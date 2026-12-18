package admin_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

// Rename is the input of an action's form.
type Rename struct {
	Title  string
	Suffix bool
}

func actionTalks() *admin.ResourceOf[Talk] {
	return admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID").Sortable()
		g.Column("Title")
		g.Column("Status")
		admin.RowAction(g, admin.Action[Talk, admin.NoInput]{
			Key: "publish", Title: "Publish", Icon: "icon-upload", Confirm: "Publish this talk?",
			Handle: func(ctx context.Context, talks []Talk, _ admin.NoInput) (string, error) {
				if talks[0].Status == "gone" {
					return "", admin.Refuse("A gone talk can't be published.")
				}
				return talks[0].Title + " is live.", model.Update(ctx, &talks[0], db.Values{"status": "live"})
			},
		})
		admin.RowAction(g, admin.Action[Talk, Rename]{
			Key: "rename", Title: "Rename",
			Form: func(f *admin.Form[Rename]) {
				f.Text("Title").Rules()
				f.Switch("Suffix")
			},
			Handle: func(ctx context.Context, talks []Talk, in Rename) (string, error) {
				title := in.Title
				if in.Suffix {
					title += "!"
				}
				return "Renamed.", model.Update(ctx, &talks[0], db.Values{"title": title})
			},
		})
		admin.BatchAction(g, admin.Action[Talk, admin.NoInput]{
			Key: "archive", Title: "Archive", Danger: true,
			Handle: func(ctx context.Context, talks []Talk, _ admin.NoInput) (string, error) {
				for i := range talks {
					if err := model.Update(ctx, &talks[i], db.Values{"status": "gone"}); err != nil {
						return "", err
					}
				}
				return fmt.Sprintf("%d archived.", len(talks)), nil
			},
		})
		admin.GridAction(g, admin.Action[Talk, admin.NoInput]{
			Key: "recount", Title: "Recount",
			Handle: func(ctx context.Context, talks []Talk, _ admin.NoInput) (string, error) {
				n, err := model.Query[Talk]().Count(ctx)
				return fmt.Sprintf("%d talks, %d rows given.", n, len(talks)), err
			},
		})
		g.BatchEdit()
	})
}

func TestActionsRunOnTheirRows(t *testing.T) {
	client := talksPanel(t, actionTalks(), nil)
	beta := find[Talk](t, client, "title", "Beta 50%")
	gone := find[Talk](t, client, "title", formula)
	alpha := find[Talk](t, client, "title", "Alpha")

	client.Get("/admin/talks").AssertOK().
		AssertSeeHTML(`<button type="submit" form="action-publish" name="ids[]" value="` + id(beta.ID) + `" class="glass-btn glass-btn-secondary glass-btn-xs" title="Publish"><i class="icon-upload"></i>`).
		AssertSeeHTML(`data-grid-confirm="Publish this talk?"`).
		AssertSeeHTML(`<button type="button" form="action-rename" name="ids[]" value="` + id(beta.ID) + `" data-grid-action-open`).
		AssertSeeHTML(`<input type="text" id="title" name="title"`).
		AssertSeeHTML(`data-grid-action-run="archive"`).
		AssertSeeHTML(`<button type="submit" form="action-recount" class="glass-btn glass-btn-secondary text-sm"><i class="icon-bolt"></i> Recount</button>`).
		AssertSeeHTML(`data-grid-batch-edit="`)

	client.From("/admin/talks?_sort=id").Post("/admin/talks/actions/publish", url.Values{"ids[]": {id(beta.ID)}}).
		AssertRedirect("/admin/talks?_sort=id").AssertSessionHas("toast", "Beta 50% is live.")
	client.AssertDatabaseHas("talks", db.Values{"id": beta.ID, "status": "live"})

	client.From("/admin/talks").Post("/admin/talks/actions/publish", url.Values{"ids[]": {id(gone.ID)}}).AssertInvalid("ids")
	client.From("/admin/talks").Post("/admin/talks/actions/publish", url.Values{"ids[]": {id(gone.ID), id(beta.ID)}}).AssertInvalid("ids")
	client.From("/admin/talks").Post("/admin/talks/actions/publish", url.Values{}).AssertInvalid("ids")
	client.From("/admin/talks").Post("/admin/talks/actions/nothing", url.Values{"ids[]": {id(beta.ID)}}).AssertNotFound()

	client.From("/admin/talks").Post("/admin/talks/actions/rename", url.Values{"ids[]": {id(alpha.ID)}, "_action": {"rename"}, "title": {""}}).
		AssertInvalid("title").
		AssertSeeHTML(`data-grid-action-reopen`).
		AssertSeeHTML(`<input type="hidden" name="ids[]" value="` + id(alpha.ID) + `">`).
		AssertSee("The title field is required.")
	client.Get("/admin/talks").AssertDontSeeHTML(`data-grid-action-reopen`)
	client.From("/admin/talks").Post("/admin/talks/actions/rename", url.Values{"ids[]": {id(alpha.ID)}, "title": {"Omega"}, "suffix": {"0", "1"}}).AssertRedirect("/admin/talks")
	client.AssertDatabaseHas("talks", db.Values{"id": alpha.ID, "title": "Omega!"})

	client.From("/admin/talks").Post("/admin/talks/actions/archive", url.Values{"ids[]": {id(alpha.ID), id(beta.ID)}}).
		AssertSessionHas("toast", "2 archived.")
	client.AssertDatabaseHas("talks", db.Values{"id": beta.ID, "status": "gone"})
	client.From("/admin/talks").Post("/admin/talks/actions/recount", url.Values{"ids[]": {id(alpha.ID)}}).
		AssertSessionHas("toast", "4 talks, 0 rows given.")
}

func TestActionsNeedTheirPermission(t *testing.T) {
	root := talksPanel(t, actionTalks(), nil)
	reader := editorOf(t, root, "", "GET:/talks")
	beta := find[Talk](t, root, "title", "Beta 50%")

	reader.Get("/admin/talks").AssertOK().AssertDontSeeHTML(`action-publish`).AssertDontSeeHTML(`data-grid-batch-edit`)
	reader.Post("/admin/talks/actions/publish", url.Values{"ids[]": {id(beta.ID)}}).AssertForbidden()
	root.AssertDatabaseHas("talks", db.Values{"id": beta.ID, "status": "draft"})
}

func TestBatchEditOpensTheNextRow(t *testing.T) {
	client := talksPanel(t, actionTalks(), nil)
	alpha, beta := find[Talk](t, client, "title", "Alpha"), find[Talk](t, client, "title", "Beta 50%")
	next := find[Talk](t, client, "title", "beta_2")

	edit := "/admin/talks/" + id(alpha.ID) + "/edit?ids[]=" + id(beta.ID) + "&ids[]=" + id(next.ID)
	client.Get(edit).AssertOK().
		AssertSeeHTML(`<input type="hidden" name="_queue[]" value="` + id(beta.ID) + `">`).
		AssertSeeHTML(`<input type="hidden" name="_queue[]" value="` + id(next.ID) + `">`)
	form := func(title string, queue ...string) url.Values {
		return url.Values{"title": {title}, "status": {"live"}, "rank": {"1"}, "price": {"1"}, "public": {"0"}, "starts_at": {"2026-12-24T10:00"}, "_queue[]": queue}
	}
	client.From(edit).Put("/admin/talks/"+id(alpha.ID), form("A", id(beta.ID), id(next.ID))).
		AssertRedirect("/admin/talks/" + id(beta.ID) + "/edit?ids%5B%5D=" + id(next.ID))
	client.Put("/admin/talks/"+id(beta.ID), form("B", id(next.ID))).AssertRedirect("/admin/talks/" + id(next.ID) + "/edit")
	client.Put("/admin/talks/"+id(next.ID), form("C")).AssertRedirect("/admin/talks")
	client.Get("/admin/talks/" + id(alpha.ID) + "/edit?ids[]=x'").AssertOK().AssertDontSeeHTML(`_queue`)
	if got := strings.Join([]string{find[Talk](t, client, "id", id(alpha.ID)).Title, find[Talk](t, client, "id", id(next.ID)).Title}, ""); got != "AC" {
		t.Errorf("the titles are %q", got)
	}
}

func TestQuickCreateAddsARowFromTheList(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("Title")
		g.QuickCreate("Title", "Rank", "Price", "StartsAt")
	}).Form(func(f *admin.Form[Talk]) {
		f.Text("Title")
		f.Select("Status").Options(admin.Choice("live", "Live"), admin.Choice("draft", "Draft")).Default("draft")
		f.Number("Rank")
		f.Number("Price")
		f.Datetime("StartsAt")
		f.Switch("Public")
	}), nil)

	client.Get("/admin/talks").AssertOK().
		AssertSeeHTML(`<form id="grid-quick-create" method="POST" action="http://example.com/admin/talks" class="mt-2 flex flex-wrap items-start gap-3 hidden">`).
		AssertSeeHTML(`name="title"`).
		AssertDontSeeHTML(`name="public"`).
		AssertDontSeeHTML(`name="status"`)
	client.From("/admin/talks").Post("/admin/talks", url.Values{"_quick": {"1"}, "title": {""}, "rank": {"1"}, "price": {"2"}, "starts_at": {"2026-12-24T10:00"}}).
		AssertInvalid("title").
		AssertSeeHTML(`<form id="grid-quick-create" method="POST" action="http://example.com/admin/talks" class="mt-2 flex flex-wrap items-start gap-3">`)
	// A field the row leaves out gets its default, and the row can't set it.
	client.From("/admin/talks").Post("/admin/talks", url.Values{"_quick": {"1"}, "title": {"Quick"}, "status": {"live"}, "rank": {"1"}, "price": {"2"}, "starts_at": {"2026-12-24T10:00"}}).
		AssertRedirect("/admin/talks")
	client.AssertDatabaseHas("talks", db.Values{"title": "Quick", "status": "draft", "public": false})
}
