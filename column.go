package admin

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"html/template"
	"iter"
	"path"
	"reflect"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/date"
)

// Column is one column of a Grid. Its methods return the column, so calls can
// be chained.
type Column[T any] struct {
	grid  *Grid[T]
	name  string
	title string
	// field is nil when the name isn't a field, which needs a display function.
	field *field
	path  relationPath
	err   error

	sortable   bool
	searchable bool
	badges     map[string]string
	image      bool
	// stored is whether the value is a file on a disk.
	stored  bool
	disk    string
	layout  string
	limit   int
	link    func(item T) string
	display func(item T) any
}

func newColumn[T any](g *Grid[T], name string) *Column[T] {
	c := &Column[T]{grid: g, name: name, title: headline(strings.ReplaceAll(name, ".", " "))}

	fields := g.fields
	last := name
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		last = name[i+1:]
		if c.path, c.err = followRelations(reflect.TypeFor[T](), name[:i]); c.err != nil {
			return c
		}
		if fields, c.err = modelFields(c.path.last); c.err != nil {
			return c
		}
		g.load(c.path.relation)
	}
	for _, f := range fields {
		if f.Name == last {
			c.field = &f
			if c.path.relation == "" {
				c.title = f.Label
			}

			return c
		}
	}
	c.err = fmt.Errorf("the model has no field %q the panel can use. Correct the name or call Display", name)

	return c
}

// check returns the column's mistake, if it has one.
func (c *Column[T]) check() error {
	plain := c.field != nil && c.path.relation == ""
	switch {
	case c.err != nil && (c.display == nil || strings.Contains(c.name, ".")):
		return c.err
	case c.sortable && !plain:
		return fmt.Errorf("the column %q can't be sorted, because it isn't a column of the model's own table", c.name)
	case c.searchable && !plain:
		return fmt.Errorf("the column %q can't be searched, because it isn't a column of the model's own table", c.name)
	case c.searchable && !canSearch(*c.field):
		return fmt.Errorf("the column %q can't be searched: only text and whole numbers can", c.name)
	case c.sortable && c.field.Kind == listKind:
		return fmt.Errorf("the column %q can't be sorted, because it holds a list", c.name)
	case c.layout != "" && (c.field == nil || c.field.Kind != timeKind && c.field.Kind != dateKind):
		return fmt.Errorf("DateTime needs a time.Time or date.Date field, and %q isn't one", c.name)
	}
	for value, color := range c.badges {
		if badgeClasses[color] == "" {
			return fmt.Errorf("the column %q has no badge color %q for %q. Use primary, success, info, warning, danger, or default", c.name, color, value)
		}
	}

	return nil
}

func canSearch(f field) bool { return f.Kind == textKind || f.whole() }

// Sortable lets the admin sort the list by clicking the column's heading.
func (c *Column[T]) Sortable() *Column[T] {
	c.sortable = true

	return c
}

// Searchable adds the column to the search box. Text matches any part of the
// column, ignoring case, and a whole number matches only an equal number.
func (c *Column[T]) Searchable() *Column[T] {
	c.searchable = true

	return c
}

// Label shows the value as a badge. colors gives some values their own color,
// by the value's text: primary, success, info, warning, danger, or default.
func (c *Column[T]) Label(colors ...map[string]string) *Column[T] {
	c.badges = map[string]string{}
	for _, m := range colors {
		for value, color := range m {
			c.badges[value] = color
		}
	}

	return c
}

// DateTime shows a time or a date in the given Go layout, in UTC:
//
//	g.Column("CreatedAt").DateTime("2 Jan 2006")
func (c *Column[T]) DateTime(layout string) *Column[T] {
	c.layout = layout

	return c
}

// Image shows the value as a small picture. It is an image's URL, or its path
// on a storage disk, as the form's Image field stores it. The default disk is
// ADMIN_UPLOAD_DISK.
func (c *Column[T]) Image(disk ...string) *Column[T] {
	c.image = true

	return c.File(disk...)
}

// File shows the value, a file's URL or its path on a storage disk, as a link
// to the file.
func (c *Column[T]) File(disk ...string) *Column[T] {
	c.stored = true
	if len(disk) > 0 {
		c.disk = disk[0]
	}

	return c
}

func (c *Column[T]) diskName() string { return cmp.Or(c.disk, c.grid.disk) }

// Limit cuts the value after a number of characters. Exports keep all of it.
func (c *Column[T]) Limit(characters int) *Column[T] {
	c.limit = characters

	return c
}

// Link makes the value a link to the URL that href returns for the row. An
// empty URL gives no link.
func (c *Column[T]) Link(href func(item T) string) *Column[T] {
	c.link = href

	return c
}

// Display shows what the function returns for the row in place of the
// field's value. Text is escaped. Return a template.HTML to show markup, and
// escape the values in it with template.HTMLEscapeString.
func (c *Column[T]) Display(show func(item T) any) *Column[T] {
	c.display = show

	return c
}

// gridCell shows one of its values: HTML, Image, Icon, each of Tags as a
// badge, or else Text. URL links to something.
type gridCell struct {
	Text string
	HTML template.HTML
	Tags []gridTag
	// Icon is "yes" or "no" for a boolean, whose word is in Text.
	Icon string
	// Image is a picture's URL.
	Image string
	URL   string
	// full is Text before Limit cut it.
	full string
}

// gridTag is a badge in the color of its CSS class.
type gridTag struct {
	Text  string
	Class string
}

// The class names are written out because Tailwind only finds whole names.
var badgeClasses = map[string]string{
	"primary": "glass-badge-primary",
	"success": "glass-badge-success",
	"info":    "glass-badge-info",
	"warning": "glass-badge-warning",
	"danger":  "glass-badge-danger",
	"default": "glass-badge bg-gray-200/80 text-gray-700",
}

func textCell(value any) gridCell { return gridCell{Text: display(reflect.ValueOf(value))} }

func tagsCell(texts []string) gridCell {
	tags := make([]gridTag, len(texts))
	for i, text := range texts {
		tags[i] = gridTag{text, badgeClasses["primary"]}
	}

	return gridCell{Tags: tags}
}

// badge returns the class for a value's text. With no colors chosen, every
// badge is primary, and otherwise the values without a color are default.
func (c *Column[T]) badge(text string) string {
	if len(c.badges) == 0 {
		return badgeClasses["primary"]
	}

	return badgeClasses[cmp.Or(c.badges[text], "default")]
}

func (c *Column[T]) cell(ctx context.Context, item T) gridCell {
	cell, value := c.content(item)
	if c.link != nil {
		cell.URL = c.link(item)
	}
	for i, tag := range cell.Tags {
		cell.Tags[i].Class = c.badge(tag.Text)
	}
	if cell.HTML != "" || len(cell.Tags) > 0 || cell.Text == "" {
		return cell
	}

	switch {
	case c.image:
		cell.Image = fileURL(ctx, c.diskName(), cell.Text)
	case c.stored:
		cell.full = cell.Text
		if cell.URL == "" {
			cell.URL = fileURL(ctx, c.diskName(), cell.Text)
		}
		cell.Text = path.Base(cell.Text)
	case c.badges != nil:
		cell.Tags, cell.Text = []gridTag{{cell.Text, c.badge(cell.Text)}}, ""
	case value.IsValid() && value.Kind() == reflect.Bool:
		cell.Icon = "no"
		if value.Bool() {
			cell.Icon = "yes"
		}
	case c.limit > 0:
		if runes := []rune(cell.Text); len(runes) > c.limit {
			cell.full = cell.Text
			cell.Text = strings.TrimSpace(string(runes[:c.limit])) + "…"
		}
	}

	return cell
}

// content returns the cell before the column's options apply, and the value
// it shows, which is the zero reflect.Value when there isn't a single one.
func (c *Column[T]) content(item T) (gridCell, reflect.Value) {
	if c.display != nil {
		switch shown := c.display(item).(type) {
		case nil:
			return gridCell{}, reflect.Value{}
		case template.HTML:
			return gridCell{HTML: shown}, reflect.Value{}
		default:
			v := reflect.ValueOf(shown)

			return gridCell{Text: c.text(v)}, indirect(v)
		}
	}

	models := c.path.values(reflect.ValueOf(item))
	if !c.path.many {
		if len(models) == 0 {
			return gridCell{}, reflect.Value{}
		}
		v := models[0].FieldByIndex(c.field.Index)

		return gridCell{Text: c.text(v)}, indirect(v)
	}

	var tags []string
	for _, m := range models {
		if text := c.text(m.FieldByIndex(c.field.Index)); text != "" {
			tags = append(tags, text)
		}
	}

	return tagsCell(tags), reflect.Value{}
}

func (c *Column[T]) text(v reflect.Value) string {
	if c.layout != "" {
		switch t := indirect(v).Interface().(type) {
		case time.Time:
			if !t.IsZero() {
				return t.UTC().Format(c.layout)
			}
		case date.Date:
			if !t.IsZero() {
				return t.Format(c.layout)
			}
		}

		return ""
	}

	return display(v)
}

// indirect follows a pointer. A nil pointer gives its type's zero value.
func indirect(v reflect.Value) reflect.Value {
	if v.Kind() != reflect.Pointer {
		return v
	}
	if v.IsNil() {
		return reflect.Zero(v.Type().Elem())
	}

	return v.Elem()
}

// Blank reports whether the cell shows nothing.
func (cell gridCell) Blank() bool {
	return cell.Text == "" && cell.HTML == "" && cell.Image == "" && cell.Icon == "" && len(cell.Tags) == 0
}

// Plain reports whether the cell shows its text, rather than markup.
func (cell gridCell) Plain() bool {
	return cell.HTML == "" && cell.Image == "" && cell.Icon == "" && len(cell.Tags) == 0
}

var tagPattern = regexp.MustCompile(`<[^>]*>`)

// plain returns the cell as text, for an export.
func (cell gridCell) plain() string {
	switch {
	case cell.HTML != "":
		return strings.TrimSpace(html.UnescapeString(tagPattern.ReplaceAllString(string(cell.HTML), " ")))
	case len(cell.Tags) > 0:
		texts := make([]string, len(cell.Tags))
		for i, tag := range cell.Tags {
			texts[i] = tag.Text
		}

		return strings.Join(texts, ", ")
	case cell.full != "":
		return cell.full
	}

	return cell.Text
}

func splitDots(name string) iter.Seq[string] { return strings.SplitSeq(name, ".") }

func joinDots(first, second string) string {
	if first == "" {
		return second
	}

	return first + "." + second
}
