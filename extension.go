package admin

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

// Extension adds pages to the panel. An application installs it with
// Admin.Extend:
//
//	type Backups struct{}
//
//	func (Backups) Name() string { return "backups" }
//
//	func (Backups) Register(panel *admin.Registrar) error {
//		panel.Describe("Backups", "Lists the backups of the database.")
//		panel.Menu("Backups", "icon-archive", "backups")
//		panel.Permission("Backups", "ext.backups", "/backups*")
//		panel.Routes(func(route *routing.Router) {
//			route.Get("/backups", index).Name("index")
//		})
//
//		return nil
//	}
type Extension interface {
	// Name is the extension's name, in lowercase letters, digits, and dashes.
	// It is part of the names of its routes, views, and assets.
	Name() string
	// Register adds what the extension has. An error stops the application at
	// startup. An application may register its packages more than once, as
	// tests do, so each call adds the same things to the Registrar it gets.
	Register(panel *Registrar) error
}

// Registrar collects what an Extension adds to the panel.
type Registrar struct {
	name        string
	title       string
	description string
	app         *laravel.Registrar
	panel       *Admin

	resources   []Resource
	menu        []menuEntry
	permissions []Permission
	routes      []func(route *routing.Router)
	assets      fs.FS
	styles      []string
	scripts     []string
	manuals     []pageManual
}

// Extend installs extensions. Run admin:import after adding one: it adds the
// extension's menu items and permissions to the database.
func (a *Admin) Extend(extensions ...Extension) *Admin {
	a.extensions = append(a.extensions, extensions...)

	return a
}

// App returns the framework's registrar, for what isn't part of the panel:
// commands, listeners, scheduled tasks, migrations, and the configuration.
func (e *Registrar) App() *laravel.Registrar { return e.app }

// Secret reports whether an input, a column or a setting with the name holds a
// secret, which the operation log and the change history mask: one whose name
// says so, such as mail.password, or one of ADMIN_SENSITIVE_FIELDS. Call it
// while the panel handles a request, not in Register.
func (e *Registrar) Secret(name string) bool { return e.panel.secretInput(name) }

// Describe sets the title and the description on the page Admin > Extensions.
func (e *Registrar) Describe(title, description string) {
	e.title, e.description = title, description
}

// Resource adds resources and pages, as New does.
func (e *Registrar) Resource(resources ...Resource) {
	e.resources = append(e.resources, resources...)
}

// Menu adds an item to the menu. The icon is a class of the panel's icon font,
// such as "icon-archive", and the path is below the panel's, such as
// "backups". Resources have an item of their own.
func (e *Registrar) Menu(title, icon, path string) {
	e.menu = append(e.menu, menuEntry{Menu: Menu{Title: title, Icon: icon, URI: ptr(strings.Trim(path, "/"))}})
}

// MenuGroup adds an item without a page of its own, which opens the items that
// SubMenu adds below it:
//
//	panel.MenuGroup("Backups", "icon-archive")
//	panel.SubMenu("Backups", "Files", "icon-file", "backups/files")
func (e *Registrar) MenuGroup(title, icon string) {
	e.menu = append(e.menu, menuEntry{Menu: Menu{Title: title, Icon: icon, URI: ptr("")}, isGroup: true})
}

// SubMenu adds an item below the MenuGroup of the extension that has the title
// group.
func (e *Registrar) SubMenu(group, title, icon, path string) {
	e.menu = append(e.menu, menuEntry{Menu: Menu{Title: title, Icon: icon, URI: ptr(strings.Trim(path, "/"))}, group: group})
}

// menuEntry is a menu item that an extension adds.
type menuEntry struct {
	Menu
	// isGroup is whether the item opens others instead of a page, and group
	// is the title of the group the item is in, or "".
	isGroup bool
	group   string
}

// in returns the row of rows that is the item, or nil. A group is an item at
// the top of the menu with its title and no page.
func (m menuEntry) in(rows []Menu) *Menu {
	if !m.isGroup {
		return itemFor(rows, menuPath(m.Menu))
	}
	i := slices.IndexFunc(rows, func(row Menu) bool {
		return row.ParentID == 0 && menuPath(row) == "" && strings.EqualFold(row.Title, m.Title)
	})
	if i < 0 {
		return nil
	}

	return &rows[i]
}

// addEntries adds the entries that rows, the whole menu, lacks, at its end,
// each in its group, and returns the rows with them. create stores an item.
func addEntries(rows []Menu, entries []menuEntry, create func(item *Menu) error) ([]Menu, error) {
	for _, entry := range entries {
		if entry.in(rows) != nil {
			continue
		}
		item := entry.Menu
		item.Order = nextOrder(rows)
		if entry.group != "" {
			if parent := (menuEntry{Menu: Menu{Title: entry.group}, isGroup: true}).in(rows); parent != nil {
				item.ParentID = parent.ID
			}
		}
		if err := create(&item); err != nil {
			return rows, err
		}
		rows = append(rows, item)
	}

	return rows, nil
}

// Permission adds a permission that allows the paths, which are below the
// panel's. "*" stands for any text, and a path may start with the methods that
// it allows, as in "GET:/backups*". Admins need a permission for every page,
// so an extension without one is open only to those who may open everything.
func (e *Registrar) Permission(name, slug string, paths ...string) {
	e.permissions = append(e.permissions, Permission{
		Name: name, Slug: slug, HTTPMethod: ptr(""), HTTPPath: ptr(strings.Join(paths, "\r\n")),
	})
}

// Routes adds routes below the panel's path. Only admins who have a permission
// for the path get through. The names start with "admin.<extension>.".
func (e *Registrar) Routes(define func(route *routing.Router)) {
	e.routes = append(e.routes, define)
}

// Views adds views. Their names start with "admin-ext-<extension>::", and an
// application replaces one with its own in views/vendor/admin-ext-<extension>.
func (e *Registrar) Views(files fs.FS) { e.app.Views(e.namespace(), files) }

// Assets adds files that the browser loads from
// /vendor/admin-ext-<extension>/. Views link to them with vendorAsset.
func (e *Registrar) Assets(files fs.FS) {
	e.assets = files
	e.app.Assets(e.namespace(), files)
}

// Styles loads stylesheets of the extension's Assets, or links that start with
// https://, on every page of the panel.
func (e *Registrar) Styles(files ...string) { e.styles = append(e.styles, files...) }

// Scripts loads scripts of the extension's Assets, or links that start with
// https://, on every page of the panel.
func (e *Registrar) Scripts(files ...string) { e.scripts = append(e.scripts, files...) }

// namespace is the name of the extension's views and assets. A template's
// starts with "admin-" too.
func (e *Registrar) namespace() string { return "admin-ext-" + e.name }

// Page responds with a widget in the panel's layout, for the routes of an
// extension. Show one of its views with a View.
func Page(r *web.Request, title string, content Widget) *web.Response {
	return widgetPage(r, title, func(*web.Request) (Widget, error) { return content, nil })
}

// registerExtensions collects what the extensions add. The application may
// register its packages more than once, so it starts from nothing each time.
func (a *Admin) registerExtensions(app *laravel.Registrar) error {
	a.installed = nil
	permissions := map[string]bool{}
	for _, extension := range a.extensions {
		e := &Registrar{name: extension.Name(), app: app, panel: a}
		if !templateName.MatchString(e.name) {
			return fmt.Errorf("extension %q: the name has lowercase letters, digits, and dashes, such as log-viewer", e.name)
		}
		if a.findExtension(e.name) != nil {
			return fmt.Errorf("two extensions are named %q", e.name)
		}
		e.title = headline(strings.ReplaceAll(e.name, "-", " "))
		err := extension.Register(e)
		if err == nil {
			err = e.check(permissions)
		}
		if err != nil {
			return fmt.Errorf("extension %q: %w", e.name, err)
		}
		a.installed = append(a.installed, e)
	}

	return nil
}

// check finds mistakes in what the extension added. taken holds the slugs of
// the permissions of the extensions before it.
func (e *Registrar) check(taken map[string]bool) error {
	for i, item := range e.menu {
		if item.Title == "" || item.Icon == "" || menuPath(item.Menu) == "" && !item.isGroup {
			return errors.New("a menu item needs a title, an icon, and a path")
		}
		if err := fits(50, item.Title, item.Icon); err != nil {
			return err
		}
		if item.group != "" && !slices.ContainsFunc(e.menu[:i], func(other menuEntry) bool { return other.isGroup && other.Title == item.group }) {
			return fmt.Errorf("the menu item %q is in the group %q, which MenuGroup must add first", item.Title, item.group)
		}
	}
	for _, permission := range e.permissions {
		switch {
		case permission.Name == "" || permission.Slug == "":
			return errors.New("a permission needs a name and a slug")
		case taken[permission.Slug]:
			return fmt.Errorf("another permission has the slug %q", permission.Slug)
		}
		taken[permission.Slug] = true
		if err := fits(50, permission.Name, permission.Slug); err != nil {
			return err
		}
		for _, route := range permission.routes() {
			// Without the slash a pattern would also match paths that start
			// with the panel's prefix, and an empty one the dashboard.
			if !strings.HasPrefix(route.Path, "/") || route.Path == "/" {
				return fmt.Errorf("permission %q: a path starts with a slash, such as /%s*, not %q", permission.Slug, e.name, route.Path)
			}
			for _, method := range route.Methods {
				if !slices.Contains(httpMethods, method) {
					return fmt.Errorf("permission %q: %q isn't an HTTP method", permission.Slug, method)
				}
			}
		}
	}
	for _, file := range slices.Concat(e.styles, e.scripts) {
		if isLink(file) {
			continue
		}
		if e.assets == nil {
			return fmt.Errorf("it loads %q but has no Assets", file)
		}
		if _, err := fs.Stat(e.assets, file); err != nil {
			return fmt.Errorf("it loads %q, which isn't in its Assets", file)
		}
	}

	return nil
}

// fits refuses texts that are longer than their columns.
func fits(characters int, texts ...string) error {
	for _, text := range texts {
		if utf8.RuneCountInString(text) > characters {
			return fmt.Errorf("%q is longer than %d characters", text, characters)
		}
	}

	return nil
}

func (a *Admin) findExtension(name string) *Registrar {
	i := slices.IndexFunc(a.installed, func(e *Registrar) bool { return e.name == name })
	if i < 0 {
		return nil
	}

	return a.installed[i]
}

// allResources returns the application's resources and pages, and then those
// of the extensions.
func (a *Admin) allResources() []Resource {
	resources := slices.Clone(a.resources)
	for _, e := range a.installed {
		resources = append(resources, e.resources...)
	}

	return resources
}

func (a *Admin) extensionRoutes(route *routing.Router) {
	for _, e := range a.installed {
		for _, define := range e.routes {
			route.Name(e.name + ".").Group(define)
		}
	}
}

// extensionAssets returns the links to the extensions' stylesheets or scripts.
func (a *Admin) extensionAssets(ctx context.Context, files func(e *Registrar) []string) []string {
	var urls []string
	for _, e := range a.installed {
		for _, file := range files(e) {
			if !isLink(file) {
				file = view.VendorAsset(ctx, e.namespace(), file)
			}
			urls = append(urls, file)
		}
	}

	return urls
}

// menuItems returns every menu item of the extension. An item that Menu added
// for a resource's page takes the place of the resource's own.
func (e *Registrar) menuItems() []menuEntry {
	items := slices.Clone(e.menu)
	for _, res := range e.resources {
		item := menuItem(res)
		if !slices.ContainsFunc(e.menu, func(own menuEntry) bool { return menuPath(own.Menu) == menuPath(item) }) {
			items = append(items, menuEntry{Menu: item})
		}
	}

	return items
}

// missing returns the extension's menu items and permissions that the database
// lacks.
func (e *Registrar) missing(ctx context.Context) (items []menuEntry, permissions []Permission, err error) {
	rows, err := menuRows(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, item := range e.menuItems() {
		if item.in(rows) == nil {
			items = append(items, item)
		}
	}
	stored, err := model.Query[Permission]().Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, permission := range e.permissions {
		if slices.ContainsFunc(stored, func(p Permission) bool { return strings.EqualFold(p.Slug, permission.Slug) }) {
			continue
		}
		// Names are unique too, and an admin may already use this one.
		if slices.ContainsFunc(stored, func(p Permission) bool { return strings.EqualFold(p.Name, permission.Name) }) {
			permission.Name = permission.Slug
		}
		permissions = append(permissions, permission)
	}

	return items, permissions, nil
}

// load adds the extension's missing menu items and permissions to the
// database, and returns how many of each.
func (e *Registrar) load(ctx context.Context) (items, permissions int, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		newItems, newPermissions, err := e.missing(ctx)
		if err != nil {
			return err
		}
		rows, err := menuRows(ctx)
		if err != nil {
			return err
		}
		if _, err := addEntries(rows, newItems, func(item *Menu) error { return model.Create(ctx, item) }); err != nil {
			return err
		}
		for _, permission := range newPermissions {
			if err := model.Create(ctx, &permission); err != nil {
				return err
			}
		}
		items, permissions = len(newItems), len(newPermissions)

		return nil
	})

	return items, permissions, err
}

// extensionCard is an extension on the page that lists them.
type extensionCard struct {
	Name        string
	Title       string
	Description string
	// URL is the extension's first page, or "".
	URL string
	// Menu and Permissions are how many the extension has.
	Menu        int
	Permissions int
	// Missing is how many of them the database lacks.
	Missing int
}

// showExtensions lists the extensions.
func (a *Admin) showExtensions(r *web.Request) *web.Response {
	cards := make([]extensionCard, 0, len(a.installed))
	for _, e := range a.installed {
		items, permissions, err := e.missing(r)
		if err != nil {
			return web.Fail(err)
		}
		all := e.menuItems()
		card := extensionCard{
			Name: e.name, Title: e.title, Description: e.description,
			Menu: len(all), Permissions: len(e.permissions), Missing: len(items) + len(permissions),
		}
		if i := slices.IndexFunc(all, func(item menuEntry) bool { return !item.isGroup }); i >= 0 {
			card.URL = a.menuURL(all[i].Menu)
		}
		cards = append(cards, card)
	}

	return viewPage(r, "extensions", map[string]any{"Title": "Extensions", "Extensions": cards})
}

// importExtension is the button that does what admin:import does.
func (a *Admin) importExtension(r *web.Request) *web.Response {
	e := a.findExtension(r.PathValue("extension"))
	if e == nil {
		return web.Abort(404)
	}
	items, permissions, err := e.load(r)
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.auth.extensions.index").With("status", e.title+": "+imported(items, permissions))
}

// imported describes what load added.
func imported(items, permissions int) string {
	if items+permissions == 0 {
		return "the menu items and permissions already exist."
	}

	return fmt.Sprintf("added %s and %s.", countOf(items, "menu item"), countOf(permissions, "permission"))
}

func countOf(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}

	return fmt.Sprintf("%d %ss", n, noun)
}
