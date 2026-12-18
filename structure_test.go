package admin_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	admin "github.com/super-admin-org/super-admin-go"
)

// Member has fields for tabs, rows, conditions, locked inputs and hooks.
type Member struct {
	ID        int64
	Name      string
	Slug      string
	Kind      string
	Company   string
	Vip       bool
	Perk      string
	Code      string
	Note      string
	City      string
	Street    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func createMembersTable(ctx context.Context) error {
	return schema.Create(ctx, "members", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("slug")
		table.String("kind")
		table.String("company")
		table.Boolean("vip")
		table.String("perk")
		table.String("code")
		table.String("note")
		table.String("city")
		table.String("street")
		table.Timestamps()
	})
}

func memberForm(f *admin.Form[Member]) {
	f.Tab("Profile", func(f *admin.Form[Member]) {
		f.Text("Name")
		f.Radio("Kind").Options(admin.Choice("person", "Person"), admin.Choice("company", "Company")).Default("person").
			When("company", func(f *admin.Form[Member]) {
				f.Text("Company")
			})
		f.Switch("Vip").When(true, func(f *admin.Form[Member]) {
			f.Text("Perk")
		})
		f.Text("Code").Readonly().Default("M-100")
		f.Text("Note").Disable()
	})
	f.Tab("Address", func(f *admin.Form[Member]) {
		f.Row(func(f *admin.Form[Member]) {
			f.Text("City")
			f.Text("Street")
		})
	})
}

// calls records what the hooks of the members resource saw.
type calls struct {
	saved   []string
	deleted []string
}

type members struct {
	*laraveltest.Client
	calls *calls
}

func openMembers(t *testing.T) *members {
	t.Helper()

	m := &members{calls: &calls{}}
	res := admin.NewResource[Member]("members", "Members").Form(memberForm).
		Saving(func(_ context.Context, member *Member, _ bool) error {
			if member.Name == "Nobody" {
				return admin.Refuse("Nobody can't be a member.")
			}
			member.Slug = strings.ToLower(strings.ReplaceAll(member.Name, " ", "-"))

			return nil
		}).
		Saved(func(_ context.Context, member *Member, creating bool) error {
			if member.ID == 0 {
				t.Error("a saved member has no ID")
			}
			what := "updated "
			if creating {
				what = "created "
			}
			m.calls.saved = append(m.calls.saved, what+member.Slug)

			return nil
		}).
		Deleting(func(_ context.Context, member *Member) error {
			if member.Name == "Keep" {
				return admin.Refuse("Keep stays.")
			}

			return nil
		}).
		Deleted(func(_ context.Context, member *Member) error {
			m.calls.deleted = append(m.calls.deleted, member.Name)

			return nil
		})
	m.Client = newPanelWith(t, laravel.Options{Packages: []laravel.Package{admin.New(res)}})
	createAdministrator(t, m.Client)
	logIn(m.Client, "root").AssertRedirect("/admin")

	return m
}

func (m *members) form(changes url.Values) url.Values {
	form := url.Values{"name": {"Ada Lovelace"}, "kind": {"person"}, "city": {"London"}, "street": {"Marylebone"}}
	for name, values := range changes {
		if values == nil {
			delete(form, name)
		} else {
			form[name] = values
		}
	}

	return form
}

func (m *members) member(t *testing.T, name string) Member {
	t.Helper()

	member, err := model.Query[Member]().Where("name", "=", name).First(m.Context())
	if err != nil {
		t.Fatal(err)
	}

	return member
}

func TestHooksRunAroundSaving(t *testing.T) {
	m := openMembers(t)

	m.From("/admin/members/create").Post("/admin/members", m.form(nil)).AssertRedirect("/admin/members")
	ada := m.member(t, "Ada Lovelace")
	if ada.Slug != "ada-lovelace" {
		t.Errorf("slug = %q", ada.Slug)
	}

	// A hook may write a column that the form doesn't have.
	page := "/admin/members/" + id(ada.ID)
	m.From(page+"/edit").Put(page, m.form(url.Values{"name": {"Ada King"}})).AssertRedirect("/admin/members")
	if got := m.member(t, "Ada King"); got.Slug != "ada-king" {
		t.Errorf("slug after an edit = %q", got.Slug)
	}
	if got := strings.Join(m.calls.saved, ", "); got != "created ada-lovelace, updated ada-king" {
		t.Errorf("saved = %s", got)
	}

	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {"Nobody"}})).
		AssertRedirectBackWithErrors("_form").AssertSee("Nobody can&#39;t be a member.")
	m.From(page+"/edit").Put(page, m.form(url.Values{"name": {"Nobody"}})).AssertRedirectBackWithErrors("_form")
	m.AssertDatabaseCount("members", 1)
	if got := m.member(t, "Ada King"); got.Slug != "ada-king" {
		t.Errorf("slug after a refusal = %q", got.Slug)
	}
}

func TestHooksRunAroundDeleting(t *testing.T) {
	m := openMembers(t)
	for _, name := range []string{"Keep", "Gone", "Also gone"} {
		m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {name}})).AssertRedirect("/admin/members")
	}
	keep, gone, also := m.member(t, "Keep"), m.member(t, "Gone"), m.member(t, "Also gone")

	m.From("/admin/members/" + id(keep.ID)).Delete("/admin/members/" + id(keep.ID)).
		AssertRedirectBackWithErrors("ids").AssertSee("Keep stays.")
	// One refusal keeps every selected row.
	selected := func(ids ...string) url.Values { return url.Values{"_method": {"DELETE"}, "ids[]": ids} }
	m.From("/admin/members").Post("/admin/members/selected", selected(id(gone.ID), id(keep.ID))).
		AssertRedirectBackWithErrors("ids").AssertSee("Keep stays.")
	m.AssertDatabaseCount("members", 3)
	if len(m.calls.deleted) != 0 {
		t.Errorf("deleted = %q before a refusal", m.calls.deleted)
	}

	m.From("/admin/members").Post("/admin/members/selected", selected(id(gone.ID), id(also.ID))).AssertRedirect("/admin/members")
	m.AssertDatabaseCount("members", 1)
	if got := strings.Join(m.calls.deleted, ", "); got != "Gone, Also gone" && got != "Also gone, Gone" {
		t.Errorf("deleted = %s", got)
	}
}

func TestTheFormGoesWhereTheAdminChose(t *testing.T) {
	m := openMembers(t)

	create := func(name, after string) *Member {
		m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {name}, "_after": {after}}))
		member := m.member(t, name)

		return &member
	}
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {"A"}, "_after": {"view"}})).
		AssertRedirect("/admin/members/" + id(m.member(t, "A").ID))
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {"B"}, "_after": {"edit"}})).
		AssertRedirect("/admin/members/" + id(m.member(t, "B").ID) + "/edit")
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {"C"}, "_after": {"create"}})).
		AssertRedirect("/admin/members/create")
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {"D"}, "_after": {"elsewhere"}})).
		AssertRedirect("/admin/members")

	d := create("E", "")
	page := "/admin/members/" + id(d.ID)
	m.From(page+"/edit").Put(page, m.form(url.Values{"name": {"E"}, "_after": {"edit"}})).AssertRedirect(page + "/edit")

	// An error keeps the choice.
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"name": {""}, "_after": {"view"}})).
		AssertSeeHTML(`<input type="radio" name="_after" value="view" checked>`)
}

func TestLockedFieldsKeepTheirValues(t *testing.T) {
	m := openMembers(t)

	m.Get("/admin/members/create").AssertOK().
		AssertSeeHTML(`<fieldset disabled class="contents">`).
		AssertSeeHTML(`name="code" value="M-100"`)

	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"code": {"HACK"}, "note": {"HACK"}})).AssertRedirect("/admin/members")
	ada := m.member(t, "Ada Lovelace")
	if ada.Code != "M-100" || ada.Note != "" {
		t.Errorf("code = %q, note = %q", ada.Code, ada.Note)
	}

	page := "/admin/members/" + id(ada.ID)
	m.From(page+"/edit").Put(page, m.form(url.Values{"code": {"HACK"}, "note": {"HACK"}})).AssertRedirect("/admin/members")
	if got := m.member(t, "Ada Lovelace"); got.Code != "M-100" || got.Note != "" {
		t.Errorf("code = %q, note = %q after an edit", got.Code, got.Note)
	}
}

func TestTabsAndRowsShowTheirFields(t *testing.T) {
	m := openMembers(t)

	m.Get("/admin/members/create").AssertOK().
		AssertSeeHTML(`<div data-form-tabs>`).
		AssertSeeHTML(`<button type="button" role="tab" id="form-tab-0-tab" aria-controls="form-tab-0" aria-selected="true" class="form-tab">Profile</button>`).
		AssertSeeHTML(`<button type="button" role="tab" id="form-tab-10-tab" aria-controls="form-tab-10" aria-selected="false" tabindex="-1" class="form-tab">Address</button>`).
		AssertSeeHTML(`<div role="tabpanel" id="form-tab-10" aria-labelledby="form-tab-10-tab" class="space-y-4 pt-4" hidden>`).
		AssertSeeHTML(`<div class="grid grid-cols-1 gap-4 md:grid-cols-2">`).
		AssertSeeHTML(`<label for="city" class="text-sm font-medium text-gray-700">City`)

	// The page opens the tab with the error.
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"city": {""}})).
		AssertSee("The city field is required.").
		AssertSeeHTML(`aria-controls="form-tab-0" aria-selected="false"`).
		AssertSeeHTML(`aria-controls="form-tab-10" aria-selected="true"`)
}

func TestWhenFieldsCountOnlyWithTheirValue(t *testing.T) {
	m := openMembers(t)

	m.Get("/admin/members/create").AssertOK().
		AssertSeeHTML(`<div class="space-y-4" data-when="kind" data-when-value="company" hidden>`).
		AssertSeeHTML(`<div class="space-y-4" data-when="vip" data-when-value="1" hidden>`)

	// A person needs no company, and the company isn't written.
	m.From("/admin/members/create").Post("/admin/members", m.form(url.Values{"company": {"Ignored"}})).AssertRedirect("/admin/members")
	ada := m.member(t, "Ada Lovelace")
	if ada.Company != "" || ada.Perk != "" {
		t.Errorf("company = %q, perk = %q", ada.Company, ada.Perk)
	}

	page := "/admin/members/" + id(ada.ID)
	m.From(page+"/edit").Put(page, m.form(url.Values{"kind": {"company"}})).
		AssertRedirectBackWithErrors("company").
		AssertSeeHTML(`<div class="space-y-4" data-when="kind" data-when-value="company">`)
	m.From(page+"/edit").Put(page, m.form(url.Values{"vip": {"1"}})).AssertRedirectBackWithErrors("perk")
	m.From(page+"/edit").Put(page, m.form(url.Values{"kind": {"company"}, "company": {"Analytical"}, "vip": {"1"}, "perk": {"Tea"}})).
		AssertRedirect("/admin/members")
	if got := m.member(t, "Ada Lovelace"); got.Company != "Analytical" || got.Perk != "Tea" || !got.Vip {
		t.Errorf("member = %+v", got)
	}

	// Back to a person, the row keeps what the company held.
	m.From(page+"/edit").Put(page, m.form(url.Values{"company": {""}})).AssertRedirect("/admin/members")
	if got := m.member(t, "Ada Lovelace"); got.Kind != "person" || got.Company != "Analytical" || got.Vip {
		t.Errorf("member = %+v", got)
	}
	m.Get(page + "/edit").AssertSeeHTML(`<div class="space-y-4" data-when="kind" data-when-value="company" hidden>`)
}
