package admin

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// Resource is a set of admin pages (list, create, edit, delete) for one
// model. Create one with NewResource.
type Resource interface {
	Slug() string
	Title() string
	check() error
	routes(route *routing.Router)
	count(ctx context.Context) (int, error)
}

// ResourceOf builds the pages for model type T from its struct fields.
type ResourceOf[T any] struct {
	slug    string
	title   string
	columns []string
	fields  []string

	grid []field
	form []field
}

// NewResource returns the pages for model T under /admin/<slug>. Without
// Columns or Fields, the list shows every column and the form edits every
// column except ID and the timestamps.
func NewResource[T any](slug, title string) *ResourceOf[T] {
	return &ResourceOf[T]{slug: slug, title: title}
}

// Columns chooses the fields the list shows, by Go field name.
func (res *ResourceOf[T]) Columns(names ...string) *ResourceOf[T] {
	res.columns = names

	return res
}

// Fields chooses the fields the form edits, by Go field name.
func (res *ResourceOf[T]) Fields(names ...string) *ResourceOf[T] {
	res.fields = names

	return res
}

// Slug returns the resource's URL segment and route-name part.
func (res *ResourceOf[T]) Slug() string { return res.slug }

// Title returns the resource's display name.
func (res *ResourceOf[T]) Title() string { return res.title }

// check reads T's fields once at startup, so a misspelled field name stops
// the application instead of failing a request later.
func (res *ResourceOf[T]) check() error {
	if res.slug == "auth" || strings.HasPrefix(res.slug, "auth/") {
		return fmt.Errorf("resource %q: the panel's own pages are under auth, so choose another slug", res.slug)
	}

	all, err := modelFields(reflect.TypeFor[T]())
	if err != nil {
		return fmt.Errorf("resource %q: %w", res.slug, err)
	}

	res.grid, err = pick(all, res.columns, nil)
	if err != nil {
		return fmt.Errorf("resource %q columns: %w", res.slug, err)
	}
	res.form, err = pick(all, res.fields, []string{"ID", "CreatedAt", "UpdatedAt", "DeletedAt"})
	if err != nil {
		return fmt.Errorf("resource %q fields: %w", res.slug, err)
	}

	return nil
}

func pick(all []field, names, skip []string) ([]field, error) {
	if len(names) == 0 {
		var picked []field
		for _, f := range all {
			if !slices.Contains(skip, f.Name) {
				picked = append(picked, f)
			}
		}

		return picked, nil
	}

	picked := make([]field, 0, len(names))
	for _, name := range names {
		i := slices.IndexFunc(all, func(f field) bool { return f.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("the model has no field %q the panel can use", name)
		}
		picked = append(picked, all[i])
	}

	return picked, nil
}

func (res *ResourceOf[T]) routes(route *routing.Router) {
	route.Resource(res.slug, routing.Resource{
		Index:     res.index,
		Create:    res.create,
		Store:     res.store,
		Edit:      res.edit,
		Update:    res.update,
		Destroy:   res.destroy,
		Parameter: "id",
	})
}

func (res *ResourceOf[T]) count(ctx context.Context) (int, error) {
	return model.Query[T]().Count(ctx)
}

type gridPage struct {
	Title     string
	Slug      string
	Headers   []string
	Rows      []gridRow
	Paginator any
	Total     int
}

type gridRow struct {
	ID    any
	Cells []gridCell
	// Locked hides the delete button.
	Locked bool
}

// gridCell shows Text, or each of Tags as a badge.
type gridCell struct {
	Text string
	Tags []string
}

func textCell(value any) gridCell { return gridCell{Text: display(reflect.ValueOf(value))} }

func (res *ResourceOf[T]) index(r *web.Request) *web.Response {
	page, err := model.Query[T]().OrderByDesc("id").Paginate(r, r.Page(20))
	if err != nil {
		return web.Fail(err)
	}

	data := gridPage{Title: res.title, Slug: res.slug, Paginator: page, Total: page.Total()}
	for _, f := range res.grid {
		data.Headers = append(data.Headers, f.Label)
	}
	for _, item := range page.Items() {
		v := reflect.ValueOf(item)
		row := gridRow{ID: v.FieldByName("ID").Interface()}
		for _, f := range res.grid {
			row.Cells = append(row.Cells, gridCell{Text: display(v.FieldByIndex(f.Index))})
		}
		data.Rows = append(data.Rows, row)
	}

	return web.View("admin::grid", data)
}

type formPage struct {
	Title  string
	Slug   string
	ID     any
	Fields []formField
}

type formField struct {
	Name     string
	Label    string
	Input    string
	Step     string
	Value    any
	Required bool
	Help     string
	// Options are the choices of a select or checkboxes field.
	Options []option
}

type option struct {
	Value any
	Label string
}

func (res *ResourceOf[T]) formPage(item *T) formPage {
	page := formPage{Title: res.title, Slug: res.slug}
	var v reflect.Value
	if item != nil {
		v = reflect.ValueOf(item).Elem()
		page.ID = v.FieldByName("ID").Interface()
	}
	for _, f := range res.form {
		ff := formField{Name: f.Column, Label: f.Label, Input: f.Input, Step: step(f), Required: required(f)}
		if item != nil {
			ff.Value = formValue(v.FieldByIndex(f.Index))
		}
		page.Fields = append(page.Fields, ff)
	}

	return page
}

func (res *ResourceOf[T]) create(r *web.Request) *web.Response {
	return web.View("admin::form", res.formPage(nil))
}

func (res *ResourceOf[T]) edit(r *web.Request) *web.Response {
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
	}

	return web.View("admin::form", res.formPage(&item))
}

func (res *ResourceOf[T]) store(r *web.Request) *web.Response {
	input, err := res.validate(r)
	if err != nil {
		return web.Fail(err)
	}

	var item T
	v := reflect.ValueOf(&item).Elem()
	for i, f := range res.form {
		v.FieldByIndex(f.Index).Set(input[i])
	}
	if err := model.Create(r, &item); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin."+res.slug+".index").With("status", res.title+" saved.")
}

func (res *ResourceOf[T]) update(r *web.Request) *web.Response {
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	input, err := res.validate(r)
	if err != nil {
		return web.Fail(err)
	}

	values := db.Values{}
	for i, f := range res.form {
		values[f.Column] = input[i].Interface()
	}
	if err := model.Update(r, &item, values); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin."+res.slug+".index").With("status", res.title+" saved.")
}

func (res *ResourceOf[T]) destroy(r *web.Request) *web.Response {
	item, err := model.FromRoute[T](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &item); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin."+res.slug+".index").With("status", res.title+" deleted.")
}

// validate binds the request into a struct built at run time from the form's
// fields only, so a request can't set a column the form doesn't show. It
// returns one value per form field, in the model's own types.
func (res *ResourceOf[T]) validate(r *web.Request) ([]reflect.Value, error) {
	structFields := make([]reflect.StructField, len(res.form))
	for i, f := range res.form {
		structFields[i] = reflect.StructField{
			Name: f.Name,
			Type: bindType(f),
			Tag:  reflect.StructTag(fmt.Sprintf(`json:%q`, f.Column)),
		}
	}
	input := reflect.New(reflect.StructOf(structFields))

	rules := make([]validation.FieldRules, len(res.form))
	for i, f := range res.form {
		rules[i] = bindRules(input.Elem().Field(i).Addr().Interface(), f)
	}
	if err := r.ValidateInto(input.Interface(), rules...); err != nil {
		return nil, err
	}

	values := make([]reflect.Value, len(res.form))
	for i, f := range res.form {
		value, err := modelValue(input.Elem().Field(i), f)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}

	return values, nil
}

// required reports whether the form insists on a value. A checkbox always has
// one, and a nullable field may be empty.
func required(f field) bool {
	return !f.Nullable && f.Input != "checkbox"
}

// step lets a number input accept decimals for float fields. Without it,
// browsers only submit whole numbers.
func step(f field) string {
	t := f.Type
	if f.Nullable {
		t = t.Elem()
	}
	if t.Kind() == reflect.Float32 || t.Kind() == reflect.Float64 {
		return "any"
	}

	return "1"
}
