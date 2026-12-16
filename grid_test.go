package admin_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"html/template"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	admin "github.com/super-admin-org/super-admin-go"
)

type Speaker struct {
	ID   int64
	Name string
}

type Topic struct {
	ID   int64
	Name string
}

// Talk has relationships, and a column, rank, that MySQL reserves.
type Talk struct {
	ID        int64
	Title     string
	Status    Status
	Rank      int64
	Price     float64
	Public    bool
	Cover     *string
	SpeakerID *int64
	StartsAt  time.Time
	EndsAt    *time.Time

	Speaker *Speaker `model:"belongs_to"`
	Topics  []Topic  `model:"belongs_to_many,table=talk_topics"`
	Reviews []Review `model:"has_many"`
}

// Review keeps its talk from being deleted.
type Review struct {
	ID     int64
	TalkID int64
}

func createTalksTables(ctx context.Context) error {
	for name, build := range map[string]func(table *schema.Blueprint){
		"speakers": func(table *schema.Blueprint) { table.ID(); table.String("name") },
		"topics":   func(table *schema.Blueprint) { table.ID(); table.String("name") },
		"talk_topics": func(table *schema.Blueprint) {
			table.BigInteger("talk_id")
			table.BigInteger("topic_id")
		},
		"talks": func(table *schema.Blueprint) {
			table.ID()
			table.String("title")
			table.String("status")
			table.Integer("rank")
			table.Double("price")
			table.Boolean("public")
			table.String("cover").Nullable()
			table.BigInteger("speaker_id").Nullable()
			table.Timestamp("starts_at")
			table.Timestamp("ends_at").Nullable()
		},
	} {
		if err := schema.Create(ctx, name, build); err != nil {
			return err
		}
	}

	return schema.Create(ctx, "reviews", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("talk_id").Constrained()
	})
}

func talksGrid(g *admin.Grid[Talk]) {
	g.Column("ID").Sortable()
	g.Column("Title").Sortable().Searchable().Link(func(talk Talk) string { return "https://example.com/talks/" + id(talk.ID) })
	g.Column("Status").Label(map[string]string{"live": "success"})
	g.Column("Rank").Sortable().Searchable()
	g.Column("Price")
	g.Column("Public")
	g.Column("Cover").Image()
	g.Column("Speaker.Name", "Speaker")
	g.Column("Topics.Name", "Topics")
	g.Column("StartsAt").DateTime("2 Jan 2006")
	g.Column("Note").Display(func(talk Talk) any {
		return template.HTML("<b>" + template.HTMLEscapeString(talk.Title) + "</b>")
	})
	g.Column("Plain").Display(func(talk Talk) any { return "<i>" + talk.Title })
	g.PerPage(2, 5)
	g.Filter(func(f *admin.Filter[Talk]) {
		f.Like("Title")
		f.Equal("Public")
		f.In("Status").Select(admin.Choice("live", "Live"), admin.Choice("draft", "Draft"))
		f.Between("Price")
		f.Gt("Rank")
		f.Equal("StartsAt")
		f.Between("EndsAt")
		f.Equal("SpeakerID", "Speaker").SelectFrom(func(ctx context.Context) ([]admin.Option, error) {
			speakers, err := model.Query[Speaker]().OrderBy("name").Get(ctx)
			options := make([]admin.Option, len(speakers))
			for i, speaker := range speakers {
				options[i] = admin.Choice(speaker.ID, speaker.Name)
			}

			return options, err
		})
		f.Scope("cheap", "Cheap", func(q *model.Builder[Talk]) *model.Builder[Talk] {
			return q.WhereLt("price", 10).OrWhereEq("status", "gone")
		})
	})
}

func at(day, hour int) time.Time { return time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC) }

// talksPanel has four talks: Alpha, Beta 50%, beta_2, and Gamma.
func talksPanel(t *testing.T, res *admin.ResourceOf[Talk], listen db.Listener) *laraveltest.Client {
	t.Helper()

	return talksPanelOf(t, admin.New(res), listen)
}

func talksPanelOf(t *testing.T, panel *admin.Admin, listen db.Listener) *laraveltest.Client {
	t.Helper()

	client := newPanelWith(t, laravel.Options{
		Packages:      []laravel.Package{panel},
		QueryListener: listen,
	})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin")

	ctx := client.Context()
	speakers := []Speaker{{Name: "Ada"}, {Name: "Rahim"}}
	topics := []Topic{{Name: "Go"}, {Name: "SQL"}}
	for _, err := range []error{model.CreateMany(ctx, speakers), model.CreateMany(ctx, topics)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	ada, rahim := find[Speaker](t, client, "name", "Ada"), find[Speaker](t, client, "name", "Rahim")
	cover, end := "/covers/a.png", at(24, 23)
	talks := []Talk{
		{Title: "Alpha", Status: "live", Rank: 3, Price: 5, Public: true, Cover: &cover, SpeakerID: &ada.ID, StartsAt: at(24, 0)},
		{Title: "Beta 50%", Status: "draft", Rank: 1, Price: 9.5, Cover: &cover, SpeakerID: &rahim.ID, StartsAt: at(24, 22), EndsAt: &end},
		{Title: "beta_2", Status: "live", Rank: 2, Price: 20, Public: true, Cover: &cover, SpeakerID: &ada.ID, StartsAt: at(25, 0)},
		{Title: `=1+1\x`, Status: "gone", Rank: 2, Price: 30, StartsAt: at(26, 0)},
	}
	for i := range talks {
		if err := model.Create(ctx, &talks[i]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"Go", "SQL"} {
		if err := model.Attach(ctx, &talks[0], "topics", find[Topic](t, client, "name", name).ID); err != nil {
			t.Fatal(err)
		}
	}

	return client
}

func talks() *admin.ResourceOf[Talk] {
	return admin.NewResource[Talk]("talks", "Talks").Grid(talksGrid)
}

func exported(t *testing.T, client *laraveltest.Client, query string) [][]string {
	t.Helper()

	response := client.Get("/admin/talks?"+query).AssertOK().AssertHeaderContains("Content-Type", "text/csv")
	body, ok := strings.CutPrefix(response.Body, "\uFEFF")
	if !ok {
		t.Error("the export has no byte order mark")
	}
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

// titles returns the titles that the list shows for a query, on all pages.
func titles(t *testing.T, client *laraveltest.Client, query string) string {
	t.Helper()

	var found []string
	for _, row := range exported(t, client, query+"&_export=all")[1:] {
		found = append(found, strings.TrimPrefix(row[1], "'"))
	}

	return strings.Join(found, ", ")
}

const formula = `=1+1\x`

func TestTheListSortsSearchesAndFilters(t *testing.T) {
	client := talksPanel(t, talks(), nil)
	ada := find[Speaker](t, client, "name", "Ada")

	for query, want := range map[string]string{
		"":                         formula + ", beta_2, Beta 50%, Alpha",
		"_sort=id":                 "Alpha, Beta 50%, beta_2, " + formula,
		"_sort=rank":               "Beta 50%, " + formula + ", beta_2, Alpha",
		"_sort=-rank":              "Alpha, " + formula + ", beta_2, Beta 50%",
		"_sort=price":              formula + ", beta_2, Beta 50%, Alpha",
		"_sort=id;drop+table":      formula + ", beta_2, Beta 50%, Alpha",
		"_search=BETA":             "beta_2, Beta 50%",
		"_search=%25":              "Beta 50%",
		"_search=_":                "beta_2",
		`_search=%5C`:              formula,
		"_search=3":                "Alpha",
		"_search=99999999999":      "",
		"_search='":                "",
		"_search=live":             "",
		"filter[rank]=99999999999": "",
		"_search=%00%ff":           formula + ", beta_2, Beta 50%, Alpha",
		"_search=beta&_sort=id":    "Beta 50%, beta_2",

		"filter[title]=beta":                           "beta_2, Beta 50%",
		"filter[title]=b_ta":                           "",
		"filter[public]=1":                             "beta_2, Alpha",
		"filter[public]=0":                             formula + ", Beta 50%",
		"filter[status][]=live&filter[status][]=draft": "beta_2, Beta 50%, Alpha",
		"filter[price][from]=9.5&filter[price][to]=20": "beta_2, Beta 50%",
		"filter[price][from]=20":                       formula + ", beta_2",
		"filter[price][to]=5":                          "Alpha",
		"filter[rank]=2":                               "Alpha",
		"filter[starts_at]=2026-12-24":                 "Beta 50%, Alpha",
		"filter[ends_at][to]=2026-12-24":               "Beta 50%",
		"filter[ends_at][to]=2026-12-23":               "",
		"filter[speaker_id]=" + id(ada.ID):             "beta_2, Alpha",
		"_scope=cheap":                                 formula + ", Beta 50%, Alpha",
		"_scope=cheap&filter[public]=1":                "Alpha",
		"filter[status][]=live%00":                     "beta_2, Alpha",
		"_scope=unknown":                               formula + ", beta_2, Beta 50%, Alpha",
		"filter[title]=beta&_search=2&_sort=title":     "beta_2",
	} {
		if got := titles(t, client, query); got != want {
			t.Errorf("%q lists %q, want %q", query, got, want)
		}
	}
}

func TestAnUnreadableFilterShowsAnErrorAndNoRows(t *testing.T) {
	client := talksPanel(t, talks(), nil)

	for query, message := range map[string]string{
		"filter[rank]=many":             "Enter a whole number.",
		"filter[price][from]=NaN":       "Enter a number.",
		"filter[starts_at]=soon":        "Enter a date.",
		"filter[starts_at]=0000-01-01":  "Enter a date.",
		"filter[public]=maybe":          "Choose Yes or No.",
		"filter[speaker_id]=1+or+1%3D1": "Enter a whole number.",
	} {
		client.Get("/admin/talks?" + query).AssertOK().AssertSee(message).AssertSee("No rows match.").AssertDontSee("Alpha")
		if got := titles(t, client, query); got != "" {
			t.Errorf("%q exports %q", query, got)
		}
	}
}

func TestTheListShowsEachKindOfColumn(t *testing.T) {
	client := talksPanel(t, talks(), nil)
	alpha := find[Talk](t, client, "title", "Alpha")

	client.Get("/admin/talks?_sort=id&per_page=5").
		AssertOK().
		AssertSeeHTML(`<a href="https://example.com/talks/` + id(alpha.ID) + `" class="text-primary-600 hover:underline">Alpha</a>`).
		AssertSeeHTML(`<span class="glass-badge-success mr-1 mb-1">live</span>`).
		AssertSeeHTML(`<span class="glass-badge bg-gray-200/80 text-gray-700 mr-1 mb-1">draft</span>`).
		AssertSeeHTML(`icon-check`).
		AssertSeeHTML(`<img src="/covers/a.png"`).
		AssertSeeHTML(`<td>Ada</td>`).
		AssertSeeHTML(`<span class="glass-badge-primary mr-1 mb-1">SQL</span>`).
		AssertSeeHTML(`<td>24 Dec 2026</td>`).
		AssertSeeHTML(`<td><b>Alpha</b></td>`).
		AssertSeeHTML(`<td>&lt;i&gt;Alpha</td>`).
		AssertSeeHTML(`<option value="` + id(*alpha.SpeakerID) + `">Ada</option>`).
		AssertSeeHTML(`aria-sort="ascending"`).
		AssertSeeHTML(`href="?_sort=-id&amp;per_page=5"`)
}

func TestRelationshipsLoadWithOneQueryEach(t *testing.T) {
	var counting bool
	var queries []string
	client := talksPanel(t, talks(), func(_ context.Context, q db.ExecutedQuery) {
		if counting && (strings.Contains(q.SQL, "speakers") || strings.Contains(q.SQL, "topics")) {
			queries = append(queries, q.SQL)
		}
	})

	counting = true
	client.Get("/admin/talks?per_page=5").AssertSee("Ada")
	// The speakers also load once for the filter's choices.
	if len(queries) != 3 {
		t.Errorf("%d queries:\n%s", len(queries), strings.Join(queries, "\n"))
	}
}

func TestPagesKeepTheSearchAndTheSort(t *testing.T) {
	client := talksPanel(t, talks(), nil)

	client.Get("/admin/talks?_sort=id&filter[price][from]=1").
		AssertSee("Alpha").AssertSee("Beta 50%").AssertDontSee("beta_2").
		AssertSeeHTML(`page=2`).AssertSeeHTML(`_sort=id&amp;filter%5Bprice%5D%5Bfrom%5D=1&amp;page=2`)
	client.Get("/admin/talks?_sort=id&page=2").AssertSee("beta_2").AssertDontSee("Alpha")
	client.Get("/admin/talks?per_page=5").AssertSee("Alpha").AssertDontSeeHTML("page=2")
	// Only the offered numbers count, and a page after the last is the last.
	client.Get("/admin/talks?per_page=100000").AssertDontSee("Alpha")
	client.Get("/admin/talks?_sort=id&page=99").AssertSee("beta_2")
	client.Get("/admin/talks?_search=nothing").AssertSee("No rows match.")
}

func TestExports(t *testing.T) {
	client := talksPanel(t, talks(), nil)
	beta := find[Talk](t, client, "title", "beta_2")

	all := exported(t, client, "_export=all&_sort=id")
	if want := []string{"ID", "Title", "Status", "Rank", "Price", "Public", "Cover", "Speaker", "Topics", "Starts At", "Note", "Plain"}; !slices.Equal(all[0], want) {
		t.Errorf("headings = %q", all[0])
	}
	if got, want := strings.Join(all[1][1:], "|"), "Alpha|live|3|5|Yes|/covers/a.png|Ada|Go, SQL|24 Dec 2026|Alpha|<i>Alpha"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
	// A title that a spreadsheet would run as a formula.
	if got := all[4][1]; got != "'"+formula {
		t.Errorf("formula = %q", got)
	}

	if rows := exported(t, client, "_export=page&_sort=id&page=2"); len(rows) != 3 || rows[1][1] != "beta_2" {
		t.Errorf("page = %q", rows)
	}
	if rows := exported(t, client, "_export=selected&ids[]="+id(beta.ID)); len(rows) != 2 || rows[1][1] != "beta_2" {
		t.Errorf("selected = %q", rows)
	}
	if rows := exported(t, client, "_export=selected"); len(rows) != 1 {
		t.Errorf("nothing selected = %q", rows)
	}
	client.Get("/admin/talks?_export=selected&ids[]=x").AssertBadRequest()
	client.Get("/admin/talks?_export=xlsx").AssertBadRequest()
	client.Get("/admin/talks?_export=all").AssertDownload("talks-" + time.Now().UTC().Format(time.DateOnly) + ".csv")
}

func TestAnExportReadsEveryChunk(t *testing.T) {
	client := talksPanel(t, talks(), nil)
	many := make([]Talk, 1200)
	for i := range many {
		many[i] = Talk{Title: fmt.Sprintf("Bulk %d", i), Status: "bulk", Rank: 7, StartsAt: at(1, 1)}
	}
	if err := model.CreateMany(client.Context(), many); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for _, row := range exported(t, client, "_export=all&_sort=rank&filter[title]=bulk")[1:] {
		seen[row[1]] = true
	}
	if len(seen) != 1200 {
		t.Errorf("the export has %d different rows, want 1200", len(seen))
	}
}

func TestSelectedRowsAreDeletedTogether(t *testing.T) {
	client := talksPanel(t, talks(), nil)
	alpha, beta := find[Talk](t, client, "title", "Alpha"), find[Talk](t, client, "title", "beta_2")
	remove := func(ids ...string) url.Values { return url.Values{"_method": {"DELETE"}, "ids[]": ids} }
	const page = "/admin/talks?_sort=id&per_page=5"

	client.From(page).Post("/admin/talks/selected", remove()).AssertRedirectBackWithErrors("ids").AssertSee("Select the rows to delete.")
	client.From(page).Post("/admin/talks/selected", remove(id(alpha.ID), "1 or 1=1")).AssertRedirectBackWithErrors("ids")
	client.AssertDatabaseCount("talks", 4)

	// A row that another table needs stays, and so does the rest.
	review := Review{TalkID: beta.ID}
	if err := model.Create(client.Context(), &review); err != nil {
		t.Fatal(err)
	}
	client.From(page).Post("/admin/talks/selected", remove(id(alpha.ID), id(beta.ID))).AssertRedirectBackWithErrors("ids").AssertSee("other records still use")
	client.From(page).Delete("/admin/talks/" + id(beta.ID)).AssertRedirectBackWithErrors("ids")
	client.AssertDatabaseCount("talks", 4)

	if err := model.Delete(client.Context(), &review); err != nil {
		t.Fatal(err)
	}
	client.From(page).Post("/admin/talks/selected", remove(id(alpha.ID), id(beta.ID), "9999")).
		AssertRedirect(page).AssertSee("Talks: 2 deleted.").AssertDontSee("Alpha")
	client.AssertDatabaseCount("talks", 2)
}

func TestButtonsFollowThePermissions(t *testing.T) {
	root, editor := editorPanel(t, "", "GET:/events\nGET:/events/*/edit\nDELETE:/events/1")
	root.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	event := id(firstEvent(t, root).ID)

	root.Get("/admin/events").AssertSee("New").AssertSeeHTML("/admin/events/" + event + `/edit"`).AssertSeeHTML("icon-trash")
	editor.Get("/admin/events").AssertOK().
		AssertSeeHTML("/admin/events/" + event + `/edit"`).
		AssertDontSeeHTML("/admin/events/create")
	editor.Post("/admin/events/selected", url.Values{"_method": {"DELETE"}, "ids[]": {event}}).AssertForbidden()
	editor.AssertDatabaseCount("events", 1)
}

func TestAListWithoutAGridSearchesItsTextColumns(t *testing.T) {
	client := signedInPanel(t)
	client.Post("/admin/events", eventForm(nil)).AssertRedirect("/admin/events")
	client.Post("/admin/events", eventForm(map[string]string{"name": "Closing", "notes": "Sweep"})).AssertRedirect("/admin/events")

	client.Get("/admin/events?_search=CAKE").AssertSee("Launch").AssertDontSee("Closing")
	client.Get("/admin/events?_sort=limit").AssertOK().AssertSeeHTML(`href="?_sort=-limit"`)
}

func TestAGridCanChangeItsQueryAndOrder(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID")
		g.Column("Title").Limit(4).Sortable().Searchable()
		g.Column("Reviews").Display(func(talk Talk) any { return len(talk.Reviews) })
		g.With("Reviews")
		g.OrderBy("Rank")
		g.OrderByDesc("Title")
		g.Query(func(q *model.Builder[Talk]) *model.Builder[Talk] {
			return q.Join("speakers", "speakers.id", "=", "talks.speaker_id").WhereNotNull("cover")
		})
	}), nil)

	if got := titles(t, client, ""); got != "Beta 50%, beta_2, Alpha" {
		t.Errorf("titles = %q", got)
	}
	if got := titles(t, client, "_search=beta&_sort=title"); !strings.Contains(got, "beta_2") || strings.Contains(got, "Alpha") {
		t.Errorf("titles = %q", got)
	}
	client.Get("/admin/talks").AssertSee("Beta…").AssertDontSee("Beta 50%").AssertSeeHTML("<td>0</td>")
}
