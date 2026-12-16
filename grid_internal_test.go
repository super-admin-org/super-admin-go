package admin

import (
	"strings"
	"testing"

	"go.laravel.com/model"
)

func TestGridMistakesStopTheApplication(t *testing.T) {
	build := func(configure func(g *Grid[article])) error {
		return NewResource[article]("articles", "Articles").Grid(configure).check(Config{})
	}

	for want, configure := range map[string]func(g *Grid[article]){
		`"Titel"`:                 func(g *Grid[article]) { g.Column("Titel") },
		"no relationship":         func(g *Grid[article]) { g.Column("Writer.Name") },
		"isn't a column of the":   func(g *Grid[article]) { g.Column("Shown").Display(func(article) any { return 1 }).Sortable() },
		"only text and whole":     func(g *Grid[article]) { g.Column("Rating").Searchable() },
		`no badge color "pink"`:   func(g *Grid[article]) { g.Column("Title").Label(map[string]string{"a": "pink"}) },
		"DateTime needs":          func(g *Grid[article]) { g.Column("Title").DateTime("2006") },
		"two columns are named":   func(g *Grid[article]) { g.Column("Title"); g.Column("Title") },
		"has no columns":          func(*Grid[article]) {},
		"numbers above 0":         func(g *Grid[article]) { g.Column("ID"); g.PerPage(0) },
		`no field "Wen"`:          func(g *Grid[article]) { g.Column("ID"); g.OrderBy("Wen") },
		"Like needs a text field": func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Like("Views") }) },
		"needs Select":            func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.In("Title") }) },
		"has two filters": func(g *Grid[article]) {
			g.Column("ID")
			g.Filter(func(f *Filter[article]) { f.Gt("Views"); f.Lt("Views") })
		},
		"need a number or a time": func(g *Grid[article]) { g.Column("ID"); g.Filter(func(f *Filter[article]) { f.Between("Title") }) },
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

	if err := NewResource[article]("articles", "Articles").Columns("ID").Grid(func(*Grid[article]) {}).check(Config{}); err == nil {
		t.Error("Columns and Grid were accepted together")
	}
}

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
