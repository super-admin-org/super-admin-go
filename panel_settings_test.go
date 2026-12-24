package admin_test

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

func logRows(t *testing.T, client *laraveltest.Client) []admin.OperationLog {
	t.Helper()

	rows, err := model.Query[admin.OperationLog]().OrderBy("id").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

func lastLog(t *testing.T, client *laraveltest.Client) (admin.OperationLog, map[string]any) {
	t.Helper()

	rows := logRows(t, client)
	if len(rows) == 0 {
		t.Fatal("the log is empty")
	}
	row := rows[len(rows)-1]
	var input map[string]any
	if err := json.Unmarshal([]byte(row.Input), &input); err != nil {
		t.Fatalf("input %q: %v", row.Input, err)
	}

	return row, input
}

func TestTheLogKeepsWhatAdminsDo(t *testing.T) {
	client := signedInPanel(t)

	client.Get("/admin/events?per_page=20&ids[]=1&ids[]=2").AssertOK()
	row, input := lastLog(t, client)
	if row.Method != "GET" || row.Path != "admin/events" || row.IP == "" || input["per_page"] != "20" || len(input["ids[]"].([]any)) != 2 {
		t.Errorf("row = %+v", row)
	}

	client.Post("/admin/events", eventForm(map[string]string{"notes": strings.Repeat("ক", 3000), "_token": "t0ken"})).AssertRedirect("/admin/events")
	client.AssertDatabaseCount("events", 1)
	var post admin.OperationLog
	for _, row := range logRows(t, client) {
		if row.Method == "POST" {
			post = row
		}
	}
	if err := json.Unmarshal([]byte(post.Input), &input); err != nil {
		t.Fatal(err)
	}
	if input["name"] != "Launch" || len([]rune(input["notes"].(string))) != 1000 || strings.Contains(post.Input, "_token") {
		t.Errorf("post = %+v", post)
	}
}

func TestTheLogLeavesSecretsOut(t *testing.T) {
	client := signedInPanel(t)
	client.Post("/admin/auth/users", url.Values{
		"username": {"sara"}, "name": {"Sara"}, "password": {"hunter2-hunter2"}, "password_confirmation": {"hunter2-hunter2"},
	}).AssertRedirect("/admin/auth/users")
	client.Get("/admin/events?api_token=hunter2&x[password]=hunter2").AssertOK()
	client.From(twoFactorPath).Put(twoFactorPath, answer("123456"))

	filtered := 0
	for _, row := range logRows(t, client) {
		if strings.Contains(row.Input, "hunter2") || strings.Contains(row.Input, "123456") {
			t.Errorf("the log has a secret: %s", row.Input)
		}
		filtered += strings.Count(row.Input, "*****-filtered-out-*****")
	}
	if filtered != 5 {
		t.Errorf("%d inputs were filtered, want 5", filtered)
	}
}

func TestRefusedRequestsAreLoggedToo(t *testing.T) {
	_, editor := editorPanel(t, "", "/events*")

	editor.Delete("/admin/auth/users/1").AssertForbidden()
	row, _ := lastLog(t, editor)
	if user := find[admin.User](t, editor, "username", "editor"); row.Method != "DELETE" || row.UserID != user.ID {
		t.Errorf("row = %+v", row)
	}
}

func TestTheLogPageListsFiltersAndDeletes(t *testing.T) {
	client := signedInPanel(t)
	client.Get("/admin/events")
	client.Post("/admin/events", eventForm(nil))
	rows := logRows(t, client)
	post := rows[slices.IndexFunc(rows, func(row admin.OperationLog) bool { return row.Method == "POST" })]

	client.Get("/admin/auth/logs").AssertOK().AssertSee("Root Admin").AssertSee("admin/events").
		AssertDontSeeHTML("icon-plus").AssertDontSeeHTML("icon-edit")
	client.Get("/admin/auth/logs?Method=POST").AssertOK()
	page := client.Get("/admin/auth/logs/" + id(post.ID)).AssertOK().AssertSee("Bring cake").AssertDontSeeHTML("icon-edit")
	if strings.Contains(string(page.Body), "/edit") {
		t.Error("the page links to an edit page")
	}
	if got := len(logRows(t, client)); got != len(rows) {
		t.Errorf("reading the log added %d rows", got-len(rows))
	}
	client.Get("/admin/auth/logs/create").AssertNotFound()
	client.Post("/admin/auth/logs", nil).AssertStatus(405)

	client.Delete("/admin/auth/logs/" + id(rows[0].ID)).AssertRedirect("/admin/auth/logs")
	client.AssertDatabaseMissing("admin_operation_log", db.Values{"id": rows[0].ID})
	// Nobody removes their traces without one.
	if row, _ := lastLog(t, client); row.Method != "DELETE" {
		t.Errorf("last row = %+v", row)
	}
}

func TestAnAccountsLogOutlivesIt(t *testing.T) {
	root, editor := editorPanel(t, "", "/events*")
	editor.Get("/admin/events").AssertOK()
	user := find[admin.User](t, root, "username", "editor")
	root.Delete("/admin/auth/users/" + id(user.ID)).AssertRedirect("/admin/auth/users")

	root.AssertDatabaseHas("admin_operation_log", db.Values{"user_id": user.ID})
	root.Get("/admin/auth/logs").AssertOK()
}

func TestThePanelSettingsChooseWhatIsLogged(t *testing.T) {
	client := signedInPanel(t)
	client.Put("/admin/auth/panel", url.Values{"operation_log": {"changes"}}).AssertRedirect("/admin/auth/panel")
	before := len(logRows(t, client))
	client.Get("/admin/events")
	client.Post("/admin/events", eventForm(nil))
	if got := len(logRows(t, client)) - before; got != 1 {
		t.Errorf("%d rows with changes only, want 1", got)
	}

	client.Put("/admin/auth/panel", url.Values{"operation_log": {"off"}})
	before = len(logRows(t, client))
	client.Post("/admin/events", eventForm(nil))
	if got := len(logRows(t, client)) - before; got != 0 {
		t.Errorf("%d rows with the log off", got)
	}
}

func TestThePanelSettingsReplaceTheEnvironment(t *testing.T) {
	client := signedInPanel(t)
	const path = "/admin/auth/panel"
	client.Get(path).AssertOK().AssertSee("Default (optional)").AssertSee("Default (all)").AssertSeeHTML(`placeholder="Super Admin"`)

	client.Put(path, url.Values{"title": {"Acme <b>"}, "two_factor": {""}}).AssertRedirect(path).AssertSee("Panel settings saved.").AssertTitle("Panel settings | Acme <b>")
	client.NewBrowser().Get("/admin/auth/login").AssertSee("Acme <b>")
	client.AssertDatabaseCount("admin_settings", 1)

	client.From(path).Put(path, url.Values{"title": {strings.Repeat("x", 61)}}).AssertRedirectBackWithErrors("title")
	client.From(path).Put(path, url.Values{"two_factor": {"maybe"}}).AssertRedirectBackWithErrors("two_factor")
	client.Put(path, url.Values{"title": {""}}).AssertRedirect(path)
	client.AssertDatabaseCount("admin_settings", 0)
	client.NewBrowser().Get("/admin/auth/login").AssertSee("Super Admin")
}

func TestOnlyAllowedAdminsChangeThePanel(t *testing.T) {
	_, editor := editorPanel(t, "", "/auth/setting*\n/auth/templates\n/auth/logs*")

	editor.Get("/admin/auth/panel").AssertForbidden()
	editor.Put("/admin/auth/panel", url.Values{"two_factor": {"off"}}).AssertForbidden()
	editor.Get("/admin/auth/templates").AssertOK()
}

func oceanFiles(changes map[string]string) fstest.MapFS {
	files := fstest.MapFS{
		"template.json":        {Data: []byte(`{"label": "Ocean", "description": "Blue and calm.", "swatches": {"primary": "#0891b2"}, "css": ["ocean.css"], "js": ["https://cdn.example.com/waves.js"]}`)},
		"assets/ocean.css":     {Data: []byte(`body { color: teal }`)},
		"partials/header.html": {Data: []byte(`<header>Ocean header of {{adminTitle}}</header>`)},
	}
	for name, text := range changes {
		if text == "" {
			delete(files, name)
		} else {
			files[name] = &fstest.MapFile{Data: []byte(text)}
		}
	}

	return files
}

func templatesPanel(t *testing.T, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	deep := fstest.MapFS{
		"template.json":   {Data: []byte(`{"extends": "ocean", "css": ["deep.css"]}`)},
		"assets/deep.css": {Data: []byte(`body { color: navy }`)},
		"dashboard.html":  {Data: []byte(`{{template "admin::layout" .}}{{define "content"}}Deep dashboard{{end}}`)},
	}
	client := newPanelWith(t, laravel.Options{
		Packages: []laravel.Package{admin.New(admin.NewResource[Event]("events", "Events")).Template("ocean", oceanFiles(nil)).Template("deep-sea", deep)},
		Views:    fstest.MapFS{"vendor/admin-deep-sea/partials/sidebar.html": {Data: []byte(`<aside>The application's sidebar</aside>`)}},
	}, with...)
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	return client
}

func TestAdminsSwitchTheTemplate(t *testing.T) {
	client := templatesPanel(t)
	const path = "/admin/auth/templates"
	client.Get(path).AssertOK().AssertSee("Ocean").AssertSee("Blue and calm.").AssertSee("Deep Sea").AssertSee("#0891b2").AssertSee("ADMIN_TEMPLATE")
	client.Get("/admin").AssertDontSee("Ocean header")

	client.Put(path, url.Values{"template": {"ocean"}}).AssertRedirect(path).AssertSee("Template switched to Ocean.").
		AssertSee("Ocean header of Super Admin").AssertSeeHTML("/vendor/admin-ocean/ocean.css?id=").AssertSeeHTML(`src="https://cdn.example.com/waves.js"`)
	client.Get("/admin/events").AssertOK().AssertSee("Ocean header")
	client.Get("/vendor/admin-ocean/ocean.css").AssertOK().AssertSee("teal")
	client.NewBrowser().Get("/admin/auth/login").AssertSeeHTML("/vendor/admin-ocean/ocean.css")

	// A template has the views of the one it extends, and the application
	// may replace them.
	client.Put(path, url.Values{"template": {"deep-sea"}}).AssertRedirect(path)
	page := client.Get("/admin").AssertOK().AssertSee("Ocean header").AssertSee("Deep dashboard").AssertSee("The application's sidebar")
	assertOrder(t, page, "super-admin.css", "ocean.css", "deep.css")

	client.Delete(path).AssertRedirect(path).AssertSee("Template reset to Tailwind Light.").AssertDontSee("Ocean header")
	client.From(path).Put(path, url.Values{"template": {"neon"}}).AssertSee("This template isn't installed.")
	if got := settingOf(t, client, "template"); got != "" {
		t.Errorf("stored template = %q", got)
	}
}

func TestTheBootstrapClassicTemplateComesWithThePackage(t *testing.T) {
	client := signedInPanel(t)
	const path = "/admin/auth/templates"
	client.Get(path).AssertOK().AssertSee("Bootstrap Classic").AssertSee("#263544").AssertSee("bootstrap-classic")

	client.Put(path, url.Values{"template": {"bootstrap-classic"}}).AssertRedirect(path).AssertSee("Template switched to Bootstrap Classic.")
	page := client.Get("/admin/events").AssertOK().AssertSeeHTML("/vendor/admin-bootstrap-classic/bootstrap-classic.css?id=")
	assertOrder(t, page, "super-admin.css", "bootstrap-classic.css")
	client.Get("/vendor/admin-bootstrap-classic/bootstrap-classic.css").AssertOK().AssertSee("--bc-menu-bg: #263544")
	client.NewBrowser().Get("/admin/auth/login").AssertOK().AssertSeeHTML("bootstrap-classic.css")

	client.Command("admin:template").AssertSuccessful().AssertOutputContains("bootstrap-classic").AssertOutputContains("Bootstrap Classic")
	if err := startError(t, nil, admin.New().Template("bootstrap-classic", oceanFiles(nil))); err == nil || !strings.Contains(err.Error(), "two templates") {
		t.Errorf("an application's template took the name of the package's: %v", err)
	}

	byEnv := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New()}}, laraveltest.Env(map[string]string{"ADMIN_TEMPLATE": "bootstrap-classic"}))
	byEnv.Get("/admin/auth/login").AssertOK().AssertSeeHTML("bootstrap-classic.css")

	// An application's template may build on it.
	teal := fstest.MapFS{
		"template.json":   {Data: []byte(`{"label": "Classic Teal", "extends": "bootstrap-classic", "css": ["teal.css"]}`)},
		"assets/teal.css": {Data: []byte(`:root { --bc-primary: #0d9488; }`)},
	}
	extended := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New().Template("classic-teal", teal)}}, laraveltest.Env(map[string]string{"ADMIN_TEMPLATE": "classic-teal"}))
	login := extended.Get("/admin/auth/login").AssertOK().AssertSeeHTML(`class="bc-auth"`)
	assertOrder(t, login, "super-admin.css", "bootstrap-classic.css", "teal.css")
}

func TestTheTemplateCommand(t *testing.T) {
	client := templatesPanel(t, laraveltest.Env(map[string]string{"ADMIN_TEMPLATE": "ocean"}))
	client.Get("/admin").AssertSee("Ocean header")

	client.Command("admin:template tailwind-light").AssertSuccessful()
	client.Get("/admin").AssertDontSee("Ocean header")
	client.Command("admin:template").AssertSuccessful().AssertOutputContains("deep-sea").AssertOutputContains("active")
	client.Command("admin:template neon").AssertFailed().AssertErrorOutputContains("neon")
	client.Command("admin:template --reset").AssertSuccessful()
	client.Get("/admin").AssertSee("Ocean header")
}

func TestARemovedTemplateFallsBackToTheDefault(t *testing.T) {
	client := templatesPanel(t)
	if err := model.Create(client.Context(), &admin.Setting{Key: "template", Value: new("removed")}); err != nil {
		t.Fatal(err)
	}

	client.Get("/admin").AssertOK().AssertDontSee("Ocean header")
	client.Get("/admin/auth/templates").AssertOK().AssertSee("ADMIN_TEMPLATE")
}

func TestAWrongTemplateStopsTheStart(t *testing.T) {
	for problem, panel := range map[string]*admin.Admin{
		"lowercase":          admin.New().Template("Ocean", oceanFiles(nil)),
		"two templates":      admin.New().Template("ocean", oceanFiles(nil)).Template("ocean", oceanFiles(nil)),
		"tailwind-light":     admin.New().Template("tailwind-light", oceanFiles(nil)),
		"template.json":      admin.New().Template("ocean", oceanFiles(map[string]string{"template.json": ""})),
		"ocean.css":          admin.New().Template("ocean", oceanFiles(map[string]string{"assets/ocean.css": ""})),
		"such as #3b82f6":    admin.New().Template("ocean", oceanFiles(map[string]string{"template.json": `{"swatches": {"primary": "red;}"}}`})),
		"isn't installed":    admin.New().Template("ocean", oceanFiles(map[string]string{"template.json": `{"extends": "sky"}`})),
		"extends itself":     admin.New().Template("ocean", oceanFiles(map[string]string{"template.json": `{"extends": "ocean"}`})),
		"it has no files":    admin.New().Template("ocean", nil),
		"broken-view":        admin.New().Template("broken-view", oceanFiles(map[string]string{"grid.html": "{{if}}"})),
		"template \"ocean\"": admin.New().Template("ocean", oceanFiles(map[string]string{"template.json": "{"})),
	} {
		if err := startError(t, nil, panel); err == nil || !strings.Contains(err.Error(), problem) {
			t.Errorf("%s: err = %v", problem, err)
		}
	}
}

func TestTheMenuCommandAddsWhatIsMissing(t *testing.T) {
	client := signedInPanel(t)
	client.Command("admin:menu").AssertSuccessful().AssertErrorOutputContains("already links to every page")

	group := find[admin.Menu](t, client, "uri", "auth/users").ParentID
	for _, uri := range []string{"events", "auth/logs", "auth/panel"} {
		if _, err := model.Query[admin.Menu]().WhereEq("uri", uri).Delete(client.Context()); err != nil {
			t.Fatal(err)
		}
	}
	client.Command("admin:menu").AssertSuccessful().AssertErrorOutputContains("Added to the menu: Events, Operation log, Panel settings.")
	client.AssertDatabaseHas("admin_menu", db.Values{"uri": "auth/logs", "parent_id": group}).
		AssertDatabaseHas("admin_menu", db.Values{"uri": "events", "parent_id": 0}).
		AssertDatabaseCount("admin_menu", 11)
}

func TestTheLogKnowsTheFormsPasswordsAndUploads(t *testing.T) {
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(
		admin.NewResource[Talk]("talks", "Talks").Form(func(f *admin.Form[Talk]) {
			f.Password("Title")
			f.Text("Status")
			f.File("Cover")
		}),
	)}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	file := manual("paper.pdf")
	file.Field = "cover"
	client.Upload("/admin/talks", url.Values{"title": {"my-pin"}, "status": {"live"}}, file)
	rows := logRows(t, client)
	post := rows[slices.IndexFunc(rows, func(row admin.OperationLog) bool { return row.Method == "POST" })]
	if strings.Contains(post.Input, "my-pin") || !strings.Contains(post.Input, `"status":"live"`) || !strings.Contains(post.Input, "paper.pdf") || strings.Contains(post.Input, "%PDF") {
		t.Errorf("input = %s", post.Input)
	}
}
