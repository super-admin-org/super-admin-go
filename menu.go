package admin

import (
	"context"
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
// permission only to admins who have it. A hidden item hides its children.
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
			if row.ParentID != parent || !row.visibleTo(user) {
				continue
			}
			items = append(items, MenuItem{Title: row.Title, Icon: row.Icon, URL: a.menuURL(row), Children: build(row.ID)})
		}

		return items
	}

	return build(0), nil
}

func (m Menu) visibleTo(user *User) bool {
	slugs := make([]string, len(m.Roles))
	for i, role := range m.Roles {
		slugs[i] = role.Slug
	}

	return (len(slugs) == 0 || user.InRoles(slugs...) || user.IsAdministrator()) &&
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
		name:    "menu",
		title:   "Menu",
		with:    []string{"roles"},
		headers: []string{"ID", "Title", "Icon", "URI", "Order", "Roles"},
		id:      func(item Menu) int64 { return item.ID },
		rows: func(ctx context.Context) ([]Menu, error) {
			rows, err := menuRows(ctx)
			tree := treeOf(rows, 0)
			for i, item := range tree.rows {
				tree.rows[i].Title = tree.title(item)
			}

			return tree.rows, err
		},
		cells: func(item Menu) []gridCell {
			return []gridCell{
				textCell(item.ID), {Text: item.Title}, {Text: item.Icon}, {Text: deref(item.URI)},
				textCell(item.Order), {Tags: roleNames(item.Roles)},
			}
		},
		fields: menuFields,
		save:   saveMenu,
		remove: removeMenu,
	}
}

// parentOptions lists the items that can be the parent of the item with the
// ID: all but itself and the items below it.
func parentOptions(rows []Menu, item int64) []option {
	options := []option{{Value: int64(0), Label: "ROOT"}}
	tree := treeOf(rows, item)
	for _, row := range tree.rows {
		options = append(options, option{Value: row.ID, Label: tree.title(row)})
	}

	return options
}

func menuFields(ctx context.Context, item *Menu) ([]formField, error) {
	rows, err := menuRows(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := roleOptions(ctx)
	if err != nil {
		return nil, err
	}
	if item == nil {
		item = &Menu{Icon: "icon-bars", Order: nextOrder(rows)}
	}

	return []formField{
		{Name: "parent_id", Label: "Parent", Input: "select", Options: parentOptions(rows, item.ID), Value: item.ParentID, Required: true},
		{Name: "title", Label: "Title", Input: "text", Value: item.Title, Required: true},
		{Name: "icon", Label: "Icon", Input: "text", Value: item.Icon, Required: true, Help: "A Font Awesome name with the prefix icon-, such as icon-users."},
		{Name: "uri", Label: "URI", Input: "text", Value: deref(item.URI), Help: "A path in the panel, such as posts, or a full URL."},
		{Name: "order", Label: "Order", Input: "number", Step: "1", Value: item.Order, Required: true, Help: "Items show from the lowest number to the highest."},
		{Name: "roles", Label: "Roles", Input: "checkboxes", Options: roles, Value: roleIDs(item.Roles), Help: "Everyone sees the item when none is chosen."},
	}, nil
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
		ParentID *int64  `json:"parent_id"`
		Title    string  `json:"title"`
		Icon     string  `json:"icon"`
		URI      *string `json:"uri"`
		Order    *int64  `json:"order"`
		Roles    []int64 `json:"roles"`
	}
	rows, err := menuRows(r)
	if err != nil {
		return err
	}
	var parents []int64
	for _, parent := range parentOptions(rows, item.ID) {
		parents = append(parents, parent.Value.(int64))
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.ParentID, rule.Required, rule.In(parents...)),
		rule.Field(&form.Title, rule.Required, rule.Max(50)),
		rule.Field(&form.Icon, rule.Required, rule.Max(50)),
		rule.Field(&form.URI, rule.Max(255)),
		rule.Field(&form.Order, rule.Required, rule.Min(0), rule.Max(1<<31-1)),
		rule.Field(&form.Roles, rule.Each(model.Exists[Role]())),
	); err != nil {
		return err
	}

	values := db.Values{"parent_id": *form.ParentID, "title": form.Title, "icon": form.Icon, "uri": form.URI, "order": *form.Order}

	return db.Transaction(r, func(ctx context.Context) error {
		if err := createOrUpdate(ctx, item, item.ID, values, func() {
			item.ParentID, item.Title, item.Icon, item.URI, item.Order = *form.ParentID, form.Title, form.Icon, form.URI, *form.Order
		}); err != nil {
			return err
		}
		_, err := model.Sync(ctx, item, "roles", form.Roles)

		return err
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
		if err := unlink(ctx, row.ID, map[string]string{"admin_role_menu": "menu_id"}); err != nil {
			return err
		}
		if err := model.Delete(ctx, &row); err != nil {
			return err
		}
	}

	return nil
}

// seedMenu lists the dashboard and the resources in an empty menu, and adds
// the Admin group to a menu that doesn't link to its pages yet.
func (a *Admin) seedMenu(ctx context.Context) (created int, err error) {
	rows, err := menuRows(ctx)
	if err != nil {
		return 0, err
	}
	if slices.ContainsFunc(rows, func(row Menu) bool { return strings.Trim(deref(row.URI), "/") == "auth/users" }) {
		return 0, nil
	}

	if len(rows) == 0 {
		rows = []Menu{{Order: 1, Title: "Dashboard", Icon: "icon-chart-bar", URI: ptr("/")}}
		for i, res := range a.resources {
			rows = append(rows, Menu{Order: int64(i + 2), Title: res.Title(), Icon: "icon-table", URI: ptr(res.Slug())})
		}
		if err := model.CreateMany(ctx, rows); err != nil {
			return 0, err
		}
		created = len(rows)
	}

	group := Menu{Order: nextOrder(rows), Title: "Admin", Icon: "icon-server", URI: ptr("")}
	if err := model.Create(ctx, &group); err != nil {
		return 0, err
	}
	pages := []Menu{
		{Title: "Users", Icon: "icon-users", URI: ptr("auth/users")},
		{Title: "Roles", Icon: "icon-user", URI: ptr("auth/roles")},
		{Title: "Permission", Icon: "icon-ban", URI: ptr("auth/permissions")},
		{Title: "Menu", Icon: "icon-bars", URI: ptr("auth/menu")},
	}
	for i := range pages {
		pages[i].ParentID, pages[i].Order = group.ID, group.Order+int64(i)+1
	}
	if err := model.CreateMany(ctx, pages); err != nil {
		return 0, err
	}

	role, err := model.Query[Role]().WhereEq("slug", administratorSlug).First(ctx)
	if db.IsNotFound(err) {
		return created + len(pages) + 1, nil
	}

	if err != nil {
		return 0, err
	}

	return created + len(pages) + 1, model.Attach(ctx, &group, "roles", role.ID)
}
