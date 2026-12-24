package admin

import (
	"errors"
	"fmt"
	"html/template"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/web"
)

// Show describes a resource's detail page. Configure it with ResourceOf.Show:
//
//	admin.NewResource[models.Post]("posts", "Posts").Show(func(s *admin.Show[models.Post]) {
//		s.Field("Title")
//		s.Field("Status").Label()
//		s.Field("Cover").Image()
//		s.One("User", "Author", func(s *admin.Show[models.User]) {
//			s.Field("Name")
//		})
//		s.Many("Comments", "Comments", func(g *admin.Grid[models.Comment]) {
//			g.Column("Body").Limit(80)
//			g.Column("CreatedAt").Sortable()
//		})
//	})
//
// A mistake, such as a field the model doesn't have, stops the application at
// startup with a message.
type Show[T any] struct {
	// grid finds fields, and reads their values.
	grid   *Grid[T]
	cfg    Config
	fields []showField[T]
	panels []showPanel[T]
	tools  []showTool[T]
	title  func(item T) string

	noList, noEdit, noDelete bool
}

// showField is a field, or a line between fields when column is nil.
type showField[T any] struct{ column *Column[T] }

// showPanel is a part of the page below the fields.
type showPanel[T any] struct {
	// relation is empty for a panel that isn't a relationship's.
	relation string
	disks    []string
	render   func(r *web.Request, item *T) (template.HTML, error)
}

type showTool[T any] struct {
	label string
	icon  string
	href  func(item T) string
}

func newShow[T any](fields []field, cfg Config) *Show[T] {
	s := &Show[T]{grid: newGrid[T](fields), cfg: cfg}
	s.grid.disk = cfg.UploadDisk

	return s
}

// Field adds a field. The name and the methods of the result are those of
// Grid.Column, so "User.Name" shows a relationship, and Label, Image, File,
// DateTime, Link, Limit, and Display work as they do in a list.
func (s *Show[T]) Field(name string, title ...string) *Column[T] {
	c := newColumn(s.grid, name)
	if len(title) > 0 {
		c.title = title[0]
	}
	s.fields = append(s.fields, showField[T]{c})

	return c
}

// Divider adds a line between two fields.
func (s *Show[T]) Divider() { s.fields = append(s.fields, showField[T]{}) }

// With loads relationships that a function of the page reads, by Go field
// name: "User" or "Comments.User". A field such as "User.Name" loads its own.
func (s *Show[T]) With(relations ...string) { s.grid.With(relations...) }

// Title chooses the page's heading for a row.
func (s *Show[T]) Title(title func(item T) string) { s.title = title }

// Tool adds a button that links to the URL that href returns for the row. An
// empty URL gives no button. icon is a class such as "icon-eye", or empty.
func (s *Show[T]) Tool(label, icon string, href func(item T) string) {
	s.tools = append(s.tools, showTool[T]{label, icon, href})
}

// DisableList hides the List button.
func (s *Show[T]) DisableList() { s.noList = true }

// DisableEdit hides the Edit button. The edit page still opens by its URL: use
// a permission to close it.
func (s *Show[T]) DisableEdit() { s.noEdit = true }

// DisableDelete hides the Delete button. The list still has its own, and a
// request can still delete the row: use a permission to prevent that.
func (s *Show[T]) DisableDelete() { s.noDelete = true }

// Content adds a widget below the fields, such as a Box or a Table. A nil
// widget adds nothing.
func (s *Show[T]) Content(content func(r *web.Request, item T) (Widget, error)) {
	s.panels = append(s.panels, showPanel[T]{render: func(r *web.Request, item *T) (template.HTML, error) {
		w, err := content(r, *item)
		if err != nil {
			return "", err
		}

		return renderWidget(r, w)
	}})
}

// One adds a panel with the fields of the row that a belongs_to, has_one, or
// similar relationship leads to. The panel links to the row's own page when
// its model has a resource.
func (s *Show[T]) One[R any](relation, title string, build func(s *Show[R])) {
	all, err := checkRelation[T, R](relation, false)
	if err != nil {
		s.grid.fail(err)
		return
	}
	related := newShow[R](all, s.cfg)
	build(related)
	if err := related.check(); err != nil {
		s.grid.fail(fmt.Errorf("One(%q): %w", relation, err))
		return
	}

	name := db.ColumnName(relation)
	s.panels = append(s.panels, showPanel[T]{relation, related.disks(), func(r *web.Request, item *T) (template.HTML, error) {
		rows, err := Owned(r, model.Related[R](item, name)).With(related.grid.relation...).Limit(1).Get(r)
		if err != nil {
			return "", err
		}
		data := relatedOne{Title: title}
		if len(rows) > 0 {
			data.Found = true
			data.Slug, data.ID = related.cfg.slug(reflect.TypeFor[R]()), idOf(rows[0])
			data.Fields, data.Tools = related.shown(r, rows[0]), related.shownTools(rows[0])
			if data.Panels, err = related.renderPanels(r, &rows[0]); err != nil {
				return "", err
			}
		}

		return render(r, "partials.related-one", data)
	}})
}

// Many adds a table with the rows of a has_many, belongs_to_many, or similar
// relationship. build configures it as a list: its columns, relationships,
// order, and page size. The rows link to their own pages when their model has
// a resource. The table has no search, filters, or export.
func (s *Show[T]) Many[R any](relation, title string, build func(g *Grid[R])) {
	all, err := checkRelation[T, R](relation, true)
	if err != nil {
		s.grid.fail(err)
		return
	}
	g := newGrid[R](all)
	g.disk = s.cfg.UploadDisk
	build(g)
	if err := g.check(); err != nil {
		s.grid.fail(fmt.Errorf("Many(%q): %w", relation, err))
		return
	}
	if g.searchable() || len(g.filter.inputs)+len(g.filter.scopes) > 0 {
		s.grid.fail(fmt.Errorf("Many(%q): a related table has no search or filters. Use Grid.Query to choose its rows", relation))
		return
	}

	name := db.ColumnName(relation)
	s.panels = append(s.panels, showPanel[T]{relation, g.disks(), func(r *web.Request, item *T) (template.HTML, error) {
		query := Owned(r, model.Related[R](item, name)).With(g.relation...)
		if g.query != nil {
			query = query.Scope(g.query)
		}
		// The page can have several tables, so each has parameters of its own.
		list := &listing[R]{grid: g, params: params{r.URL.Query(), name + "_"}, query: query}
		list.order()
		list.columns = list.pickColumns()
		page, err := list.paginate(r)
		if err != nil {
			return "", err
		}

		data := relatedMany{
			Title: title, Name: name, Slug: s.cfg.slug(reflect.TypeFor[R]()), Headers: list.headers(),
			Total: page.Total(), Paginator: relatedPages{page.LastPage(), page.WithQueryString().Links()},
		}
		// A link to another page or order returns to the table, not to the top.
		anchor := "#related-" + name
		for i := range data.Headers {
			if data.Headers[i].SortURL != "" {
				data.Headers[i].SortURL += anchor
			}
		}
		for i := range data.Paginator.Links {
			if data.Paginator.Links[i].URL != "" {
				data.Paginator.Links[i].URL += anchor
			}
		}
		for _, row := range page.Items() {
			data.Rows = append(data.Rows, gridRow{ID: idOf(row), Cells: g.row(r, row, list.columns)})
		}

		return render(r, "partials.related-many", data)
	}})
}

// relatedOne is the data of the view partials.related-one.
type relatedOne struct {
	Title string
	// Found is false when the row has no related row.
	Found bool
	// Slug is empty when the related model has no resource.
	Slug   string
	ID     any
	Fields []shownField
	Tools  []shownTool
	Panels []template.HTML
}

// relatedMany is the data of the view partials.related-many.
type relatedMany struct {
	Title string
	// Name is the relationship's name, which the table's ID contains.
	Name string
	// Slug is empty when the related model has no resource.
	Slug      string
	Headers   []gridHeader
	Rows      []gridRow
	Total     int
	Paginator relatedPages
}

// relatedPages has what the view partials.pagination reads of a paginator.
type relatedPages struct {
	LastPage int
	Links    []pagination.Link
}

// Span is the number of table columns, with the actions.
func (m relatedMany) Span() int { return len(m.Headers) + 1 }

// checkRelation checks that a relationship of T holds rows of R, one or many,
// and returns R's fields.
func checkRelation[T, R any](name string, many bool) (fields []field, err error) {
	method, other := "One", "Many"
	if many {
		method, other = other, method
	}
	if strings.Contains(name, ".") {
		return nil, fmt.Errorf("%s(%q): name a relationship of %s itself", method, name, reflect.TypeFor[T]())
	}
	path, err := followRelations(reflect.TypeFor[T](), name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", method, err)
	}
	if path.last != reflect.TypeFor[R]() {
		return nil, fmt.Errorf("%s(%q): the relationship leads to %s, and the function configures %s", method, name, path.last, reflect.TypeFor[R]())
	}
	if path.many != many {
		return nil, fmt.Errorf("%s(%q): use %s for this relationship", method, name, other)
	}

	// The framework panics when it can't use a relationship.
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("%s(%q): %v", method, name, problem)
		}
	}()
	model.Related[R](new(T), db.ColumnName(name))

	return modelFields(path.last)
}

// check returns every mistake made while the page was configured.
func (s *Show[T]) check() (err error) {
	seen := map[string]bool{}
	for _, f := range s.fields {
		c := f.column
		if c == nil {
			continue
		}
		s.grid.fail(c.check())
		if c.sortable || c.searchable {
			s.grid.fail(fmt.Errorf("the field %q can't be Sortable or Searchable, which are for lists", c.name))
		}
		if seen[c.name] {
			s.grid.fail(fmt.Errorf("two fields are named %q", c.name))
		}
		seen[c.name] = true
	}
	if len(s.fields) == 0 && len(s.panels) == 0 {
		s.grid.fail(errors.New("the page shows nothing"))
	}
	seen = map[string]bool{}
	for _, p := range s.panels {
		if p.relation != "" && seen[p.relation] {
			s.grid.fail(fmt.Errorf("two panels show the relationship %q", p.relation))
		}
		seen[p.relation] = true
	}
	if err := errors.Join(s.grid.errs...); err != nil {
		return err
	}

	// The framework panics when it can't use a relationship.
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("%v", problem)
		}
	}()
	model.Query[T]().With(s.grid.relation...)

	return nil
}

func (s *Show[T]) disks() []string {
	var disks []string
	for _, f := range s.fields {
		if f.column != nil && f.column.stored {
			disks = append(disks, f.column.diskName())
		}
	}
	for _, p := range s.panels {
		disks = append(disks, p.disks...)
	}

	return disks
}

// fromPages shows what the list and the form show, for a resource without a
// Show. Showing every field could reveal one that its pages left out.
func (s *Show[T]) fromPages(g *Grid[T], f *Form[T]) {
	s.grid.relation = slices.Clone(g.relation)
	seen := map[string]bool{}
	add := func(c Column[T]) {
		if seen[c.name] {
			return
		}
		seen[c.name] = true
		c.grid, c.sortable, c.searchable, c.limit = s.grid, false, false, 0
		s.fields = append(s.fields, showField[T]{&c})
	}
	for _, c := range g.columns {
		add(*c)
	}

	for _, ff := range f.fields {
		if ff.shown != nil {
			c := *ff.shown
			c.title = ff.label
			for _, relation := range f.grid.relation {
				s.grid.load(relation)
			}
			add(c)
			continue
		}
		if ff.layout || ff.nest != nil || ff.input == "password" || ff.input == "hidden" {
			continue
		}
		name := ff.source
		if name == "" {
			name = ff.field.Name
		} else if relation, _, _ := strings.Cut(name, "."); slices.ContainsFunc(g.columns, func(c *Column[T]) bool { return strings.HasPrefix(c.name, relation+".") }) {
			continue
		}
		c := newColumn(s.grid, name)
		c.title = ff.label
		if ff.uploads() && !ff.multiple() {
			c.stored, c.image, c.disk = true, ff.input == "image", ff.diskName()
		}
		add(*c)
	}
}

// showPage is the data of the view show.
type showPage struct {
	Title string
	// Heading is the row's own title, or empty.
	Heading string
	Slug    string
	ID      any
	Fields  []shownField
	Tools   []shownTool
	Panels  []template.HTML
	// Actions are the row actions with Detail.
	Actions []shownAction

	NoList, NoEdit, NoDelete bool
}

type shownField struct {
	Label string
	Cell  gridCell
	// Divider is whether this is a line in place of a field.
	Divider bool
}

type shownTool struct {
	Label string
	Icon  string
	URL   string
}

func (s *Show[T]) shown(r *web.Request, item T) []shownField {
	fields := make([]shownField, len(s.fields))
	for i, f := range s.fields {
		if f.column == nil {
			fields[i].Divider = true
			continue
		}
		fields[i].Label, fields[i].Cell = f.column.title, f.column.cell(r, item)
	}

	return fields
}

func (s *Show[T]) shownTools(item T) []shownTool {
	var tools []shownTool
	for _, tool := range s.tools {
		if href := tool.href(item); href != "" {
			tools = append(tools, shownTool{tool.label, tool.icon, href})
		}
	}

	return tools
}

func (s *Show[T]) renderPanels(r *web.Request, item *T) ([]template.HTML, error) {
	var panels []template.HTML
	for _, p := range s.panels {
		html, err := p.render(r, item)
		if err != nil {
			return nil, err
		}
		if html != "" {
			panels = append(panels, html)
		}
	}

	return panels, nil
}

// show is the detail page.
func (res *ResourceOf[T]) show(r *web.Request) *web.Response {
	item, err := fromRoute[T](r, r)
	if relations := res.detail.grid.relation; err == nil && len(relations) > 0 {
		err = model.Load(r, &item, relations...)
	}
	if err != nil {
		return web.Fail(err)
	}

	s := res.detail
	page := showPage{
		Title: res.title, Slug: res.routeName(), ID: idOf(item), Fields: s.shown(r, item), Tools: s.shownTools(item),
		NoList: s.noList, NoEdit: s.noEdit || res.readOnly, NoDelete: s.noDelete,
	}
	if s.title != nil {
		page.Heading = s.title(item)
	}
	if page.Panels, err = s.renderPanels(r, &item); err != nil {
		return web.Fail(err)
	}
	actions, err := res.shownActions(r)
	if err != nil {
		return web.Fail(err)
	}
	for i, a := range res.grid.actions {
		if about := a.about(); about.detail {
			page.Actions = append(page.Actions, actions[i])
		}
	}

	return viewPage(r, "show", page)
}
