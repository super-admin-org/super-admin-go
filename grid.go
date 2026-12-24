package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"reflect"
	"slices"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/pagination"
	"go.laravel.com/web"
)

// defaultPerPage and perPageChoices are the PHP edition's.
const defaultPerPage = 20

var perPageChoices = []int{10, 20, 30, 50, 100}

// Grid describes a resource's list page. Configure it with ResourceOf.Grid:
//
//	admin.NewResource[models.Post]("posts", "Posts").Grid(func(g *admin.Grid[models.Post]) {
//		g.Column("ID").Sortable()
//		g.Column("Title").Sortable().Searchable()
//		g.Column("User.Name", "Author")
//		g.Filter(func(f *admin.Filter[models.Post]) {
//			f.Between("CreatedAt")
//		})
//	})
//
// A mistake, such as a field the model doesn't have, stops the application at
// startup with a message.
type Grid[T any] struct {
	fields   []field
	idColumn string
	// id is nil when the ID has a type the panel can't read from a request.
	id       *field
	columns  []*Column[T]
	filter   Filter[T]
	relation []string
	query    func(*model.Builder[T]) *model.Builder[T]
	orders   []order
	perPage  int
	choices  []int
	errs     []error
	// disk is where the files of Image and File columns are, unless a column
	// names another disk.
	disk string

	header, footer       func(ctx context.Context, rows *model.Builder[T]) any
	fixHeader            bool
	fixHead, fixTail     int
	doubleClick, hotKeys bool
	noSelector           bool
	actions              []gridAction[T]
	batchEdit            bool
	quickNames           []string
	quick                []*FormField[T]
	// sortable is the number field that the admin orders the rows by,
	// dragging them, or nil.
	sortable *field
}

type order struct {
	column    string
	direction db.Direction
}

func newGrid[T any](fields []field) *Grid[T] {
	id, _ := reflect.TypeFor[T]().FieldByName("ID")
	g := &Grid[T]{fields: fields, idColumn: columnName(id), perPage: defaultPerPage, choices: perPageChoices}
	g.filter.grid = g
	if i := slices.IndexFunc(fields, func(f field) bool { return f.Name == "ID" }); i >= 0 {
		g.id = &fields[i]
	}

	return g
}

// Column adds a column for a Go field of the model. A name with dots reads a
// relationship, which the list loads with one query for all rows: "User.Name"
// shows the name of the post's user, and "Tags.Name" one badge for each tag.
// Another name is an error unless the column has a Display function.
//
// title is the column's heading. Without it, the heading comes from the name.
func (g *Grid[T]) Column(name string, title ...string) *Column[T] {
	c := newColumn(g, name)
	if len(title) > 0 {
		c.title = title[0]
	}
	g.columns = append(g.columns, c)

	return c
}

// With loads relationships that a Display or Link function reads, by Go field
// name: "User" or "Comments.User". A column such as "User.Name" loads its own.
func (g *Grid[T]) With(relations ...string) {
	for _, name := range relations {
		path, err := followRelations(reflect.TypeFor[T](), name)
		g.fail(err)
		g.load(path.relation)
	}
}

func (g *Grid[T]) load(relation string) {
	if relation != "" && !slices.Contains(g.relation, relation) {
		g.relation = append(g.relation, relation)
	}
}

// Query changes the query behind the list, such as to leave rows out. It
// doesn't protect those rows: their pages still open by their URLs.
func (g *Grid[T]) Query(query func(q *model.Builder[T]) *model.Builder[T]) {
	g.query = query
}

// OrderBy sorts the list by a field until someone clicks a heading. Call it
// more than once to sort by several fields. The default is the newest ID first.
func (g *Grid[T]) OrderBy(name string) { g.orderBy(name, db.Asc) }

// OrderByDesc sorts the list by a field, from high to low.
func (g *Grid[T]) OrderByDesc(name string) { g.orderBy(name, db.Desc) }

func (g *Grid[T]) orderBy(name string, direction db.Direction) {
	if f, ok := g.field(name); ok {
		g.orders = append(g.orders, order{f.Column, direction})
	}
}

// Sortable lets the admin order the rows by dragging them by a handle, or
// moving them with the arrow keys, and save the order with a button above the
// list. name is a whole number field, such as Position, that keeps the order.
// The list sorts by it until the admin sorts by a column, and saving gives the
// rows of the page the numbers they had, in their new order:
//
//	g.Sortable("Position")
func (g *Grid[T]) Sortable(name string) {
	f, ok := g.field(name)
	if !ok {
		return
	}
	if !f.whole() || f.Nullable {
		g.fail(fmt.Errorf("Sortable needs a whole number field that isn't a pointer, and %q isn't one", name))

		return
	}
	g.sortable = &f
}

// PerPage sets how many rows a page shows, and optionally which numbers the
// admin can choose from.
func (g *Grid[T]) PerPage(rows int, choices ...int) {
	if rows < 1 || slices.ContainsFunc(choices, func(n int) bool { return n < 1 }) {
		g.fail(errors.New("PerPage needs numbers above 0"))
		return
	}
	if len(choices) == 0 {
		choices = perPageChoices
	}
	choices = append(slices.Clone(choices), rows)
	slices.Sort(choices)
	g.perPage, g.choices = rows, slices.Compact(choices)
}

// Filter adds the filter panel's inputs and the scopes above the table.
func (g *Grid[T]) Filter(build func(f *Filter[T])) { build(&g.filter) }

func (g *Grid[T]) fail(err error) {
	if err != nil {
		g.errs = append(g.errs, err)
	}
}

// field finds a field of the model, and records an error when there is none.
func (g *Grid[T]) field(name string) (field, bool) {
	i := slices.IndexFunc(g.fields, func(f field) bool { return f.Name == name })
	if i < 0 {
		g.fail(fmt.Errorf("the model has no field %q the panel can use", name))

		return field{}, false
	}

	return g.fields[i], true
}

// check returns every mistake made while the grid was configured.
func (g *Grid[T]) check() (err error) {
	for _, c := range g.columns {
		g.fail(c.check())
	}
	g.fail(g.filter.check())
	if len(g.columns) == 0 {
		g.fail(errors.New("the grid has no columns"))
	}
	for i, c := range g.columns {
		if slices.ContainsFunc(g.columns[:i], func(other *Column[T]) bool { return other.name == c.name }) {
			g.fail(fmt.Errorf("two columns are named %q", c.name))
		}
	}
	if err := errors.Join(g.errs...); err != nil {
		return err
	}

	// The framework panics when it can't use a relationship.
	defer func() {
		if problem := recover(); problem != nil {
			err = fmt.Errorf("%v", problem)
		}
	}()
	model.Query[T]().With(g.relation...)

	return nil
}

// listing is the query of one request: the search, the filters, and the sort.
type listing[T any] struct {
	grid    *Grid[T]
	params  params
	query   *model.Builder[T]
	filters []filterInput
	sort    order
	// columns are the columns that the list shows.
	columns []*Column[T]
	// invalid is set when a filter's value can't be read. The list is empty
	// then, since showing unfiltered rows would be misleading.
	invalid bool
}

func (g *Grid[T]) listing(r *web.Request) (*listing[T], error) {
	l := &listing[T]{grid: g, params: params{Values: r.URL.Query()}, query: Owned(r, model.Query[T]()).With(g.relation...)}
	if g.query != nil {
		l.query = l.query.Scope(g.query)
	}
	dialect := db.From(r).Dialect()
	l.search(dialect)
	if err := g.filter.apply(r, l, dialect); err != nil {
		return nil, err
	}
	l.order()
	l.columns = l.pickColumns()

	return l, nil
}

func (l *listing[T]) search(dialect db.Dialect) {
	text := l.params.text("_search")
	if text == "" || !l.grid.searchable() {
		return
	}

	l.query = l.query.WhereGroup(func(q *model.Builder[T]) *model.Builder[T] {
		// An integer column can't match text, so start from "nothing matches".
		q = q.WhereRaw("1 = 0")
		for _, c := range l.grid.columns {
			if !c.searchable {
				continue
			}
			if c.field.Kind == textKind {
				q = orWhereContains(q, dialect, c.field.Column, text)
			} else if value, err := queryValue(dialect, *c.field, text); err == nil {
				q = q.OrWhereEq(c.field.Column, value)
			}
		}

		return q
	})
}

func (g *Grid[T]) disks() []string {
	var disks []string
	for _, c := range g.columns {
		if c.stored {
			disks = append(disks, c.diskName())
		}
	}

	return disks
}

func (g *Grid[T]) searchable() bool {
	return slices.ContainsFunc(g.columns, func(c *Column[T]) bool { return c.searchable })
}

// order sorts by the column of the _sort parameter, "title" or "-title", and
// otherwise as the grid says. The ID comes last, so rows with equal values
// can't move between pages.
func (l *listing[T]) order() {
	name := l.params.get("_sort")
	direction := db.Asc
	if len(name) > 0 && name[0] == '-' {
		name, direction = name[1:], db.Desc
	}
	orders := l.grid.orders
	if f := l.grid.sortable; f != nil && (len(orders) == 0 || orders[0].column != f.Column) {
		orders = append([]order{{f.Column, db.Asc}}, orders...)
	}
	for _, c := range l.grid.columns {
		if c.sortable && c.field.Column == name {
			l.sort = order{name, direction}
			orders = []order{l.sort}
			l.query = l.query.Reorder()
		}
	}

	for _, o := range orders {
		l.query = l.query.OrderByDirection(o.column, o.direction)
	}
	if !slices.ContainsFunc(orders, func(o order) bool { return o.column == l.grid.idColumn }) {
		l.query = l.query.OrderByDesc(l.grid.idColumn)
	}
}

// dragging reports whether the admin may drag the rows: the list is sorted by
// the Sortable field, and not by a column.
func (l *listing[T]) dragging() bool { return l.grid.sortable != nil && l.sort == order{} }

func (l *listing[T]) perPage() int {
	if n, err := strconv.Atoi(l.params.get("per_page")); err == nil && slices.Contains(l.grid.choices, n) {
		return n
	}

	return l.grid.perPage
}

// paginate loads the request's page. A page after the last one, which
// deleting rows can leave behind, becomes the last page.
func (l *listing[T]) paginate(r *web.Request) (*pagination.Paginator[T], error) {
	page := r.Page(l.perPage())
	if l.params.prefix != "" {
		page = r.PageNamed(l.params.prefix+"page", l.perPage())
	}
	result, err := l.query.Paginate(r, page)
	if err == nil && len(result.Items()) == 0 && result.Total() > 0 {
		page.Number = result.LastPage()
		result, err = l.query.Paginate(r, page)
	}

	return result, err
}

type gridPage struct {
	Title     string
	Slug      string
	Headers   []gridHeader
	Rows      []gridRow
	Paginator any
	Total     int

	// Viewable is whether the rows have a detail page.
	Viewable bool
	// ReadOnly is whether there are no pages to create and edit rows.
	ReadOnly bool

	// Above is shown above the list, such as the settings of the hierarchy.
	Above template.HTML

	// Tools holds the search, filter, and export controls. It is nil for the
	// panel's own tables, which have none.
	Tools *gridTools

	// Header and Footer are shown above and below the list, and Totals is the
	// total row, or nil.
	Header, Footer template.HTML
	Totals         []gridCell
	// FixHeader, FixHead, and FixTail keep the headings and columns in view.
	FixHeader        bool
	FixHead, FixTail int
	// DoubleClick opens a row on a double click, and HotKeys turns on keys.
	DoubleClick, HotKeys bool
	// Actions are the list's actions, and BatchEdit whether the selected
	// rows can be edited one after another.
	Actions   []shownAction
	BatchEdit bool
	// QuickCreate holds the inputs of the quick create row, and QuickOpen
	// whether it opens at once, to show its errors.
	QuickCreate []formField
	QuickOpen   bool
	// Sortable is whether the admin may drag the rows into another order.
	Sortable bool
}

// Span is the number of table columns, with the checkboxes, the handles to
// drag the rows by, and the actions.
func (p gridPage) Span() int {
	if p.Sortable {
		return len(p.Headers) + 3
	}

	return len(p.Headers) + 2
}

type gridHeader struct {
	Label string
	// Help explains the column, and Filter is the filter in its heading.
	Help   string
	Filter *filterInput
	// SortURL is empty when the column can't be sorted.
	SortURL string
	// Sorted is "asc" or "desc" when the list is sorted by the column.
	Sorted string
}

type gridRow struct {
	ID    any
	Cells []gridCell
	// Locked hides the delete button, and NoEdit the edit button.
	Locked, NoEdit bool
}

// ShowFilters reports whether the list has a filter that the panel shows.
func (t gridTools) ShowFilters() bool {
	return slices.ContainsFunc(t.Filters, func(in filterInput) bool { return in.Input != "hidden" && !in.Header && in.Choices == nil })
}

type gridTools struct {
	Searchable bool
	Search     string
	Sort       string
	Filters    []filterInput
	// Filtered is whether a filter has a value.
	Filtered bool
	Scopes   []gridScope
	Scope    string
	PerPage  int
	Choices  []int
	// Selectable is whether the rows have checkboxes.
	Selectable bool
	// ResetURL is the list without its search and filters.
	ResetURL          string
	ExportAllURL      string
	ExportPageURL     string
	ExportSelectedURL string
	// Excel are the links of the exports as Excel workbooks: all, page, and
	// selected.
	ExcelAllURL, ExcelPageURL, ExcelSelectedURL string
	// Columns are the choices of the column selector, or nil without one.
	Columns []columnChoice
}

type gridScope struct {
	Label  string
	URL    string
	Active bool
}

func textHeaders(labels []string) []gridHeader {
	headers := make([]gridHeader, len(labels))
	for i, label := range labels {
		headers[i] = gridHeader{Label: label}
	}

	return headers
}

func (l *listing[T]) tools() *gridTools {
	tools := &gridTools{
		Searchable:        l.grid.searchable(),
		Search:            l.params.text("_search"),
		Sort:              l.params.Get("_sort"),
		Filters:           l.filters,
		Filtered:          slices.ContainsFunc(l.filters, func(in filterInput) bool { return !in.Header && in.Choices == nil && in.filled() }),
		PerPage:           l.perPage(),
		Choices:           l.grid.choices,
		Selectable:        l.grid.id != nil,
		ExportAllURL:      l.params.url("_export", "all"),
		ExportPageURL:     l.params.url("_export", "page"),
		ExportSelectedURL: l.params.url("_export", "selected"),
	}
	tools.ResetURL = l.params.only("_sort", "per_page", "_scope")
	tools.Columns = l.columnChoices()
	tools.ExcelAllURL = tools.ExportAllURL + "&_format=xlsx"
	tools.ExcelPageURL = tools.ExportPageURL + "&_format=xlsx"
	tools.ExcelSelectedURL = tools.ExportSelectedURL + "&_format=xlsx"

	scopes := l.grid.filter.scopes
	if len(scopes) > 0 {
		active := l.params.Get("_scope")
		if i := slices.IndexFunc(scopes, func(s scope[T]) bool { return s.key == active }); i < 0 {
			active = ""
		}
		tools.Scope = active
		tools.Scopes = append(tools.Scopes, gridScope{Label: "All", URL: l.params.url("_scope", ""), Active: active == ""})
		for _, s := range scopes {
			tools.Scopes = append(tools.Scopes, gridScope{Label: s.label, URL: l.params.url("_scope", s.key), Active: active == s.key})
		}
	}

	return tools
}

func (l *listing[T]) headers() []gridHeader {
	headers := make([]gridHeader, len(l.columns))
	for i, c := range l.columns {
		headers[i].Label, headers[i].Help = c.title, c.help
		if c.field != nil && c.path.relation == "" {
			if j := slices.IndexFunc(l.filters, func(in filterInput) bool { return in.Header && in.Field == c.field.Name }); j >= 0 {
				headers[i].Filter = &l.filters[j]
			}
		}
		if !c.sortable {
			continue
		}
		next := c.field.Column
		if l.sort.column == c.field.Column {
			headers[i].Sorted = "desc"
			if l.sort.direction == db.Asc {
				headers[i].Sorted = "asc"
				next = "-" + next
			}
		}
		headers[i].SortURL = l.params.url("_sort", next)
	}

	return headers
}

func (g *Grid[T]) row(ctx context.Context, item T, columns []*Column[T]) []gridCell {
	cells := make([]gridCell, len(columns))
	for i, c := range columns {
		cells[i] = c.cell(ctx, item)
		if d := cells[i].Detail; d != nil && d.Kind == "expand" {
			// The list opens the content in a row of its own.
			d.InRow = true
		}
	}

	return cells
}

func (res *ResourceOf[T]) index(r *web.Request) *web.Response {
	if res.tree != nil {
		return res.showTree(r)
	}
	list, err := res.grid.listing(r)
	if err != nil {
		return web.Fail(err)
	}
	if export := list.params.Get("_export"); export != "" {
		return res.export(r, list, export)
	}
	page, err := list.paginate(r)
	if err != nil {
		return web.Fail(err)
	}

	g := res.grid
	data := gridPage{
		Title: res.title, Slug: res.routeName(), Headers: list.headers(), Tools: list.tools(),
		Paginator: page.WithQueryString(), Total: page.Total(), Viewable: true, ReadOnly: res.readOnly,
		FixHeader: g.fixHeader, FixHead: g.fixHead, FixTail: g.fixTail, DoubleClick: g.doubleClick, HotKeys: g.hotKeys,
	}
	for _, item := range page.Items() {
		data.Rows = append(data.Rows, gridRow{ID: idOf(item), Cells: g.row(r, item, list.columns), Locked: res.keepRows})
	}
	if data.Totals, err = list.totals(r); err != nil {
		return web.Fail(err)
	}
	data.Header, data.Footer = list.around(r)
	if res.keepRows {
		data.Tools.Selectable = false
	}
	data.BatchEdit = g.batchEdit
	data.Sortable = list.dragging()
	if data.QuickCreate, err = g.quickFields(r); err != nil {
		return web.Fail(err)
	}
	data.QuickOpen = len(sessionErrors(r)) > 0 && slices.Equal(first(oldInput(r, "_quick")), []string{"1"})
	if data.Actions, err = res.shownActions(r); err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "grid", data)
}

func idOf(item any) any { return reflect.ValueOf(item).FieldByName("ID").Interface() }

// destroySelected deletes the rows whose IDs the list's checkboxes sent. It
// deletes them one by one, as their delete buttons do, and all or none.
func (res *ResourceOf[T]) destroySelected(r *web.Request) *web.Response {
	var form struct {
		IDs []string `json:"ids"`
	}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	ids, err := res.parseIDs(db.From(r).Dialect(), form.IDs)
	if err != nil || len(ids) == 0 {
		return web.Invalid("ids", "Select the rows to delete.")
	}

	items, err := whereAny(Owned(r, model.Query[T]()), res.grid.idColumn, ids).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	if items, err = res.remove(r, items); err != nil {
		return deleteFailed(err)
	}
	res.removeFiles(r, items...)

	return res.back(r).With("status", fmt.Sprintf("%s: %d deleted.", res.title, len(items)))
}

// saveRowOrder gives the rows that the admin dragged the numbers of the
// Sortable field that they had, in the order they now have. Numbers that two
// rows share become one apart, so the order holds.
func (res *ResourceOf[T]) saveRowOrder(r *web.Request) *web.Response {
	var form struct {
		IDs []string `json:"ids"`
	}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	ids, err := res.parseIDs(db.From(r).Dialect(), form.IDs)
	if err != nil || len(ids) == 0 {
		return web.Invalid("ids", "Drag the rows into their order first.")
	}
	// On PostgreSQL an ID to query is a cast, so the keys come from the text.
	keys := make([]string, len(ids))
	for i, text := range form.IDs {
		value, err := parseText(*res.grid.id, text)
		if err != nil {
			return web.Invalid("ids", "Drag the rows into their order first.")
		}
		keys[i] = fmt.Sprint(value)
	}
	if len(slices.Compact(slices.Sorted(slices.Values(keys)))) != len(keys) {
		return web.Invalid("ids", "A row can't be in the order twice.")
	}

	f := res.grid.sortable
	err = db.Transaction(r, func(ctx context.Context) error {
		items, err := whereAny(Owned(ctx, model.Query[T]()), res.grid.idColumn, ids).Get(ctx)
		if err != nil {
			return err
		}
		if len(items) != len(ids) {
			return inputError("ids", "The list has changed since you opened this page, so the order wasn't saved. Try again.")
		}
		byKey := map[string]*T{}
		numbers := make([]int64, len(items))
		for i := range items {
			byKey[fmt.Sprint(idOf(items[i]))] = &items[i]
			numbers[i] = wholeNumber(reflect.ValueOf(items[i]).FieldByIndex(f.Index))
		}
		slices.Sort(numbers)
		for i := 1; i < len(numbers); i++ {
			numbers[i] = max(numbers[i], numbers[i-1]+1)
		}
		for i, key := range keys {
			item := byKey[key]
			if item == nil {
				return inputError("ids", "The list has changed since you opened this page, so the order wasn't saved. Try again.")
			}
			if wholeNumber(reflect.ValueOf(*item).FieldByIndex(f.Index)) == numbers[i] {
				continue
			}
			if err := model.Update(ctx, item, db.Values{f.Column: numbers[i]}); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	// The order is saved at the list's own path.
	return res.backTo(r, r.URL.Path).With("status", res.title+": the order is saved.")
}

// wholeNumber reads a signed or unsigned whole number.
func wholeNumber(v reflect.Value) int64 {
	if v.CanInt() {
		return v.Int()
	}

	return int64(v.Uint())
}

// parseIDs converts the IDs of a request to values to compare with the ID.
func (res *ResourceOf[T]) parseIDs(dialect db.Dialect, texts []string) ([]any, error) {
	if res.grid.id == nil {
		return nil, errors.New("super admin: the model's ID has a type that can't be selected")
	}
	ids := make([]any, len(texts))
	for i, text := range texts {
		value, err := queryValue(dialect, *res.grid.id, text)
		if err != nil {
			return nil, err
		}
		ids[i] = value
	}

	return ids, nil
}

// deleteFailed explains the failure an admin can do something about.
func deleteFailed(err error) *web.Response {
	if refused, ok := errors.AsType[*refusal](err); ok {
		return web.Invalid("ids", refused.message)
	}
	if db.FailureOf(err) == db.ForeignKeyViolation {
		return web.Invalid("ids", "Nothing was deleted, because other records still use a row.")
	}

	return web.Fail(err)
}

// relationPath is the way from a model to a relationship or to a field of it.
type relationPath struct {
	// relation is the name the framework loads it by, such as "comments.user".
	relation string
	indexes  [][]int
	// many is whether a step has many related models.
	many bool
	last reflect.Type
}

// followRelations follows relationship fields, named by Go field, from type t.
func followRelations(t reflect.Type, name string) (relationPath, error) {
	p := relationPath{last: t}
	for step := range splitDots(name) {
		sf, ok := p.last.FieldByName(step)
		if !ok || sf.Tag.Get("model") == "" {
			return p, fmt.Errorf("%s has no relationship %q", p.last, step)
		}
		p.indexes = append(p.indexes, sf.Index)
		p.relation = cmp.Or(joinDots(p.relation, db.ColumnName(sf.Name)), p.relation)
		p.last = sf.Type
		if p.last.Kind() == reflect.Slice {
			p.many, p.last = true, p.last.Elem()
		}
		if p.last.Kind() == reflect.Pointer {
			p.last = p.last.Elem()
		}
		if p.last.Kind() != reflect.Struct {
			return p, fmt.Errorf("the relationship %q of %s isn't a struct, which a column needs. Use Display", step, t)
		}
	}

	return p, nil
}

// values returns the models the path leads to from v. Missing ones are left
// out.
func (p relationPath) values(v reflect.Value) []reflect.Value {
	values := []reflect.Value{v}
	for _, index := range p.indexes {
		var next []reflect.Value
		for _, value := range values {
			related := value.FieldByIndex(index)
			if related.Kind() != reflect.Slice {
				next = appendModel(next, related)
				continue
			}
			for i := range related.Len() {
				next = appendModel(next, related.Index(i))
			}
		}
		values = next
	}

	return values
}

func appendModel(values []reflect.Value, v reflect.Value) []reflect.Value {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return values
		}
		v = v.Elem()
	}

	return append(values, v)
}
