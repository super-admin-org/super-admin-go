package admin_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

// extension is an Extension made of a name and a function.
type extension struct {
	name     string
	register func(panel *admin.Registrar) error
}

func (e extension) Name() string { return e.name }

func (e extension) Register(panel *admin.Registrar) error { return e.register(panel) }

type backupCommand struct{}

func (backupCommand) Name() string        { return "backups:run" }
func (backupCommand) Description() string { return "Back up" }
func (backupCommand) Run(_ context.Context, out *console.Console) error {
	out.Info("Backed up.")

	return nil
}

func backups() admin.Extension {
	return extension{"backups", func(panel *admin.Registrar) error {
		panel.Describe("Database backups", "Lists the backups.")
		panel.Menu("Backups", "icon-archive", "/backups")
		panel.Permission("Backups", "ext.backups", "GET:/backups*", "/backups/settings")
		panel.Resource(admin.NewPage("backup-report", "Backup report", func(*web.Request) (admin.Widget, error) {
			return admin.Text("Nothing was lost"), nil
		}))
		panel.Views(fstest.MapFS{"index.html": {Data: []byte(`<p>{{.}} from {{adminTitle}}</p>`)}})
		panel.Assets(fstest.MapFS{"backups.css": {Data: []byte(`.backup {}`)}, "backups.js": {Data: []byte(`1`)}})
		panel.Styles("backups.css")
		panel.Scripts("backups.js", "https://cdn.example.com/zip.js")
		panel.App().Commands(backupCommand{})
		panel.Routes(func(route *routing.Router) {
			route.Get("/backups", func(r *web.Request) *web.Response {
				return admin.Page(r, "Backups", admin.View{Name: "admin-ext-backups::index", Data: "<3 backups>"})
			}).Name("index")
			route.Post("/backups", func(r *web.Request) *web.Response {
				return web.RedirectRoute("admin.backups.index").With("status", "Backed up.")
			}).Name("run")
		})

		return nil
	}}
}

func extendedPanel(t *testing.T, extensions ...admin.Extension) *laraveltest.Client {
	t.Helper()

	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewResource[Event]("events", "Events")).Template("ocean", oceanFiles(nil)).Extend(extensions...),
	}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	return client
}

func TestAnExtensionAddsPagesToThePanel(t *testing.T) {
	client := extendedPanel(t, backups())

	page := client.Get("/admin/backups").AssertOK().AssertTitle("Backups | Super Admin").
		AssertSeeHTML("<p>&lt;3 backups&gt; from Super Admin</p>").
		AssertSeeHTML(`href="/admin/backups"`).AssertSeeHTML(`href="/admin/backup-report"`).
		AssertSeeHTML(`src="https://cdn.example.com/zip.js"`)
	assertOrder(t, page, "super-admin.css", "/vendor/admin-ext-backups/backups.css?id=", "super-admin-js.js", "/vendor/admin-ext-backups/backups.js?id=")
	client.Get("/vendor/admin-ext-backups/backups.css").AssertOK().AssertSee(".backup")
	client.Get("/admin/backup-report").AssertOK().AssertSee("Nothing was lost")
	client.Post("/admin/backups", nil).AssertRedirect("/admin/backups").AssertSee("Backed up.")
	client.Command("backups:run").AssertSuccessful().AssertErrorOutputContains("Backed up.")
	if row, _ := lastLog(t, client); !strings.HasPrefix(row.Path, "admin/backups") {
		t.Errorf("the operation log misses the extension: %+v", row)
	}

	// Its pages have the template's layout, and the template has the last word
	// about styles.
	client.Put("/admin/auth/templates", url.Values{"template": {"ocean"}})
	page = client.Get("/admin/backups").AssertOK().AssertSee("Ocean header")
	assertOrder(t, page, "backups.css", "ocean.css")
}

func TestExtensionPagesNeedALoginAndAPermission(t *testing.T) {
	client := extendedPanel(t, backups())
	client.NewBrowser().Get("/admin/backups").AssertRedirect("/admin/auth/login")

	editor := createAdmin(t, client, "editor")
	browser := client.NewBrowser()
	logIn(browser, "editor")
	browser.Get("/admin/backups").AssertForbidden()
	browser.Post("/admin/auth/extensions/backups", nil).AssertForbidden()

	permission := find[admin.Permission](t, client, "slug", "ext.backups")
	if err := model.Attach(client.Context(), &editor, "permissions", permission.ID); err != nil {
		t.Fatal(err)
	}
	browser.Get("/admin/backups").AssertOK()
	browser.Post("/admin/backups", nil).AssertForbidden()
	browser.Get("/admin/auth/extensions").AssertForbidden()
}

func TestImportingAnExtension(t *testing.T) {
	client := extendedPanel(t, backups())
	// The application had a menu and permissions before the extension.
	forget := func() {
		t.Helper()
		for _, uri := range []string{"backups", "backup-report"} {
			if _, err := model.Query[admin.Menu]().WhereEq("uri", uri).Delete(client.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := model.Query[admin.Permission]().WhereEq("slug", "ext.backups").Delete(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	imported := func() {
		t.Helper()
		client.AssertDatabaseHas("admin_menu", db.Values{"uri": "backups", "title": "Backups", "icon": "icon-archive", "parent_id": 0}).
			AssertDatabaseHas("admin_menu", db.Values{"uri": "backup-report"}).
			AssertDatabaseHas("admin_permissions", db.Values{"slug": "ext.backups", "http_path": "GET:/backups*\r\n/backups/settings"})
	}
	imported()
	menu, err := model.Query[admin.Menu]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	const path = "/admin/auth/extensions"
	client.Get(path).AssertOK().AssertSee("Database backups").AssertSee("Lists the backups.").AssertSee("Imported").
		AssertDontSeeHTML(path + "/backups").AssertSeeHTML(`href="/admin/backups"`)
	forget()
	client.Get(path).AssertOK().AssertSee("Not imported").AssertSee("Missing: 3")
	client.Post(path+"/backups", nil).AssertRedirect(path).AssertSee("Database backups: added 2 menu items and 1 permission.")
	imported()
	client.Post(path+"/neon", nil).AssertNotFound()

	forget()
	client.Command("admin:import neon").AssertFailed().AssertErrorOutputContains(`no extension "neon"`)
	client.Command("admin:import backups").AssertSuccessful().AssertErrorOutputContains("added 2 menu items and 1 permission")
	imported()
	client.Command("admin:import").AssertSuccessful().AssertErrorOutputContains("already exist")
	client.AssertDatabaseCount("admin_menu", menu)
}

func TestAnExtensionsMenuGroupHoldsItsItems(t *testing.T) {
	tools := extension{"tools", func(panel *admin.Registrar) error {
		panel.MenuGroup("Tools", "icon-cogs")
		panel.SubMenu("Tools", "Hammer", "icon-hammer", "tools/hammer")
		panel.SubMenu("Tools", "Saw", "icon-cut", "tools/saw")
		panel.Routes(func(route *routing.Router) {
			route.Get("/tools/hammer", func(r *web.Request) *web.Response { return web.Text("Hammer") }).Name("hammer")
		})

		return nil
	}}
	client := extendedPanel(t, tools)
	group := find[admin.Menu](t, client, "title", "Tools")
	if group.ParentID != 0 || group.URI == nil || *group.URI != "" {
		t.Errorf("the group is %+v", group)
	}
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "tools/hammer", "parent_id": group.ID}).
		AssertDatabaseHas("admin_menu", db.Values{"uri": "tools/saw", "parent_id": group.ID})
	client.Get("/admin/auth/extensions").AssertOK().AssertSeeHTML(`href="/admin/tools/hammer"`)

	// An item that an admin removed comes back in its group.
	menu, err := model.Query[admin.Menu]().Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := model.Query[admin.Menu]().WhereEq("uri", "tools/saw").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.Command("admin:import tools").AssertSuccessful().AssertErrorOutputContains("added 1 menu item")
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "tools/saw", "parent_id": group.ID}).AssertDatabaseCount("admin_menu", menu)

	// Without its group, the items come back with a new one.
	if _, err := model.Query[admin.Menu]().WhereEq("parent_id", group.ID).OrWhereEq("id", group.ID).Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.Command("admin:import tools").AssertSuccessful().AssertErrorOutputContains("added 3 menu items")
	again := find[admin.Menu](t, client, "title", "Tools")
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "tools/hammer", "parent_id": again.ID}).AssertDatabaseCount("admin_menu", menu)
}

func TestImportingKeepsAnAdminsPermissionWithTheSameName(t *testing.T) {
	client := extendedPanel(t, backups())
	if _, err := model.Query[admin.Permission]().WhereEq("slug", "ext.backups").Update(client.Context(), db.Values{"slug": "own", "name": "BACKUPS"}); err != nil {
		t.Fatal(err)
	}

	client.Command("admin:import backups").AssertSuccessful()
	client.AssertDatabaseHas("admin_permissions", db.Values{"slug": "own"}).
		AssertDatabaseHas("admin_permissions", db.Values{"slug": "ext.backups", "name": "ext.backups"})
}

func TestAPanelWithoutExtensionsHasNoPageForThem(t *testing.T) {
	client := signedInPanel(t)
	client.Get("/admin/auth/extensions").AssertNotFound()
	client.AssertDatabaseMissing("admin_menu", db.Values{"uri": "auth/extensions"})
	client.Command("admin:import").AssertSuccessful().AssertErrorOutputContains("no extensions")
}

func TestAWrongExtensionStopsTheStart(t *testing.T) {
	with := func(register func(panel *admin.Registrar)) []admin.Extension {
		return []admin.Extension{extension{"broken", func(panel *admin.Registrar) error {
			register(panel)

			return nil
		}}}
	}
	for problem, extensions := range map[string][]admin.Extension{
		"lowercase":               {extension{"Log Viewer", nil}},
		"two extensions":          {backups(), backups()},
		"deadline exceeded":       {extension{"printer", func(*admin.Registrar) error { return context.DeadlineExceeded }}},
		"starts with a slash":     with(func(p *admin.Registrar) { p.Permission("X", "x", "x*") }),
		"not \"/\"":               with(func(p *admin.Registrar) { p.Permission("X", "x", "/") }),
		"not \"\"":                with(func(p *admin.Registrar) { p.Permission("X", "x") }),
		"isn't an HTTP method":    with(func(p *admin.Registrar) { p.Permission("X", "x", "FETCH:/x") }),
		"needs a name":            with(func(p *admin.Registrar) { p.Permission("", "x", "/x") }),
		"has the slug":            with(func(p *admin.Registrar) { p.Permission("X", "x", "/x"); p.Permission("Y", "x", "/y") }),
		"longer than 50":          with(func(p *admin.Registrar) { p.Menu(strings.Repeat("x", 51), "icon-x", "x") }),
		"needs a title":           with(func(p *admin.Registrar) { p.Menu("X", "icon-x", "/") }),
		"MenuGroup must add":      with(func(p *admin.Registrar) { p.SubMenu("Tools", "X", "icon-x", "x") }),
		"has no Assets":           with(func(p *admin.Registrar) { p.Styles("x.css") }),
		"isn't in its Assets":     with(func(p *admin.Registrar) { p.Assets(fstest.MapFS{"a.css": {}}); p.Scripts("x.js") }),
		"use the slug \"events\"": with(func(p *admin.Registrar) { p.Resource(admin.NewResource[Event]("events", "Events")) }),
	} {
		err := startError(t, nil, admin.New(admin.NewResource[Event]("events", "Events")).Extend(extensions...))
		if err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: err = %v", problem, err)
		}
	}
}
