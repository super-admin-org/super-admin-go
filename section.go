package admin

import (
	"context"
	"net/http"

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
	// rows lists every item in the order to show. When it is nil, the list is
	// paginated by ID.
	rows   func(ctx context.Context) ([]T, error)
	cells  func(item T) []gridCell
	fields func(ctx context.Context, item *T) ([]formField, error)
	// save validates the request and writes it to item, which has no ID yet
	// when it is new.
	save   func(r *web.Request, item *T) error
	remove func(ctx context.Context, item *T) error
	// removed runs after a deleted item is gone for good.
	removed func(ctx context.Context, item T)
	// locked reports whether item can't be deleted.
	locked func(ctx context.Context, item T) bool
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
	data := gridPage{Title: s.title, Slug: s.slug(), Headers: textHeaders(s.headers)}
	var items []T
	if s.rows != nil {
		all, err := s.rows(r)
		if err != nil {
			return web.Fail(err)
		}
		items, data.Total = all, len(all)
	} else {
		page, err := model.Query[T]().With(s.with...).OrderBy("id").Paginate(r, r.Page(20))
		if err != nil {
			return web.Fail(err)
		}
		items, data.Total, data.Paginator = page.Items(), page.Total(), page
	}
	for _, item := range items {
		data.Rows = append(data.Rows, gridRow{ID: s.id(item), Cells: s.cells(item), Locked: s.isLocked(r, item)})
	}

	return viewPage(r, "grid", data)
}

func (s section[T]) isLocked(ctx context.Context, item T) bool {
	return s.locked != nil && s.locked(ctx, item)
}

func (s section[T]) create(r *web.Request) *web.Response {
	fields, err := s.fields(r, nil)
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "form", formPage{Title: s.title, Slug: s.slug(), Fields: fields})
}

func (s section[T]) edit(r *web.Request) *web.Response {
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	if len(s.with) > 0 {
		if err := model.Load(r, &item, s.with...); err != nil {
			return web.Fail(err)
		}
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
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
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
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	if s.isLocked(r, item) {
		return web.Abort(http.StatusForbidden)
	}
	err = db.Transaction(r, func(ctx context.Context) error { return s.remove(ctx, &item) })
	if err != nil {
		return web.Fail(err)
	}
	if s.removed != nil {
		s.removed(r, item)
	}

	return web.RedirectRoute("admin."+s.slug()+".index").With("status", s.title+" deleted.")
}

// unlink deletes a row's links in the panel's join tables, which have no
// foreign keys. links maps each table to the column that holds the row's ID.
func unlink(ctx context.Context, id int64, links map[string]string) error {
	for table, column := range links {
		if _, err := db.Table(table).Where(column, "=", id).Delete(ctx); err != nil {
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
