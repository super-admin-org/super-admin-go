package admin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"iter"
	"log/slog"
	"math"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/numeric"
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

	prefix, suffix string
	copyable       bool
	// copies is the text that the copy button copies, or nil for the value.
	copies   func(item T) string
	download bool
	secret   bool
	// progress is the value of a full bar, or 0 without a bar.
	progress float64
	carousel bool
	table    bool
	// expand and modal return the content that a button shows.
	expand, modal func(item T) any
	modalTitle    string

	// edit is how the admin changes the value in the list, or "". edits
	// names the fields it changes, and inputs holds their form fields once
	// the resource is built. route names the update route.
	edit        string
	editOptions []Option
	edits       []string
	inputs      []*FormField[T]
	route       string

	// hidden leaves the column out until the admin picks it, help explains
	// it in its heading, and total shows its sum below the list.
	hidden bool
	help   string
	total  func(total float64) any
	qrcode bool

	// using replaces values by their text, and usingElse is the text of the
	// others, when it is set. json, markup, and fileSize choose how the value
	// shows.
	using     map[string]string
	usingElse *string
	json      bool
	markup    bool
	fileSize  bool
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
	// A JSON column of rows or of an object can show as a Table.
	t := reflect.TypeFor[T]()
	if c.path.relation != "" {
		t = c.path.last
	}
	if sf, ok := t.FieldByName(last); ok && sf.IsExported() && structured(sf.Type) {
		c.field = &field{Name: sf.Name, Column: columnName(sf), Label: headline(sf.Name), Kind: nestedKind, Type: sf.Type, Index: sf.Index}
		if c.path.relation == "" {
			c.title = c.field.Label
		}

		return c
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
	case c.sortable && c.field.many():
		return fmt.Errorf("the column %q can't be sorted, because it holds a list or a map", c.name)
	case c.layout != "" && (c.field == nil || c.field.Kind != timeKind && c.field.Kind != dateKind):
		return fmt.Errorf("DateTime needs a time.Time or date.Date field, and %q isn't one", c.name)
	case c.field != nil && c.field.Kind == nestedKind && !c.table && !c.json && c.display == nil:
		return fmt.Errorf("the column %q holds rows or an object. Call Table or JSON to show it", c.name)
	case c.sortable && c.field.Kind == nestedKind:
		return fmt.Errorf("the column %q can't be sorted, because it holds rows or an object", c.name)
	case c.progress < 0:
		return fmt.Errorf("the ProgressBar of %q needs a maximum above 0", c.name)
	case c.carousel && c.display == nil && (c.field == nil || c.field.Kind != listKind && c.field.Kind != textKind):
		return fmt.Errorf("Carousel needs a field of image paths or URLs, and %q isn't one", c.name)
	case c.total != nil && (!plain || c.field.Kind != numberKind):
		return fmt.Errorf("TotalRow needs a number field of the model's own table, and %q isn't one", c.name)
	case c.edit == "order" && (c.field == nil || c.path.relation != ""):
		return fmt.Errorf("Orderable needs a number field of the model's own table, and %q isn't one", c.name)
	case c.edit != "" && (c.expand != nil || c.modal != nil || c.copyable || c.secret || c.link != nil || c.stored || c.qrcode):
		return fmt.Errorf("the column %q can't be edited and also open, copy, hide, or link its value", c.name)
	case (c.json || c.markup || c.fileSize) && c.shownWays() > 1:
		return fmt.Errorf("the column %q shows its value in more than one way. Choose one of JSON, HTML, FileSize, Image, File, Label, ProgressBar, Carousel, and Table", c.name)
	}
	for value, color := range c.badges {
		if badgeClasses[color] == "" {
			return fmt.Errorf("the column %q has no badge color %q for %q. Use primary, success, info, warning, danger, or default", c.name, color, value)
		}
	}

	return nil
}

// shownWays counts the options that choose how the value shows.
func (c *Column[T]) shownWays() int {
	ways := 0
	for _, on := range []bool{c.stored, c.badges != nil, c.progress != 0, c.carousel, c.table, c.json, c.markup, c.fileSize} {
		if on {
			ways++
		}
	}

	return ways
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

// Copyable adds a button that copies the value, or the text that the function
// returns for the row.
func (c *Column[T]) Copyable(text ...func(item T) string) *Column[T] {
	c.copyable = true
	if len(text) > 0 {
		c.copies = text[0]
	}

	return c
}

// Prefix and Suffix show a text before and after the value, such as a unit.
// Exports leave them out.
func (c *Column[T]) Prefix(text string) *Column[T] {
	c.prefix = text

	return c
}

// Suffix shows a text after the value. See Prefix.
func (c *Column[T]) Suffix(text string) *Column[T] {
	c.suffix = text

	return c
}

// ProgressBar shows a number as a bar. The bar is full at max, which is 100
// without one.
func (c *Column[T]) ProgressBar(max ...float64) *Column[T] {
	c.progress = 100
	if len(max) > 0 {
		c.progress = max[0]
		if c.progress == 0 {
			c.progress = -1
		}
	}

	return c
}

// Secret hides the value behind dots until the admin clicks it. The value is
// still in the page, so don't use it for what the admin may not see.
func (c *Column[T]) Secret() *Column[T] {
	c.secret = true

	return c
}

// Downloadable shows a file, as File does, with a link that downloads it.
func (c *Column[T]) Downloadable(disk ...string) *Column[T] {
	c.download = true

	return c.File(disk...)
}

// Carousel shows a list of images, or one image, as small pictures that open
// larger. Each is a URL, or a path on a storage disk, as MultipleImage stores
// it.
func (c *Column[T]) Carousel(disk ...string) *Column[T] {
	c.carousel = true
	if len(disk) > 0 {
		c.disk = disk[0]
	}

	return c
}

// Table shows rows as a small table: a db.JSON of a slice of structs, of a
// struct, or of a map[string]string, or such a value of Display.
func (c *Column[T]) Table() *Column[T] {
	c.table = true

	return c
}

// Expand shows a button that opens what content returns for the row below it.
// The content is a Widget, a template.HTML, or text:
//
//	g.Column("Title").Expand(func(post models.Post) any { return admin.Text(post.Body) })
//
// The button shows the column's value, or "Show" without one.
func (c *Column[T]) Expand(content func(item T) any) *Column[T] {
	c.expand = content

	return c
}

// Modal shows a button that opens what content returns for the row in a
// dialog with the title. It takes content as Expand does.
func (c *Column[T]) Modal(title string, content func(item T) any) *Column[T] {
	c.modal, c.modalTitle = content, title

	return c
}

// Using shows each value as its text in values, such as a code as its name.
// A value's key is its text as the column shows it, and true or false for a
// bool. Values that aren't keys show as they are, or as fallback when it is
// given:
//
//	g.Column("Status").Using(map[string]string{"1": "Open", "2": "Closed"}, "Unknown")
func (c *Column[T]) Using(values map[string]string, fallback ...string) *Column[T] {
	c.using = values
	if len(fallback) > 0 {
		c.usingElse = &fallback[0]
	}

	return c
}

// JSON shows the value as indented JSON: a db.JSON field, a slice, a struct,
// or a text that holds JSON.
func (c *Column[T]) JSON() *Column[T] {
	c.json = true

	return c
}

// HTML shows the value as markup, without escaping it. Only use it for markup
// that the application wrote or cleaned, because markup from a user can run
// scripts in the admin's browser.
func (c *Column[T]) HTML() *Column[T] {
	c.markup = true

	return c
}

// FileSize shows a number of bytes in B, KB, MB, GB, or TB, such as "1.5 MB".
func (c *Column[T]) FileSize() *Column[T] {
	c.fileSize = true

	return c
}

// jsonText returns a value as indented JSON. A text that holds JSON is
// indented, and other text shows as it is.
func jsonText(v reflect.Value) string {
	v = indirect(v)
	if v.Kind() == reflect.String {
		var out bytes.Buffer
		if json.Indent(&out, []byte(v.String()), "", "  ") == nil {
			return out.String()
		}

		return v.String()
	}
	out, err := json.MarshalIndent(v.Interface(), "", "  ")
	if err != nil {
		return display(v)
	}

	return string(out)
}

// fileSize returns a number of bytes in the largest unit below it.
func fileSize(size float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	unit := 0
	for math.Abs(size) >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}

	return strconv.FormatFloat(math.Round(size*100)/100, 'f', -1, 64) + " " + units[unit]
}

// gridCell shows one of its values: HTML, Image, Icon, each of Tags as a
// badge, or else Text. URL links to something.
type gridCell struct {
	Text string
	HTML template.HTML
	// Code is preformatted text, such as JSON.
	Code string
	Tags []gridTag
	// Icon is "yes" or "no" for a boolean, whose word is in Text.
	Icon string
	// Image is a picture's URL.
	Image string
	URL   string
	// full is Text before Limit cut it.
	full string

	// Prefix and Suffix are shown around the value.
	Prefix, Suffix string
	// Copy is the text that a copy button copies, and "" without one.
	Copy string
	// Download is whether the link downloads a file.
	Download bool
	// Secret is whether the text is hidden until the admin clicks it.
	Secret bool
	// Progress is the percentage of a bar, and nil without one.
	Progress *float64
	// Images are the pictures of a carousel.
	Images []string
	// Table is a small table of rows.
	Table *gridTable
	// Detail is the content of an Expand or a Modal.
	Detail *gridDetail
	// Edit is the editor of a cell that the admin can change in the list.
	Edit *gridEdit
}

// gridTable is a small table in a cell.
type gridTable struct {
	Headers []string
	Rows    [][]string
}

// gridDetail is the content that a cell's button opens.
type gridDetail struct {
	// Kind is "expand" or "modal".
	Kind  string
	ID    string
	Title string
	// Label is the text of the button, and Icon the icon before it.
	Label   string
	Icon    string
	Content template.HTML
	// InRow is whether a list shows the content in a row of its own.
	InRow bool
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
	cell = c.shape(ctx, cell, value)
	if !cell.Blank() && cell.Table == nil && len(cell.Images) == 0 {
		cell.Prefix, cell.Suffix = c.prefix, c.suffix
		if c.copyable && cell.Plain() {
			cell.Copy = cmp.Or(cell.full, cell.Text)
			if c.copies != nil {
				cell.Copy = c.copies(item)
			}
		}
		cell.Secret = c.secret && cell.Plain()
	}
	for _, d := range []struct {
		kind    string
		content func(item T) any
	}{{"expand", c.expand}, {"modal", c.modal}} {
		if d.content == nil {
			continue
		}
		label := cell.plain()
		if label == "" {
			label = "Show"
		}
		cell = gridCell{full: cell.plain(), Detail: &gridDetail{Kind: d.kind, ID: nextDetailID(), Title: c.modalTitle, Label: label, Content: detailContent(ctx, d.content(item))}}
	}
	if c.qrcode && cell.Detail == nil {
		cell = qrCell(ctx, cell)
	}
	if c.route != "" {
		cell = c.editable(ctx, item, cell)
	}

	return cell
}

// detailIDs numbers the contents of Expand and Modal, which need an element
// ID that no other cell of the page has.
var detailIDs atomic.Uint64

func nextDetailID() string { return fmt.Sprintf("cell-detail-%d", detailIDs.Add(1)) }

// detailContent renders the content of an Expand or a Modal.
func detailContent(ctx context.Context, content any) template.HTML {
	switch content := content.(type) {
	case nil:
		return ""
	case Widget:
		shown, err := renderWidget(ctx, content)
		if err != nil {
			slog.ErrorContext(ctx, "super admin: a cell's content failed", "error", err)

			return template.HTML(template.HTMLEscapeString("The content can't be shown."))
		}

		return shown
	case template.HTML:
		return content
	}

	return template.HTML(template.HTMLEscapeString(display(reflect.ValueOf(content))))
}

// shape applies the column's options to the cell.
func (c *Column[T]) shape(ctx context.Context, cell gridCell, value reflect.Value) gridCell {
	switch {
	case c.table:
		if value.IsValid() {
			cell = gridCell{Table: tableOf(value)}
		}

		return cell
	case c.carousel:
		var images []string
		if value.IsValid() {
			if elem, ok := listElem(value.Type()); ok && elem.Kind() == reflect.String {
				images = value.Field(0).Interface().([]string)
			} else if value.Kind() == reflect.String && value.String() != "" {
				images = []string{value.String()}
			}
		}
		urls := make([]string, 0, len(images))
		for _, image := range images {
			if image != "" {
				urls = append(urls, fileURL(ctx, c.diskName(), image))
			}
		}
		cell = gridCell{Images: urls, full: strings.Join(images, ", ")}

		return cell
	case c.json:
		if value.IsValid() {
			cell = gridCell{Code: jsonText(value)}
		}

		return cell
	}
	if cell.HTML != "" || len(cell.Tags) > 0 || cell.Text == "" {
		return cell
	}

	switch {
	case c.markup:
		cell.HTML, cell.Text = template.HTML(cell.Text), ""
	case c.fileSize:
		if number, ok := numberOf(value); ok {
			cell.Text = fileSize(number)
		}
	case c.progress > 0:
		if number, ok := numberOf(value); ok {
			percent := min(max(number/c.progress*100, 0), 100)
			cell.Progress = &percent
		}
	case c.image:
		cell.Image = fileURL(ctx, c.diskName(), cell.Text)
	case c.stored:
		cell.full = cell.Text
		if cell.URL == "" {
			cell.URL = fileURL(ctx, c.diskName(), cell.Text)
		}
		cell.Text, cell.Download = path.Base(cell.Text), c.download
	case c.badges != nil:
		cell.Tags, cell.Text = []gridTag{{cell.Text, c.badge(cell.Text)}}, ""
	case value.IsValid() && value.Kind() == reflect.Bool && c.using == nil:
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
	if c.using != nil {
		key := display(v)
		if value := indirect(v); value.Kind() == reflect.Bool {
			key = strconv.FormatBool(value.Bool())
		}
		if text, ok := c.using[key]; ok {
			return text
		}
		if c.usingElse != nil {
			return *c.usingElse
		}

		return c.shownText(v)
	}

	return c.shownText(v)
}

// shownText returns the value as text, in the column's layout.
func (c *Column[T]) shownText(v reflect.Value) string {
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

// numberOf returns a number field's value as a float.
func numberOf(v reflect.Value) (float64, bool) {
	if !v.IsValid() {
		return 0, false
	}
	if n, ok := v.Interface().(numeric.Decimal); ok {
		return n.Float64(), true
	}
	switch {
	case v.CanInt():
		return float64(v.Int()), true
	case v.CanUint():
		return float64(v.Uint()), true
	case v.CanFloat():
		return v.Float(), true
	}

	return 0, false
}

// structured reports whether t is a db.JSON of a struct, of a slice of
// structs, or of a map[string]string.
func structured(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.PkgPath() != reflect.TypeFor[db.JSON[int]]().PkgPath() || !strings.HasPrefix(t.Name(), "JSON[") {
		return false
	}
	inner := t.Field(0).Type
	if inner.Kind() == reflect.Slice {
		inner = inner.Elem()
	}

	return inner.Kind() == reflect.Struct && inner != timeType && inner != dateType && inner != decimalType || isTextMap(t)
}

// tableOf returns rows as a small table: a slice of structs, a struct, or a
// map, as they are or in a db.JSON.
func tableOf(v reflect.Value) *gridTable {
	v = indirect(v)
	if v.Kind() == reflect.Struct && strings.HasPrefix(v.Type().Name(), "JSON[") && v.Type().PkgPath() == reflect.TypeFor[db.JSON[int]]().PkgPath() {
		v = v.Field(0)
	}
	t := &gridTable{}
	switch v.Kind() {
	case reflect.Map:
		t.Headers = []string{"Key", "Value"}
		for _, entry := range mapEntries(v) {
			t.Rows = append(t.Rows, []string{entry.Key, entry.Value})
		}

		return t
	case reflect.Struct:
		t.Headers = []string{"Field", "Value"}
		for i := range v.NumField() {
			if sf := v.Type().Field(i); sf.IsExported() {
				t.Rows = append(t.Rows, []string{headline(sf.Name), display(v.Field(i))})
			}
		}

		return t
	case reflect.Slice:
		elem := v.Type().Elem()
		if elem.Kind() != reflect.Struct {
			for i := range v.Len() {
				t.Rows = append(t.Rows, []string{display(v.Index(i))})
			}

			return t
		}
		var fields []int
		for i := range elem.NumField() {
			if sf := elem.Field(i); sf.IsExported() {
				fields = append(fields, i)
				t.Headers = append(t.Headers, headline(sf.Name))
			}
		}
		for i := range v.Len() {
			row := make([]string, len(fields))
			for j, k := range fields {
				row[j] = display(v.Index(i).Field(k))
			}
			t.Rows = append(t.Rows, row)
		}
	}

	return t
}

// Percent is the width of a progress bar.
func (cell gridCell) Percent() string {
	if cell.Progress == nil {
		return "0"
	}

	return strconv.FormatFloat(*cell.Progress, 'f', 1, 64)
}

// Blank reports whether the cell shows nothing.
func (cell gridCell) Blank() bool {
	return cell.Text == "" && cell.HTML == "" && cell.Code == "" && cell.Image == "" && cell.Icon == "" && len(cell.Tags) == 0 &&
		cell.Table == nil && len(cell.Images) == 0 && cell.Detail == nil && cell.Edit == nil
}

// Plain reports whether the cell shows its text, rather than markup.
func (cell gridCell) Plain() bool {
	return cell.HTML == "" && cell.Code == "" && cell.Image == "" && cell.Icon == "" && len(cell.Tags) == 0 &&
		cell.Progress == nil && cell.Table == nil && len(cell.Images) == 0 && cell.Detail == nil && cell.Edit == nil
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
	case cell.Code != "":
		return cell.Code
	case cell.Table != nil:
		rows := make([]string, len(cell.Table.Rows))
		for i, row := range cell.Table.Rows {
			rows[i] = strings.Join(row, " ")
		}

		return strings.Join(rows, "; ")
	case cell.Detail != nil, cell.Edit != nil:
		return ""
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
