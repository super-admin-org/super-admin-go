package helpers_test

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/process"
	"go.laravel.com/processtest"
	"go.laravel.com/schema"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/extensions/helpers"
	"github.com/super-admin-org/super-admin-go/internal/paneltest"
)

// openHelpers starts a panel with the helpers, for an application in base.
func openHelpers(t *testing.T, base string) *laraveltest.Client {
	t.Helper()

	books := db.Migration{Name: "2026_12_18_000000_create_books_table", Run: createBooksTable}

	return paneltest.New(t, laravel.Options{Migrations: []db.Migration{books}}, map[string]string{"APP_BASE_PATH": base}, helpers.New())
}

// createBooksTable makes a table of the application for "Start from a table".
// MySQL commits the test's transaction on a schema change, so a migration
// makes it, before the transaction.
func createBooksTable(ctx context.Context) error {
	return schema.Create(ctx, "books", func(table *schema.Blueprint) {
		table.ID()
		table.String("title").Unique()
		table.Integer("pages").Default(0)
		table.Decimal("price", 8, 2).Nullable()
		table.Boolean("published").Default(false)
		table.ForeignID("author_id").Nullable()
		table.Text("summary").Nullable()
		table.Timestamps()
	})
}

func TestTheHelpersHaveAMenuGroup(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	client.Command("admin:import helpers").AssertSuccessful().AssertErrorOutputContains("already exist")

	group, err := model.Query[admin.Menu]().WhereEq("title", "Helpers").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, uri := range []string{"helpers/scaffold", "helpers/terminal/database", "helpers/terminal/commands", "helpers/routes"} {
		client.AssertDatabaseHas("admin_menu", db.Values{"uri": uri, "parent_id": group.ID})
	}
	client.Get("/admin").AssertOK().AssertSee("Database terminal").AssertSee("Scaffold")
}

func TestTheDatabaseTerminalRunsSQL(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	page := "/admin/helpers/terminal/database"
	run := func(query string) *webtest.Response {
		return client.From(page).Post(page, url.Values{"connection": {"default"}, "query": {query}})
	}

	client.Get(page).AssertOK().AssertSee("End a query with")
	run("select username, name from admin_users order by id").AssertOK().
		AssertSeeHTML("<th>username</th>").AssertSee("root").AssertSee("1 row in set (0.")
	run(`select username, null as empty_value from admin_users \G`).AssertOK().
		AssertSee("1. row").AssertSeeHTML(`<dt class="text-right text-gray-500">empty_value:</dt>`).AssertSee("NULL")
	run("update admin_users set name = 'Rooted' where username = 'root';").AssertOK().AssertSee("Query OK, 1 row affected")
	client.AssertDatabaseHas("admin_users", db.Values{"username": "root", "name": "Rooted"})
	run("select * from admin_users where username = 'nobody'").AssertSee("Empty set")
	run("select * from no_such_table").AssertOK().AssertSeeHTML("glass-alert-danger")

	client.From(page).Post(page, url.Values{"connection": {"elsewhere"}, "query": {"select 1"}}).AssertInvalid("connection")
	client.From(page).Post(page, url.Values{"connection": {"default"}, "query": {""}}).AssertInvalid("query")
}

const listing = `Laravel for Go

Usage:
  command [options] [arguments]

Commands:
  about           Show the application's details
  migrate         Run the migrations
 migrate
  migrate:status  Show the status of each migration
  migrate:fresh   Drop all tables and migrate
`

func TestTheCommandsPageRunsCommands(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	page := "/admin/helpers/terminal/commands"
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var ran []string
	answer := processtest.Answer(processtest.Result{Output: "Migrated <posts>\n"})
	processtest.New(client).Respond("*", processtest.AnswerFunc(func(cmd *process.Command) processtest.Answer {
		if len(cmd.Args) > 0 && cmd.Args[0] == "list" {
			return processtest.Result{Output: listing}
		}
		ran = append([]string{cmd.Program}, cmd.Args...)

		return answer
	}))

	client.Get(page).AssertOK().AssertSeeInOrder("General", "about", "Show the application", "migrate", "migrate:status").
		AssertSeeHTML(`href="?command=migrate%3afresh"`)
	client.Get(page + "?command=migrate:status").AssertSeeHTML(`value="migrate:status"`)

	run := func(command string) *webtest.Response {
		return client.From(page).Post(page, url.Values{"command": {command}})
	}
	run(`laravel migrate:status --path "a b"`).AssertOK().AssertSee("Migrated <posts>").AssertSee("Exit code 0")
	if want := []string{program, "migrate:status", "--no-interaction", "--path", "a b"}; strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Errorf("ran %q, want %q", ran, want)
	}

	answer = processtest.Result{ExitCode: 2, ErrorOutput: "No database"}
	run("migrate").AssertSee("Exit code 2").AssertSee("No database")
	answer = processtest.TimedOut(processtest.Result{Output: "half way"})
	run("migrate").AssertSee("The command was stopped after 1m0s.").AssertSee("half way")

	ran = nil
	for _, command := range []string{"serve", "queue:work", "schedule:work", "laravel", `migrate "a`, " "} {
		run(command).AssertInvalid("command")
	}
	if ran != nil {
		t.Errorf("ran %q", ran)
	}
}

const routes = `[
	{"methods": ["GET", "HEAD"], "uri": "/posts/{post}", "name": "posts.show", "handler": "handlers.ShowPost", "middleware": ["web"]},
	{"methods": ["POST"], "uri": "/posts", "name": "posts.store", "handler": "handlers.StorePost", "middleware": ["web", "auth"]},
	{"methods": [], "uri": "/about", "name": "", "handler": "handlers.About", "middleware": []}
]`

func TestTheRoutesPageListsTheRoutes(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	page := "/admin/helpers/routes"
	processtest.New(client).Respond("*", processtest.Result{Output: routes})

	client.Get(page).AssertOK().AssertSee("(3)").
		AssertSeeHTML(`/posts/<code>{post}</code>`).AssertSeeHTML(`<span class="badge bg-success mr-1">GET</span>`).
		AssertSeeHTML(`<span class="badge bg-secondary">ANY</span>`).AssertSee("handlers.StorePost").AssertSee("auth")
	client.Get(page + "?method=POST").AssertSee("(2 of 3)").AssertSee("posts.store").AssertSee("handlers.About").AssertDontSee("posts.show")
	client.Get(page + "?name=SHOW").AssertSee("(1 of 3)").AssertSee("posts.show")
	client.Get(page + "?handler=about&uri=about").AssertSee("(1 of 3)").AssertSee("handlers.About")
	client.Get(page + "?uri=nothing").AssertSee("No routes match.")
	client.Get(page+"?sort=uri").AssertSeeInOrder("handlers.About", "handlers.StorePost", "handlers.ShowPost").AssertSeeHTML(`href="?sort=-uri"`)
	client.Get(page+"?sort=-uri").AssertSeeInOrder("handlers.ShowPost", "handlers.StorePost", "handlers.About")
}

func TestTheRoutesPageSaysWhyItHasNoRoutes(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	processtest.New(client).Respond("*", processtest.Result{ExitCode: 1, ErrorOutput: "no routes here"})

	client.Get("/admin/helpers/routes").AssertOK().AssertSee("The routes couldn't be listed: no routes here")
}

func TestTheHelpersNeedTheirPermission(t *testing.T) {
	client := openHelpers(t, t.TempDir())
	editor := paneltest.Editor(t, client, "/auth/users*")
	editor.Get("/admin/helpers/terminal/database").AssertForbidden()
	editor.Post("/admin/helpers/terminal/database", url.Values{"connection": {"default"}, "query": {"delete from admin_users"}}).AssertForbidden()
	editor.Get("/admin/helpers/scaffold").AssertForbidden()
	client.AssertDatabaseCount("admin_users", 2)
}

// application writes a Go module with a model, for the scaffold to write in.
func application(t *testing.T) string {
	t.Helper()

	app := t.TempDir()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("../../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	goMod := strings.Replace(string(mod), "module github.com/super-admin-org/super-admin-go", "module app", 1) +
		"\nrequire github.com/super-admin-org/super-admin-go v0.0.0\n\nreplace github.com/super-admin-org/super-admin-go => " + filepath.ToSlash(repo) + "\n"
	files := map[string]string{
		"go.mod": goMod, "go.sum": string(sum),
		"models/author.go": "package models\n\ntype Author struct {\n\tID   int64\n\tName string\n}\n",
		"main.go":          appMain,
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(app, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	return app
}

const appMain = `package main

import (
	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"

	admin "github.com/super-admin-org/super-admin-go"

	"app/database/migrations"
	"app/panel"
)

func main() {
	laravel.Run(laravel.Options{
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Packages:   []laravel.Package{admin.New(panel.Resources...)},
	})
}
`

// postsScaffold is the form of a scaffold of a posts table.
func postsScaffold(changes url.Values) url.Values {
	form := url.Values{
		"table_name": {"posts"}, "model_name": {""}, "path": {""},
		"writes[]": {"model", "migration", "resource", "menu"}, "timestamps": {"1"},
		"columns[_key][]":          {"", "", "", "", ""},
		"columns[position][]":      {"1", "2", "3", "4", "5"},
		"columns[name][]":          {"title", "body", "status", "author_id", "price"},
		"columns[type][]":          {"string", "text", "string", "foreignId", "decimal"},
		"columns[nullable][]":      {"0", "0", "0", "1", "1"},
		"columns[key_type][]":      {"unique", "", "index", "", ""},
		"columns[default_value][]": {"", "", "draft", "", ""},
		"columns[comment][]":       {"The post's title", "", "", "", ""},
		"columns[input_type][]":    {"", "", "radio", "", ""},
		"columns[option_source][]": {"", "", "static", "Author", ""},
		"columns[option_values][]": {"", "", "draft,published", "", ""},
		"columns[option_labels][]": {"", "", "Draft,Published", "", ""},
	}
	for name, values := range changes {
		form[name] = values
	}

	return form
}

func read(t *testing.T, app, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(app, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(data)
}

func TestTheScaffoldWritesAModelAMigrationAndAResource(t *testing.T) {
	app := application(t)
	client := openHelpers(t, app)
	page := "/admin/helpers/scaffold"

	client.Get(page + "/create").AssertOK().AssertSee("Model Author").AssertSee("foreignId")
	client.From(page+"/create").Post(page, postsScaffold(nil)).AssertRedirect(page)

	modelSource := read(t, app, "models/post.go")
	for _, want := range []string{
		"type Post struct", "Title string `json:\"title\"` // The post's title", "Body string `json:\"body\"`",
		"AuthorID *int64 `json:\"author_id\"`", "Price *float64 `json:\"price\"`", "CreatedAt time.Time",
		"Author *Author `json:\"author,omitzero\" model:\"belongs_to\"`",
	} {
		if !strings.Contains(strings.Join(strings.Fields(modelSource), " "), strings.Join(strings.Fields(want), " ")) {
			t.Errorf("the model lacks %s:\n%s", want, modelSource)
		}
	}
	if strings.Contains(modelSource, "TableName") {
		t.Errorf("the model names its table, which its name gives:\n%s", modelSource)
	}

	migrations, err := filepath.Glob(filepath.Join(app, "database", "migrations", "*_create_posts_table.go"))
	if err != nil || len(migrations) != 1 {
		t.Fatalf("migrations = %v, %v", migrations, err)
	}
	migration := read(t, app, "database/migrations/"+filepath.Base(migrations[0]))
	for _, want := range []string{
		`func createPostsTable(ctx context.Context) error`, `table.ID()`, `table.String("title").Unique().Comment("The post's title")`,
		`table.Text("body")`, `table.String("status").Default("draft").Index()`, `table.ForeignID("author_id").Nullable()`,
		`table.Decimal("price", 8, 2).Nullable()`, `table.Timestamps()`,
	} {
		if !strings.Contains(migration, want) {
			t.Errorf("the migration lacks %s:\n%s", want, migration)
		}
	}
	stamp := strings.TrimSuffix(filepath.Base(migrations[0]), ".go")
	if list := read(t, app, "database/migrations/migrations.go"); !strings.Contains(list, `{Name: "`+stamp+`", Run: createPostsTable},`) {
		t.Errorf("migrations.All lacks the migration:\n%s", list)
	}

	resource := read(t, app, "panel/posts.go")
	for _, want := range []string{
		`admin.NewResource[models.Post]("posts", "Posts")`, `g.Column("Title").Sortable().Searchable()`,
		`g.Column("Author.Name", "Author")`, `f.BelongsTo("Author", "Name")`, `f.Text("Title").Help("The post's title")`,
		`f.Textarea("Body")`, `f.Radio("Status").Options(admin.Choice("draft", "Draft"), admin.Choice("published", "Published")).Default("draft")`,
		`f.Decimal("Price")`, `g.Column("CreatedAt", "Created").Sortable()`,
	} {
		if !strings.Contains(resource, want) {
			t.Errorf("the resource lacks %s:\n%s", want, resource)
		}
	}
	if list := read(t, app, "panel/panel.go"); !strings.Contains(list, "Posts(),") {
		t.Errorf("panel.Resources lacks the resource:\n%s", list)
	}
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "posts", "title": "Posts", "icon": "icon-file"})

	// The detail page shows the code, and saving again keeps the migration's
	// name and backs up the files.
	s, err := modelQueryScaffold(client)
	if err != nil {
		t.Fatal(err)
	}
	client.Get(page + "/" + id(s.ID)).AssertOK().AssertSee("The code that saving writes").AssertSee("type Post struct")
	client.From(page+"/"+id(s.ID)+"/edit").Put(page+"/"+id(s.ID), postsScaffold(url.Values{
		"columns[_key][]": keysOf(t, client, s.ID),
	})).AssertRedirect(page)
	again, _ := filepath.Glob(filepath.Join(app, "database", "migrations", "*_create_posts_table.go"))
	if len(again) != 1 || again[0] != migrations[0] {
		t.Errorf("migrations = %v", again)
	}
	if backups, _ := filepath.Glob(filepath.Join(app, "storage", "scaffold_backups", "*", "models", "post.go.bak")); len(backups) == 0 {
		t.Error("the model wasn't backed up")
	}
	if items, err := model.Query[admin.Menu]().WhereEq("uri", "posts").Get(client.Context()); err != nil || len(items) != 1 {
		t.Errorf("menu items of posts = %v, %v", items, err)
	}

	buildsAndMigrates(t, app)

	// A new model name and path write other files, and remove the old ones.
	client.From(page+"/"+id(s.ID)+"/edit").Put(page+"/"+id(s.ID), postsScaffold(url.Values{
		"columns[_key][]": keysOf(t, client, s.ID), "model_name": {"Article"}, "path": {"articles"},
	})).AssertRedirect(page)
	if _, err := os.Stat(filepath.Join(app, "models", "post.go.bak")); err == nil {
		t.Error("models/post.go is still there")
	}
	if !strings.Contains(read(t, app, "models/article.go"), "func (Article) TableName() string { return \"posts\" }") {
		t.Errorf("the model doesn't name its table:\n%s", read(t, app, "models/article.go"))
	}
	list := read(t, app, "panel/panel.go")
	if strings.Contains(list, "Posts(),") || !strings.Contains(list, "Articles(),") {
		t.Errorf("panel.Resources = %s", list)
	}
	client.AssertDatabaseMissing("admin_menu", db.Values{"uri": "posts"}).AssertDatabaseHas("admin_menu", db.Values{"uri": "articles"})

	// Its row action removes what it wrote.
	client.From(page).Post(page+"/actions/remove-files", url.Values{"ids[]": {id(s.ID)}}).AssertRedirect(page).
		AssertSee("Removed models/article.go")
	for _, rel := range []string{"models/article.go", "panel/articles.go"} {
		if _, err := os.Stat(filepath.Join(app, rel)); err == nil {
			t.Errorf("%s is still there", rel)
		}
	}
	if list := read(t, app, "database/migrations/migrations.go"); strings.Contains(list, "createPostsTable") {
		t.Errorf("migrations.All = %s", list)
	}
	client.AssertDatabaseMissing("admin_menu", db.Values{"uri": "articles"})
}

func TestTheScaffoldRefusesWhatItCantWrite(t *testing.T) {
	app := application(t)
	client := openHelpers(t, app)
	page := "/admin/helpers/scaffold"
	refused := map[string]url.Values{
		"the table has the column id already":                               {"columns[name][]": {"id", "body", "status", "author_id", "price"}},
		"the column title of the type string can't have the input switch":   {"columns[input_type][]": {"switch", "", "radio", "", ""}},
		"which needs options":                                               {"columns[option_source][]": {"", "", "", "Author", ""}},
		"give a label for every value, or none":                             {"columns[option_labels][]": {"", "", "Draft", "", ""}},
		"so its name ends in _id":                                           {"columns[option_source][]": {"Author", "", "static", "Author", ""}},
		"can't have the default":                                            {"columns[default_value][]": {"", "", "draft", "", "cheap"}},
		"which another column is already":                                   {"columns[name][]": {"title", "body", "status", "author_id", "title_"}},
		"models/author.go exists already, and the scaffold didn't write it": {"model_name": {"Author"}},
	}
	for message, changes := range refused {
		client.From(page+"/create").Post(page, postsScaffold(changes)).AssertSee(message)
	}
	client.From(page+"/create").Post(page, postsScaffold(url.Values{"columns[option_source][]": {"", "", "static", "Writer", ""}})).AssertInvalid("columns.option_source.3")
	client.From(page+"/create").Post(page, postsScaffold(url.Values{"table_name": {"Posts"}})).AssertInvalid("table_name")
	client.From(page+"/create").Post(page, postsScaffold(url.Values{"model_name": {"post"}})).AssertInvalid("model_name")
	client.AssertDatabaseCount("helper_scaffolds", 0)
	if _, err := os.Stat(filepath.Join(app, "panel")); err == nil {
		t.Error("a refused scaffold wrote files")
	}

	// Without go.mod, there is nowhere to write.
	if err := os.Remove(filepath.Join(app, "go.mod")); err != nil {
		t.Fatal(err)
	}
	client.From(page+"/create").Post(page, postsScaffold(nil)).AssertSee("the application has no go.mod")
}

func TestTheScaffoldStartsFromATable(t *testing.T) {
	app := application(t)
	client := openHelpers(t, app)
	page := "/admin/helpers/scaffold"
	ctx := client.Context()

	client.Get(page).AssertOK().AssertSee("Start from a table")
	client.From(page).Post(page+"/actions/from-table", url.Values{"table": {"admin_users"}}).AssertInvalid("table")
	client.From(page).Post(page+"/actions/from-table", url.Values{"table": {"books"}}).AssertOK().AssertSee("Edit")

	s, err := modelQueryScaffold(client)
	if err != nil {
		t.Fatal(err)
	}
	if s.Table != "books" || !s.Timestamps {
		t.Errorf("scaffold = %+v", s)
	}
	columns, err := model.Query[helpers.ScaffoldColumn]().WhereEq("scaffold_id", s.ID).OrderBy("position").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range columns {
		row := []string{c.Name, c.Type, text(c.Index), text(c.Default), strconv.FormatBool(c.Nullable)}
		if c.Name == "published" && slices.Contains([]string{"0", "false"}, row[3]) {
			row[3] = "false"
		}
		got = append(got, strings.Join(row, ":"))
	}
	want := []string{
		"title:string:unique::false", "pages:integer::0:false", "price:decimal:::true", "published:boolean::false:false",
		"author_id:foreignId:::true", "summary:text:::true",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("columns = %q, want %q", got, want)
	}
}

func modelQueryScaffold(client *laraveltest.Client) (helpers.Scaffold, error) {
	return model.Query[helpers.Scaffold]().OrderByDesc("id").First(client.Context())
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

// keysOf returns the keys of a scaffold's columns, for the rows of its form.
func keysOf(t *testing.T, client *laraveltest.Client, scaffold int64) []string {
	t.Helper()

	columns, err := model.Query[helpers.ScaffoldColumn]().WhereEq("scaffold_id", scaffold).OrderBy("position").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, c := range columns {
		keys = append(keys, id(c.ID))
	}

	return keys
}

// buildsAndMigrates builds the application with the scaffold's code, and runs
// its migrations.
func buildsAndMigrates(t *testing.T, app string) {
	t.Helper()

	if testing.Short() {
		return
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Log("building the scaffold's code needs the go command")
		return
	}
	env := append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOSUMDB=off", "GOWORK=off")
	vet := exec.Command(goTool, "vet", "./...")
	vet.Dir, vet.Env = app, env
	if out, err := vet.CombinedOutput(); err != nil {
		t.Fatalf("the scaffold's code doesn't build: %v\n%s", err, out)
	}
	program := filepath.Join(t.TempDir(), "app.exe")
	build := exec.Command(goTool, "build", "-o", program, ".")
	build.Dir, build.Env = app, env
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the scaffold's code doesn't build: %v\n%s", err, out)
	}
	database := "sqlite:" + filepath.ToSlash(filepath.Join(t.TempDir(), "app.sqlite"))
	for _, args := range [][]string{{"migrate", "--no-interaction"}, {"admin"}} {
		run := exec.Command(program, args...)
		run.Dir = app
		run.Env = append(env, "APP_ENV=local", "DATABASE_URL="+database, "APP_KEY=base64:"+strings.Repeat("A", 43)+"=", "APP_BASE_PATH="+app)
		if out, err := run.CombinedOutput(); err != nil {
			t.Fatalf("%s fails: %v\n%s", args[0], err, out)
		}
	}
}

func text(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
