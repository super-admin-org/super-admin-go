package admin_test

import (
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

// company is a panel with the tree root > lead > worker, and other next to
// lead. The events belong to the account in their column limit.
type company struct {
	root, lead, worker, other *laraveltest.Client
	ids                       map[string]int64
}

func (c company) role(t *testing.T, slug, level string, permissions ...string) string {
	t.Helper()

	form := url.Values{"slug": {slug}, "name": {strings.ToTitle(slug)}, "level": {level}}
	for _, permission := range permissions {
		form.Add("permissions[]", id(find[admin.Permission](t, c.root, "slug", permission).ID))
	}
	c.root.Post("/admin/auth/roles", form).AssertRedirect("/admin/auth/roles")

	return id(find[admin.Role](t, c.root, "slug", slug).ID)
}

func account(username string, changes url.Values) url.Values {
	form := url.Values{"username": {username}, "name": {strings.ToTitle(username)}, "password": {"secret-password"}, "password_confirmation": {"secret-password"}}
	for name, values := range changes {
		form[name] = values
	}

	return form
}

func openCompany(t *testing.T, enable string) company {
	t.Helper()

	c := company{ids: map[string]int64{}}
	c.root = newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(
		admin.NewResource[Event]("events", "Events").OwnedBy("Limit"),
	)}}, laraveltest.Env(map[string]string{"ADMIN_HIERARCHY": enable}))
	createAdministrator(t, c.root)
	logIn(c.root, "root").AssertRedirect("/admin")
	for slug, path := range map[string]string{"events": "/events*", "users": "/auth/users*\n/auth/roles*", "logs": "/auth/logs*"} {
		c.root.Post("/admin/auth/permissions", url.Values{"slug": {slug}, "name": {slug}, "http_path": {path}}).AssertRedirect("/admin/auth/permissions")
	}
	lead := c.role(t, "leads", "50", "events", "users")
	work := c.role(t, "workers", "10", "events", "logs")
	c.ids["root"] = find[admin.User](t, c.root, "username", "root").ID
	add := func(username, parent, role string) *laraveltest.Client {
		c.root.Post("/admin/auth/users", account(username, url.Values{"parent_id": {id(c.ids[parent])}, "roles[]": {role}})).AssertRedirect("/admin/auth/users")
		c.ids[username] = find[admin.User](t, c.root, "username", username).ID
		browser := c.root.NewBrowser()
		logIn(browser, username).AssertRedirect("/admin")

		return browser
	}
	c.lead = add("lead", "root", lead)
	c.worker = add("worker", "lead", work)
	c.other = add("other", "root", work)

	return c
}

func (c company) user(username string) string { return "/admin/auth/users/" + id(c.ids[username]) }

func TestPermissionsFlowUp(t *testing.T) {
	c := openCompany(t, "on")
	c.lead.Get("/admin/auth/logs").AssertOK()
	c.worker.Get("/admin/auth/users").AssertForbidden()
	c.root.Get(c.user("lead") + "/edit").AssertOK().AssertSee("Inherited permissions").AssertSee("logs (WORKER)").AssertSee("Default (on)")

	// The account's own switch wins.
	c.root.Put(c.user("lead"), account("lead", url.Values{"parent_id": {id(c.ids["root"])}, "inherit_permissions": {"off"},
		"roles[]": {id(find[admin.Role](t, c.root, "slug", "leads").ID)}})).AssertRedirect("/admin/auth/users")
	logIn(c.lead, "lead")
	c.lead.Get("/admin/auth/logs").AssertForbidden()
}

// Two panels in one test would wait for each other on a database server: each
// keeps its transaction open until its test ends.
func TestTheHierarchyCanBeOff(t *testing.T) {
	off := openCompany(t, "off")
	off.lead.Get("/admin/auth/logs").AssertForbidden()
	off.worker.Post("/admin/events", eventForm(map[string]string{"name": "Seen", "limit": ""})).AssertRedirect("/admin/events")
	off.other.Get("/admin/events").AssertOK().AssertSee("Seen")
}

func TestRowsBelongToTheirOwner(t *testing.T) {
	c := openCompany(t, "on")
	create := func(client *laraveltest.Client, name string) Event {
		client.Post("/admin/events", eventForm(map[string]string{"name": name, "limit": ""})).AssertRedirect("/admin/events")

		return find[Event](t, c.root, "name", name)
	}
	mine, worked, others := create(c.lead, "Leads"), create(c.worker, "Works"), create(c.other, "Others")
	if *worked.Limit != c.ids["worker"] || *mine.Limit != c.ids["lead"] {
		t.Errorf("owners = %d and %d", *mine.Limit, *worked.Limit)
	}
	c.lead.Get("/admin/events").AssertOK().AssertSee("Leads").AssertSee("Works").AssertDontSee("Others")
	c.worker.Get("/admin/events").AssertOK().AssertSee("Works").AssertDontSee("Leads").AssertDontSee("Others")
	c.root.Get("/admin/events").AssertOK().AssertSee("Leads").AssertSee("Works").AssertSee("Others")

	path := "/admin/events/" + id(others.ID)
	c.lead.Get(path).AssertNotFound()
	c.lead.Get(path + "/edit").AssertNotFound()
	c.lead.Put(path, eventForm(nil)).AssertNotFound()
	c.lead.Delete(path).AssertNotFound()
	c.lead.Post("/admin/events/selected", url.Values{"_method": {"DELETE"}, "ids[]": {id(others.ID)}})
	c.root.AssertDatabaseCount("events", 3)
	if export := c.lead.Get("/admin/events?_export=all").AssertOK().Body; strings.Contains(export, "Others") {
		t.Errorf("the export has %s", export)
	}

	// Nobody gives a row to an account they don't reach.
	c.lead.From("/admin/events/"+id(mine.ID)+"/edit").Put("/admin/events/"+id(mine.ID), eventForm(map[string]string{"limit": id(c.ids["other"])})).AssertSee("to yourself or to the users below you")
	c.lead.Put("/admin/events/"+id(mine.ID), eventForm(map[string]string{"name": "Given", "limit": id(c.ids["worker"])})).AssertRedirect("/admin/events")
	c.worker.Get("/admin/events").AssertOK().AssertSee("Given")
}

func TestAdminsManageOnlyThoseBelow(t *testing.T) {
	c := openCompany(t, "on")
	leads, workers := id(find[admin.Role](t, c.root, "slug", "leads").ID), id(find[admin.Role](t, c.root, "slug", "workers").ID)
	administrator := id(find[admin.Role](t, c.root, "slug", "administrator").ID)

	c.lead.Get("/admin/auth/users").AssertOK().AssertSee("WORKER").AssertDontSee("OTHER").AssertDontSeeHTML(`data-manual="hierarchy"`)
	c.root.Get("/admin/auth/users").AssertOK().AssertSeeHTML(`data-manual="hierarchy"`).AssertSee("User tree")
	for _, username := range []string{"root", "other"} {
		c.lead.Put(c.user(username), account(username, url.Values{"name": {"Hacked"}}))
		c.lead.Delete(c.user(username))
	}
	c.root.AssertDatabaseCount("admin_users", 4)
	if name := find[admin.User](t, c.root, "username", "other").Name; name != "OTHER" {
		t.Errorf("name = %q", name)
	}

	c.lead.From(c.user("worker")+"/edit").Put(c.user("worker"), account("worker", url.Values{"roles[]": {administrator}})).AssertInvalid("roles")
	c.lead.From(c.user("worker")+"/edit").Put(c.user("worker"), account("worker", url.Values{"roles[]": {workers}, "parent_id": {id(c.ids["other"])}})).AssertInvalid("parent_id")
	c.lead.Post("/admin/auth/users", account("fresh", url.Values{"roles[]": {workers, leads}})).AssertRedirect("/admin/auth/users")
	if fresh := find[admin.User](t, c.root, "username", "fresh"); fresh.ParentID == nil || *fresh.ParentID != c.ids["lead"] {
		t.Errorf("parent = %v", fresh.ParentID)
	}
	c.lead.From("/admin/auth/users/create").Post("/admin/auth/users", account("sly", url.Values{"parent_id": {id(c.ids["root"])}})).AssertInvalid("parent_id")

	// Roles: only those below the own level.
	c.lead.From("/admin/auth/roles/create").Post("/admin/auth/roles", url.Values{"slug": {"boss"}, "name": {"Boss"}, "level": {"50"}}).AssertInvalid("level")
	c.lead.Put("/admin/auth/roles/"+leads, url.Values{"slug": {"leads"}, "name": {"Leads"}, "level": {"99"}})
	if role := find[admin.Role](t, c.root, "slug", "leads"); role.Level != 50 {
		t.Errorf("level = %d", role.Level)
	}
	c.root.From("/admin/auth/roles/create").Post("/admin/auth/roles", url.Values{"slug": {"boss"}, "name": {"Boss"}, "level": {"1000001"}}).AssertInvalid("level")

	// Nobody can be above themselves.
	c.root.From(c.user("lead")+"/edit").Put(c.user("lead"), account("lead", url.Values{"parent_id": {id(c.ids["worker"])}})).AssertInvalid("parent_id")

	// The accounts below a deleted one move up, and come back with it.
	c.root.Delete(c.user("lead")).AssertRedirect("/admin/auth/users")
	if worker := find[admin.User](t, c.root, "username", "worker"); worker.ParentID == nil || *worker.ParentID != c.ids["root"] {
		t.Errorf("parent = %v", worker.ParentID)
	}
	undone(t, c.root, lastChange(t, c.root, "deleted", "admin_users"), "batch")
	if worker := find[admin.User](t, c.root, "username", "worker"); worker.ParentID == nil || *worker.ParentID != c.ids["lead"] {
		t.Errorf("parent = %v", worker.ParentID)
	}
}

func TestTheHierarchySwitches(t *testing.T) {
	c := openCompany(t, "off")
	const path = "/admin/auth/users/hierarchy"
	c.lead.Put(path, url.Values{"enable": {"1"}, "permissions": {"1"}, "rows": {"1"}, "users": {"1"}}).AssertForbidden()
	c.root.From("/admin/auth/users").Put(path, url.Values{"enable": {"2"}}).AssertInvalid("enable", "rows")
	c.root.Put(path, url.Values{"enable": {"1"}, "permissions": {"0"}, "rows": {"1"}, "users": {"1"}}).AssertRedirect("/admin/auth/users")
	if got := settingOf(t, c.root, "hierarchy.enable") + settingOf(t, c.root, "hierarchy.permissions"); got != "10" {
		t.Errorf("settings = %q", got)
	}
	c.lead.Get("/admin/auth/logs").AssertForbidden()
	c.lead.Get("/admin/auth/users").AssertOK().AssertDontSee("OTHER")

	c.root.Command("admin:hierarchy --permissions=on").AssertSuccessful().AssertOutputContains("Top user")
	c.lead.Get("/admin/auth/logs").AssertOK()
	c.root.Command("admin:hierarchy --rows=maybe").AssertFailed()
	c.root.Command("admin:hierarchy --disable").AssertSuccessful()
	c.lead.Get("/admin/auth/logs").AssertForbidden()
	c.lead.Get("/admin/auth/users").AssertOK().AssertSee("OTHER")
}

func TestOnlyANewPanelStartsWithTheHierarchy(t *testing.T) {
	fresh := newPanel(t, nil)
	fresh.Command("admin:install").AssertSuccessful()
	if got := settingOf(t, fresh, "hierarchy.enable"); got != "1" {
		t.Errorf("hierarchy.enable = %q", got)
	}
}

func TestAnOldPanelKeepsTheHierarchyOff(t *testing.T) {
	old := newPanel(t, nil)
	createAdministrator(t, old)
	if count, err := model.Query[admin.Setting]().WhereEq("key", "hierarchy.enable").Count(old.Context()); err != nil || count != 0 {
		t.Errorf("count = %d, err = %v", count, err)
	}
}
