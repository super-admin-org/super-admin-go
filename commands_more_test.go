package admin_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

func TestTheAdminCommandListsTheCommands(t *testing.T) {
	client := newPanel(t, nil)

	client.Command("admin").AssertSuccessful().
		AssertOutputContains("Super Admin for Laravel Go " + admin.Version).
		AssertOutputContains("admin:make").AssertOutputContains("admin:export-seed").AssertOutputContains("admin:permissions")
}

func TestPermissionsForResourcesAndPages(t *testing.T) {
	reports := admin.NewPage("reports", "Reports", func(*web.Request) (admin.Widget, error) { return admin.HTML("Reports"), nil })
	client := talksPanelOf(t, admin.New(actionTalks(), reports), nil)

	client.Command("admin:permissions --resources=nope").AssertFailed().AssertErrorOutputContains(`no resource or page "nope"`)
	client.Command("admin:permissions --resources=reports").AssertSuccessful().AssertErrorOutputContains("reports added.")
	client.AssertDatabaseMissing("admin_permissions", db.Values{"slug": "talks.list"})
	client.Command("admin:permissions").AssertSuccessful().
		AssertErrorOutputContains("reports exists already.").AssertErrorOutputContains("Added 6 permissions.")
	for slug, want := range map[string][2]string{
		"reports":       {"", "/reports\r\n/reports/*"},
		"talks.list":    {"GET", "/talks"},
		"talks.view":    {"GET", "/talks/*"},
		"talks.create":  {"POST", "/talks"},
		"talks.edit":    {"PUT,PATCH", "/talks\r\n/talks/*"},
		"talks.delete":  {"DELETE", "/talks/*"},
		"talks.actions": {"POST", "/talks/actions/*"},
	} {
		client.AssertDatabaseHas("admin_permissions", db.Values{"slug": slug, "http_method": want[0], "http_path": want[1]})
	}
	client.AssertDatabaseHas("admin_permissions", db.Values{"slug": "talks.list", "name": "Talks: list"})

	// An admin with the list and view permissions opens the list and a row,
	// and can't delete it.
	ctx := client.Context()
	role := admin.Role{Name: "Viewer", Slug: "viewer"}
	if err := model.Create(ctx, &role); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"talks.list", "talks.view"} {
		if err := model.Attach(ctx, &role, "permissions", find[admin.Permission](t, client, "slug", slug).ID); err != nil {
			t.Fatal(err)
		}
	}
	viewer := createAdmin(t, client, "viewer")
	if err := model.Attach(ctx, &viewer, "roles", role.ID); err != nil {
		t.Fatal(err)
	}
	alpha := find[Talk](t, client, "title", "Alpha")
	other := client.NewBrowser()
	logIn(other, "viewer").AssertRedirect("/admin")
	other.Get("/admin/talks").AssertOK()
	other.Get("/admin/talks/" + id(alpha.ID)).AssertOK()
	other.Delete("/admin/talks/" + id(alpha.ID)).AssertForbidden()
}

func TestTheMenuCommandCanShowWhatItWouldAdd(t *testing.T) {
	client := signedInPanel(t)
	ctx := client.Context()
	if _, err := model.Query[admin.Menu]().WhereEq("uri", "events").Delete(ctx); err != nil {
		t.Fatal(err)
	}

	client.Command("admin:menu --dry-run").AssertSuccessful().AssertErrorOutputContains("It would add to the menu: Events.")
	client.AssertDatabaseMissing("admin_menu", db.Values{"uri": "events"})
	client.Command("admin:menu").AssertSuccessful().AssertErrorOutputContains("Added to the menu: Events.")
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "events"})
}

func TestRestoreTablesPutsBackTheMenuRolesAndPermissions(t *testing.T) {
	client := signedInPanel(t)
	ctx := client.Context()
	hidden := find[admin.Menu](t, client, "uri", "events")
	if err := model.Update(ctx, &hidden, db.Values{"is_visible": false}); err != nil {
		t.Fatal(err)
	}
	saved := tablesOf(t, ctx, true)
	if len(saved.Permissions) == 0 || len(saved.Menu) == 0 || len(saved.RoleUsers) == 0 {
		t.Fatalf("the panel has no rows to save: %+v", saved)
	}

	// Change everything, then put it back without the accounts.
	if _, err := model.Query[admin.Menu]().WhereEq("uri", "events").Delete(ctx); err != nil {
		t.Fatal(err)
	}
	extra := admin.Role{Name: "Extra", Slug: "extra"}
	if err := model.Create(ctx, &extra); err != nil {
		t.Fatal(err)
	}
	root := find[admin.User](t, client, "username", "root")
	if err := model.Attach(ctx, &root, "roles", extra.ID); err != nil {
		t.Fatal(err)
	}
	if err := admin.RestoreTables(ctx, admin.Tables{
		Permissions: saved.Permissions, Roles: saved.Roles, Menu: saved.Menu,
		RolePermissions: saved.RolePermissions, RoleMenu: saved.RoleMenu,
	}); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "events", "is_visible": false})
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "auth/users", "is_visible": true})
	client.AssertDatabaseMissing("admin_roles", db.Values{"slug": "extra"})
	client.AssertDatabaseMissing("admin_role_users", db.Values{"role_id": extra.ID})
	client.AssertDatabaseHas("admin_role_users", db.Values{"user_id": root.ID})
	if got := tablesOf(t, ctx, true); len(got.Menu) != len(saved.Menu) || len(got.RoleUsers) != len(saved.RoleUsers) {
		t.Errorf("restored %d menu items and %d accounts' roles, want %d and %d", len(got.Menu), len(got.RoleUsers), len(saved.Menu), len(saved.RoleUsers))
	}

	// With the accounts, an account made since is gone, and new rows get new IDs.
	createAdmin(t, client, "later")
	if err := admin.RestoreTables(ctx, saved); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseMissing("admin_users", db.Values{"username": "later"})
	logIn(client.NewBrowser(), "root").AssertRedirect("/admin")
	permission, role, item := admin.Permission{Name: "New", Slug: "new"}, admin.Role{Name: "New", Slug: "new"}, admin.Menu{Title: "New"}
	for _, err := range []error{model.Create(ctx, &permission), model.Create(ctx, &role), model.Create(ctx, &item)} {
		if err != nil {
			t.Errorf("creating a row after the restore: %v", err)
		}
	}
}

// tablesOf reads the panel's tables as admin:export-seed does.
func tablesOf(t *testing.T, ctx context.Context, users bool) admin.Tables {
	t.Helper()

	var tables admin.Tables
	var err error
	pairs := func(table, first, second string) [][2]int64 {
		type pair struct {
			First  int64 `db:"first"`
			Second int64 `db:"second"`
		}
		rows, err := db.Table(table).Select(first+" as first", second+" as second").Get[pair](ctx)
		if err != nil {
			t.Fatal(err)
		}
		result := make([][2]int64, len(rows))
		for i, row := range rows {
			result[i] = [2]int64{row.First, row.Second}
		}

		return result
	}
	if tables.Permissions, err = model.Query[admin.Permission]().OrderBy("id").Get(ctx); err != nil {
		t.Fatal(err)
	}
	if tables.Roles, err = model.Query[admin.Role]().OrderBy("id").Get(ctx); err != nil {
		t.Fatal(err)
	}
	if tables.Menu, err = model.Query[admin.Menu]().OrderBy("id").Get(ctx); err != nil {
		t.Fatal(err)
	}
	tables.RolePermissions = pairs("admin_role_permissions", "role_id", "permission_id")
	tables.RoleMenu = pairs("admin_role_menu", "role_id", "menu_id")
	if users {
		if tables.Users, err = model.Query[admin.User]().OrderBy("id").Get(ctx); err != nil {
			t.Fatal(err)
		}
		tables.RoleUsers = pairs("admin_role_users", "role_id", "user_id")
		tables.UserPermissions = pairs("admin_user_permissions", "user_id", "permission_id")
	}

	return tables
}

const appModels = `package models

import (
	"time"

	"go.laravel.com/db"
)

type Author struct {
	ID   int64
	Name string
}

type Post struct {
	ID          int64
	AuthorID    int64
	Title       string
	Body        string
	Email       string
	Published   bool
	Views       int64
	Price       float64
	PublishedAt *time.Time
	Tags        db.JSON[[]string]
	Meta        db.JSON[map[string]string]
	Token       string ` + "`json:\"-\"`" + `
	Password    string ` + "`json:\"-\"`" + `
	Size        complex128
	Author      *Author ` + "`model:\"belongs_to\"`" + `
	CreatedAt   time.Time
	UpdatedAt   time.Time
}
`

// appMain uses everything that the generators write, so that the build checks
// it.
const appMain = `package main

import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	admin "github.com/super-admin-org/super-admin-go"

	"app/database/seeders"
	"app/extensions/backups"
	"app/models"
	"app/panel"
)

var _ = []any{seeders.AdminTables, seeders.EveryAdmin}

func main() {
	resources := append(panel.Resources, admin.NewResource[models.Post]("more-posts", "More posts").Grid(func(g *admin.Grid[models.Post]) {
		g.Column("ID")
		panel.PublishPost(g)
		panel.ArchivePosts(g)
		panel.ImportPosts(g)
	}))
	laravel.Run(laravel.Options{Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{admin.New(resources...).Extend(backups.New())}})
}
`

func TestGeneratorsWriteCodeThatBuilds(t *testing.T) {
	app := t.TempDir()
	repo, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("go.sum")
	if err != nil {
		t.Fatal(err)
	}
	goMod := strings.Replace(string(mod), "module github.com/super-admin-org/super-admin-go", "module app", 1) +
		"\nrequire github.com/super-admin-org/super-admin-go v0.0.0\n\nreplace github.com/super-admin-org/super-admin-go => " + filepath.ToSlash(repo) + "\n"
	for name, data := range map[string]string{"go.mod": goMod, "go.sum": string(sum), "models/models.go": appModels, "main.go": appMain} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New()}}, laraveltest.Env(map[string]string{"APP_BASE_PATH": app}))
	createAdministrator(t, client)
	client.Command("admin:make Nope").AssertFailed().AssertErrorOutputContains("models has no struct Nope")
	client.Command("admin:make post").AssertFailed().AssertErrorOutputContains("exported Go type")
	client.Command("admin:make Post").AssertSuccessful().
		AssertErrorOutputContains("Resource Posts written to panel/posts.go.").
		AssertErrorOutputContains("Size (complex128): choose its input yourself").
		AssertErrorOutputContains("admin.New(panel.Resources...)")
	client.Command("admin:make Post").AssertFailed().AssertErrorOutputContains("panel/posts.go exists already")
	client.Command("admin:make --slug=writers --title=Writers Author").AssertSuccessful().AssertErrorOutputMissing("panel.Resources...")
	client.Command("admin:action PublishPost").AssertFailed().AssertErrorOutputContains("--model")
	client.Command("admin:action --model=Post --batch --grid PublishPost").AssertFailed().AssertErrorOutputContains("not both")
	client.Command("admin:action --model=Post PublishPost").AssertSuccessful().AssertErrorOutputContains("panel/publish_post.go")
	client.Command("admin:action --model=Post --batch --input ArchivePosts").AssertSuccessful()
	client.Command("admin:action --model=Post --grid ImportPosts").AssertSuccessful()
	client.Command("admin:form Announcement").AssertSuccessful().AssertErrorOutputContains("panel/announcement.go")
	client.Command("admin:extend Backups").AssertFailed().AssertErrorOutputContains("lowercase letters")
	client.Command("admin:extend backups").AssertSuccessful().AssertErrorOutputContains("extensions/backups/backups.go")
	client.Command("admin:export-seed").AssertSuccessful().AssertErrorOutputContains("database/seeders/admin_tables.go").
		AssertErrorOutputMissing("password hashes")
	client.Command("admin:export-seed --users EveryAdmin").AssertSuccessful().AssertErrorOutputContains("password hashes")

	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(app, name))
		if err != nil {
			t.Fatal(err)
		}

		return string(data)
	}
	posts := read("panel/posts.go")
	for _, want := range []string{
		`admin.NewResource[models.Post]("posts", "Posts")`, `g.Column("Author.Name", "Author")`, `f.BelongsTo("Author", "Name")`,
		`g.Column("Title").Sortable().Searchable()`, `f.Textarea("Body")`, `f.Email("Email")`, `f.Switch("Published")`,
		`f.Number("Views")`, `f.Decimal("Price")`, `f.Datetime("PublishedAt")`, `f.Tags("Tags")`, `f.KeyValue("Meta")`,
		`f.Password("Password")`, `// Size (complex128) needs an input of your choice.`,
	} {
		if !strings.Contains(posts, want) {
			t.Errorf("panel/posts.go lacks %s:\n%s", want, posts)
		}
	}
	for _, unwanted := range []string{`"Token"`, `g.Column("Body")`, `f.Number("AuthorID")`, `f.Text("CreatedAt")`} {
		if strings.Contains(posts, unwanted) {
			t.Errorf("panel/posts.go has %s", unwanted)
		}
	}
	list := read("panel/panel.go")
	for _, want := range []string{"Posts(),", "Authors(),", "Announcement(),"} {
		if !strings.Contains(list, want) {
			t.Errorf("panel.Resources lacks %s:\n%s", want, list)
		}
	}
	if seed := read("database/seeders/admin_tables.go"); !strings.Contains(seed, `Slug: "auth.login"`) || strings.Contains(seed, "Users:") {
		t.Errorf("the seeder is wrong:\n%s", seed)
	}
	if seed := read("database/seeders/every_admin.go"); !strings.Contains(seed, `Username: "root", Password: "$2`) {
		t.Errorf("the seeder lacks the accounts:\n%s", seed)
	}

	if testing.Short() {
		t.Skip("building the generated code takes a while")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("building the generated code needs the go command")
	}
	build := exec.Command(goTool, "vet", "./...")
	build.Dir = app
	build.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the generated code doesn't build: %v\n%s", err, out)
	}

	// The panel checks the resources when the application starts.
	run := exec.Command(build.Path, "run", ".", "admin")
	run.Dir = app
	run.Env = append(build.Env, "DATABASE_URL=sqlite::memory:", "APP_KEY=base64:"+strings.Repeat("A", 43)+"=", "APP_BASE_PATH="+app)
	if out, err := run.CombinedOutput(); err != nil || !strings.Contains(string(out), "admin:make") {
		t.Fatalf("the generated application doesn't start: %v\n%s", err, out)
	}
}
