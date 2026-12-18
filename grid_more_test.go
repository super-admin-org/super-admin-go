package admin_test

import (
	"archive/zip"
	"context"
	"fmt"
	"html/template"
	"io"
	"strings"
	"testing"

	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

// moreTalks shows the talks with the other column options and filters.
func moreTalks() *admin.ResourceOf[Talk] {
	return admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID").Sortable()
		g.Column("Title").Copyable()
		g.Column("Rank").ProgressBar(4)
		g.Column("Price").Prefix("$").Suffix(" net")
		g.Column("Status").Secret()
		g.Column("Cover").Carousel()
		g.Column("Public").Expand(func(talk Talk) any { return admin.Text("Expanded " + talk.Title) })
		g.Column("Speaker.Name", "Speaker").Modal("About the speaker", func(Talk) any { return template.HTML("<b>bold</b>") })
		g.Filter(func(f *admin.Filter[Talk]) {
			f.StartsWith("Title").Help("The first letters.")
			f.NotEqual("Status")
			f.NotIn("Rank").Select(admin.Choice(1, "One"), admin.Choice(2, "Two"), admin.Choice(3, "Three"))
			f.Group("Price")
			f.Day("StartsAt")
			f.Time("EndsAt")
			f.Equal("Public").Hidden()
			f.Where("speaker", "Speaker", func(q *model.Builder[Talk], name string) *model.Builder[Talk] {
				return q.WhereHas[Speaker]("speaker", func(q *model.Builder[Speaker]) *model.Builder[Speaker] {
					return q.WhereLike("name", name+"%", false)
				})
			})
		})
	})
}

// otherTalks has the filters that moreTalks can't have, one filter a field.
func otherTalks() *admin.ResourceOf[Talk] {
	return admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID")
		g.Column("Title")
		g.Filter(func(f *admin.Filter[Talk]) {
			f.EndsWith("Title")
			f.Month("StartsAt")
			f.Year("EndsAt")
			f.Group("Status")
		})
	})
}

func TestTheOtherFiltersKeepTheirRows(t *testing.T) {
	client := talksPanel(t, moreTalks(), nil)

	for query, want := range map[string]string{
		"filter[title]=BE":                                  "beta_2, Beta 50%",
		"filter[title]=eta":                                 "",
		"filter[status]=live":                               formula + ", Beta 50%",
		"filter[rank][]=2":                                  "Beta 50%, Alpha",
		"filter[rank][]=2&filter[rank][]=3":                 "Beta 50%",
		"filter[price][op]=gt&filter[price][value]=9.5":     formula + ", beta_2",
		"filter[price][op]=ne&filter[price][value]=5":       formula + ", beta_2, Beta 50%",
		"filter[price][op]=lt&filter[price][value]=":        formula + ", beta_2, Beta 50%, Alpha",
		"filter[price][op]=contains&filter[price][value]=1": "",
		"filter[starts_at]=24":                              "Beta 50%, Alpha",
		"filter[starts_at]=32":                              "",
		"filter[ends_at]=23:00":                             "Beta 50%",
		"filter[ends_at]=22:00":                             "",
		"filter[speaker]=Rah":                               "Beta 50%",
		"filter[public]=1":                                  "beta_2, Alpha",
	} {
		if got := titles(t, client, query); got != want {
			t.Errorf("%q lists %q, want %q", query, got, want)
		}
	}

	client.Get("/admin/talks").AssertOK().
		AssertSeeHTML(`<p class="mt-1 text-xs text-gray-500">The first letters.</p>`).
		AssertSeeHTML(`<select name="filter[price][op]" form="grid-form"`).
		AssertSeeHTML(`<option value="gt">is above</option>`).
		AssertDontSeeHTML(`<option value="contains">`).
		AssertSeeHTML(`type="number" name="filter[starts_at]" value="" step="1" min="1" max="31"`).
		AssertSeeHTML(`type="time" name="filter[ends_at]"`).
		AssertDontSeeHTML(`filter[public]`)
	client.Get("/admin/talks?filter[public]=1").AssertSeeHTML(`<input type="hidden" name="filter[public]" value="1" form="grid-form">`)
	client.Get("/admin/talks?filter[starts_at]=32").AssertSee("Enter a whole number from 1 to 31.")
}

func TestFiltersOfTextAndParts(t *testing.T) {
	client := talksPanel(t, otherTalks(), nil)

	for query, want := range map[string]string{
		"filter[title]=2":                                     "beta_2",
		"filter[title]=%25":                                   "Beta 50%",
		"filter[starts_at]=12":                                formula + ", beta_2, Beta 50%, Alpha",
		"filter[starts_at]=11":                                "",
		"filter[ends_at]=2026":                                "Beta 50%",
		"filter[ends_at]=2025":                                "",
		"filter[status][op]=starts&filter[status][value]=L":   "beta_2, Alpha",
		"filter[status][op]=ends&filter[status][value]=T":     "Beta 50%",
		"filter[status][op]=contains&filter[status][value]=o": formula,
		"filter[status][op]=eq&filter[status][value]=live":    "beta_2, Alpha",
		"filter[status][op]=gt&filter[status][value]=a":       "",
	} {
		if got := titles(t, client, query); got != want {
			t.Errorf("%q lists %q, want %q", query, got, want)
		}
	}
}

func TestTheOtherColumnOptionsShow(t *testing.T) {
	client := talksPanel(t, moreTalks(), nil)

	page := client.Get("/admin/talks?_sort=id").AssertOK().
		AssertSeeHTML(`data-cell-copy="Alpha"`).
		AssertSeeHTML(`style="width: 75.0%"`).
		AssertSeeHTML(`<span class="text-gray-500">$</span>5<span class="text-gray-500"> net</span>`).
		AssertSeeHTML(`data-cell-secret aria-label="Show the value">••••••</button><span hidden>live</span>`).
		AssertSeeHTML(`data-carousel-open="0"`).
		AssertSeeHTML(`data-cell-expand>`).
		AssertSeeHTML(`class="cell-expanded" hidden><td colspan="10"><p class="text-sm text-gray-700 whitespace-pre-line">Expanded Alpha</p></td></tr>`).
		AssertSeeHTML(`<h3 id="cell-detail-`).
		AssertSeeHTML(`About the speaker</h3>`).
		AssertSeeHTML(`<b>bold</b>`)
	if got := strings.Count(page.Body, `class="glass-modal hidden"`); got != 4 {
		t.Errorf("the page has %d modals, want one for each talk", got)
	}
	page.AssertSeeHTML(`data-cell-modal><i class="icon-clone"></i> Ada</button>`).
		AssertSeeHTML(`data-cell-modal><i class="icon-clone"></i> Show</button>`)

	// Exports leave out what only the page shows.
	rows := exported(t, client, "_export=all&_sort=id")
	if got := strings.Join(rows[1][1:], "|"); got != "Alpha|3|5|live|/covers/a.png|Yes|Ada" {
		t.Errorf("the first row is %q", got)
	}
}

func TestTablesShowRowsAndObjects(t *testing.T) {
	o := openOrdersWith(t, admin.NewResource[Order]("orders", "Orders").Form(orderForm).Grid(func(g *admin.Grid[Order]) {
		g.Column("ID")
		g.Column("Number").Downloadable()
		g.Column("Prices").Table()
		g.Column("Address").Table()
	}))
	o.From("/admin/orders/create").Post("/admin/orders", o.form(nil)).AssertRedirect("/admin/orders")

	o.Get("/admin/orders").AssertOK().
		AssertSeeHTML(`<thead><tr><th>Label</th><th>Amount</th></tr></thead>`).
		AssertSeeHTML(`<tr><td>Gross</td><td>11.9</td></tr>`).
		AssertSeeHTML(`<tr><td>Street</td><td>1 Main Street</td></tr>`).
		AssertSeeHTML(` download><i class="icon-download"></i> A-1</a>`)
}

func toolsTalks() *admin.ResourceOf[Talk] {
	return admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID").Sortable()
		g.Column("Title").Help("What the talk is called.").QRCode()
		g.Column("Rank").TotalRow()
		g.Column("Price").TotalRow(func(total float64) any { return fmt.Sprintf("$%.2f", total) })
		g.Column("Status").Hide()
		g.Header(func(ctx context.Context, rows *model.Builder[Talk]) any {
			n, err := rows.Count(ctx)
			if err != nil {
				return err.Error()
			}
			return admin.Text(fmt.Sprintf("%d talks match", n))
		})
		g.Footer(func(context.Context, *model.Builder[Talk]) any { return template.HTML("<b>The end</b>") })
		g.FixHeader()
		g.FixColumns(1, 1)
		g.DoubleClick()
		g.HotKeys()
		g.Filter(func(f *admin.Filter[Talk]) { f.Like("Title") })
	})
}

func TestTheListsTools(t *testing.T) {
	client := talksPanel(t, toolsTalks(), nil)
	alpha := find[Talk](t, client, "title", "Alpha")

	page := client.Get("/admin/talks?filter[title]=beta").AssertOK().
		AssertSeeHTML(`data-sa-tooltip="What the talk is called."`).
		AssertSeeHTML(`<i class="icon-qrcode"></i> beta_2</button>`).
		AssertSeeHTML(`<svg`).
		AssertSeeHTML(`2 talks match`).
		AssertSeeHTML(`<b>The end</b>`).
		AssertSeeHTML(`<td><span class="font-semibold">Total</span></td>`).
		AssertSeeHTML(`<td>3</td><td>$29.50</td>`).
		AssertSeeHTML(`grid-fixed-header"`).
		AssertSeeHTML(`data-grid-fix="1 1"`).
		AssertSeeHTML(`data-grid-hotkeys`).
		AssertSeeHTML(`<input type="checkbox" name="_columns[]" value="Status" form="grid-form" class="rounded"> Status</label>`).
		AssertSeeHTML(`<input type="checkbox" name="_columns[]" value="Rank" form="grid-form" checked class="rounded"> Rank</label>`)
	if strings.Contains(page.Body, `<span class="text-gray-500"></span>`) || strings.Contains(page.Body, ">draft<") {
		t.Error("the hidden Status column shows")
	}
	client.Get("/admin/talks").AssertSeeHTML(`data-grid-open="` + "http://example.com/admin/talks/" + id(alpha.ID) + `/edit"`)

	// The admin picks the columns, and the export has the same.
	rows := exported(t, client, "_export=all&_sort=id&_columns[]=Title&_columns[]=Status")
	if got := fmt.Sprint(rows[0], rows[1]); got != "[Title Status] [Alpha live]" {
		t.Errorf("the export is %s", got)
	}
	client.Get("/admin/talks?_columns[]=Nope").AssertSee("Rank")
}

func TestFiltersInTheHeadings(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID")
		g.Column("Title").Filter()
		g.Column("Price").Filter()
		g.Column("Status").Filter(func(f *admin.Filter[Talk]) *admin.FilterInput {
			return f.In("Status").Select(admin.Choice("live", "Live"), admin.Choice("draft", "Draft"))
		})
		g.Column("Public").Filter()
	}), nil)

	for query, want := range map[string]string{
		"filter[title]=beta":                                           "beta_2, Beta 50%",
		"filter[price][from]=9&filter[price][to]=20":                   "beta_2, Beta 50%",
		"filter[status][]=draft":                                       "Beta 50%",
		"filter[public]=1":                                             "beta_2, Alpha",
		"filter[public]=0&filter[status][]=live":                       "",
		"filter[title]=a&filter[price][from]=9":                        "beta_2, Beta 50%",
		"filter[title]=a&filter[price][from]=10&filter[status][]=live": "beta_2",
	} {
		if got := titles(t, client, query); got != want {
			t.Errorf("%q lists %q, want %q", query, got, want)
		}
	}
	page := client.Get("/admin/talks?filter[title]=beta").AssertOK().
		AssertSeeHTML(`class="text-primary-600" data-sa-toggle="dropdown" data-column-filter aria-expanded="false" title="Filter Title"`).
		AssertSeeHTML(`<input id="filter[title]" type="text" name="filter[title]" value="beta"`).
		AssertSeeHTML(`name="filter[price][from]"`).
		AssertDontSeeHTML(`data-sa-target="#grid-filter"`)
	if strings.Count(page.Body, `name="filter[title]"`) != 1 {
		t.Error("the panel shows a filter of the headings too")
	}
}

func TestSelectorsFilterWithOneClick(t *testing.T) {
	client := talksPanel(t, admin.NewResource[Talk]("talks", "Talks").Grid(func(g *admin.Grid[Talk]) {
		g.Column("ID")
		g.Column("Title")
		g.Filter(func(f *admin.Filter[Talk]) {
			f.In("Status").Select(admin.Choice("live", "Live"), admin.Choice("draft", "Draft"), admin.Choice("gone", "Gone")).Selector()
			f.Equal("Rank").Select(admin.Choice(1, "One"), admin.Choice(2, "Two")).Selector()
		})
	}), nil)

	if got := titles(t, client, "filter[status][]=live&filter[status][]=gone&filter[rank]=2"); got != formula+", beta_2" {
		t.Errorf("the selectors list %q", got)
	}
	client.Get("/admin/talks?filter[status][]=live&page=2").AssertOK().
		AssertSeeHTML(`aria-label="Status"`).
		AssertSeeHTML(`<a href="?" class="grid-selector-choice no-underline">All</a>`).
		AssertSeeHTML(`<a href="?" class="grid-selector-choice no-underline grid-selector-chosen" aria-current="true">Live</a>`).
		AssertSeeHTML(`<a href="?filter%5Bstatus%5D%5B%5D=live&amp;filter%5Bstatus%5D%5B%5D=draft" class="grid-selector-choice no-underline">Draft</a>`).
		AssertSeeHTML(`<a href="?filter%5Brank%5D=2&amp;filter%5Bstatus%5D%5B%5D=live" class="grid-selector-choice no-underline">Two</a>`).
		AssertDontSeeHTML(`data-sa-target="#grid-filter"`)
}

func TestExcelExports(t *testing.T) {
	client := talksPanel(t, talks(), nil)

	response := client.Get("/admin/talks?_export=all&_format=xlsx&_sort=id&filter[status][]=live&filter[status][]=draft").AssertOK().
		AssertHeaderContains("Content-Type", "spreadsheetml.sheet").
		AssertHeaderContains("Content-Disposition", ".xlsx")
	archive, err := zip.NewReader(strings.NewReader(response.Body), int64(len(response.Body)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r)
		files[file.Name] = string(body)
	}
	if !strings.Contains(files["xl/workbook.xml"], `<sheet name="Talks"`) || files["[Content_Types].xml"] == "" {
		t.Errorf("the workbook is %q", files["xl/workbook.xml"])
	}
	sheet := files["xl/worksheets/sheet1.xml"]
	for _, want := range []string{
		`<c r="A1" s="1" t="inlineStr"><is><t xml:space="preserve">ID</t></is></c>`,
		`<c r="B2" t="inlineStr"><is><t xml:space="preserve">Alpha</t></is></c>`,
		`<c r="D2"><v>3</v></c>`,
		`<c r="E3"><v>9.5</v></c>`,
		`<t xml:space="preserve">Beta 50%</t>`,
		`state="frozen"`,
	} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet has no %s: %s", want, sheet[:min(len(sheet), 1500)])
		}
	}
	if strings.Contains(sheet, "gone") || strings.Count(sheet, "<row ") != 4 {
		t.Errorf("the sheet has %d rows", strings.Count(sheet, "<row "))
	}
	client.Get("/admin/talks").AssertSeeHTML(`_export=all&amp;_format=xlsx`)
}
