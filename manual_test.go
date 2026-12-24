package admin_test

import (
	"net/url"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	admin "github.com/super-admin-org/super-admin-go"
)

func TestPagesShowTheirManualInEnglish(t *testing.T) {
	client := newPanel(t, nil, laraveltest.Env(map[string]string{"ADMIN_MANUAL_PROJECT": "show"}))
	createAdministrator(t, client)
	logIn(client, "root")

	client.Get("/admin").AssertOK().
		AssertSeeHTML(`id="page-manual"`).AssertSeeHTML(`data-manual-open`).
		AssertSee("How to use this page").AssertSee("The dashboard is the first page after login.").
		AssertSeeHTML(`href="https://super-admin.org/go/manual/dashboard"`).
		AssertSeeHTML(`href="/admin/auth/panel" class="manual-settings"`).
		AssertDontSee("এই পেজটি কীভাবে ব্যবহার করবেন")

	// A role needs permissions, and the manual links to them.
	client.Get("/admin/auth/roles").AssertOK().
		AssertSee("Before you start").AssertSeeHTML(`<a href="/admin/auth/permissions">Permissions</a>`).
		AssertSee("A role is a set of permissions, so create the permissions first.")
	client.Get("/admin/auth/users/create").AssertOK().
		AssertSeeHTML(`<a href="/admin/auth/roles">Roles</a>`).AssertSeeHTML(`data-manual-step="#roles"`)

	// The application's resources get the manuals of lists, forms and detail pages.
	client.Get("/admin/events").AssertOK().
		AssertSee("This list shows the rows of Events.").AssertSeeHTML(`data-manual-step="[data-grid-create]"`).
		AssertSeeHTML(`href="https://super-admin.org/go/manual/lists"`)
	client.Get("/admin/events/create").AssertOK().
		AssertSee("Add a row to Events, or change one.").AssertSeeHTML(`href="https://super-admin.org/go/manual/forms"`)
	client.Post("/admin/events", eventForm(nil))
	event := find[Event](t, client, "name", "Launch")
	client.Get("/admin/events/" + id(event.ID)).AssertOK().
		AssertSee("This page shows one row of Events in full.").AssertSeeHTML(`data-manual="edit"`)

	client.NewBrowser().Get("/admin/auth/login").AssertOK().
		AssertSee("Log in with the account an administrator gave you.").AssertSeeHTML(`data-manual="login"`).
		AssertDontSeeHTML(`class="manual-settings"`)
}

func TestThePanelSettingsChooseTheManualsLanguage(t *testing.T) {
	client := signedInPanel(t)
	const path = "/admin/auth/panel"
	client.Get(path).AssertOK().AssertSee("Default (show)").AssertSee("Default (english)").
		AssertSeeHTML(`name="manual_hidden[]" value="auth/roles"`).AssertSee("Events: list")

	client.Put(path, url.Values{"manual_language": {"bangla"}}).AssertRedirect(path)
	client.Get("/admin/auth/roles").AssertOK().
		AssertSee("শুরু করার আগে").AssertSee("রোল হলো পারমিশনের সেট, তাই আগে পারমিশন তৈরি করুন।").
		AssertSeeHTML(`href="https://super-admin.org/bn/go/manual/roles"`).
		AssertDontSee("Before you start").AssertDontSeeHTML(`href="https://super-admin.org/go/manual/roles"`)

	client.Put(path, url.Values{"manual_language": {"both"}}).AssertRedirect(path)
	client.Get("/admin/auth/roles").AssertOK().
		AssertSee("Before you start").AssertSee("শুরু করার আগে").
		AssertSeeHTML(`href="https://super-admin.org/go/manual/roles"`).AssertSeeHTML(`href="https://super-admin.org/bn/go/manual/roles"`)

	client.From(path).Put(path, url.Values{"manual_language": {"french"}}).AssertRedirectBackWithErrors("manual_language")
	client.From(path).Put(path, url.Values{"manual": {"maybe"}}).AssertRedirectBackWithErrors("manual")
}

func TestThePanelSettingsHideTheManuals(t *testing.T) {
	client := signedInPanel(t)
	const path = "/admin/auth/panel"

	client.Put(path, url.Values{"manual": {"hide"}}).AssertRedirect(path)
	client.Get("/admin").AssertOK().AssertDontSeeHTML(`id="page-manual"`).AssertDontSeeHTML(`data-manual-open`)
	client.NewBrowser().Get("/admin/auth/login").AssertOK().AssertDontSeeHTML(`id="page-manual"`)

	// One page can hide its manual, and an unknown page is left out.
	client.Put(path, url.Values{"manual": {"show"}, "manual_hidden[]": {"auth/roles", "nowhere", "events/form", "auth/roles"}}).AssertRedirect(path)
	if got := settingOf(t, client, "manual_hidden"); got != "auth/roles,events/form" {
		t.Errorf("manual_hidden = %q", got)
	}
	client.Get("/admin/auth/roles").AssertOK().AssertDontSeeHTML(`id="page-manual"`)
	client.Get("/admin/events/create").AssertOK().AssertDontSeeHTML(`id="page-manual"`)
	client.Get("/admin/auth/users").AssertOK().AssertSeeHTML(`id="page-manual"`)
	client.Get(path).AssertOK().AssertSeeHTML(`value="auth/roles" checked`)

	client.Put(path, url.Values{}).AssertRedirect(path)
	client.Get("/admin/auth/roles").AssertOK().AssertSeeHTML(`id="page-manual"`)
}

func TestTheEnvironmentChoosesTheManualsDefault(t *testing.T) {
	hidden := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New()}}, laraveltest.Env(map[string]string{"ADMIN_MANUAL": "hide"}))
	hidden.Get("/admin/auth/login").AssertOK().AssertDontSeeHTML(`id="page-manual"`)

	both := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New()}}, laraveltest.Env(map[string]string{"ADMIN_MANUAL_LANGUAGE": "both"}))
	both.Get("/admin/auth/login").AssertOK().AssertSee("How to use this page").AssertSee("এই পেজটি কীভাবে ব্যবহার করবেন")

	for name, value := range map[string]string{"ADMIN_MANUAL": "off", "ADMIN_MANUAL_LANGUAGE": "bn"} {
		if err := startError(t, map[string]string{name: value}, admin.New()); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: err = %v", name, value, err)
		}
	}
	if err := startError(t, nil, admin.New().Manual("/events", admin.Manual{})); err == nil || !strings.Contains(err.Error(), "without a slash") {
		t.Errorf("err = %v", err)
	}
}

func TestTheApplicationWritesItsOwnManual(t *testing.T) {
	panel := admin.New(admin.NewResource[Event]("events", "Events")).Manual("events", admin.Manual{
		Title:   "Our events",
		English: "Every event of the club <b>.",
		Bangla:  "ক্লাবের সব ইভেন্ট।",
		Steps:   []admin.ManualStep{{Target: "#nowhere", English: "A step."}, {English: "Ask Sara."}},
		Needs:   []admin.ManualNeed{{Page: "auth/users", English: "Somebody runs it."}},
		Docs:    "https://example.com/events",
	})
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{panel}}, laraveltest.Env(map[string]string{"ADMIN_MANUAL_PROJECT": "show"}))
	createAdministrator(t, client)
	logIn(client, "root")

	client.Get("/admin/events").AssertOK().
		AssertSee("Every event of the club <b>.").AssertSeeHTML(`data-manual-step="#nowhere"`).AssertSee("Ask Sara.").
		AssertSeeHTML(`<a href="/admin/auth/users">Users</a>`).AssertSeeHTML(`href="https://example.com/events"`).
		AssertDontSee("This list shows the rows of Events.")
	// The other pages of the resource keep the generic manuals.
	client.Get("/admin/events/create").AssertOK().AssertSee("Add a row to Events, or change one.")
	client.Get("/admin/auth/panel").AssertOK().AssertSee("Our events")
}

func TestTheTwoGroupsOfManualsHaveTheirOwnSwitch(t *testing.T) {
	client := signedInPanel(t)
	const path = "/admin/auth/panel"

	// The application's pages have no manual until the owner wants one.
	client.Get("/admin/events").AssertOK().AssertDontSeeHTML(`id="page-manual"`)
	client.Get("/admin/auth/users").AssertOK().AssertSeeHTML(`id="page-manual"`)
	client.Get("/admin").AssertOK().AssertSeeHTML(`id="page-manual"`)

	client.Put(path, url.Values{"manual_super_admin": {"hide"}, "manual_project": {"show"}}).AssertRedirect(path)
	if own, project := settingOf(t, client, "manual_super_admin"), settingOf(t, client, "manual_project"); own != "0" || project != "1" {
		t.Errorf("the settings are %q and %q", own, project)
	}
	client.Get("/admin/events").AssertOK().AssertSeeHTML(`id="page-manual"`)
	client.Get("/admin/auth/users").AssertOK().AssertDontSeeHTML(`id="page-manual"`)
	client.From(path).Put(path, url.Values{"manual_project": {"maybe"}}).AssertRedirectBackWithErrors("manual_project")

	client.Command("admin:manual --super-admin=show --project=hide").AssertSuccessful()
	client.Get("/admin/events").AssertOK().AssertDontSeeHTML(`id="page-manual"`)
	client.Get("/admin/auth/users").AssertOK().AssertSeeHTML(`id="page-manual"`)
	client.Command("admin:manual --project=on").AssertFailed()
}

func TestTheManualLinksOnlyToPagesTheAdminMayOpen(t *testing.T) {
	_, editor := editorPanel(t, "", "/auth/roles*")

	editor.Get("/admin/auth/roles").AssertOK().
		AssertSee("Before you start").AssertSeeHTML(`<strong>Permissions</strong>`).
		AssertDontSeeHTML(`<a href="/admin/auth/permissions">`).AssertDontSeeHTML(`class="manual-settings"`)
}

func TestTheFooterAndTheLoginLinkToTheWebsite(t *testing.T) {
	client := signedInPanel(t)
	client.Get("/admin").AssertOK().AssertSeeHTML(`<a href="https://super-admin.org/" target="_blank" rel="noopener"`)
	client.NewBrowser().Get("/admin/auth/login").AssertOK().AssertSeeHTML(`Powered by <a href="https://super-admin.org/"`)

	classic := newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New()}}, laraveltest.Env(map[string]string{"ADMIN_TEMPLATE": "bootstrap-classic"}))
	classic.Get("/admin/auth/login").AssertOK().
		AssertSeeHTML(`Powered by <a href="https://super-admin.org/"`).AssertSeeHTML(`id="page-manual"`)
}
