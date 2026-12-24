package admin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// Resource is something the panel has pages for: a model, made by NewResource,
// or a page of widgets, made by NewPage.
type Resource interface {
	Slug() string
	Title() string
	// icon is the icon of its menu item.
	icon() string
	check(cfg Config) error
	// disks returns the storage disks that the pages use.
	disks() []string
	routes(route *routing.Router)
}

// modelResource is a Resource with the rows of a model.
type modelResource interface {
	Resource
	model() reflect.Type
	count(ctx context.Context) (int, error)
	// secretInputs are the form's inputs that the operation log leaves out.
	secretInputs() []string
}

// ResourceOf builds the pages for model type T from its struct fields.
type ResourceOf[T any] struct {
	slug  string
	title string
	// name is the part of the route names after "admin.", and is empty when
	// it is the slug.
	name string
	// readOnly is whether rows can only be shown and deleted.
	readOnly bool
	columns  []string
	fields   []string

	configure func(g *Grid[T])
	build     func(f *Form[T])
	describe  func(s *Show[T])

	grid   *Grid[T]
	form   *Form[T]
	detail *Show[T]

	saving, saved     []func(ctx context.Context, item *T, creating bool) error
	deleting, deleted []func(ctx context.Context, item *T) error

	// tree shows the rows as a tree on the list page, and is nil without one.
	tree *Tree[T]

	// ownerName is the field of OwnedBy, and ownerField what check found.
	ownerName  string
	ownerField *field
	// untracked leaves the changes out of the history.
	untracked bool
	// keepRows is whether the rows can't be selected and deleted.
	keepRows bool
}

// NewResource returns the pages for model T under /admin/<slug>. Without
// Columns, Grid, Fields or Form, the list shows every column and the form edits
// every column except ID and the timestamps. Both leave out the fields tagged
// json:"-", and the list also leaves out a field named Password. Without Show,
// the detail page shows what the list and the form show.
func NewResource[T any](slug, title string) *ResourceOf[T] {
	return &ResourceOf[T]{slug: slug, title: title}
}

// Columns chooses the fields the list shows, by Go field name. Every column
// can be sorted, and the search box covers the text columns. Use Grid to
// choose more than the fields.
func (res *ResourceOf[T]) Columns(names ...string) *ResourceOf[T] {
	res.columns = names

	return res
}

// Grid configures the list page in place of Columns.
func (res *ResourceOf[T]) Grid(configure func(g *Grid[T])) *ResourceOf[T] {
	res.configure = configure

	return res
}

// Fields chooses the fields the form edits, by Go field name. Each gets the
// input that suits its type. Use Form to choose the inputs.
func (res *ResourceOf[T]) Fields(names ...string) *ResourceOf[T] {
	res.fields = names

	return res
}

// Form configures the create and edit pages in place of Fields.
func (res *ResourceOf[T]) Form(build func(f *Form[T])) *ResourceOf[T] {
	res.build = build

	return res
}

// Show configures the detail page.
func (res *ResourceOf[T]) Show(describe func(s *Show[T])) *ResourceOf[T] {
	res.describe = describe

	return res
}

// Slug returns the resource's URL segment and route-name part.
func (res *ResourceOf[T]) Slug() string { return res.slug }

// Title returns the resource's display name.
func (res *ResourceOf[T]) Title() string { return res.title }

func (res *ResourceOf[T]) routeName() string { return cmp.Or(res.name, res.slug) }

func (res *ResourceOf[T]) passwordInputs() []string {
	names := res.form.passwordNames()
	for _, a := range res.grid.actions {
		names = append(names, a.passwordNames()...)
	}

	return names
}

func (res *ResourceOf[T]) secretInputs() []string {
	names := res.form.secretNames()
	for _, a := range res.grid.actions {
		names = append(names, a.secretNames()...)
	}

	return names
}

func (res *ResourceOf[T]) icon() string { return "icon-table" }

func (res *ResourceOf[T]) model() reflect.Type { return reflect.TypeFor[T]() }

// checkSlug refuses a slug that would take over another page of the panel.
func checkSlug(kind, slug string) error {
	if strings.Trim(slug, "/") != slug || slug == "" {
		return fmt.Errorf("%s %q: the slug is a path such as reports, without a slash at its ends", kind, slug)
	}
	if slug == "auth" || strings.HasPrefix(slug, "auth/") {
		return fmt.Errorf("%s %q: the panel's own pages are under auth, so choose another slug", kind, slug)
	}

	return nil
}

// check reads T's fields once at startup, so a misspelled field name stops
// the application instead of failing a request later.
func (res *ResourceOf[T]) check(cfg Config) error {
	if err := checkSlug("resource", res.slug); err != nil {
		return err
	}

	all, err := modelFields(reflect.TypeFor[T]())
	if err != nil {
		return fmt.Errorf("resource %q: %w", res.slug, err)
	}

	if res.ownerName != "" {
		i := slices.IndexFunc(all, func(f field) bool { return f.Name == res.ownerName })
		if i < 0 || !all[i].whole() {
			return fmt.Errorf("resource %q: OwnedBy needs a whole number field that holds the ID of an admin, and %q isn't one", res.slug, res.ownerName)
		}
		res.ownerField = &all[i]
	}
	if err := res.buildGrid(all, cfg.UploadDisk); err != nil {
		return fmt.Errorf("resource %q grid: %w", res.slug, err)
	}
	if err := res.buildForm(all, cfg.UploadDisk); err != nil {
		return fmt.Errorf("resource %q form: %w", res.slug, err)
	}
	if res.tree != nil {
		if err := res.tree.check(all, res.grid.id); err != nil {
			return fmt.Errorf("resource %q: %w", res.slug, err)
		}
	}
	if res.grid != nil && res.grid.sortable != nil && (res.readOnly || res.tree != nil) {
		return fmt.Errorf("resource %q grid: Sortable needs edit pages and a list without a Tree", res.slug)
	}
	if err := res.linkTree(); err != nil {
		return fmt.Errorf("resource %q form: %w", res.slug, err)
	}
	if err := res.linkEdits(); err != nil {
		return fmt.Errorf("resource %q grid: %w", res.slug, err)
	}
	if err := res.checkActions(cfg.UploadDisk); err != nil {
		return fmt.Errorf("resource %q grid: %w", res.slug, err)
	}
	res.detail = newShow[T](all, cfg)
	if res.describe != nil {
		res.describe(res.detail)
	} else {
		res.detail.fromPages(res.grid, res.form)
	}
	if err := res.detail.check(); err != nil {
		return fmt.Errorf("resource %q show: %w", res.slug, err)
	}

	return nil
}

func (res *ResourceOf[T]) disks() []string {
	disks := append(res.grid.disks(), res.detail.disks()...)
	for _, ff := range res.form.fields {
		if ff.uploads() {
			disks = append(disks, ff.diskName())
		}
	}

	return disks
}

func (res *ResourceOf[T]) buildForm(all []field, disk string) error {
	res.form = newForm[T](all, disk)
	res.form.saving, res.form.saved = res.saving, res.saved
	if res.build != nil {
		if len(res.fields) > 0 {
			return errors.New("use either Fields or Form, not both")
		}
		res.build(res.form)

		return res.form.check()
	}

	fields, err := pick(all, res.fields, func(f field) bool {
		return slices.Contains([]string{"ID", "CreatedAt", "UpdatedAt", "DeletedAt"}, f.Name) ||
			f.Secret && f.Name != "Password" || f.Input == ""
	})
	if err != nil {
		return err
	}
	for _, f := range fields {
		res.form.auto(f)
	}

	return res.form.check()
}

func (res *ResourceOf[T]) buildGrid(all []field, disk string) error {
	res.grid = newGrid[T](all)
	res.grid.disk = disk
	if res.configure != nil {
		if len(res.columns) > 0 {
			return errors.New("use either Columns or Grid, not both")
		}
		res.configure(res.grid)

		return res.grid.check()
	}

	columns, err := pick(all, res.columns, func(f field) bool { return f.Secret })
	if err != nil {
		return err
	}
	for _, f := range columns {
		c := res.grid.Column(f.Name)
		if !f.many() {
			c.Sortable()
		}
		if f.Kind == textKind {
			c.Searchable()
		}
	}

	return res.grid.check()
}

// pick returns the named fields, or all that skip doesn't leave out when there
// are no names.
func pick(all []field, names []string, skip func(f field) bool) ([]field, error) {
	if len(names) == 0 {
		var picked []field
		for _, f := range all {
			if !skip(f) {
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

// hasActions is whether the list has actions, which need a permission of
// their own.
func (res *ResourceOf[T]) hasActions() bool { return res.grid != nil && len(res.grid.actions) > 0 }

func (res *ResourceOf[T]) routes(route *routing.Router) {
	// A path of its own, so a permission for the list doesn't include it.
	route.Delete("/"+res.slug+"/selected", res.destroySelected).Name(res.slug + ".destroy-selected")
	route.Post("/"+res.slug+"/actions/{action}", res.act).Name(res.slug + ".action")
	switch {
	case res.tree != nil:
		route.Put("/"+res.slug, res.saveTree).Name(res.slug + ".order")
	case res.grid != nil && res.grid.sortable != nil:
		route.Put("/"+res.slug, res.saveRowOrder).Name(res.slug + ".order")
	}
	pages := routing.Resource{
		Index:     res.index,
		Show:      res.show,
		Destroy:   res.destroy,
		Parameter: "id",
	}
	if !res.readOnly {
		pages.Create, pages.Store, pages.Edit, pages.Update = res.create, res.store, res.edit, res.update
	}
	route.Resource(res.slug, pages)
}

func (res *ResourceOf[T]) count(ctx context.Context) (int, error) {
	return Owned(ctx, model.Query[T]()).Count(ctx)
}

func (res *ResourceOf[T]) create(r *web.Request) *web.Response { return res.page(r, nil) }

func (res *ResourceOf[T]) edit(r *web.Request) *web.Response {
	item, err := res.find(r)
	if err != nil {
		return web.Fail(err)
	}

	return res.page(r, &item)
}

// find loads the row of the request with the relationships the form shows.
func (res *ResourceOf[T]) find(r *web.Request) (T, error) {
	item, err := fromRoute[T](r, r)
	if relations := res.form.relations(); err == nil && len(relations) > 0 {
		err = model.Load(r, &item, relations...)
	}
	for _, ff := range res.form.fields {
		if err == nil && ff.nest != nil {
			ff.nest.limit(r, reflect.ValueOf(&item))
		}
	}

	return item, err
}

func (res *ResourceOf[T]) page(r *web.Request, item *T) *web.Response {
	page := formPage{Title: res.title, Slug: res.routeName()}
	if item != nil {
		page.ID, page.Viewable = idOf(*item), true
		if res.grid.batchEdit {
			page.Queue = res.queue(r, r.URL.Query()["ids[]"])
		}
	}
	var err error
	if page.Fields, err = res.form.show(r, item); err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "form", page)
}

func (res *ResourceOf[T]) store(r *web.Request) *web.Response {
	// The quick create row sends its own fields only, and the others keep
	// their defaults.
	var only []*FormField[T]
	var quick struct {
		Quick string `json:"_quick"`
	}
	if res.grid != nil && len(res.grid.quick) > 0 && r.BindInto(&quick) == nil && quick.Quick == "1" {
		only = res.grid.quick
	}
	in, err := res.form.read(r, nil, only...)
	if err != nil {
		return web.Fail(err)
	}
	var item T

	return res.save(r, &item, in, true)
}

func (res *ResourceOf[T]) update(r *web.Request) *web.Response {
	item, err := res.find(r)
	if err != nil {
		return web.Fail(err)
	}
	// A cell of the list sends one value, and _inline names it.
	var cell struct {
		Inline string `json:"_inline"`
	}
	if err := r.BindInto(&cell); err == nil && cell.Inline != "" {
		return res.inline(r, &item)
	}
	in, err := res.form.read(r, &item)
	if err != nil {
		return web.Fail(err)
	}

	return res.save(r, &item, in, false)
}

func (res *ResourceOf[T]) save(r *web.Request, item *T, in *submission, creating bool) *web.Response {
	if err := res.form.save(r, item, in, creating); err != nil {
		return saveFailed(r, err)
	}

	name := "admin." + res.routeName()
	var next *web.Response
	if queue := res.queue(r, in.queue); !creating && in.after == "" && len(queue) > 0 && res.grid.batchEdit {
		list, _ := path.Split(r.URL.Path)
		link := list + url.PathEscape(queue[0]) + "/edit"
		if len(queue) > 1 {
			link += "?" + url.Values{"ids[]": queue[1:]}.Encode()
		}

		return web.Redirect(link).With("status", res.title+" saved.")
	}
	switch in.after {
	case "view":
		next = web.RedirectRoute(name+".show", "id", idOf(*item))
	case "edit":
		next = web.RedirectRoute(name+".edit", "id", idOf(*item))
	case "create":
		next = web.RedirectRoute(name + ".create")
	default:
		next = web.RedirectRoute(name + ".index")
	}

	return next.With("status", res.title+" saved.")
}

func (res *ResourceOf[T]) destroy(r *web.Request) *web.Response {
	item, err := fromRoute[T](r, r)
	if err != nil {
		return web.Fail(err)
	}
	items, err := res.remove(r, []T{item})
	if err != nil {
		return deleteFailed(err)
	}
	res.removeFiles(r, items...)

	return res.back(r).With("status", res.title+" deleted.")
}

// removeFiles deletes the files of rows that were deleted.
func (res *ResourceOf[T]) removeFiles(ctx context.Context, items ...T) {
	for _, item := range items {
		for _, file := range res.form.storedFiles(&item) {
			removeFile[T](ctx, file.change.disk, file.field, file.change.old)
		}
	}
}

// back returns to the list a delete came from, with its search, filters, and
// page.
func (res *ResourceOf[T]) back(r *web.Request) *web.Response {
	list, _ := path.Split(r.URL.Path)

	return res.backTo(r, strings.TrimSuffix(list, "/"))
}

// backTo returns to the list at the path list, with the search and filters
// that the admin came from.
func (res *ResourceOf[T]) backTo(r *web.Request, list string) *web.Response {
	from, err := url.Parse(r.Header.Get("Referer"))
	if err != nil || from.Path != list || from.RawQuery == "" {
		return web.RedirectRoute("admin." + res.routeName() + ".index")
	}

	return web.Redirect(list + "?" + from.RawQuery)
}

// queue returns the IDs of a batch edit that are IDs of the model, at most a
// hundred.
func (res *ResourceOf[T]) queue(ctx context.Context, ids []string) []string {
	if len(ids) > 100 {
		ids = ids[:100]
	}
	if _, err := res.parseIDs(db.From(ctx).Dialect(), ids); err != nil {
		return nil
	}

	return ids
}
