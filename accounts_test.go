package admin_test

import (
	"fmt"
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

func find[T any](t *testing.T, client *laraveltest.Client, column, value string) T {
	t.Helper()

	item, err := model.Query[T]().WhereEq(column, value).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return item
}

func id(n int64) string { return fmt.Sprint(n) }

// editorPanel returns a panel and a second browser, signed in as an admin
// whose only role allows the given paths.
func editorPanel(t *testing.T, httpMethod, httpPath string) (root, editor *laraveltest.Client) {
	t.Helper()

	root = signedInPanel(t)

	return root, editorOf(t, root, httpMethod, httpPath)
}

// editorOf returns a second browser of the panel that root has open, signed in
// as an admin whose only role allows the given paths.
func editorOf(t *testing.T, root *laraveltest.Client, httpMethod, httpPath string) *laraveltest.Client {
	t.Helper()

	form := url.Values{"slug": {"work"}, "name": {"Work"}, "http_path": {httpPath}}
	if httpMethod != "" {
		form.Set("http_method[]", httpMethod)
	}
	root.Post("/admin/auth/permissions", form).AssertRedirect("/admin/auth/permissions")
	permission := find[admin.Permission](t, root, "slug", "work")
	root.Post("/admin/auth/roles", url.Values{
		"slug": {"editor"}, "name": {"Editor"}, "permissions[]": {id(permission.ID)},
	}).AssertRedirect("/admin/auth/roles")
	role := find[admin.Role](t, root, "slug", "editor")
	root.Post("/admin/auth/users", url.Values{
		"username": {"editor"}, "name": {"Ed Itor"}, "password": {"secret-password"},
		"password_confirmation": {"secret-password"}, "roles[]": {id(role.ID)},
	}).AssertRedirect("/admin/auth/users").AssertSee("Ed Itor").AssertSee("Editor")

	editor := root.NewBrowser()
	logIn(editor, "editor").AssertRedirect("/admin")

	return editor
}

func TestPermissionsDecideWhichPagesOpen(t *testing.T) {
	_, editor := editorPanel(t, "GET", "/events*\n/\nPUT,POST:/events*")

	editor.Get("/admin").AssertOK()
	editor.Get("/admin/events").AssertOK()
	editor.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	event := firstEvent(t, editor)
	editor.Put("/admin/events/"+id(event.ID), eventForm(map[string]string{"name": "Renamed"})).AssertRedirect("/admin/events").AssertSee("Renamed")

	editor.Delete("/admin/events/" + id(event.ID)).AssertForbidden().AssertSee("Permission denied")
	editor.AssertDatabaseCount("events", 1)
	for _, page := range []string{"users", "roles", "permissions", "menu", "setting"} {
		editor.Get("/admin/auth/" + page).AssertForbidden()
	}
	editor.WithHeader("Accept", "application/json").Get("/admin/auth/users").AssertForbidden().AssertDontSee("<html")
	editor.Post("/admin/auth/logout", nil).AssertRedirect("/admin/auth/login")
}

func TestAnAllowedPathCantReachAnotherPage(t *testing.T) {
	_, editor := editorPanel(t, "", "/events*")

	for _, path := range []string{
		"/admin/events/../auth/users",
		"/admin/events/%2e%2e/auth/users",
		"/admin/events%2f..%2fauth%2fusers",
		"/admin//auth/users",
		"/admin/auth/users/",
		"/admin/auth/users?x=/admin/events",
	} {
		editor.Get(path).AssertDontSee("Ed Itor</td>")
	}
}

func TestAnAccountWithoutARoleOpensNothing(t *testing.T) {
	client := signedInPanel(t)
	createAdmin(t, client, "nobody")
	nobody := client.NewBrowser()
	logIn(nobody, "nobody")

	nobody.Get("/admin").AssertForbidden()
	nobody.Get("/admin/events").AssertForbidden()
}

func TestTheDashboardCountsOnlyWhatTheAdminMayOpen(t *testing.T) {
	root, editor := editorPanel(t, "", "/")

	root.Get("/admin").AssertSeeHTML(`/admin/events" class="glass-card`)
	editor.Get("/admin").AssertOK().AssertDontSeeHTML(`/admin/events" class="glass-card`)
}

func TestTheMenuHidesItemsOfOtherRoles(t *testing.T) {
	root, editor := editorPanel(t, "", "*")

	root.Get("/admin").AssertSee("/admin/auth/roles")
	editor.Get("/admin").AssertSee("Events").AssertDontSee("/admin/auth/roles")

	err := db.Table("admin_menu").Insert(root.Context(), db.Values{"title": "Secret page", "icon": "icon-bars", "permission": "top-secret"})
	if err != nil {
		t.Fatal(err)
	}
	root.Get("/admin").AssertSee("Secret page")
	editor.Get("/admin").AssertDontSee("Secret page")
}

func TestUsersAreValidatedAndEdited(t *testing.T) {
	root, _ := editorPanel(t, "", "*")
	user := find[admin.User](t, root, "username", "editor")
	page := "/admin/auth/users/" + id(user.ID)
	form := func(changes url.Values) url.Values {
		values := url.Values{"username": {"editor"}, "name": {"Ed Itor"}}
		for name, value := range changes {
			values[name] = value
		}

		return values
	}

	for field, changes := range map[string]url.Values{
		"username":      {"username": {"root"}},
		"name":          {"name": {""}},
		"password":      {"password": {"one"}, "password_confirmation": {"two"}},
		"roles.0":       {"roles[]": {"999"}},
		"permissions.0": {"permissions[]": {"999"}},
	} {
		root.Put(page, form(changes)).AssertInvalid(field)
	}
	root.Post("/admin/auth/users", url.Values{"username": {"new"}, "name": {"New"}}).AssertInvalid("password")
	root.Get(page + "/edit").AssertSee(`value="Ed Itor"`).AssertDontSee(user.Password)

	// No password keeps the old one, and no roles removes them.
	root.Put(page, form(url.Values{"name": {"Edith"}})).AssertRedirect("/admin/auth/users")
	fresh := find[admin.User](t, root, "username", "editor")
	if fresh.Name != "Edith" || fresh.Password != user.Password {
		t.Errorf("user = %+v", fresh)
	}
	root.AssertDatabaseMissing("admin_role_users", db.Values{"user_id": user.ID})

	root.Put(page, form(url.Values{"password": {"new-password"}, "password_confirmation": {"new-password"}})).AssertRedirect("/admin/auth/users")
	if fresh = find[admin.User](t, root, "username", "editor"); !hash.Check("new-password", fresh.Password) {
		t.Error("the password didn't change")
	}
}

func TestUncheckedRolesStayUncheckedAfterAnError(t *testing.T) {
	root, _ := editorPanel(t, "", "*")
	user := find[admin.User](t, root, "username", "editor")
	role := find[admin.Role](t, root, "slug", "editor")
	page := "/admin/auth/users/" + id(user.ID)
	checked := fmt.Sprintf(`name="roles[]" value="%d" checked`, role.ID)

	root.Get(page + "/edit").AssertSeeHTML(checked)
	root.From(page+"/edit").Put(page, url.Values{"username": {"editor"}, "name": {""}}).
		AssertSee("required").AssertDontSeeHTML(checked)
}

func TestDeletingRemovesTheLinks(t *testing.T) {
	root, _ := editorPanel(t, "", "*")
	user := find[admin.User](t, root, "username", "editor")
	role := find[admin.Role](t, root, "slug", "editor")
	permission := find[admin.Permission](t, root, "slug", "work")

	root.Delete("/admin/auth/permissions/" + id(permission.ID)).AssertRedirect("/admin/auth/permissions")
	root.AssertDatabaseMissing("admin_role_permissions", db.Values{"permission_id": permission.ID})
	root.Delete("/admin/auth/roles/" + id(role.ID)).AssertRedirect("/admin/auth/roles")
	root.AssertDatabaseMissing("admin_role_users", db.Values{"role_id": role.ID})
	root.Delete("/admin/auth/users/" + id(user.ID)).AssertRedirect("/admin/auth/users")
	root.AssertDatabaseMissing("admin_users", db.Values{"username": "editor"})
}

func TestYourOwnAccountAndTheAdministratorRoleCantBeDeleted(t *testing.T) {
	root := signedInPanel(t)
	user := find[admin.User](t, root, "username", "root")
	role := find[admin.Role](t, root, "slug", "administrator")

	root.Get("/admin/auth/users").AssertOK().AssertDontSeeHTML("icon-trash")
	root.Delete("/admin/auth/users/" + id(user.ID)).AssertForbidden()
	root.Delete("/admin/auth/roles/" + id(role.ID)).AssertForbidden()
	root.AssertDatabaseCount("admin_users", 1).AssertDatabaseCount("admin_roles", 1)
}

func TestPermissionPathsAreChecked(t *testing.T) {
	root := signedInPanel(t)
	form := func(path string) url.Values {
		return url.Values{"slug": {"p"}, "name": {"P"}, "http_path": {path}}
	}

	for _, path := range []string{"", "posts", "FETCH:/posts", "/ok\nposts"} {
		root.Post("/admin/auth/permissions", form(path)).AssertInvalid("http_path")
	}
	root.Post("/admin/auth/permissions", url.Values{"slug": {"p"}, "name": {"P"}, "http_path": {"/x"}, "http_method[]": {"FETCH"}}).AssertInvalid("http_method.0")

	root.Post("/admin/auth/permissions", form(" /posts* \n\nGET:/pages\n")).AssertRedirect("/admin/auth/permissions").
		AssertSee("ANY /admin/posts*").AssertSee("GET /admin/pages")
	root.AssertDatabaseHas("admin_permissions", db.Values{"slug": "p", "http_path": "/posts*\r\nGET:/pages", "http_method": ""})
}

func TestMenuItemsAreEditedAsATree(t *testing.T) {
	root := signedInPanel(t)
	group := find[admin.Menu](t, root, "title", "Admin")
	users := find[admin.Menu](t, root, "title", "Users")
	page := "/admin/auth/menu/" + id(group.ID)
	form := func(parent int64) url.Values {
		return url.Values{"parent_id": {id(parent)}, "title": {"System"}, "icon": {"icon-cog"}, "uri": {""}, "order": {"9"}}
	}

	root.Get("/admin/auth/menu").AssertOK().AssertSee("— Users")
	// An item can't move below itself.
	root.Put(page, form(group.ID)).AssertInvalid("parent_id")
	root.Put(page, form(users.ID)).AssertInvalid("parent_id")
	root.Put(page, form(0)).AssertRedirect("/admin/auth/menu")
	root.AssertDatabaseHas("admin_menu", db.Values{"id": group.ID, "title": "System", "order": 9})

	// Three levels show in the sidebar.
	root.Post("/admin/auth/menu", url.Values{
		"parent_id": {id(users.ID)}, "title": {"Deep link"}, "icon": {"icon-link"}, "uri": {"https://example.com/x"}, "order": {"0"},
	}).AssertRedirect("/admin/auth/menu")
	root.Get("/admin").AssertSee(`href="https://example.com/x"`)

	// Deleting a group deletes what is below it: 4 pages and the deep link.
	root.Delete(page).AssertRedirect("/admin/auth/menu")
	root.AssertDatabaseCount("admin_menu", 2).AssertDatabaseEmpty("admin_role_menu")
}

func TestMenuItemsAreMovedByDragging(t *testing.T) {
	root := signedInPanel(t)
	group := find[admin.Menu](t, root, "title", "Admin")
	dashboard := find[admin.Menu](t, root, "title", "Dashboard")
	users := find[admin.Menu](t, root, "title", "Users")
	roles := find[admin.Menu](t, root, "title", "Roles")
	save := func(order string) *webtest.Response {
		return root.From("/admin/auth/menu").Put("/admin/auth/menu", url.Values{"_order": {order}})
	}

	root.Get("/admin/auth/menu").AssertOK().AssertSeeHTML(fmt.Sprintf(`data-id="%d"`, users.ID))
	save(fmt.Sprintf(`[{"id":%d,"children":[{"id":%d,"children":[{"id":%d}]}]},{"id":%d,"children":[]}]`, group.ID, roles.ID, users.ID, dashboard.ID)).
		AssertRedirect("/admin/auth/menu").AssertSee("Menu order saved.")
	for _, want := range []db.Values{
		{"id": group.ID, "parent_id": 0, "order": 1},
		{"id": roles.ID, "parent_id": group.ID, "order": 2},
		{"id": users.ID, "parent_id": roles.ID, "order": 3},
		{"id": dashboard.ID, "parent_id": 0, "order": 4},
	} {
		root.AssertDatabaseHas("admin_menu", want)
	}

	// Nothing moves when a part of the order is wrong.
	for _, order := range []string{
		"", "nonsense",
		fmt.Sprintf(`[{"id":%d},{"id":999}]`, dashboard.ID),
		fmt.Sprintf(`[{"id":%d,"children":[{"id":%d}]}]`, dashboard.ID, dashboard.ID),
	} {
		save(order).AssertInvalid("_order")
	}
	root.AssertDatabaseHas("admin_menu", db.Values{"id": dashboard.ID, "parent_id": 0, "order": 4})
}

func TestTheSwitchHidesAMenuItemFromEveryAdmin(t *testing.T) {
	root, editor := editorPanel(t, "", "*")
	events := find[admin.Menu](t, root, "uri", "events")
	link := `/admin/events" class="glass-menu-item"`
	flip := func(item admin.Menu, visible string) *webtest.Response {
		return root.From("/admin/auth/menu").Put("/admin/auth/menu/"+id(item.ID)+"/visibility", url.Values{"visible": {visible}})
	}

	root.Get("/admin/auth/menu").AssertOK().AssertSeeHTML(link).AssertSeeHTML(`aria-checked="true"`).AssertDontSeeHTML(`aria-checked="false"`)
	flip(events, "0").AssertRedirect("/admin/auth/menu").AssertSee("is hidden from the menu for everyone.").
		AssertDontSeeHTML(link).AssertSeeHTML(`aria-checked="false"`).AssertSeeHTML("dd-item dd-hidden")
	root.AssertDatabaseHas("admin_menu", db.Values{"id": events.ID, "is_visible": false, "title": events.Title, "order": events.Order})
	editor.Get("/admin").AssertOK().AssertDontSeeHTML(link)
	// The page still opens.
	root.Get("/admin/events").AssertOK()

	flip(events, "maybe").AssertInvalid("visible")
	flip(events, "").AssertInvalid("visible")
	flip(admin.Menu{ID: 999}, "0").AssertNotFound()

	// Editing an item leaves its switch alone.
	root.Put("/admin/auth/menu/"+id(events.ID), url.Values{"parent_id": {"0"}, "title": {"Shows"}, "icon": {"icon-bars"}, "uri": {"events"}}).
		AssertRedirect("/admin/auth/menu")
	root.AssertDatabaseHas("admin_menu", db.Values{"id": events.ID, "is_visible": false, "title": "Shows"})

	flip(events, "1").AssertRedirect("/admin/auth/menu").AssertSee("is shown in the menu.").AssertSeeHTML(link)
	editor.Get("/admin").AssertSeeHTML(link)
}

func TestAHiddenGroupHidesItsItems(t *testing.T) {
	root := signedInPanel(t)
	group := find[admin.Menu](t, root, "title", "Admin")
	users := `/admin/auth/users" class="glass-menu-item"`
	flip := func(item int64, visible string) *webtest.Response {
		return root.From("/admin/auth/menu").Put("/admin/auth/menu/"+id(item)+"/visibility", url.Values{"visible": {visible}})
	}

	// The group has the link to the menu page, which the message gives.
	flip(group.ID, "0").AssertRedirect("/admin/auth/menu").AssertSee("Open /admin/auth/menu to show it again.").AssertDontSeeHTML(users)
	flip(group.ID, "1").AssertRedirect("/admin/auth/menu").AssertSeeHTML(users)

	// A group whose items are all hidden is hidden too.
	items, err := model.Query[admin.Menu]().WhereEq("parent_id", group.ID).Get(root.Context())
	if err != nil {
		t.Fatal(err)
	}
	heading := `<span class="sidebar-text">Admin</span>`
	for _, item := range items {
		root.Get("/admin").AssertSeeHTML(heading)
		flip(item.ID, "0").AssertRedirect("/admin/auth/menu")
	}
	root.Get("/admin").AssertDontSeeHTML(heading)
	root.Get("/admin/auth/menu").AssertOK().AssertSeeHTML(fmt.Sprintf(`data-id="%d"`, group.ID))
}

func TestTheMenuPageShowsLostItems(t *testing.T) {
	root := signedInPanel(t)
	dashboard := find[admin.Menu](t, root, "title", "Dashboard")
	lost := []db.Values{
		{"id": 901, "parent_id": 900, "title": "Lost", "icon": "icon-bars"},
		{"id": 902, "parent_id": 903, "title": "One", "icon": "icon-bars"},
		{"id": 903, "parent_id": 902, "title": "Two", "icon": "icon-bars"},
	}
	for _, values := range lost {
		if err := db.Table("admin_menu").Insert(root.Context(), values); err != nil {
			t.Fatal(err)
		}
	}

	page := root.Get("/admin/auth/menu").AssertOK()
	for _, item := range []int64{dashboard.ID, 901, 902, 903} {
		page.AssertSeeHTML(fmt.Sprintf(`data-id="%d"`, item))
	}
}

func TestAMenuItemNeedsAPermission(t *testing.T) {
	root, editor := editorPanel(t, "", "*")
	form := url.Values{"parent_id": {"0"}, "title": {"Vault"}, "icon": {"icon-lock"}, "uri": {"vault"}}

	form.Set("permission", "missing")
	root.Post("/admin/auth/menu", form).AssertInvalid("permission")
	form.Set("permission", "auth.setting")
	root.Post("/admin/auth/menu", form).AssertRedirect("/admin/auth/menu")
	item := find[admin.Menu](t, root, "title", "Vault")
	root.Get("/admin").AssertSee("Vault")
	editor.Get("/admin").AssertDontSee("Vault")

	// Saving without an order keeps it.
	form.Set("permission", "")
	root.Put("/admin/auth/menu/"+id(item.ID), form).AssertRedirect("/admin/auth/menu")
	root.AssertDatabaseHas("admin_menu", db.Values{"id": item.ID, "order": item.Order})
	editor.Get("/admin").AssertSee("Vault")
}

func TestTheMenuPageShowsOnlyWhatTheAdminMayDo(t *testing.T) {
	root, editor := editorPanel(t, "GET", "*")

	root.Get("/admin/auth/menu").AssertSeeHTML("data-menu-save").AssertSeeHTML(`role="switch"`).AssertSeeHTML("dd-action-delete").AssertSee("Submit")
	editor.Get("/admin/auth/menu").AssertOK().
		AssertDontSeeHTML("data-menu-save>").AssertDontSeeHTML(`role="switch"`).AssertDontSeeHTML("dd-action-delete").AssertDontSeeHTML(">Submit</button>")
	editor.Put("/admin/auth/menu", url.Values{"_order": {"[]"}}).AssertForbidden()
	item := find[admin.Menu](t, root, "uri", "events")
	editor.Put("/admin/auth/menu/"+id(item.ID)+"/visibility", url.Values{"visible": {"0"}}).AssertForbidden()
	root.AssertDatabaseHas("admin_menu", db.Values{"id": item.ID, "is_visible": true})
}

func TestAdminsChangeTheirOwnPassword(t *testing.T) {
	root := signedInPanel(t)
	other := root.NewBrowser()
	logIn(other, "root").AssertRedirect("/admin")
	form := url.Values{"name": {"New Name"}, "password": {"new-password"}, "password_confirmation": {"new-password"}}

	root.Put("/admin/auth/setting", form).AssertInvalid("current_password")
	form.Set("current_password", "secret-password")
	root.Put("/admin/auth/setting", form).AssertRedirect("/admin/auth/setting").AssertSee("User setting saved.").AssertSee("New Name")

	root.Get("/admin").AssertOK()
	other.Get("/admin").AssertRedirect("/admin/auth/login")
	other.Post("/admin/auth/login", url.Values{"username": {"root"}, "password": {"new-password"}}).AssertRedirect("/admin")
}
