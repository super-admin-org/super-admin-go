package admin

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/view"
)

// Widget is a piece of a page: a Box, an InfoBox, a Table, Tabs, an Alert, a
// Callout, a Carousel, a Collapse, a View, Text, or HTML, or a Row or Stack of
// others. Widgets escape the text
// they show. Only HTML, and a template.HTML in a Table, is shown as markup.
//
// An application can add its own by writing Render.
type Widget interface {
	Render(ctx context.Context) (template.HTML, error)
}

// Text is a paragraph of escaped text. It keeps its line breaks.
type Text string

// HTML is markup, shown as it is. Escape the values in it with
// template.HTMLEscapeString.
type HTML template.HTML

// View shows one of the application's views, without the panel's layout.
type View struct {
	Name string
	Data any
}

// Stack shows widgets below each other.
type Stack []Widget

// Row shows widgets next to each other, and below each other on a phone. They
// share the width equally, except the ones in a Span.
type Row []Widget

// Span gives a widget in a Row a width of 1 to 12 twelfths of the row.
type Span struct {
	Width   int
	Content Widget
}

// Box is a card with a title.
type Box struct {
	Title   string
	Content Widget
	Footer  Widget
	// Collapsible lets the admin fold the box by its title, and Collapsed
	// shows it folded. A box needs a Title to fold.
	Collapsible bool
	Collapsed   bool
}

// InfoBox shows one number, such as a count of rows, with an icon and a link.
type InfoBox struct {
	Title string
	Value any
	// Icon is a class of the panel's icon font, such as "icon-users".
	Icon string
	// Color is primary, success, info, warning, or danger. The default is
	// primary.
	Color string
	URL   string
	// Link is the link's text. The default is "More".
	Link string
}

// Table shows rows of values. A value may be a Widget or a template.HTML, and
// anything else is shown as escaped text, as in a list.
type Table struct {
	Headers []string
	Rows    [][]any
	// Empty is the text for a table without rows. The default is "No rows
	// yet.".
	Empty string
}

// Tabs shows the content of one tab at a time.
type Tabs []Tab

// Tab is one of Tabs. A tab with a URL is a link, and has no Content.
type Tab struct {
	Title   string
	Content Widget
	URL     string
	// Active is whether the tab is open at first. The default is the first
	// tab with content.
	Active bool
}

// Alert is a colored message.
type Alert struct {
	// Style is success, info, warning, or danger. The default is info.
	Style string
	Title string
	Text  string
	// Dismissible adds a button that hides the alert until the next request.
	Dismissible bool
}

// Callout is a note with a colored edge, for a remark beside other content.
type Callout struct {
	// Style is danger, warning, info, or success. The default is danger.
	Style string
	Title string
	Text  string
}

// Carousel shows pictures one at a time, with buttons to the others.
type Carousel struct {
	Title  string
	Slides []Slide
	// Height is the height of the pictures in pixels. The default is 300.
	Height int
}

// Slide is a picture of a Carousel: its URL, and a caption below it.
type Slide struct {
	Image   string
	Caption string
}

// Collapse shows titles that the admin opens to see their content. Opening
// one closes the others.
type Collapse []CollapseItem

// CollapseItem is one of a Collapse. Open shows it open at first.
type CollapseItem struct {
	Title   string
	Content Widget
	Open    bool
}

// render renders one of the panel's partials.
func render(ctx context.Context, name string, data any) (template.HTML, error) {
	html, err := view.Render(ctx, viewName(ctx, name), data)

	return template.HTML(html), err
}

// renderWidget renders a widget, which may be nil.
func renderWidget(ctx context.Context, w Widget) (template.HTML, error) {
	if w == nil {
		return "", nil
	}

	return w.Render(ctx)
}

// Render implements Widget.
func (t Text) Render(context.Context) (template.HTML, error) {
	return template.HTML(`<p class="text-sm text-gray-700 whitespace-pre-line">` + template.HTMLEscapeString(string(t)) + `</p>`), nil
}

// Render implements Widget.
func (h HTML) Render(context.Context) (template.HTML, error) { return template.HTML(h), nil }

// Render implements Widget.
func (v View) Render(ctx context.Context) (template.HTML, error) {
	html, err := view.Render(ctx, v.Name, v.Data)

	return template.HTML(html), err
}

// Render implements Widget.
func (s Stack) Render(ctx context.Context) (template.HTML, error) {
	cells := make([]rowCell, len(s))
	for i, w := range s {
		html, err := renderWidget(ctx, w)
		if err != nil {
			return "", err
		}
		cells[i].HTML = html
	}

	return render(ctx, "widgets.row", rowData{Class: "space-y-4", Cells: cells})
}

type rowData struct {
	Class string
	Cells []rowCell
}

type rowCell struct {
	Class string
	HTML  template.HTML
}

// The class names are written out because Tailwind only finds whole names.
var (
	equalColumns = map[int]string{
		1: "grid-cols-1",
		2: "grid-cols-1 lg:grid-cols-2",
		3: "grid-cols-1 lg:grid-cols-3",
		4: "grid-cols-1 sm:grid-cols-2 xl:grid-cols-4",
		5: "grid-cols-1 sm:grid-cols-2 xl:grid-cols-5",
		6: "grid-cols-1 sm:grid-cols-2 xl:grid-cols-6",
	}
	spans = map[int]string{
		1: "lg:col-span-1", 2: "lg:col-span-2", 3: "lg:col-span-3", 4: "lg:col-span-4",
		5: "lg:col-span-5", 6: "lg:col-span-6", 7: "lg:col-span-7", 8: "lg:col-span-8",
		9: "lg:col-span-9", 10: "lg:col-span-10", 11: "lg:col-span-11", 12: "lg:col-span-12",
	}
)

// Render implements Widget.
func (row Row) Render(ctx context.Context) (template.HTML, error) {
	if len(row) == 0 {
		return "", nil
	}
	data := rowData{Cells: make([]rowCell, len(row))}

	used, spanned := 0, 0
	for _, w := range row {
		if span, ok := w.(Span); ok {
			if span.Width < 1 || span.Width > 12 {
				return "", fmt.Errorf("super admin: a Span is 1 to 12 wide, not %d", span.Width)
			}
			used += span.Width
			spanned++
		}
	}
	// The other widgets share what the spans leave of the 12 columns.
	share := 12
	if rest := len(row) - spanned; rest > 0 {
		share = max((12-used)/rest, 1)
	}
	data.Class = "grid gap-4 grid-cols-1 lg:grid-cols-12"
	if spanned == 0 {
		data.Class = "grid gap-4 " + equalColumns[min(len(row), 6)]
	}

	for i, w := range row {
		if spanned > 0 {
			data.Cells[i].Class = spans[share]
		}
		if span, ok := w.(Span); ok {
			data.Cells[i].Class, w = spans[span.Width], span.Content
		}
		var err error
		if data.Cells[i].HTML, err = renderWidget(ctx, w); err != nil {
			return "", err
		}
	}

	return render(ctx, "widgets.row", data)
}

// Render implements Widget. Outside a Row, a Span has no width.
func (s Span) Render(ctx context.Context) (template.HTML, error) { return renderWidget(ctx, s.Content) }

// Render implements Widget.
func (b Box) Render(ctx context.Context) (template.HTML, error) {
	content, err := renderWidget(ctx, b.Content)
	if err != nil {
		return "", err
	}
	footer, err := renderWidget(ctx, b.Footer)
	if err != nil {
		return "", err
	}

	return render(ctx, "widgets.box", map[string]any{
		"Title": b.Title, "Content": content, "Footer": footer,
		"Collapsible": (b.Collapsible || b.Collapsed) && b.Title != "", "Collapsed": b.Collapsed,
	})
}

var infoBoxClasses = map[string]string{
	"primary": "bg-primary-100 text-primary-600",
	"success": "bg-emerald-100 text-emerald-600",
	"info":    "bg-sky-100 text-sky-600",
	"warning": "bg-amber-100 text-amber-600",
	"danger":  "bg-red-100 text-red-600",
}

// Render implements Widget.
func (b InfoBox) Render(ctx context.Context) (template.HTML, error) {
	class, err := styleOf("InfoBox", infoBoxClasses, b.Color, "primary")
	if err != nil {
		return "", err
	}
	value, err := widgetValue(ctx, b.Value)
	if err != nil {
		return "", err
	}
	link := b.Link
	if link == "" {
		link = "More"
	}

	return render(ctx, "widgets.info-box", map[string]any{
		"Title": b.Title, "Value": value, "Icon": b.Icon, "Class": class, "URL": b.URL, "Link": link,
	})
}

// Render implements Widget.
func (t Table) Render(ctx context.Context) (template.HTML, error) {
	rows := make([][]template.HTML, len(t.Rows))
	span := len(t.Headers)
	for i, row := range t.Rows {
		rows[i] = make([]template.HTML, len(row))
		span = max(span, len(row))
		for j, value := range row {
			var err error
			if rows[i][j], err = widgetValue(ctx, value); err != nil {
				return "", err
			}
		}
	}
	empty := t.Empty
	if empty == "" {
		empty = "No rows yet."
	}

	return render(ctx, "widgets.table", map[string]any{
		"Headers": t.Headers, "Rows": rows, "Empty": empty, "Span": max(span, 1),
	})
}

// widgetValue shows a value: a widget, markup, or anything else as text.
func widgetValue(ctx context.Context, value any) (template.HTML, error) {
	switch value := value.(type) {
	case nil:
		return "", nil
	case Widget:
		return value.Render(ctx)
	case template.HTML:
		return value, nil
	}

	return template.HTML(template.HTMLEscapeString(display(reflect.ValueOf(value)))), nil
}

// Render implements Widget.
func (tabs Tabs) Render(ctx context.Context) (template.HTML, error) {
	type shownTab struct {
		ID, Title, URL string
		Content        template.HTML
		Active         bool
	}
	active := slices.IndexFunc(tabs, func(tab Tab) bool { return tab.Active && tab.URL == "" })
	if active < 0 {
		active = slices.IndexFunc(tabs, func(tab Tab) bool { return tab.URL == "" })
	}

	// A page may have several Tabs, so each gets IDs of its own.
	id := "tab-" + strings.ToLower(rand.Text()[:10])
	shown := make([]shownTab, len(tabs))
	for i, tab := range tabs {
		content, err := renderWidget(ctx, tab.Content)
		if err != nil {
			return "", err
		}
		shown[i] = shownTab{ID: fmt.Sprintf("%s-%d", id, i+1), Title: tab.Title, URL: tab.URL, Content: content, Active: i == active}
	}

	return render(ctx, "widgets.tabs", shown)
}

var (
	alertClasses = map[string]string{
		"success": "glass-alert-success",
		"info":    "glass-alert-info",
		"warning": "glass-alert-warning",
		"danger":  "glass-alert-danger",
	}
	alertIcons = map[string]string{
		"success": "icon-check-circle",
		"info":    "icon-info-circle",
		"warning": "icon-exclamation-triangle",
		"danger":  "icon-exclamation-circle",
	}
)

// Render implements Widget.
func (a Alert) Render(ctx context.Context) (template.HTML, error) {
	class, err := styleOf("Alert", alertClasses, a.Style, "info")
	if err != nil {
		return "", err
	}
	icon, _ := styleOf("Alert", alertIcons, a.Style, "info")

	return render(ctx, "widgets.alert", map[string]any{
		"Title": a.Title, "Text": a.Text, "Class": class, "Icon": icon, "Dismissible": a.Dismissible,
	})
}

var calloutClasses = map[string]string{
	"success": "callout-success",
	"info":    "callout-info",
	"warning": "callout-warning",
	"danger":  "callout-danger",
}

// Render implements Widget.
func (c Callout) Render(ctx context.Context) (template.HTML, error) {
	class, err := styleOf("Callout", calloutClasses, c.Style, "danger")
	if err != nil {
		return "", err
	}

	return render(ctx, "widgets.callout", map[string]any{"Title": c.Title, "Text": c.Text, "Class": class})
}

// Render implements Widget.
func (c Carousel) Render(ctx context.Context) (template.HTML, error) {
	if c.Height < 0 {
		return "", errors.New("super admin: a Carousel's Height can't be below 0")
	}

	type shownSlide struct {
		Slide
		// Label is the slide's place, such as "2 of 5".
		Label string
	}
	slides := make([]shownSlide, len(c.Slides))
	for i, slide := range c.Slides {
		slides[i] = shownSlide{slide, fmt.Sprintf("%d of %d", i+1, len(c.Slides))}
	}

	return render(ctx, "widgets.carousel", map[string]any{
		"ID": "carousel-" + strings.ToLower(rand.Text()[:10]), "Title": c.Title, "Slides": slides, "Height": cmp.Or(c.Height, 300),
	})
}

// Render implements Widget.
func (c Collapse) Render(ctx context.Context) (template.HTML, error) {
	type shownItem struct {
		Title   string
		Content template.HTML
		Open    bool
	}
	items := make([]shownItem, len(c))
	for i, item := range c {
		content, err := renderWidget(ctx, item.Content)
		if err != nil {
			return "", err
		}
		items[i] = shownItem{item.Title, content, item.Open}
	}

	// The items of one Collapse share a name, so the browser opens one at a
	// time.
	return render(ctx, "widgets.collapse", map[string]any{"Name": "collapse-" + strings.ToLower(rand.Text()[:10]), "Items": items})
}

// styleOf returns the class for a widget's color. A misspelled one is an
// error, so it shows up the first time the page opens.
func styleOf(widget string, classes map[string]string, name, fallback string) (string, error) {
	if name == "" {
		name = fallback
	}
	class, ok := classes[name]
	if !ok {
		return "", errors.New("super admin: " + widget + " has no color \"" + name + "\". Use " +
			strings.Join(slices.Sorted(maps.Keys(classes)), ", "))
	}

	return class, nil
}
