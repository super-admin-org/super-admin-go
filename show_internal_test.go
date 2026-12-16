package admin

import (
	"strings"
	"testing"

	"go.laravel.com/web"
)

func TestShowMistakesStopTheApplication(t *testing.T) {
	name := func(s *Show[writer]) { s.Field("Name") }
	column := func(g *Grid[writer]) { g.Column("Name") }
	for want, build := range map[string]func(s *Show[book]){
		`no field "Titel"`:                      func(s *Show[book]) { s.Field("Titel") },
		"shows nothing":                         func(*Show[book]) {},
		"shows nothing ":                        func(s *Show[book]) { s.DisableEdit() },
		`two fields are named "Title"`:          func(s *Show[book]) { s.Field("Title"); s.Field("Title") },
		"which are for lists":                   func(s *Show[book]) { s.Field("Title").Sortable() },
		`no relationship "Author"`:              func(s *Show[book]) { s.One("Author", "Author", name) },
		`use Many for this relationship`:        func(s *Show[book]) { s.One("Fans", "Fans", name) },
		`use One for this relationship`:         func(s *Show[book]) { s.Many("Writer", "Writer", column) },
		"the function configures admin.book":    func(s *Show[book]) { s.Many("Fans", "Fans", func(g *Grid[book]) { g.Column("Title") }) },
		"of admin.book itself":                  func(s *Show[book]) { s.One("Writer.Boss", "Boss", name) },
		`One("Writer"): the model has no field`: func(s *Show[book]) { s.One("Writer", "Writer", func(s *Show[writer]) { s.Field("Nick") }) },
		`Many("Fans"): the grid has no columns`: func(s *Show[book]) { s.Many("Fans", "Fans", func(*Grid[writer]) {}) },
		"has no search or filters":              func(s *Show[book]) { s.Many("Fans", "Fans", func(g *Grid[writer]) { g.Column("Name").Searchable() }) },
		"has no search or filters. Use": func(s *Show[book]) {
			s.Many("Fans", "Fans", func(g *Grid[writer]) { g.Column("Name"); g.Filter(func(f *Filter[writer]) { f.Like("Name") }) })
		},
		`two panels show the relationship`: func(s *Show[book]) { s.Many("Fans", "Fans", column); s.Many("Fans", "Fans", column) },
	} {
		err := NewResource[book]("books", "Books").Show(build).check(Config{})
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

func TestShowFindsTheDisksOfItsPanels(t *testing.T) {
	res := NewResource[book]("books", "Books").Show(func(s *Show[book]) {
		s.Field("Cover").Image("covers")
		s.One("Writer", "Writer", func(s *Show[writer]) { s.Field("Name").File("letters") })
		s.Many("Fans", "Fans", func(g *Grid[writer]) { g.Column("Name").Image() })
	})
	if err := res.check(Config{UploadDisk: "public"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(res.disks(), " "); got != "covers letters public" {
		t.Errorf("disks = %s", got)
	}
}

func TestAPageNeedsItsOwnPath(t *testing.T) {
	for slug, ok := range map[string]bool{"reports": true, "stats/reports": true, "": false, "/": false, "/reports": false, "reports/": false, "auth": false, "auth/reports": false} {
		err := NewPage(slug, "Reports", func(*web.Request) (Widget, error) { return nil, nil }).check(Config{})
		if (err == nil) != ok {
			t.Errorf("check(%q) = %v", slug, err)
		}
	}
}
