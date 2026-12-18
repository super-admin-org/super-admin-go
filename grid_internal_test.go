package admin

import (
	"context"
	"strings"
	"testing"

	"go.laravel.com/model"
)

func TestGridMistakesStopTheApplication(t *testing.T) {
	build := func(configure func(g *Grid[article])) error {
		return NewResource[article]("articles", "Articles").Grid(configure).check(Config{})
	}

	for want, configure := range map[string]func(g *Grid[article]){
		`"Titel"`:                   func(g *Grid[article]) { g.Column("Titel") },
		"no relationship":           func(g *Grid[article]) { g.Column("Writer.Name") },
		"isn't a column of the":     func(g *Grid[article]) { g.Column("Shown").Display(func(article) any { return 1 }).Sortable() },
		"only text and whole":       func(g *Grid[article]) { g.Column("Rating").Searchable() },
		`no badge color "pink"`:     func(g *Grid[article]) { g.Column("Title").Label(map[string]string{"a": "pink"}) },
		"DateTime needs":            func(g *Grid[article]) { g.Column("Title").DateTime("2006") },
		"two columns are named":     func(g *Grid[article]) { g.Column("Title"); g.Column("Title") },
		"has no columns":            func(*Grid[article]) {},
		"numbers above 0":           func(g *Grid[article]) { g.Column("ID"); g.PerPage(0) },
		`no field "Wen"`:            func(g *Grid[article]) { g.Column("ID"); g.OrderBy("Wen") },
		"need a text field":         func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Like("Views") }) },
		"need Select or SelectFrom": func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.In("Title") }) },
		"has two filters": func(g *Grid[article]) {
			g.Column("ID")
			g.Filter(func(f *Filter[article]) { f.Gt("Views"); f.Lt("Views") })
		},
		"need a number or a time":        func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Between("Title") }) },
		"a maximum above 0":              func(g *Grid[article]) { g.Column("Views").ProgressBar(0) },
		"Carousel needs":                 func(g *Grid[article]) { g.Column("Views").Carousel() },
		"more than one way":              func(g *Grid[article]) { g.Column("Title").JSON().Image() },
		"in more than one way":           func(g *Grid[article]) { g.Column("Views").FileSize().ProgressBar() },
		"Like, StartsWith, and EndsWith": func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.EndsWith("Views") }) },
		"Day, Month, and Year":           func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Month("Title") }) },
		"Time needs a time.Time":         func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Time("Views") }) },
		"In and NotIn":                   func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.NotIn("Title") }) },
		"used twice": func(g *Grid[article]) {
			g.Column("ID")
			same := func(q *model.Builder[article]) *model.Builder[article] { return q }
			g.Filter(func(f *Filter[article]) { f.Scope("a", "A", same); f.Scope("a", "B", same) })
		},
	} {
		if err := build(configure); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}

	for want, configure := range map[string]func(g *Grid[article]){
		"the form has no field":          func(g *Grid[article]) { g.Column("ID").Editable() },
		"need a bool field":              func(g *Grid[article]) { g.Column("Title").Switch() },
		"holds a list":                   func(g *Grid[article]) { g.Column("Title").Checkbox(Choice("a", "A")) },
		"needs options":                  func(g *Grid[article]) { g.Column("Title").Radio() },
		"and also open, copy":            func(g *Grid[article]) { g.Column("Title").Editable().Copyable() },
		"doesn't show a column":          func(g *Grid[article]) { g.Column("Shown").Display(func(article) any { return 1 }).Editable() },
		"names no fields":                func(g *Grid[article]) { g.Column("ID"); g.SwitchGroup("Flags") },
		"TotalRow needs":                 func(g *Grid[article]) { g.Column("Title").TotalRow() },
		"which the create page requires": func(g *Grid[article]) { g.Column("ID"); g.QuickCreate("Body") },
		"QuickCreate shows":              func(g *Grid[article]) { g.Column("ID"); g.QuickCreate("Nope") },
		"lowercase letters": func(g *Grid[article]) {
			g.Column("ID")
			RowAction(g, Action[article, NoInput]{Key: "Bad Key", Title: "A", Handle: noAction})
		},
		"has no Handle": func(g *Grid[article]) { g.Column("ID"); GridAction(g, Action[article, NoInput]{Key: "a", Title: "A"}) },
		"two actions have": func(g *Grid[article]) {
			g.Column("ID")
			BatchAction(g, Action[article, NoInput]{Key: "a", Title: "A", Handle: noAction})
			GridAction(g, Action[article, NoInput]{Key: "a", Title: "B", Handle: noAction})
		},
		"saves to a table": func(g *Grid[article]) {
			g.Column("ID")
			RowAction(g, Action[article, note]{Key: "a", Title: "A", Form: func(f *Form[note]) { f.Text("Text").Unique() }, Handle: func(context.Context, []article, note) (string, error) { return "", nil }})
		},
		"the Selector of": func(g *Grid[article]) {
			g.Column("ID")
			g.Filter(func(f *Filter[article]) { f.Like("Title").Selector() })
		},
		"can't have a filter": func(g *Grid[article]) { g.Column("Shown").Display(func(article) any { return 1 }).Filter() },
		"Orderable needs":     func(g *Grid[article]) { g.Column("Rating").Orderable() },
		"Sortable needs":      func(g *Grid[article]) { g.Column("ID"); g.Sortable("Title") },
		"can't show on detail pages": func(g *Grid[article]) {
			g.Column("ID")
			BatchAction(g, Action[article, NoInput]{Key: "a", Title: "A", Detail: true, Handle: noAction})
		},
	} {
		if err := build(configure); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
	readOnly := NewResource[article]("articles", "Articles").Grid(func(g *Grid[article]) { g.Column("Title").Editable() })
	readOnly.readOnly = true
	if err := readOnly.check(Config{}); err == nil || !strings.Contains(err.Error(), "no edit pages") {
		t.Errorf("err = %v, want the resource's edit pages", err)
	}
	sorted := NewResource[article]("articles", "Articles").Grid(func(g *Grid[article]) { g.Column("Title"); g.Sortable("ID") })
	sorted.readOnly = true
	if err := sorted.check(Config{}); err == nil || !strings.Contains(err.Error(), "Sortable needs edit pages") {
		t.Errorf("err = %v, want Sortable's edit pages", err)
	}

	for want, configure := range map[string]func(g *Grid[book]){
		"Call Table":              func(g *Grid[book]) { g.Column("Specs") },
		"holds rows or an object": func(g *Grid[book]) { g.Column("Info").Table().Sortable() },
	} {
		if err := NewResource[book]("books", "Books").Grid(configure).check(Config{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}

	if err := NewResource[article]("articles", "Articles").Columns("ID").Grid(func(*Grid[article]) {}).check(Config{}); err == nil {
		t.Error("Columns and Grid were accepted together")
	}
}

type note struct{ Text string }

func noAction(context.Context, []article, NoInput) (string, error) { return "", nil }

func TestSafeCell(t *testing.T) {
	for text, want := range map[string]string{
		"": "", "plain": "plain", "-5": "-5", "+1.5e3": "+1.5e3", "a=b": "a=b",
		"=HYPERLINK(1)": "'=HYPERLINK(1)", "-2+3": "'-2+3", "@SUM(1)": "'@SUM(1)", "\t=1": "'\t=1",
	} {
		if got := safeCell(text); got != want {
			t.Errorf("safeCell(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestExcelColumnsAndText(t *testing.T) {
	for i, want := range map[int]string{0: "A", 25: "Z", 26: "AA", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA"} {
		if got := columnLetters(i); got != want {
			t.Errorf("columnLetters(%d) = %q, want %q", i, got, want)
		}
	}
	for text, want := range map[string]bool{"5": true, "-9.5": true, "007": false, "1e5": false, "12345678901234567": false, "=1+1": false, "": false} {
		if got := plainNumber.MatchString(text); got != want {
			t.Errorf("%q is a number: %v", text, got)
		}
	}
	if got := xmlText("a<b>&\x00c\x1f"); got != "a&lt;b&gt;&amp;c" {
		t.Errorf("xmlText = %q", got)
	}
	if got := sheetName(" [Big]: sheet/name that is far too long for Excel "); got != "Big   sheet name that is far t" && len([]rune(got)) > 31 {
		t.Errorf("sheetName = %q", got)
	}
}
