package admin_test

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

func changeRows(t *testing.T, client *laraveltest.Client) []admin.ChangeRecord {
	t.Helper()

	rows, err := model.Query[admin.ChangeRecord]().OrderBy("id").Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

// lastChange returns the newest change of a kind to a table.
func lastChange(t *testing.T, client *laraveltest.Client, action, table string) admin.ChangeRecord {
	t.Helper()

	rows := changeRows(t, client)
	for _, row := range slices.Backward(rows) {
		if row.Action == action && row.SubjectType == table {
			return row
		}
	}
	t.Fatalf("no change %q of %q in %+v", action, table, rows)

	return admin.ChangeRecord{}
}

func undo(client *laraveltest.Client, c admin.ChangeRecord, scope string, confirmed bool) *webtest.Response {
	form := url.Values{"scope": {scope}}
	if confirmed {
		form.Set("confirmed", "1")
	}

	return client.From("/admin/auth/history/"+id(c.ID)).Post("/admin/auth/history/"+id(c.ID)+"/rollback", form)
}

func undone(t *testing.T, client *laraveltest.Client, c admin.ChangeRecord, scope string) {
	t.Helper()

	undo(client, c, scope, false).AssertRedirect("/admin/auth/history/" + id(c.ID)).AssertSee("Rolled back")
	if got := find[admin.ChangeRecord](t, client, "id", id(c.ID)); got.RolledBackAt == nil {
		t.Errorf("change %d isn't marked", c.ID)
	}
}

func TestChangesAreKeptAndRolledBack(t *testing.T) {
	client := signedInPanel(t)
	client.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	event := firstEvent(t, client)
	created := lastChange(t, client, "created", "events")
	if *created.SubjectID != id(event.ID) || created.OldValues != nil || !strings.Contains(*created.NewValues, `"name":"Launch"`) ||
		*created.UserName != "Root Admin" || *created.Path != "POST admin/events" {
		t.Errorf("created = %+v", created)
	}

	client.Put("/admin/events/"+id(event.ID), eventForm(map[string]string{"name": "Renamed", "seats": "9", "starts_at": "2027-01-01T10:00"})).AssertRedirect("/admin/events")
	updated := lastChange(t, client, "updated", "events")
	if !strings.Contains(*updated.OldValues, `"name":"Launch"`) || !strings.Contains(*updated.NewValues, `"seats":9`) || strings.Contains(*updated.NewValues, "updated_at") || strings.Contains(*updated.NewValues, "notes") {
		t.Errorf("updated = %s -> %s", *updated.OldValues, *updated.NewValues)
	}
	client.Get("/admin/auth/history").AssertOK().AssertSee("Events #" + id(event.ID)).AssertSee("name, seats, starts_at").AssertDontSeeHTML(`data-grid-create`).AssertDontSeeHTML("icon-trash")
	client.Get("/admin/auth/history?filter[action]=created&filter[subject_type]=events").AssertOK().AssertDontSee("name, seats, starts_at")
	client.Get("/admin/auth/history/" + id(updated.ID)).AssertOK().AssertSee("Launch").AssertSee("Renamed").AssertSee("PUT admin/events")

	undone(t, client, updated, "entry")
	if got := firstEvent(t, client); got.Name != "Launch" || got.Seats != 120 || !got.StartsAt.Equal(event.StartsAt) {
		t.Errorf("event = %+v", got)
	}
	back := lastChange(t, client, "updated", "events")
	if back.RollbackOf == nil || *back.RollbackOf != updated.ID {
		t.Errorf("rollback = %+v", back)
	}
	undo(client, updated, "entry", false).AssertInvalid("rollback").AssertSee("already rolled back")

	// The rollback can be undone too.
	undone(t, client, back, "entry")
	if got := firstEvent(t, client); got.Name != "Renamed" {
		t.Errorf("event = %+v", got)
	}

	client.Delete("/admin/events/" + id(event.ID)).AssertRedirect("/admin/events")
	deleted := lastChange(t, client, "deleted", "events")
	undone(t, client, deleted, "entry")
	if got := firstEvent(t, client); got.ID != event.ID || got.Name != "Renamed" || got.Price != 19.95 || *got.Limit != 50 || !got.CreatedAt.Equal(event.CreatedAt) {
		t.Errorf("event = %+v", got)
	}

	// Undoing the creation deletes the row; its values changed since.
	undo(client, created, "entry", false).AssertOK().AssertSee("changed again later").AssertSee("Events #" + id(event.ID) + ": name")
	client.AssertDatabaseCount("events", 1)
	undo(client, created, "entry", true).AssertRedirect("/admin/auth/history/" + id(created.ID))
	client.AssertDatabaseCount("events", 0)
	undo(client, back, "entry", true).AssertInvalid("rollback")
}

func TestARollbackAsksBeforeItOverwritesNewerValues(t *testing.T) {
	client := signedInPanel(t)
	client.Post("/admin/events", eventForm(nil))
	event := firstEvent(t, client)
	path := "/admin/events/" + id(event.ID)
	client.Put(path, eventForm(map[string]string{"name": "Second", "seats": "2"}))
	second := lastChange(t, client, "updated", "events")
	client.Put(path, eventForm(map[string]string{"name": "Third", "seats": "2"}))

	undo(client, second, "entry", false).AssertOK().AssertSeeHTML("data-history-conflicts").AssertSee("Events #" + id(event.ID) + ": name").AssertDontSee(": seats")
	if got := firstEvent(t, client); got.Name != "Third" {
		t.Errorf("event = %+v", got)
	}
	undo(client, second, "entry", true).AssertRedirect("/admin/auth/history/" + id(second.ID))
	if got := firstEvent(t, client); got.Name != "Launch" || got.Seats != 120 {
		t.Errorf("event = %+v", got)
	}
}

func TestADeletedUserComesBackWithRolesButWithoutThePassword(t *testing.T) {
	root, editor := editorPanel(t, "", "*")
	user := find[admin.User](t, root, "username", "editor")
	for _, row := range changeRows(t, root) {
		for _, text := range []*string{row.OldValues, row.NewValues} {
			if text != nil && (strings.Contains(*text, "$2y$") || strings.Contains(*text, "secret-password")) {
				t.Errorf("the history has a password: %s", *text)
			}
		}
	}

	root.Delete("/admin/auth/users/" + id(user.ID)).AssertRedirect("/admin/auth/users")
	deleted := lastChange(t, root, "deleted", "admin_users")
	links := lastChange(t, root, "relation", "admin_users")
	if links.Batch != deleted.Batch || *links.Relation != "admin_role_users.user_id" {
		t.Errorf("links = %+v", links)
	}
	root.Get("/admin/auth/history/" + id(deleted.ID)).AssertOK().AssertSee("Changed in the same request").AssertSee("Links changed: User #" + id(user.ID)).AssertSee("filtered-out")
	undo(root, deleted, "batch", false).AssertRedirect("/admin/auth/history/" + id(deleted.ID)).AssertSee("random password")
	again := find[admin.User](t, root, "username", "editor")
	if again.ID != user.ID || again.Password == user.Password || !strings.HasPrefix(again.Password, "$2y$") {
		t.Errorf("user = %+v", again)
	}
	root.AssertDatabaseHas("admin_role_users", db.Values{"user_id": user.ID})
	logIn(root.NewBrowser(), "editor").AssertSessionMissing("_super_admin.id")

	// Only administrators see the history, whatever their permissions are.
	root.Put("/admin/auth/users/"+id(user.ID), url.Values{
		"username": {"editor"}, "name": {"Ed"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"},
		"roles[]": {id(find[admin.Role](t, root, "slug", "editor").ID)},
	}).AssertRedirect("/admin/auth/users")
	logIn(editor, "editor").AssertRedirect("/admin")
	editor.Get("/admin/auth/history").AssertForbidden()
	editor.Get("/admin/auth/history/" + id(deleted.ID)).AssertForbidden()
	undo(editor, deleted, "entry", true).AssertForbidden()
	changed := lastChange(t, root, "updated", "admin_users")
	undo(root, changed, "entry", false).AssertSee("keeps its current value")
	logIn(root.NewBrowser(), "editor").AssertRedirect("/admin")
}

func TestYourOwnCreationIsntRolledBack(t *testing.T) {
	root, _ := editorPanel(t, "", "*")
	role := find[admin.Role](t, root, "slug", "administrator")
	root.Post("/admin/auth/users", url.Values{
		"username": {"boss"}, "name": {"Boss"}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}, "roles[]": {id(role.ID)},
	}).AssertRedirect("/admin/auth/users")
	created := lastChange(t, root, "created", "admin_users")
	boss := root.NewBrowser()
	logIn(boss, "boss").AssertRedirect("/admin")
	undo(boss, created, "batch", true).AssertInvalid("rollback").AssertSee("your own account")
	root.AssertDatabaseHas("admin_users", db.Values{"username": "boss"})
	undo(root, created, "batch", true).AssertRedirect("/admin/auth/history/" + id(created.ID))
	root.AssertDatabaseMissing("admin_users", db.Values{"username": "boss"})
}

func TestDeletedFilesComeBack(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil, webtest.FakeImage("cover", "a.png", 4, 3)).AssertRedirect("/admin/products")
	before := s.product(t)
	page := "/admin/products/" + id(before.ID)
	inTrash := func() int {
		files, err := filepath.Glob(filepath.Join(s.private, "admin-trash", "*", "*"))
		if err != nil {
			t.Fatal(err)
		}

		return len(files)
	}

	form := s.form(url.Values{"topics[]": nil, "labels[]": nil})
	form.Set("_method", "PUT")
	s.Upload(page, form, webtest.FakeImage("cover", "b.png", 5, 3)).AssertRedirect("/admin/products")
	if inTrash() != 1 {
		t.Errorf("%d files in the trash", inTrash())
	}
	changed := lastChange(t, s.Client, "updated", "products")
	undone(t, s.Client, changed, "batch")
	after := s.product(t)
	if *after.Cover != *before.Cover || !slices.Contains(s.stored(t), *before.Cover) || len(after.Topics) != 2 || len(after.Labels) != 1 {
		t.Errorf("product = %+v, files %q", after, s.stored(t))
	}

	s.Delete(page).AssertRedirect("/admin/products")
	if files := s.stored(t); len(files) != 0 && !(len(files) == 1 && files[0] != *before.Cover) {
		t.Errorf("files = %q", files)
	}
	// Rolling back only the row brings its own files back too.
	deleted := lastChange(t, s.Client, "deleted", "products")
	undone(t, s.Client, deleted, "entry")
	again := s.product(t)
	if again.ID != before.ID || again.SKU != "HM-1" || again.Price.String() != before.Price.String() || again.Active != before.Active || again.Released != before.Released || !slices.Contains(s.stored(t), *before.Cover) || !slices.Contains(s.stored(t), before.Manual) {
		t.Errorf("product = %+v, files %q", again, s.stored(t))
	}
	if again.Secret != "" {
		t.Errorf("secret = %q", again.Secret)
	}

	s.Command("admin:history").AssertSuccessful().AssertOutputContains("Entries")
	s.Command("admin:history --prune=0", laraveltest.Answer("Delete the history older than 0 days? Those changes can't be rolled back any more.", "no")).AssertSuccessful()
	if len(changeRows(t, s.Client)) == 0 {
		t.Error("the history was deleted without an answer")
	}
	s.Travel(1e9)
	s.Command("admin:history --prune=0 --force").AssertSuccessful()
	if len(changeRows(t, s.Client)) != 0 || inTrash() != 0 {
		t.Errorf("%d entries and %d files are left", len(changeRows(t, s.Client)), inTrash())
	}
}

func TestTheRowsOfANestedFormAreRolledBack(t *testing.T) {
	o := openOrders(t)
	o.Post("/admin/orders", o.form(nil)).AssertRedirect("/admin/orders")
	before := o.order(t)
	o.Put("/admin/orders/"+id(before.ID), o.form(url.Values{
		"number": {"A-2"}, "lines[_key][]": {id(before.Lines[0].ID)}, "lines[product][]": {"Pencil"}, "lines[quantity][]": {"3"},
		"lines[gift][]": {"0"}, "lines[size][]": {"s"}, "address[city]": {"Dhaka"},
	})).AssertRedirect("/admin/orders")
	if changed := o.order(t); len(changed.Lines) != 1 || changed.Lines[0].Product != "Pencil" {
		t.Fatalf("order = %+v", changed)
	}
	undone(t, o.Client, lastChange(t, o.Client, "deleted", "order_lines"), "batch")
	after := o.order(t)
	if after.Number != "A-1" || after.Address != before.Address || len(after.Lines) != 2 ||
		after.Lines[0].Product != "Pen" || after.Lines[1].ID != before.Lines[1].ID || after.Lines[1].Product != "Ink" || !after.Lines[1].Gift {
		t.Errorf("order = %+v, want %+v", after, before)
	}
}

func TestTheHistoryCanBeOff(t *testing.T) {
	off := newPanel(t, nil, laraveltest.Env(map[string]string{"ADMIN_HISTORY": "off"}))
	createAdministrator(t, off)
	logIn(off, "root")
	off.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	off.AssertDatabaseCount("admin_change_history", 0)
	off.Get("/admin/auth/history").AssertOK()
}

func TestAResourceCanLeaveTheHistory(t *testing.T) {
	untracked := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(admin.NewResource[Event]("events", "Events").Untracked())}})
	createAdministrator(t, untracked)
	logIn(untracked, "root")
	untracked.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	untracked.AssertDatabaseMissing("admin_change_history", db.Values{"subject_type": "events"})
}

func TestTheRedactCommandMasksOldEntries(t *testing.T) {
	client := signedInPanel(t)
	user := find[admin.User](t, client, "username", "root")
	inputs := map[string]string{
		`{"password":"hunter2","name":"Sara"}`:   `{"name":"Sara","password":"*****-filtered-out-*****"}`,
		`{"name":"password","value":"hunter2"}`:  `{"name":"password","value":"*****-filtered-out-*****"}`,
		`{"title":"password tips"}`:              `{"title":"password tips"}`,
		`{"password":"hunter2","half":"cut off `: `{"input":"*****-filtered-out-*****"}`,
	}
	ids := map[int64]string{}
	for input, want := range inputs {
		row := admin.OperationLog{UserID: user.ID, Path: "auth/users", Method: "POST", IP: "127.0.0.1", Input: input}
		if err := model.Create(client.Context(), &row); err != nil {
			t.Fatal(err)
		}
		ids[row.ID] = want
	}
	client.Command("admin:redact-log --dry-run").AssertSuccessful().AssertErrorOutputContains("3 operation log entries hold a secret.")
	client.Command("admin:redact-log").AssertSuccessful().AssertErrorOutputContains("3 operation log entries masked.")
	client.Command("admin:redact-log").AssertSuccessful().AssertErrorOutputContains("0 operation log entries masked.")
	for row, want := range ids {
		if got := find[admin.OperationLog](t, client, "id", id(row)).Input; got != want {
			t.Errorf("input = %s, want %s", got, want)
		}
	}
}

func TestSecretsLeaveThePage(t *testing.T) {
	client := newPanel(t, nil, laraveltest.Env(map[string]string{"ADMIN_SENSITIVE_FIELDS": "subtitle"}))
	createAdministrator(t, client)
	logIn(client, "root")
	user := find[admin.User](t, client, "username", "root")
	client.Get("/admin/auth/users/" + id(user.ID) + "/edit").AssertOK().AssertDontSee(user.Password)

	client.Post("/admin/events", eventForm(map[string]string{"subtitle": "hush-hush"})).AssertRedirect("/admin/events")
	if row := lastChange(t, client, "created", "events"); strings.Contains(*row.NewValues, "hush-hush") {
		t.Errorf("the history has %s", *row.NewValues)
	}
	for _, row := range logRows(t, client) {
		if strings.Contains(row.Input, "hush-hush") {
			t.Errorf("the log has %s", row.Input)
		}
	}
}

func TestMain(m *testing.M) {
	code := m.Run()
	if _, err := os.Stat("storage"); err == nil && code == 0 {
		println("a test wrote uploads to the package's folder: give it a temporary disk \"local\"")
		code = 1
	}
	os.Exit(code)
}
