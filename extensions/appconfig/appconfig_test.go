package appconfig_test

import (
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/extensions/appconfig"
	"github.com/super-admin-org/super-admin-go/internal/paneltest"
)

const path = "/admin/config"

func open(t *testing.T) *laraveltest.Client {
	t.Helper()

	return paneltest.New(t, laravel.Options{}, nil, appconfig.New())
}

func store(client *laraveltest.Client, name, value string) {
	client.From(path+"/create").Post(path, url.Values{"name": {name}, "value": {value}, "description": {""}}).AssertRedirect(path)
}

func idOf(t *testing.T, client *laraveltest.Client, name string) int64 {
	t.Helper()

	setting, err := model.Query[appconfig.Setting]().Where("name", "=", name).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return setting.ID
}

func TestTheApplicationReadsTheSettings(t *testing.T) {
	client := open(t)
	get := func(want, name string, fallback ...string) {
		t.Helper()
		if got, err := appconfig.Get(client.Context(), name, fallback...); err != nil || got != want {
			t.Errorf("Get(%q, %q) = %q, %v; want %q", name, fallback, got, err, want)
		}
	}

	get("", "site.title")
	get("My site", "site.title", "My site")
	store(client, "site.title", "Shop <1>")
	store(client, "site.motto", "")
	get("Shop <1>", "site.title", "My site")
	get("", "site.motto", "A motto")

	all, err := appconfig.All(client.Context())
	if want := map[string]string{"site.title": "Shop <1>", "site.motto": ""}; err != nil || !reflect.DeepEqual(all, want) {
		t.Errorf("All() = %v, %v; want %v", all, err, want)
	}

	client.Get(path).AssertOK().AssertSee("Shop <1>").AssertSeeHTML(`data-cell-copy="appconfig.Get(ctx, &#34;site.title&#34;)"`).
		AssertSeeHTML(`data-sa-target="#grid-filter"`).AssertSeeHTML(`data-manual="row-actions"`) // The manual points at these.
	client.Get(path + "/create").AssertSeeHTML(`name="name"`).AssertSeeHTML(`name="value"`).AssertSeeHTML(`name="description"`).AssertSeeHTML(`data-manual="save"`)
	client.Get("/admin/auth/extensions").AssertSee("Menu items: 1")
	client.From(path+"/create").Post(path, url.Values{"name": {"site.title"}}).AssertInvalid("name")
	client.From(path+"/create").Post(path, url.Values{"name": {""}}).AssertInvalid("name")
}

func TestSecretsShowOnlyInTheForm(t *testing.T) {
	client := open(t)
	store(client, "mail.password", "hunter22")
	id := idOf(t, client, "mail.password")
	page := fmt.Sprintf("%s/%d", path, id)

	client.Get(path).AssertOK().AssertSee("mail.password").AssertDontSee("hunter22")
	client.Get(path + "/export").AssertDontSee("hunter22")
	client.Get(page).AssertOK().AssertDontSee("hunter22")
	client.Get(page + "/edit").AssertOK().AssertSee("hunter22")
	client.From(page+"/edit").Put(page, url.Values{"name": {"mail.password"}, "value": {"hunter33"}, "description": {""}}).AssertRedirect(path)
	if got, err := appconfig.Get(client.Context(), "mail.password"); err != nil || got != "hunter33" {
		t.Errorf("the value is %q, %v", got, err)
	}

	changes, err := model.Query[admin.ChangeRecord]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	entries, err := model.Query[admin.OperationLog]().Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	var kept strings.Builder
	for _, change := range changes {
		for _, values := range []*string{change.OldValues, change.NewValues} {
			if values != nil {
				kept.WriteString(*values)
			}
		}
	}
	if len(changes) < 2 || strings.Contains(kept.String(), "hunter") {
		t.Errorf("the history has %d changes: %s", len(changes), kept.String())
	}
	if len(entries) == 0 || strings.Contains(fmt.Sprintf("%+v", entries), "hunter") {
		t.Errorf("the log has %d entries, or a secret", len(entries))
	}
}

func TestThePageNeedsItsPermission(t *testing.T) {
	client := open(t)

	paneltest.Editor(t, client, "/posts*").Get(path).AssertForbidden()
}

func TestAnAdminWithThePermissionOpensThePage(t *testing.T) {
	client := open(t)

	editor := paneltest.Editor(t, client, "/config\r\n/config/*")
	editor.Get(path).AssertOK()
	editor.Get(path + "/create").AssertOK()
}
