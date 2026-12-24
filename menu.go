package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// MenuItem is a sidebar entry with its children, ready for the views.
type MenuItem struct {
	Title    string
	Icon     string
	URL      string
	Children []MenuItem
}

// menuRows loads admin_menu in the order the PHP edition uses.
func menuRows(ctx context.Context) ([]Menu, error) {
	return model.Query[Menu]().With("roles").OrderBy("order").OrderBy("id").Get(ctx)
}

// menu returns the sidebar items the signed-in admin may see. An item with
// roles shows only to those roles and to administrators, and an item with a
// permission only to admins who have it. An item that shows to nobody, or not
// to this admin, leaves out its children too.
func (a *Admin) menu(ctx context.Context) ([]MenuItem, error) {
	rows, err := menuRows(ctx)
	if err != nil {
		return nil, err
	}
	user := CurrentUser(ctx)

	var build func(parent int64) []MenuItem
	build = func(parent int64) []MenuItem {
		var items []MenuItem
		for _, row := range rows {
			if row.ParentID != parent || hiddenFromAll(rows, row) || !row.visibleTo(user) {
				continue
			}
			items = append(items, MenuItem{Title: row.Title, Icon: row.Icon, URL: a.menuURL(row), Children: build(row.ID)})
		}

		return items
	}

	return build(0), nil
}

// hiddenFromAll reports whether item, which the menu's top leads to, is
// switched off, or is a group whose items are all switched off.
func hiddenFromAll(rows []Menu, item Menu) bool {
	if item.Hidden {
		return true
	}
	group := false
	for _, row := range rows {
		if row.ParentID != item.ID {
			continue
		}
		if !hiddenFromAll(rows, row) {
			return false
		}
		group = true
	}

	return group
}

func (m Menu) visibleTo(user *User) bool {
	slugs := make([]string, len(m.Roles))
	for i, role := range m.Roles {
		slugs[i] = role.Slug
	}

	inherits := user != nil && slices.ContainsFunc(user.inherited.roles, func(slug string) bool { return slices.Contains(slugs, slug) })

	return (len(slugs) == 0 || inherits || user.InRoles(slugs...) || user.IsAdministrator()) &&
		(deref(m.Permission) == "" || user.Can(*m.Permission))
}

func (a *Admin) menuURL(item Menu) string {
	uri := deref(item.URI)
	if strings.HasPrefix(uri, "http://") || strings.HasPrefix(uri, "https://") {
		return uri
	}

	return a.url(uri)
}

// menuTree is the menu's items in tree order, each with its depth.
type menuTree struct {
	rows  []Menu
	depth map[int64]int
}

// treeOf orders rows as a tree, without the item whose ID is except and
// everything below it. Items whose parent is missing come last, so they can
// still be edited.
func treeOf(rows []Menu, except int64) menuTree {
	tree := menuTree{depth: map[int64]int{}}
	seen := map[int64]bool{}
	var walk func(parent int64, depth int, keep bool)
	walk = func(parent int64, depth int, keep bool) {
		for _, row := range rows {
			if row.ParentID != parent || seen[row.ID] {
				continue
			}
			seen[row.ID] = true
			keepRow := keep && row.ID != except
			if keepRow {
				tree.rows = append(tree.rows, row)
				tree.depth[row.ID] = depth
			}
			walk(row.ID, depth+1, keepRow)
		}
	}
	walk(0, 0, true)
	for _, row := range rows {
		if !seen[row.ID] && row.ID != except {
			tree.rows = append(tree.rows, row)
		}
	}

	return tree
}

func (t menuTree) title(item Menu) string {
	return strings.Repeat("— ", t.depth[item.ID]) + item.Title
}

// menus is the menu items' pages.
func (a *Admin) menus() section[Menu] {
	return section[Menu]{
		name:   "menu",
		title:  "Menu",
		with:   []string{"roles"},
		id:     func(item Menu) int64 { return item.ID },
		list:   a.showMenu,
		fields: menuFields,
		save:   saveMenu,
		remove: removeMenu,
	}
}

// menuBranch is an item of the tree on the menu page, with the items below it.
type menuBranch struct {
	ID    int64
	Title string
	Icon  string
	// URL is empty for an item with others below it, which only opens them.
	URL string
	// Hidden is true for an item that is switched off for every admin.
	Hidden   bool
	Children []menuBranch
}

type menuPage struct {
	Title string
	Slug  string
	Items []menuBranch
	// Fields is the form for a new item.
	Fields []formField
}

// showMenu shows the menu as a tree, beside the form for a new item.
func (a *Admin) showMenu(r *web.Request) *web.Response {
	rows, err := menuRows(r)
	if err != nil {
		return web.Fail(err)
	}
	fields, err := menuFields(r, nil)
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "menu", menuPage{Title: "Menu", Slug: "auth.menu", Items: a.branches(rows), Fields: fields})
}

// branches nests the whole menu. An item whose parent is missing shows at the
// top, and so does one of a group of items that are below each other, so the
// admin can move them to their place.
func (a *Admin) branches(rows []Menu) []menuBranch {
	known := map[int64]bool{}
	for _, row := range rows {
		known[row.ID] = true
	}
	seen := map[int64]bool{}
	var branch func(row Menu) menuBranch
	branch = func(row Menu) menuBranch {
		seen[row.ID] = true
		item := menuBranch{ID: row.ID, Title: row.Title, Icon: row.Icon, Hidden: bool(row.Hidden)}
		for _, child := range rows {
			if child.ParentID == row.ID && !seen[child.ID] {
				item.Children = append(item.Children, branch(child))
			}
		}
		if len(item.Children) == 0 {
			item.URL = a.menuURL(row)
		}

		return item
	}

	var items []menuBranch
	for _, row := range rows {
		if !known[row.ParentID] {
			items = append(items, branch(row))
		}
	}
	for _, row := range rows {
		if !seen[row.ID] {
			items = append(items, branch(row))
		}
	}

	return items
}

// menuPlace is an item in the tree that the menu page sends, in the PHP
// edition's format.
type menuPlace struct {
	ID       int64       `json:"id"`
	Children []menuPlace `json:"children"`
}

// saveMenuOrder moves the items to the places the admin dragged them to.
func (a *Admin) saveMenuOrder(r *web.Request) *web.Response {
	var form struct {
		Order string `json:"_order"`
	}
	if err := r.ValidateInto(&form, rule.Field(&form.Order, rule.Required)); err != nil {
		return web.Fail(err)
	}
	var places []menuPlace
	if err := json.Unmarshal([]byte(form.Order), &places); err != nil {
		return web.Invalid("_order", "The order isn't valid.")
	}

	err := db.Transaction(r, func(ctx context.Context) error {
		rows, err := menuRows(ctx)
		if err != nil {
			return err
		}
		left := map[int64]*Menu{}
		for i := range rows {
			left[rows[i].ID] = &rows[i]
		}
		order := int64(0)
		var place func(parent int64, places []menuPlace) error
		place = func(parent int64, places []menuPlace) error {
			for _, p := range places {
				// Each item has one place, so none can end up below itself.
				item := left[p.ID]
				if item == nil {
					return inputError("_order", "The menu has changed since you opened this page, so the order wasn't saved. Try again.")
				}
				delete(left, p.ID)
				order++
				if item.ParentID != parent || item.Order != order {
					if err := model.Update(ctx, item, db.Values{"parent_id": parent, "order": order}); err != nil {
						return err
					}
				}
				if err := place(p.ID, p.Children); err != nil {
					return err
				}
			}

			return nil
		}

		return place(0, places)
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.auth.menu.index").With("status", "Menu order saved.")
}

// saveMenuVisibility shows or hides an item for every admin. Its page stays
// open to those who may open it. A script gets the new sidebar menu as HTML,
// and the form without one goes back to the menu page.
func (a *Admin) saveMenuVisibility(r *web.Request) *web.Response {
	item, err := model.FromRoute[Menu](r, "id")
	if err != nil {
		return web.Fail(err)
	}
	var form struct {
		Visible *bool `json:"visible"`
	}
	if err := r.ValidateInto(&form, rule.Field(&form.Visible, rule.Required)); err != nil {
		return web.Fail(err)
	}
	if err := model.Update(r, &item, db.Values{"is_visible": *form.Visible}); err != nil {
		return web.Fail(err)
	}

	message := fmt.Sprintf("%q is shown in the menu.", item.Title)
	if item.Hidden {
		rows, err := menuRows(r)
		if err != nil {
			return web.Fail(err)
		}
		message = fmt.Sprintf("%q is hidden from the menu for everyone.", item.Title)
		if leadsTo(rows, item.ID, "auth/menu") {
			message = fmt.Sprintf("%q is hidden, and with it the link to this page. Open %s to show it again.", item.Title, a.url("auth/menu"))
		}
	}
	if !r.ExpectsJSON() {
		return web.RedirectRoute("admin.auth.menu.index").With("status", message)
	}

	items, err := a.menu(r)
	if err != nil {
		return web.Fail(err)
	}
	var menu template.HTML
	for _, item := range items {
		html, err := render(r, "partials.menu", item)
		if err != nil {
			return web.Fail(err)
		}
		menu += html
	}

	return web.JSON(map[string]any{"visible": !item.Hidden, "message": message, "menu": menu})
}

// leadsTo reports whether the item with the ID links to the path, or is above
// the item that does.
func leadsTo(rows []Menu, id int64, path string) bool {
	seen := map[int64]bool{}
	for at := itemFor(rows, path); at != nil && !seen[at.ID]; {
		if at.ID == id {
			return true
		}
		seen[at.ID] = true
		i := slices.IndexFunc(rows, func(row Menu) bool { return row.ID == at.ParentID })
		if i < 0 {
			return false
		}
		at = &rows[i]
	}

	return false
}

// parentOptions lists the items that can be the parent of the item with the
// ID: all but itself and the items below it.
func parentOptions(rows []Menu, item int64) []Option {
	options := []Option{{Value: int64(0), Label: "ROOT"}}
	tree := treeOf(rows, item)
	for _, row := range tree.rows {
		options = append(options, Option{Value: row.ID, Label: tree.title(row)})
	}

	return options
}

func menuFields(ctx context.Context, item *Menu) ([]formField, error) {
	rows, err := menuRows(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := roleOptions(ctx, func(Role) bool { return true })
	if err != nil {
		return nil, err
	}
	creating := item == nil
	if creating {
		item = &Menu{Icon: "icon-bars"}
	}
	permissions, err := menuPermissions(ctx, deref(item.Permission))
	if err != nil {
		return nil, err
	}

	fields := []formField{
		{Name: "parent_id", Label: "Parent", Input: "select", Options: parentOptions(rows, item.ID), Value: item.ParentID, Required: true},
		{Name: "title", Label: "Title", Input: "text", Value: item.Title, Required: true},
		{Name: "icon", Label: "Icon", Input: "icon", Value: item.Icon, Required: true, Help: "Choose an icon, or type to search."},
		{Name: "uri", Label: "URI", Input: "text", Value: deref(item.URI), Help: "A path in the panel, such as posts, or a full URL."},
		{Name: "roles", Label: "Roles", Input: "checkboxes", Options: roles, Value: roleIDs(item.Roles), Help: "Everyone sees the item when none is chosen."},
		{Name: "permission", Label: "Permission", Input: "select", Options: permissions, Value: deref(item.Permission), Empty: true, Help: "Only admins with this permission see the item."},
	}
	if !creating {
		// A new item goes last. The menu page moves items by dragging, and this
		// moves them without a mouse.
		fields = append(fields, formField{
			Name: "order", Label: "Order", Input: "number", Step: "1", Value: item.Order, Required: true,
			Help: "Items show from the lowest number to the highest.",
		})
	}

	return fields, nil
}

// menuPermissions lists the permissions by slug, and current, which may be the
// slug of a deleted one, so that saving the item keeps it.
func menuPermissions(ctx context.Context, current string) ([]Option, error) {
	permissions, err := model.Query[Permission]().OrderBy("id").Get(ctx)
	var options []Option
	for _, p := range permissions {
		options = append(options, Option{Value: p.Slug, Label: p.Name})
	}
	if current != "" && !slices.ContainsFunc(options, func(o Option) bool { return o.Value == current }) {
		options = append(options, Option{Value: current, Label: current})
	}

	return options, err
}

// nextOrder returns the order that puts a new item last.
func nextOrder(rows []Menu) int64 {
	order := int64(1)
	for _, row := range rows {
		order = max(order, row.Order+1)
	}

	return order
}

func saveMenu(r *web.Request, item *Menu) error {
	var form struct {
		ParentID   *int64  `json:"parent_id"`
		Title      string  `json:"title"`
		Icon       string  `json:"icon"`
		URI        *string `json:"uri"`
		Order      *int64  `json:"order"`
		Roles      []int64 `json:"roles"`
		Permission *string `json:"permission"`
	}
	rows, err := menuRows(r)
	if err != nil {
		return err
	}
	var parents []int64
	for _, parent := range parentOptions(rows, item.ID) {
		parents = append(parents, parent.Value.(int64))
	}
	permissions, err := menuPermissions(r, deref(item.Permission))
	if err != nil {
		return err
	}
	var slugs []string
	for _, permission := range permissions {
		slugs = append(slugs, permission.Value.(string))
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.ParentID, rule.Required, rule.In(parents...)),
		rule.Field(&form.Title, rule.Required, rule.Max(50)),
		rule.Field(&form.Icon, rule.Required, rule.Max(50)),
		rule.Field(&form.URI, rule.Max(255)),
		rule.Field(&form.Order, rule.Min(0), rule.Max(1<<31-1)),
		rule.Field(&form.Roles, rule.Each(model.Exists[Role]())),
		rule.Field(&form.Permission, rule.In(slugs...)),
	); err != nil {
		return err
	}
	order := item.Order
	if form.Order != nil {
		order = *form.Order
	} else if item.ID == 0 {
		order = nextOrder(rows)
	}

	values := db.Values{
		"parent_id": *form.ParentID, "title": form.Title, "icon": form.Icon, "uri": form.URI,
		"order": order, "permission": form.Permission,
	}

	return db.Transaction(r, func(ctx context.Context) error {
		if err := createOrUpdate(ctx, item, item.ID, values, func() {
			item.ParentID, item.Title, item.Icon, item.URI = *form.ParentID, form.Title, form.Icon, form.URI
			item.Order, item.Permission = order, form.Permission
		}); err != nil {
			return err
		}

		return syncIDs(ctx, item, "roles", form.Roles)
	})
}

// removeMenu deletes the item and everything below it.
func removeMenu(ctx context.Context, item *Menu) error {
	rows, err := menuRows(ctx)
	if err != nil {
		return err
	}
	kept := treeOf(rows, item.ID).rows
	for _, row := range rows {
		if slices.ContainsFunc(kept, func(k Menu) bool { return k.ID == row.ID }) {
			continue
		}
		if err := cleanMenu(ctx, &row); err != nil {
			return err
		}
		if err := model.Delete(ctx, &row); err != nil {
			return err
		}
	}

	return nil
}

func cleanMenu(ctx context.Context, item *Menu) error {
	return unlink[Menu](ctx, item.ID, map[string]string{"admin_role_menu": "menu_id"})
}

// panelMenu is the Admin group's items.
func (a *Admin) panelMenu() []Menu {
	items := []Menu{
		{Title: "Users", Icon: "icon-users", URI: ptr("auth/users")},
		{Title: "Roles", Icon: "icon-user", URI: ptr("auth/roles")},
		{Title: "Permission", Icon: "icon-ban", URI: ptr("auth/permissions")},
		{Title: "Menu", Icon: "icon-bars", URI: ptr("auth/menu")},
		{Title: "Operation log", Icon: "icon-history", URI: ptr("auth/logs")},
		{Title: "Change history", Icon: "icon-undo", URI: ptr("auth/history")},
		{Title: "Templates", Icon: "icon-palette", URI: ptr("auth/templates")},
		{Title: "Panel settings", Icon: "icon-sliders-h", URI: ptr("auth/panel")},
	}
	if len(a.installed) > 0 {
		items = append(items, Menu{Title: "Extensions", Icon: "icon-puzzle-piece", URI: ptr("auth/extensions")})
	}

	return items
}

func menuItem(res Resource) Menu {
	return Menu{Title: res.Title(), Icon: res.icon(), URI: ptr(res.Slug())}
}

func menuPath(item Menu) string { return strings.Trim(deref(item.URI), "/") }

// itemFor returns the item of rows that links to the path, or nil.
func itemFor(rows []Menu, path string) *Menu {
	i := slices.IndexFunc(rows, func(row Menu) bool {
		// A group has no URI, as the dashboard's may be.
		return menuPath(row) == path && (path != "" || deref(row.URI) != "")
	})
	if i < 0 {
		return nil
	}

	return &rows[i]
}

// seedMenu lists the dashboard, the resources, and the pages in an empty menu,
// and adds the Admin group to a menu that doesn't link to its pages yet.
func (a *Admin) seedMenu(ctx context.Context) ([]string, error) {
	rows, err := menuRows(ctx)
	if err != nil || itemFor(rows, "auth/users") != nil {
		return nil, err
	}

	return a.fillMenu(ctx, rows, len(rows) == 0)
}

// fillMenu adds the items that rows, the whole menu, lacks, and returns their
// titles. The application's own pages are left out unless own is true.
func (a *Admin) fillMenu(ctx context.Context, rows []Menu, own bool) ([]string, error) {
	var created []string
	add := func(items ...Menu) error {
		for _, item := range items {
			if err := model.Create(ctx, &item); err != nil {
				return err
			}
			rows = append(rows, item)
			created = append(created, item.Title)
		}

		return nil
	}

	if own {
		items := []menuEntry{{Menu: Menu{Title: "Dashboard", Icon: "icon-chart-bar", URI: ptr("/")}}}
		for _, res := range a.resources {
			items = append(items, menuEntry{Menu: menuItem(res)})
		}
		for _, e := range a.installed {
			items = append(items, e.menuItems()...)
		}
		var err error
		rows, err = addEntries(rows, items, func(item *Menu) error {
			if err := model.Create(ctx, item); err != nil {
				return err
			}
			created = append(created, item.Title)

			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	var missing []Menu
	parent := int64(-1)
	for _, item := range a.panelMenu() {
		if found := itemFor(rows, menuPath(item)); found == nil {
			missing = append(missing, item)
		} else if parent < 0 {
			// The new items go beside the panel's other pages.
			parent = found.ParentID
		}
	}
	if len(missing) == 0 {
		return created, nil
	}
	if parent < 0 {
		group := Menu{Order: nextOrder(rows), Title: "Admin", Icon: "icon-server", URI: ptr("")}
		if err := add(group); err != nil {
			return nil, err
		}
		group = rows[len(rows)-1]
		parent = group.ID
		role, err := model.Query[Role]().WhereEq("slug", administratorSlug).First(ctx)
		if err == nil {
			err = model.Attach(ctx, &group, "roles", role.ID)
		}
		if err != nil && !db.IsNotFound(err) {
			return nil, err
		}
	}
	for i := range missing {
		missing[i].ParentID, missing[i].Order = parent, nextOrder(rows)+int64(i)
	}

	return created, add(missing...)
}
