package admin_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"go.laravel.com/laraveltest"
	"go.laravel.com/validation/rule"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

// editedTalks lets the admin change talks in the list. Its Saving hook marks
// what it saves, so the tests see that the hooks run.
func editedTalks() *admin.ResourceOf[Talk] {
	res := admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID").Sortable()
		g.Column("Title").Editable()
		g.Column("Status").Select().Label(map[string]string{"live": "success"})
		g.Column("Rank").Radio(admin.Choice(1, "First"), admin.Choice(2, "Second"), admin.Choice(3, "Third"))
		g.Column("Price").Textarea()
		g.Column("Public").Switch()
		g.SwitchGroup("Flags", "Public")
	}).Form(func(f *admin.Form[Talk]) {
		f.Text("Title").Rules(rule.Max(20))
		f.Select("Status").Options(admin.Choice("live", "Live"), admin.Choice("draft", "Draft"), admin.Choice("gone", "Gone"))
		f.Number("Rank").Range(1, 3)
		f.Number("Price")
		f.Switch("Public")
	})

	return res.Saving(func(_ context.Context, talk *Talk, creating bool) error {
		if !creating && strings.HasPrefix(talk.Title, "hook") {
			talk.Title = strings.ToUpper(talk.Title)
		}

		return nil
	})
}

func inline(client *laraveltest.Client, talk Talk, values url.Values) *webtest.Response {
	return client.WithHeader("Accept", "application/json").WithHeader("X-Requested-With", "XMLHttpRequest").
		Put("/admin/talks/"+id(talk.ID), values)
}

func TestCellsAreEditedInTheList(t *testing.T) {
	client := talksPanel(t, editedTalks(), nil)
	alpha := find[Talk](t, client, "title", "Alpha")

	client.Get("/admin/talks?_sort=id").AssertOK().
		AssertSeeHTML(`data-inline="title" data-inline-cell="1" data-inline-url="`).
		AssertSeeHTML(`/admin/talks/` + id(alpha.ID) + `">`).
		AssertSeeHTML(`<input type="text" name="title" value="Alpha" aria-label="New value"`).
		AssertSeeHTML(`<select name="status" data-inline-select data-value="live"`).
		AssertSeeHTML(`<option value="live" selected>Live</option>`).
		AssertSeeHTML(`<input type="radio" name="rank" value="3" checked> Third`).
		AssertSeeHTML(`<textarea name="price" rows="3" aria-label="New value" class="glass-input text-sm">5</textarea>`).
		AssertSeeHTML(`name="public" value="1" data-off="0" data-inline-switch class="form-check-input" checked aria-label="Public">`).
		AssertSeeHTML(`data-inline-switch class="form-check-input" checked> Public</label>`)

	response := inline(client, alpha, url.Values{"_inline": {"title"}, "_cell": {"1"}, "title": {"Alpha two"}}).AssertOK()
	if cell := response.JSON[map[string]string]()["cell"]; !strings.Contains(cell, `value="Alpha two"`) {
		t.Errorf("the cell is %q", cell)
	}
	edited := find[Talk](t, client, "id", id(alpha.ID))
	if edited.Title != "Alpha two" || edited.Status != "live" || edited.Rank != 3 || edited.Price != 5 || !edited.Public {
		t.Errorf("the talk is %+v", edited)
	}

	inline(client, alpha, url.Values{"_inline": {"status"}, "_cell": {"2"}, "status": {"draft"}}).AssertOK()
	inline(client, alpha, url.Values{"_inline": {"rank"}, "_cell": {"3"}, "rank": {"1"}}).AssertOK()
	inline(client, alpha, url.Values{"_inline": {"public"}, "_cell": {"6"}, "public": {"0"}}).AssertOK()
	inline(client, alpha, url.Values{"_inline": {"title"}, "_cell": {"1"}, "title": {"hooked"}}).AssertOK()
	edited = find[Talk](t, client, "id", id(alpha.ID))
	if edited.Title != "HOOKED" || edited.Status != "draft" || edited.Rank != 1 || edited.Public {
		t.Errorf("the talk is %+v", edited)
	}
}

func TestCellEditsFollowTheFormsRules(t *testing.T) {
	client := talksPanel(t, editedTalks(), nil)
	alpha := find[Talk](t, client, "title", "Alpha")

	for _, values := range []url.Values{
		{"_inline": {"title"}, "_cell": {"1"}, "title": {""}},
		{"_inline": {"title"}, "_cell": {"1"}, "title": {strings.Repeat("x", 21)}},
		{"_inline": {"status"}, "_cell": {"2"}, "status": {"lost"}},
		{"_inline": {"rank"}, "_cell": {"3"}, "rank": {"4"}},
		// Only the column's own field, and only by its column.
		{"_inline": {"rank"}, "_cell": {"1"}, "rank": {"2"}},
		{"_inline": {"title"}, "_cell": {"9"}, "title": {"Far"}},
		{"_inline": {"price"}, "_cell": {"4"}, "price": {"many"}},
	} {
		inline(client, alpha, values).AssertUnprocessable()
	}
	if got := find[Talk](t, client, "id", id(alpha.ID)); got.Title != "Alpha" || got.Status != "live" || got.Rank != 3 || got.Price != 5 {
		t.Errorf("a refused edit changed the talk: %+v", got)
	}
}

func TestCellsNeedTheUpdatePermission(t *testing.T) {
	root := talksPanel(t, editedTalks(), nil)
	reader := editorOf(t, root, "", "GET:/talks")
	alpha := find[Talk](t, root, "title", "Alpha")

	reader.Get("/admin/talks").AssertOK().AssertDontSeeHTML(`data-inline=`).AssertSee("Alpha")
	inline(reader, alpha, url.Values{"_inline": {"title"}, "_cell": {"1"}, "title": {"Stolen"}}).AssertForbidden()
}

func TestTheEditPageStillSavesEverything(t *testing.T) {
	client := talksPanel(t, editedTalks(), nil)
	alpha := find[Talk](t, client, "title", "Alpha")

	client.From("/admin/talks/"+id(alpha.ID)+"/edit").Put("/admin/talks/"+id(alpha.ID), url.Values{
		"title": {"Alpha"}, "status": {"gone"}, "rank": {"2"}, "price": {"7"}, "public": {"0"},
	}).AssertRedirect("/admin/talks")
	if got := find[Talk](t, client, "id", id(alpha.ID)); got.Status != "gone" || got.Rank != 2 || got.Price != 7 || got.Public {
		t.Errorf("the talk is %+v", got)
	}
}

func TestRowsMoveUpAndDown(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("Title")
		g.Column("Rank").Orderable()
		g.OrderBy("Rank")
	}), nil)
	ranks := func() string {
		var all []string
		for _, row := range exported(t, client, "_export=all")[1:] {
			all = append(all, strings.TrimPrefix(row[0], "'")+"="+row[1])
		}

		return strings.Join(all, ", ")
	}
	beta := find[Talk](t, client, "title", "Beta 50%")
	alpha := find[Talk](t, client, "title", "Alpha")

	client.Get("/admin/talks").AssertOK().AssertSeeHTML(`data-inline="rank" data-inline-cell="1"`).AssertSeeHTML(`data-inline-move="up"`)
	inline(client, beta, url.Values{"_inline": {"rank"}, "_cell": {"1"}, "_move": {"up"}}).AssertOK()
	if got := ranks(); got != "Beta 50%=1, "+formula+"=2, beta_2=2, Alpha=3" {
		t.Errorf("the first row moved up: %s", got)
	}
	inline(client, beta, url.Values{"_inline": {"rank"}, "_cell": {"1"}, "_move": {"down"}}).AssertOK().AssertJSONPath("reload", true)
	inline(client, alpha, url.Values{"_inline": {"rank"}, "_cell": {"1"}, "_move": {"up"}}).AssertOK()
	// Beta swapped with beta_2, the first row with rank 2, and Alpha with
	// Beta.
	if got := ranks(); got != "beta_2=1, "+formula+"=2, Alpha=2, Beta 50%=3" {
		t.Errorf("the rows are %s", got)
	}
	inline(client, alpha, url.Values{"_inline": {"rank"}, "_cell": {"1"}, "_move": {"sideways"}}).AssertUnprocessable()
}

func TestRowsAreDraggedIntoTheirOrder(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("Title").Sortable()
		g.Column("Rank")
		g.Sortable("Rank")
	}), nil)
	ranks := func() string {
		var all []string
		for _, row := range exported(t, client, "_export=all")[1:] {
			all = append(all, strings.TrimPrefix(row[0], "'")+"="+row[1])
		}

		return strings.Join(all, ", ")
	}
	alpha := find[Talk](t, client, "title", "Alpha")
	beta := find[Talk](t, client, "title", "Beta 50%")
	beta2 := find[Talk](t, client, "title", "beta_2")
	other := find[Talk](t, client, "title", formula)

	page := client.Get("/admin/talks").AssertOK().AssertSee("Save order").AssertSeeHTML("data-grid-drag-head").
		AssertSeeHTML(`name="ids[]" value="` + id(alpha.ID) + `" form="grid-order"`)
	assertOrder(t, page, "Beta 50%", "Alpha")
	// Sorted by a column, the rows can't be dragged.
	client.Get("/admin/talks?_sort=title").AssertOK().AssertDontSeeHTML("</i> Save order</button>").AssertDontSeeHTML("data-grid-drag-head")

	order := func(talks ...Talk) url.Values {
		values := url.Values{}
		for _, talk := range talks {
			values.Add("ids[]", id(talk.ID))
		}

		return values
	}
	client.From("/admin/talks?page=1").Put("/admin/talks", order(alpha, beta, other, beta2)).
		AssertRedirect("/admin/talks?page=1").AssertSee("Talks: the order is saved.")
	// The ranks were 1, 2, 2 and 3. The rows that shared 2 now differ.
	if got := ranks(); got != "Alpha=1, Beta 50%=2, "+formula+"=3, beta_2=4" {
		t.Errorf("the order is %s", got)
	}

	client.From("/admin/talks").Put("/admin/talks", order(alpha, alpha)).AssertSee("A row can&#39;t be in the order twice.")
	client.From("/admin/talks").Put("/admin/talks", url.Values{"ids[]": {id(alpha.ID), "99999"}}).AssertSee("The list has changed since you opened this page")
	client.From("/admin/talks").Put("/admin/talks", nil).AssertSee("Drag the rows into their order first.")
	if got := ranks(); got != "Alpha=1, Beta 50%=2, "+formula+"=3, beta_2=4" {
		t.Errorf("a refused order changed the rows: %s", got)
	}
}
