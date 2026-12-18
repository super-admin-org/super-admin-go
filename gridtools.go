package admin

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"slices"
	"strconv"

	"go.laravel.com/model"
)

// Hide leaves the column out of the list until the admin picks it in the
// column selector.
func (c *Column[T]) Hide() *Column[T] {
	c.hidden = true

	return c
}

// Help shows a question mark in the column's heading, which shows text.
func (c *Column[T]) Help(text string) *Column[T] {
	c.help = text

	return c
}

// TotalRow shows the sum of the column below the list: the sum over every row
// that the search and the filters leave, not only the page. format shows the
// sum, as a Widget, a template.HTML, or text; without it the sum shows as a
// number.
//
//	g.Column("Price").TotalRow(func(total float64) any { return fmt.Sprintf("$%.2f", total) })
func (c *Column[T]) TotalRow(format ...func(total float64) any) *Column[T] {
	c.total = func(total float64) any { return strconv.FormatFloat(total, 'f', -1, 64) }
	if len(format) > 0 {
		c.total = format[0]
	}

	return c
}

// QRCode shows a button that opens a QR code of the value, such as a link to
// open on a phone.
func (c *Column[T]) QRCode() *Column[T] {
	c.qrcode = true

	return c
}

// Header shows content above the list. content receives the query of the rows
// that the search and the filters leave, for figures about them, and returns a
// Widget, a template.HTML, or text.
//
//	g.Header(func(ctx context.Context, rows *model.Builder[models.Order]) any {
//		n, _ := rows.Where("paid", "=", false).Count(ctx)
//		return admin.Alert{Style: "warning", Text: fmt.Sprint(n, " unpaid")}
//	})
func (g *Grid[T]) Header(content func(ctx context.Context, rows *model.Builder[T]) any) {
	g.header = content
}

// Footer shows content below the list, as Header does above it.
func (g *Grid[T]) Footer(content func(ctx context.Context, rows *model.Builder[T]) any) {
	g.footer = content
}

// FixHeader keeps the headings in view while the list scrolls.
func (g *Grid[T]) FixHeader() { g.fixHeader = true }

// FixColumns keeps the first head columns, after the checkboxes, and the last
// tail columns in view while the list scrolls sideways. The buttons of each
// row count as the last column, so FixColumns(1, 1) keeps the first column
// and the buttons.
func (g *Grid[T]) FixColumns(head, tail int) {
	g.fixHead, g.fixTail = max(head, 0), max(tail, 0)
}

// DoubleClick opens a row's edit page when the admin double-clicks it, or its
// detail page when the rows can't be edited.
func (g *Grid[T]) DoubleClick() { g.doubleClick = true }

// HotKeys lets the admin use keys on the list: s to search, f to open the
// filters, c to create a row, r to load the list again, and the left and right
// arrows to go to the page before and after.
func (g *Grid[T]) HotKeys() { g.hotKeys = true }

// HideColumnSelector leaves out the menu where the admin picks the columns
// the list shows.
func (g *Grid[T]) HideColumnSelector() { g.noSelector = true }

// pickColumns returns the columns that the list shows: those the admin picked
// in the column selector, or else those that aren't hidden.
func (l *listing[T]) pickColumns() []*Column[T] {
	picked := l.params.texts(l.params.prefix + "_columns[]")
	var columns []*Column[T]
	for _, c := range l.grid.columns {
		if slices.Contains(picked, c.name) {
			columns = append(columns, c)
		}
	}
	if len(columns) > 0 && !l.grid.noSelector {
		return columns
	}
	for _, c := range l.grid.columns {
		if !c.hidden {
			columns = append(columns, c)
		}
	}

	return columns
}

// columnChoice is a column in the column selector.
type columnChoice struct {
	Name, Label string
	Shown       bool
}

func (l *listing[T]) columnChoices() []columnChoice {
	if l.grid.noSelector || len(l.grid.columns) < 2 {
		return nil
	}
	choices := make([]columnChoice, len(l.grid.columns))
	for i, c := range l.grid.columns {
		choices[i] = columnChoice{Name: c.name, Label: c.title, Shown: slices.Contains(l.columns, c)}
	}

	return choices
}

// totals returns the cells of the total row, or nil without one.
func (l *listing[T]) totals(ctx context.Context) ([]gridCell, error) {
	if !slices.ContainsFunc(l.columns, func(c *Column[T]) bool { return c.total != nil }) {
		return nil, nil
	}
	cells := make([]gridCell, len(l.columns))
	for i, c := range l.columns {
		if c.total == nil {
			continue
		}
		var sum float64
		if !l.invalid {
			var err error
			if sum, err = l.query.Reorder().Sum[float64](ctx, c.field.Column); err != nil {
				return nil, err
			}
		}
		cells[i] = shownCell(ctx, c.total(sum))
	}

	return cells, nil
}

// shownCell is a cell that shows content: a Widget, a template.HTML, or text.
func shownCell(ctx context.Context, content any) gridCell {
	switch text := content.(type) {
	case nil:
		return gridCell{}
	case string:
		return gridCell{Text: text}
	}

	return gridCell{HTML: detailContent(ctx, content)}
}

// around returns the content above and below the list.
func (l *listing[T]) around(ctx context.Context) (header, footer template.HTML) {
	for _, part := range []struct {
		content func(context.Context, *model.Builder[T]) any
		shown   *template.HTML
	}{{l.grid.header, &header}, {l.grid.footer, &footer}} {
		if part.content != nil {
			*part.shown = detailContent(ctx, part.content(ctx, l.query.Reorder()))
		}
	}

	return header, footer
}

// qrCell is a button that opens a QR code of the cell's text.
func qrCell(ctx context.Context, cell gridCell) gridCell {
	text := cell.plain()
	if text == "" {
		return cell
	}
	code, err := qrSVG(text)
	if err != nil {
		slog.WarnContext(ctx, "super admin: a QR code can't hold this text", "error", err)

		return cell
	}

	return gridCell{full: text, Detail: &gridDetail{
		Kind: "modal", ID: nextDetailID(), Title: "QR code", Label: text, Icon: "icon-qrcode",
		Content: template.HTML(`<div class="mx-auto w-56">`) + code + template.HTML(`</div><p class="mt-3 break-all text-center text-xs text-gray-500">`+template.HTMLEscapeString(text)+`</p>`),
	}}
}

// Filter adds a filter of the column's field to its heading. Without build the
// filter fits the field: Like for text, Equal for a bool, and Between for a
// number or a time. build adds another filter of the field:
//
//	g.Column("Status").Filter(func(f *admin.Filter[models.Post]) *admin.FilterInput {
//		return f.In("Status").Select(admin.Choice("draft", "Draft"), admin.Choice("live", "Live"))
//	})
func (c *Column[T]) Filter(build ...func(f *Filter[T]) *FilterInput) *Column[T] {
	if c.field == nil || c.path.relation != "" || c.field.Kind == nestedKind {
		c.grid.fail(fmt.Errorf("the column %q can't have a filter, because it doesn't show a field of the model's own table", c.name))
		return c
	}
	f := &c.grid.filter
	var in *FilterInput
	switch {
	case len(build) > 0:
		in = build[0](f)
	case c.field.Kind == textKind:
		in = f.Like(c.field.Name, c.title)
	case c.field.Kind == numberKind, c.field.Kind == timeKind, c.field.Kind == dateKind:
		in = f.Between(c.field.Name, c.title)
	default:
		in = f.Equal(c.field.Name, c.title)
	}
	if in == nil || in.field.Name != c.field.Name {
		c.grid.fail(fmt.Errorf("the filter in the heading of %q must be a filter of its field %q", c.name, c.field.Name))
		return c
	}
	in.header = true

	return c
}

// QuickCreate adds a row of inputs above the list that creates a row without
// opening the create page. names are the Go fields of the form's fields that
// it shows. It must show every field that the create page requires, and the
// form's rules check what it sends.
//
//	g.QuickCreate("Title", "Status")
func (g *Grid[T]) QuickCreate(names ...string) { g.quickNames = names }

// linkQuickCreate finds the form's fields of the quick create row.
func (res *ResourceOf[T]) linkQuickCreate() error {
	g := res.grid
	if len(g.quickNames) == 0 {
		return nil
	}
	if res.readOnly {
		return fmt.Errorf("QuickCreate needs the resource's create page")
	}
	g.quick = nil
	for _, name := range g.quickNames {
		ff := res.form.fieldNamed(name)
		if ff == nil {
			return fmt.Errorf("QuickCreate shows %q, but the form has no field %q", name, name)
		}
		if ff.uploads() || ff.nest != nil || ff.locked() {
			return fmt.Errorf("QuickCreate can't show %q, which uploads files, holds rows, or is locked", name)
		}
		g.quick = append(g.quick, ff)
	}
	for _, ff := range res.form.fields {
		if ff.mustFill(nil) && ff.initial == nil && !slices.Contains(g.quick, ff) {
			return fmt.Errorf("QuickCreate must show %q, which the create page requires", ff.name)
		}
	}

	return nil
}

// quickFields returns the inputs of the quick create row.
func (g *Grid[T]) quickFields(ctx context.Context) ([]formField, error) {
	var shown []formField
	for _, ff := range g.quick {
		fields, err := ff.show(ctx, nil)
		if err != nil {
			return nil, err
		}
		shown = append(shown, fields...)
	}

	return shown, nil
}

// first returns the first of two results.
func first[A, B any](a A, _ B) A { return a }
