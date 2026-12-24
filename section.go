package admin

import (
	"context"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// section is the list, form, and delete pages of one of the panel's own
// tables, under /auth/<name> with the route names auth.<name>.*.
type section[T any] struct {
	name    string
	title   string
	with    []string
	headers []string
	id      func(item T) int64
	// list replaces the table of items with another page.
	list func(r *web.Request) *web.Response
	// above returns what the list shows above its table.
	above  func(r *web.Request) (template.HTML, error)
	cells  func(item T) []gridCell
	fields func(ctx context.Context, item *T) ([]formField, error)
	// save validates the request and writes it to item, which has no ID yet
	// when it is new.
	save   func(r *web.Request, item *T) error
	remove func(ctx context.Context, item *T) error
	// removed runs after a deleted item is gone for good.
	removed func(ctx context.Context, item T)
	// rules returns what the signed-in admin may do with the items, and is nil
	// when every admin who opens the pages may do everything.
	rules func(ctx context.Context) (sectionRules[T], error)
}

// sectionRules are the rules of one request.
type sectionRules[T any] struct {
	// reach limits the list, and is nil when it shows every item.
	reach func(q *model.Builder[T]) *model.Builder[T]
	// mayChange reports whether the admin may edit and delete item, and refused
	// says why not.
	mayChange func(item T) bool
	refused   string
	// locked reports whether item can't be deleted.
	locked func(item T) bool
}

func (rules sectionRules[T]) allows(item T) bool {
	return rules.mayChange == nil || rules.mayChange(item)
}

func (rules sectionRules[T]) locks(item T) bool {
	return !rules.allows(item) || rules.locked != nil && rules.locked(item)
}

func (s section[T]) rulesOf(ctx context.Context) (sectionRules[T], error) {
	if s.rules == nil {
		return sectionRules[T]{}, nil
	}

	return s.rules(ctx)
}

func (s section[T]) routes(route *routing.Router) {
	route.Prefix("/auth").Name("auth.").Group(func(route *routing.Router) {
		route.Resource(s.name, routing.Resource{
			Index:     s.index,
			Create:    s.create,
			Store:     s.store,
			Edit:      s.edit,
			Update:    s.update,
			Destroy:   s.destroy,
			Parameter: "id",
		})
	})
}

func (s section[T]) slug() string { return "auth." + s.name }

func (s section[T]) index(r *web.Request) *web.Response {
	if s.list != nil {
		return s.list(r)
	}
	rules, err := s.rulesOf(r)
	if err != nil {
		return web.Fail(err)
	}
	query := model.Query[T]().With(s.with...)
	if rules.reach != nil {
		query = rules.reach(query)
	}
	page, err := query.OrderBy("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}
	data := gridPage{Title: s.title, Slug: s.slug(), Headers: textHeaders(s.headers), Total: page.Total(), Paginator: page}
	for _, item := range page.Items() {
		data.Rows = append(data.Rows, gridRow{ID: s.id(item), Cells: s.cells(item), Locked: rules.locks(item), NoEdit: !rules.allows(item)})
	}
	if s.above != nil {
		if data.Above, err = s.above(r); err != nil {
			return web.Fail(err)
		}
	}

	return viewPage(r, "grid", data)
}

// find loads the item of the request, and returns a response when there is
// none or the admin may not change it.
func (s section[T]) find(r *web.Request) (T, sectionRules[T], *web.Response) {
	item, err := model.FromRoute[T](r, "id")
	if err == nil && len(s.with) > 0 {
		err = model.Load(r, &item, s.with...)
	}
	if err != nil {
		return item, sectionRules[T]{}, web.Fail(err)
	}
	rules, err := s.rulesOf(r)
	if err != nil {
		return item, rules, web.Fail(err)
	}
	if !rules.allows(item) {
		return item, rules, denied(r, rules.refused)
	}

	return item, rules, nil
}

func (s section[T]) create(r *web.Request) *web.Response {
	fields, err := s.fields(r, nil)
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "form", formPage{Title: s.title, Slug: s.slug(), Fields: fields})
}

func (s section[T]) edit(r *web.Request) *web.Response {
	item, _, refused := s.find(r)
	if refused != nil {
		return refused
	}
	fields, err := s.fields(r, &item)
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "form", formPage{Title: s.title, Slug: s.slug(), ID: s.id(item), Fields: fields})
}

func (s section[T]) store(r *web.Request) *web.Response {
	var item T

	return s.write(r, &item)
}

func (s section[T]) update(r *web.Request) *web.Response {
	item, _, refused := s.find(r)
	if refused != nil {
		return refused
	}

	return s.write(r, &item)
}

func (s section[T]) write(r *web.Request, item *T) *web.Response {
	if err := s.save(r, item); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin."+s.slug()+".index").With("status", s.title+" saved.")
}

func (s section[T]) destroy(r *web.Request) *web.Response {
	item, rules, refused := s.find(r)
	if refused != nil {
		return refused
	}
	if rules.locks(item) {
		return web.Abort(http.StatusForbidden)
	}
	err := db.Transaction(r, func(ctx context.Context) error { return s.remove(ctx, &item) })
	if err != nil {
		return deleteFailed(err)
	}
	if s.removed != nil {
		s.removed(r, item)
	}

	return web.RedirectRoute("admin."+s.slug()+".index").With("status", s.title+" deleted.")
}

// unlink deletes the links of a row of T in the panel's join tables, which have
// no foreign keys. links maps each table to the column that holds the row's ID.
func unlink[T any](ctx context.Context, id int64, links map[string]string) error {
	for _, table := range slices.Sorted(maps.Keys(links)) {
		if err := relinkJoin(ctx, TrackModel[T](), table, links[table], strconv.FormatInt(id, 10), nil); err != nil {
			return err
		}
	}

	return nil
}

// createOrUpdate inserts item, filled in by fill, when id is zero, and
// otherwise updates its row with values.
func createOrUpdate[T any](ctx context.Context, item *T, id int64, values db.Values, fill func()) error {
	if id != 0 {
		return model.Update(ctx, item, values)
	}
	fill()

	return model.Create(ctx, item)
}
