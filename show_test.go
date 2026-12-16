package admin_test

import (
	"context"
	"html/template"
	"net/url"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

func talkPage(s *admin.Show[Talk]) {
	s.Title(func(talk Talk) string { return "Talk: " + talk.Title })
	s.Field("Title")
	s.Field("Status").Label(map[string]string{"live": "success"})
	s.Field("Cover").Image()
	s.Divider()
	s.Field("EndsAt", "Ends")
	s.Field("Topics.Name", "Topic names")
	s.Field("Shout").Display(func(talk Talk) any { return strings.ToUpper(talk.Title) + "\n<b>" })
	s.Tool("Website", "icon-external-link-alt", func(talk Talk) string {
		if !talk.Public {
			return ""
		}

		return "https://example.com/" + id(talk.ID)
	})
	s.One("Speaker", "Who speaks", func(s *admin.Show[Speaker]) { s.Field("Name", "Full name") })
	s.Many("Topics", "Its topics", func(g *admin.Grid[Topic]) {
		g.Column("Name", "Topic").Sortable()
		g.OrderBy("Name")
		g.PerPage(2)
	})
	s.Many("Reviews", "Its reviews", func(g *admin.Grid[Review]) {
		g.Column("ID").Sortable()
		g.PerPage(3)
	})
	s.Content(func(r *web.Request, talk Talk) (admin.Widget, error) {
		if talk.Title != "Alpha" {
			return nil, nil
		}

		return admin.Box{Title: "Seen by " + admin.CurrentUser(r).Name, Content: admin.Text("<i>" + talk.Title)}, nil
	})
}

func speakers() *admin.ResourceOf[Speaker] {
	return admin.NewResource[Speaker]("speakers", "Speakers")
}

func showPanel(t *testing.T) *laraveltest.Client {
	t.Helper()

	return talksPanelOf(t, admin.New(talks().Show(talkPage), speakers()), nil)
}

// assertOrder checks that the page has the texts in this order.
func assertOrder(t *testing.T, response *webtest.Response, texts ...string) {
	t.Helper()

	from := 0
	for _, text := range texts {
		i := strings.Index(response.Body[from:], text)
		if i < 0 {
			t.Fatalf("the page doesn't have %q after the texts before it", text)
		}
		from += i + len(text)
	}
}

func TestTheDetailPageShowsFieldsAndRelationships(t *testing.T) {
	client := showPanel(t)
	alpha := find[Talk](t, client, "title", "Alpha")

	page := client.Get("/admin/talks/" + id(alpha.ID)).AssertOK().
		AssertSee("Talk: Alpha").
		AssertSeeHTML(`<span class="glass-badge-success mr-1 mb-1">live</span>`).
		AssertSeeHTML(`<a href="/covers/a.png"><img src="/covers/a.png" alt="Cover"`).
		AssertSeeHTML(`<span class="whitespace-pre-wrap">ALPHA` + "\n" + `&lt;b&gt;</span>`).
		AssertSeeHTML(`href="https://example.com/` + id(alpha.ID) + `"`).
		AssertSee("Website").
		AssertSeeHTML(`/admin/talks/` + id(alpha.ID) + `/edit"`).
		AssertSeeHTML(viewButton("speakers/" + id(*alpha.SpeakerID))).
		AssertSeeHTML("Seen by Root Admin").
		AssertSeeHTML("&lt;i&gt;Alpha").
		AssertSee("No rows yet.").
		AssertDontSee("Rank")
	assertOrder(t, page, "Status", "Cover", "show-divider", "Ends", "text-gray-400\">—", "Topic names", "Who speaks", "Full name", "Ada", "Its topics", "Go", "SQL", "Its reviews", "Seen by")

	// The last talk has no speaker, and isn't public.
	client.Get("/admin/talks/" + id(find[Talk](t, client, "title", formula).ID)).AssertOK().
		AssertSee("None.").AssertDontSee("Website").AssertDontSee("Seen by")
	client.Get("/admin/talks/999999").AssertNotFound()
	client.Get("/admin/talks/selected").AssertNotFound()
}

// viewButton is the end of the HTML of a View button that opens the path.
func viewButton(path string) string {
	return "/admin/" + path + `" class="glass-btn glass-btn-secondary`
}

func TestRelatedTablesSortAndTurnPagesOnTheirOwn(t *testing.T) {
	client := showPanel(t)
	ctx := client.Context()
	alpha, beta := find[Talk](t, client, "title", "Alpha"), find[Talk](t, client, "title", "beta_2")
	for _, name := range []string{"C", "Rust", "Zig"} {
		topic := Topic{Name: name}
		if err := model.Create(ctx, &topic); err != nil {
			t.Fatal(err)
		}
		if err := model.Attach(ctx, &alpha, "topics", topic.ID); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 8 {
		review := Review{TalkID: alpha.ID}
		if i == 7 {
			review.TalkID = beta.ID
		}
		if err := model.Create(ctx, &review); err != nil {
			t.Fatal(err)
		}
	}
	path := "/admin/talks/" + id(alpha.ID)

	client.Get(path).AssertSeeHTML(`Its topics <span class="text-gray-400 font-normal">(5)`).
		AssertSeeHTML(`Its reviews <span class="text-gray-400 font-normal">(7)`)
	topics := func(query string) string {
		body := client.Get(path + "?" + query).AssertOK().Body
		body = body[strings.Index(body, `id="related-topics"`):strings.Index(body, `id="related-reviews"`)]
		var found []string
		for _, name := range []string{"C", "Go", "Rust", "SQL", "Zig"} {
			if strings.Contains(body, "<td>"+name+"</td>") {
				found = append(found, name)
			}
		}

		return strings.Join(found, " ")
	}
	for query, want := range map[string]string{
		"":                               "C Go",
		"topics_page=2":                  "Rust SQL",
		"topics_page=99":                 "Zig",
		"topics__sort=-name":             "SQL Zig",
		"topics__sort=nothing":           "C Go",
		"reviews_page=2":                 "C Go",
		"page=2&_sort=-name":             "C Go",
		"topics_per_page=50":             "C Go Rust SQL Zig",
		"topics_page=2&reviews__sort=id": "Rust SQL",
	} {
		if got := topics(query); got != want {
			t.Errorf("%q shows %q, want %q", query, got, want)
		}
	}

	// A table's links keep the other table's page and sort.
	client.Get(path + "?topics_page=2&reviews__sort=id").
		AssertSeeHTML(`href="?reviews__sort=id&amp;topics__sort=name#related-topics"`).
		AssertSeeHTML(`href="?reviews__sort=-id&amp;topics_page=2#related-reviews"`).
		AssertSeeHTML(`topics_page=2&amp;reviews__sort=id&amp;reviews_page=2#related-reviews"`)
}

func TestWithoutShowThePageHasTheFieldsOfTheListAndTheForm(t *testing.T) {
	s := openShop(t, productForm)
	s.create(nil, webtest.FakeImage("cover", "a.png", 4, 3)).AssertRedirect("/admin/products")
	p := s.product(t)

	page := s.Get("/admin/products/" + id(p.ID)).AssertOK().
		AssertSee("Details · Products").
		AssertSee("Hits nails").AssertSee("19.95").AssertSee("red, blue").
		AssertSee("Current category").AssertSee("Made by").AssertSee("Ada").
		AssertSeeHTML(*p.Cover).AssertSeeHTML(`max-h-64`).AssertSeeHTML(p.Manual).
		AssertSee("Hammer <HM-1>").
		// The password and the hidden input, and a field of neither page.
		AssertDontSee("Secret").AssertDontSeeHTML(template.HTMLEscapeString(p.Secret)).AssertDontSee("Source").AssertDontSee("Updated at")
	assertOrder(t, page, "Price", "Released", "Colors", "Summary", "About", "Email", "Topics", "Labels")

	s.Get("/admin/products").AssertSeeHTML(viewButton("products/" + id(p.ID)))
	s.Get("/admin/products/" + id(p.ID) + "/edit").AssertSeeHTML(viewButton("products/" + id(p.ID)))
}

func TestTheDetailPageFollowsThePermissions(t *testing.T) {
	root := showPanel(t)
	alpha := find[Talk](t, root, "title", "Alpha")
	path := "/admin/talks/" + id(alpha.ID)
	editor := editorOf(t, root, "GET", "/talks\n/talks/*")

	root.Get(path).AssertSeeHTML(`value="DELETE"`).AssertSeeHTML("icon-eye")
	editor.Get(path).AssertOK().AssertDontSeeHTML(`value="DELETE"`).AssertDontSeeHTML("icon-eye")
	editor.Get("/admin/speakers/" + id(*alpha.SpeakerID)).AssertForbidden()
	editor.Get("/admin/talks?_sort=id").AssertSeeHTML(viewButton("talks/" + id(alpha.ID)))
}

func TestARowIsDeletedFromItsDetailPage(t *testing.T) {
	client := showPanel(t)
	alpha, beta := find[Talk](t, client, "title", "Alpha"), find[Talk](t, client, "title", "beta_2")
	if err := model.Create(client.Context(), &Review{TalkID: alpha.ID}); err != nil {
		t.Fatal(err)
	}
	remove := func(talk Talk) *webtest.Response {
		path := "/admin/talks/" + id(talk.ID)

		return client.From(path).Post(path, url.Values{"_method": {"DELETE"}})
	}

	remove(alpha).AssertRedirect("/admin/talks/" + id(alpha.ID)).AssertSee("Nothing was deleted")
	remove(beta).AssertRedirect("/admin/talks").AssertSee("Talks deleted.")
	client.AssertDatabaseCount("talks", 3)
}

func TestShowButtonsCanBeHidden(t *testing.T) {
	client := talksPanelOf(t, admin.New(talks().Show(func(s *admin.Show[Talk]) {
		s.Field("Title")
		s.DisableList()
		s.DisableEdit()
		s.DisableDelete()
	})), nil)

	client.Get("/admin/talks/" + id(find[Talk](t, client, "title", "Alpha").ID)).AssertOK().
		AssertSee("Alpha").AssertDontSeeHTML("icon-edit").AssertDontSeeHTML("icon-trash").AssertDontSeeHTML("icon-list")
}

func TestTheDetailPageLoadsEachRelationshipOnce(t *testing.T) {
	var counting bool
	var queries []string
	client := talksPanelOf(t, admin.New(talks().Show(talkPage), speakers()), func(_ context.Context, q db.ExecutedQuery) {
		if counting && (strings.Contains(q.SQL, "speakers") || strings.Contains(q.SQL, "topics")) {
			queries = append(queries, q.SQL)
		}
	})
	path := "/admin/talks/" + id(find[Talk](t, client, "title", "Alpha").ID)

	counting = true
	client.Get(path).AssertSee("Ada").AssertSee("SQL")
	// The field of topic names, the speaker, and the table's count and rows.
	if len(queries) != 4 {
		t.Errorf("%d queries:\n%s", len(queries), strings.Join(queries, "\n"))
	}
}

func reports(r *web.Request) (admin.Widget, error) {
	count, err := model.Query[Event]().Count(r)

	return admin.Stack{
		admin.Row{
			admin.InfoBox{Title: "Events", Value: count, Icon: "icon-table", Color: "success", URL: admin.URL(r, "events"), Link: "See them"},
			admin.InfoBox{Title: "Share", Value: "<1%"},
		},
		admin.Row{
			admin.Span{Width: 8, Content: admin.Box{
				Title: "Latest <events>", Collapsed: true, Footer: admin.Text("Footer & more"),
				Content: admin.Table{Headers: []string{"Name", "Public"}, Rows: [][]any{
					{"<script>", true},
					{template.HTML("<b>bold</b>"), nil},
					{admin.Text("nested"), time.Date(2026, 12, 24, 18, 30, 0, 0, time.UTC)},
				}},
			}},
			admin.Text("line one\nline two"),
			nil,
		},
		admin.Tabs{
			{Title: "Docs", URL: "https://example.com/docs"},
			{Title: "First", Content: admin.Alert{Title: "Careful", Text: "<em>", Style: "warning", Dismissible: true}},
			{Title: "Second", Content: admin.HTML("<hr>")},
		},
		admin.Table{Headers: []string{"A", "B"}, Empty: "Nothing here."},
	}, err
}

func TestAPageShowsWidgets(t *testing.T) {
	client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
		admin.New(admin.NewResource[Event]("events", "Events"), admin.NewPage("stats/reports", "Reports", reports)).
			Dashboard(func(r *web.Request) (admin.Widget, error) {
				return admin.Text("Welcome, " + admin.CurrentUser(r).Name), nil
			}),
	}})
	createAdministrator(t, client)
	logIn(client, "root").AssertRedirect("/admin").AssertSee("Welcome, Root Admin").
		AssertSeeHTML(`href="/admin/stats/reports"`)

	page := client.Get("/admin/stats/reports").AssertOK().
		AssertSeeHTML(`<div class="text-2xl font-bold text-gray-800">0</div>`).
		AssertSeeHTML("bg-emerald-100").AssertSeeHTML("&lt;1%").
		AssertSeeHTML(`/admin/events" class="block`).AssertSee("See them").
		AssertSeeHTML("lg:col-span-8").AssertSeeHTML("lg:col-span-2").
		AssertSeeHTML("Latest &lt;events&gt;").AssertSeeHTML(`<details class="glass-card widget-box">`).
		AssertSeeHTML("<td>&lt;script&gt;</td><td>Yes</td>").AssertSeeHTML("<td><b>bold</b></td><td></td>").
		AssertSeeHTML(`nested</p></td><td>2026-12-24 18:30</td>`).
		AssertSeeHTML("Footer &amp; more").
		AssertSeeHTML(`href="https://example.com/docs"`).
		AssertSeeHTML(`glass-alert-warning`).AssertSeeHTML("&lt;em&gt;").AssertSeeHTML(`aria-label="Dismiss"`).
		AssertSeeHTML("<hr>").
		AssertSeeHTML(`<td colspan="2" class="text-center text-gray-400 py-8">Nothing here.</td>`)
	// The first tab with content is open, and its panel is the one that shows.
	if strings.Count(page.Body, "tab-pane widget-box-body active") != 1 || strings.Count(page.Body, "tab-pane widget-box-body hidden") != 1 {
		t.Error("the tabs don't show one panel")
	}

	editor := editorOf(t, client, "GET", "/events*")
	editor.Get("/admin/stats/reports").AssertForbidden()
}

func TestAWidgetsMistakeFailsThePage(t *testing.T) {
	for name, w := range map[string]admin.Widget{
		"color": admin.Alert{Style: "waring"},
		"box":   admin.Stack{admin.Box{Content: admin.InfoBox{Color: "pink"}}},
		"span":  admin.Row{admin.Span{Width: 13}},
		"view":  admin.View{Name: "missing"},
		"cell":  admin.Table{Rows: [][]any{{admin.Span{Content: admin.Alert{Style: "x"}}}}},
	} {
		t.Run(name, func(t *testing.T) {
			client := newPanelWith(t, laravel.Options{Packages: []laravel.Package{
				admin.New(admin.NewPage("broken", "Broken", func(*web.Request) (admin.Widget, error) { return w, nil })),
			}})
			if _, err := w.Render(client.Context()); err == nil {
				t.Errorf("%#v rendered", w)
			}
		})
	}
}
