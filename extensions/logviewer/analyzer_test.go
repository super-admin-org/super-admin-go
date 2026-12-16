package logviewer

import (
	"fmt"
	"strings"
	"testing"
)

func analyze(t *testing.T, a *analyzer, limit int64, lines ...string) *summary {
	t.Helper()

	text := strings.Join(lines, "\n") + "\n"
	s, err := a.analyze(strings.NewReader(text), int64(len(text)), limit)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

func TestEqualEntriesAreOneIssue(t *testing.T) {
	var lines []string
	for i := range 5 {
		lines = append(lines,
			fmt.Sprintf(`time=2026-02-01T10:00:0%dZ level=INFO msg="GET /posts/%d 200" status=200 duration_ms=%d`, i, i, i),
			fmt.Sprintf(`time=2026-02-01T10:00:0%dZ level=WARN msg="Order %d of user%d@example.com is late"`, i, i, i),
			fmt.Sprintf(`time=2026-02-01T10:00:0%dZ level=ERROR msg="open /tmp/a%d/b.csv: no such file or directory" method=GET path=/export/%d location=/srv/app/export.go:12 type=*fs.PathError`, i, i, i),
		)
	}
	lines = append(lines,
		`time=2026-02-01T10:00:06Z level=ERROR msg="open /tmp/x/b.csv: no such file or directory" location=/srv/app/import.go:40 type=*fs.PathError`,
		`time=2026-02-01T10:00:07Z level=INFO msg="GET /posts/9 404" status=404`,
		`time=2026-02-01T10:00:08Z level=DEBUG msg=hello`,
		`not an entry`,
	)
	s := analyze(t, &analyzer{base: "/srv"}, analyzeLimit, lines...)

	if s.Total != 18 || s.Alerts != 11 || s.counts["error"] != 6 || s.counts["warning"] != 5 || s.counts["info"] != 6 || s.Partly {
		t.Errorf("s = %+v", s)
	}
	if s.First != "2026-02-01 10:00:00 Z" || s.Last != "2026-02-01 10:00:08 Z" {
		t.Errorf("from %s to %s", s.First, s.Last)
	}
	if s.IssueCount != 3 || len(s.Issues) != 3 {
		t.Fatalf("%d issues, want 3", s.IssueCount)
	}
	// Errors first, then the most frequent. The latest entry stands for all.
	first := s.Issues[0]
	if first.Level != "error" || first.Count != 5 || first.Location != "app/export.go:12" || fmt.Sprint(first.Origin) != "[GET /export/4]" ||
		first.First != "2026-02-01 10:00:00 Z" || first.Time != "2026-02-01 10:00:04 Z" || first.Fix.Title != "A file is missing" || !first.Known {
		t.Errorf("first = %+v", first)
	}
	if s.Issues[1].Location != "app/import.go:40" || s.Issues[2].Level != "warning" || s.Issues[2].Count != 5 {
		t.Errorf("issues = %+v, %+v", s.Issues[1], s.Issues[2])
	}
	// Requests with another status are another activity.
	if s.ActivityCount != 3 || s.Activity[0].Count != 5 {
		t.Errorf("activity = %+v", s.Activity)
	}
}

func TestTheSummaryShowsTheMostImportantIssues(t *testing.T) {
	lines := []string{`time=2026-02-01T10:00:00Z level=ERROR msg="One error"`}
	for i := range 12 {
		for range i + 1 {
			lines = append(lines, fmt.Sprintf(`time=2026-02-01T10:00:00Z level=WARN msg="Warning %s"`, strings.Repeat("x", i+1)), fmt.Sprintf(`time=2026-02-01T10:00:00Z level=INFO msg="Info %s"`, strings.Repeat("x", i+1)))
		}
	}
	s := analyze(t, &analyzer{}, analyzeLimit, lines...)

	if s.IssueCount != 13 || len(s.Issues) != issueLimit || s.ActivityCount != 12 || len(s.Activity) != activityLimit {
		t.Fatalf("%d of %d issues, %d of %d activities", len(s.Issues), s.IssueCount, len(s.Activity), s.ActivityCount)
	}
	if s.Issues[0].Level != "error" || s.Issues[1].Count != 12 || s.Issues[7].Count != 6 || s.Activity[0].Count != 12 {
		t.Error("the issues aren't in order")
	}
}

func TestTheSummaryReadsTheEndOfALargeFile(t *testing.T) {
	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf(`time=2026-02-01T10:00:00Z level=INFO msg="Entry %03d"`, i))
	}
	size := int64(len(lines[0]) + 1)
	s := analyze(t, &analyzer{}, 10*size+5, lines...)

	if !s.Partly || s.Total != 10 || s.Activity[0].Message != "Entry 099" {
		t.Errorf("s = %+v", s)
	}
	// A single line longer than the limit, and an empty file.
	if s := analyze(t, &analyzer{}, 10, strings.Repeat("x", 100)); s.Total != 0 {
		t.Errorf("s = %+v", s)
	}
	if s, err := (&analyzer{}).analyze(strings.NewReader(""), 0, 10); err != nil || s.Total != 0 {
		t.Errorf("s = %+v, %v", s, err)
	}
	// The application emptied the file after its size was read.
	if s, err := (&analyzer{}).analyze(strings.NewReader(""), 100, 100); err != nil || s.Total != 0 {
		t.Errorf("s = %+v, %v", s, err)
	}
}

func TestTheNumberOfGroupsHasALimit(t *testing.T) {
	var lines []string
	for i := range groupLimit + 50 {
		name := strings.Map(func(r rune) rune { return r - '0' + 'a' }, fmt.Sprintf("%06d", i))
		lines = append(lines, `time=2026-02-01T10:00:00Z level=ERROR msg=`+name)
	}
	s := analyze(t, &analyzer{}, analyzeLimit, lines...)
	if s.Total != groupLimit+50 || s.Alerts != groupLimit+50 || s.IssueCount != groupLimit {
		t.Errorf("%d entries, %d alerts, %d issues", s.Total, s.Alerts, s.IssueCount)
	}
}

func TestAnIssueSaysWhereItComesFrom(t *testing.T) {
	stack := `goroutine 7 [running]:\nexample.com/lib.Get(0x0)\n\t/go/pkg/mod/example.com/lib@v1.2.3/lib.go:9 +0x1d\nshop/app.Show(...)\n\t/srv/shop/app/show.go:21 +0x44\n`
	s := analyze(t, &analyzer{base: "/srv/shop"}, analyzeLimit,
		`time=2026-02-01T10:00:00Z level=ERROR msg="panic: runtime error: invalid memory address or nil pointer dereference" method=GET path=/nil location=/go/pkg/mod/example.com/lib@v1.2.3/lib.go:9 type=*web.PanicError stack="`+stack+`"`,
	)
	if g := s.Issues[0]; g.Location != "app/show.go:21" || g.Type != "*web.PanicError" {
		t.Errorf("g = %+v", g)
	}

	s = analyze(t, &analyzer{base: "/srv/shop"}, analyzeLimit,
		`time=2026-02-01T10:00:00Z level=ERROR msg="Import failed" error="no such table: posts (SQL: select count(*) from posts where id in (?))" location=/go/pkg/mod/example.com/lib@v1.2.3/lib.go:9 job=jobs.Import`,
	)
	g := s.Issues[0]
	if g.Error != "no such table: posts" || g.SQL != "select count(*) from posts where id in (?)" || g.Location != "example.com/lib@v1.2.3/lib.go:9" || fmt.Sprint(g.Origin) != "[job jobs.Import]" {
		t.Errorf("g = %+v", g)
	}
	if g.Fix.Title != "A table is missing" {
		t.Errorf("fix = %+v", g.Fix)
	}
}

func TestWindowsPathsAreShortened(t *testing.T) {
	a := &analyzer{base: "D:/Work/shop"}
	if got := a.locate("d:/Work/shop/app/show.go:21", ""); got != "app/show.go:21" {
		t.Errorf("got %s", got)
	}
	if got := a.locate("D:/Work/shopping/app/show.go:21", ""); got != "D:/Work/shopping/app/show.go:21" {
		t.Errorf("got %s", got)
	}
}

// Go writes a crash to standard error, over many lines and without a level.
func TestACrashIsOneIssue(t *testing.T) {
	s := analyze(t, &analyzer{base: "/srv/shop"}, analyzeLimit,
		"fatal error: concurrent map writes", "", "goroutine 7 [running]:", "main.main()", "\t/srv/shop/main.go:5 +0x1",
		`time=2026-02-01T10:00:00Z level=INFO msg=started`, "a line of its own",
	)
	if s.Total != 2 || s.IssueCount != 1 {
		t.Fatalf("s = %+v", s)
	}
	g := s.Issues[0]
	if g.Location != "main.go:5" || g.Fix.Title != "Two goroutines used one map at once" || !strings.Contains(g.Attrs[0].Value, "main.main()") || strings.Contains(g.Attrs[0].Value, "of its own") {
		t.Errorf("g = %+v", g)
	}
}

func TestKnownErrorsHaveAFix(t *testing.T) {
	// Messages that the framework, the database drivers and Go write.
	for text, title := range map[string]string{
		"Vite has no build, so pages load no assets: run npm run build, or npm run dev\nvite: the manifest can't be read: The system cannot find the path specified.": "The front end isn't built",
		"no application encryption key has been specified": "The encryption key is missing",
		"crypt: the payload is invalid":                    "Encrypted data can't be read",
		"laravel: the application has no database: set DATABASE_URL, such as postgres://postgres@127.0.0.1/laravel": "No database is configured",
		"view: there's no view named missing.view: add resources/views/missing/view.html":                           "A view is missing or broken",
		`template: posts:3:9: executing "posts" at <.Titel>: can't evaluate field Titel in type models.Post`:        "A view failed while it rendered",
		`urls: no route is named "nope"`: "A route name doesn't exist",
		"urls: signed URL has expired":   "A signed link was refused",
		"queue: jobs.X isn't a job the application knows: add jobs.X{} to laravel.Options.Jobs": "A job isn't registered",

		"SQL logic error: no such table: posts (1)":                                     "A table is missing",
		`ERROR: relation "posts" does not exist (SQLSTATE 42P01)`:                       "A table is missing",
		"Error 1146 (42S02): Table 'laravelgo.posts' doesn't exist":                     "A table is missing",
		"SQL logic error: no such column: nope (1)":                                     "A column is missing",
		`ERROR: column "nope" does not exist (SQLSTATE 42703)`:                          "A column is missing",
		"Error 1054 (42S22): Unknown column 'nope' in 'field list'":                     "A column is missing",
		`db: Post has no column views: name the column in a db tag, such as db:"views"`: "The struct lacks a column of the query",
		"constraint failed: UNIQUE constraint failed: admin_users.username (2067)":      "The value exists already",
		"Error 1062 (23000): Duplicate entry 'root' for key 'admin_users.username'":     "The value exists already",
		"constraint failed: NOT NULL constraint failed: posts.title (1299)":             "A required column got no value",
		"constraint failed: FOREIGN KEY constraint failed (787)":                        "The related row is missing or still in use",
		`ERROR: invalid input syntax for type bigint: "x" (SQLSTATE 22P02)`:             "The value doesn't fit the column",
		"ERROR: deadlock detected (SQLSTATE 40P01)":                                     "Two transactions blocked each other",
		"database is locked (5) (SQLITE_BUSY)":                                          "SQLite is busy",
		`SQL logic error: near "nothing": syntax error (1)`:                             "The SQL has a mistake",
		`FATAL: password authentication failed for user "x" (SQLSTATE 28P01)`:           "The database refused the login",
		`FATAL: database "x" does not exist (SQLSTATE 3D000)`:                           "The database doesn't exist",
		"dial tcp 127.0.0.1:5432: connect: connection refused":                          "The database server doesn't answer",
		"dial tcp 127.0.0.1:6379: connect: connection refused":                          "Redis doesn't answer",
		"the smtp mailer failed, so the failover mailer is trying the next one":         "A mail couldn't be sent",
		"dial tcp 127.0.0.1:1025: connect: connection refused":                          "A mail couldn't be sent",
		"panic: assignment to entry in nil map":                                         "The code wrote to a map that doesn't exist",
		"panic: runtime error: index out of range [5] with length 0":                    "The code read past the end of a list",
		"panic: interface conversion: interface {} is string, not int":                  "A value has another type than expected",
		"panic: runtime error: integer divide by zero":                                  "The code divided by zero",
		"panic: something else":                                                         "The code panicked",
		"dial tcp: lookup nope.invalid: no such host":                                   "A host name can't be found",
		`Get "http://127.0.0.1:1/x": dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it.`: "A service doesn't accept connections",
		`Get "https://x.test": tls: failed to verify certificate: x509: certificate signed by unknown authority`:                                   "The secure connection failed",
		"context deadline exceeded":                                                   "Something took too long",
		"context canceled":                                                            "The other side closed the connection",
		"listen tcp :8080: bind: address already in use":                              "The port is taken",
		"write /var/log/x: no space left on device":                                   "The disk is full",
		"open storage/app/x: permission denied":                                       "The application may not use a file",
		"open /nope/x.csv: The system cannot find the path specified.\n*fs.PathError": "A file is missing",
		"invalid character '<' looking for beginning of value":                        "The JSON isn't what the code expects",
		`strconv.Atoi: parsing "x": invalid syntax`:                                   "A text isn't a number",
		"queue: jobs.X has been attempted more than its 3 Tries allow":                "A job used up its attempts",
		"the job failed and will be retried: no stock":                                "A job failed and will run again",
		"the job failed and will be retried: dial tcp: lookup x: no such host":        "A host name can't be found",
		"slow query": "A query is slow",
		`laravel: SESSION_DRIVER is set to "x", which isn't a session driver: use cookie`: "A setting is wrong",
	} {
		if fix, known := (&analyzer{}).solve("error", text); !known || fix.Title != title {
			t.Errorf("%s\n got %s\nwant %s", text, fix.Title, title)
		}
	}

	for _, text := range []string{"invoice 12 has no lines\n\n*errors.errorString", "order 429 is late", "the striped shirt is sold out"} {
		for _, level := range []string{"error", "warning"} {
			if fix, known := (&analyzer{}).solve(level, text); known || fix.Title != "Unknown "+level || len(fix.Steps) == 0 {
				t.Errorf("%s has the fix %+v", text, fix)
			}
		}
	}
}

func TestEveryFixIsComplete(t *testing.T) {
	titles := map[string]bool{}
	for _, r := range builtIn {
		if r.fix.Title == "" || r.fix.Cause == "" || len(r.fix.Steps) == 0 || titles[r.fix.Title] {
			t.Errorf("the rule %s is incomplete or double", r.fix.Title)
		}
		titles[r.fix.Title] = true
	}
}

func TestSecretsAreHidden(t *testing.T) {
	text := parse([]byte(`time=x level=INFO msg=a password=one user.Token=two tokens=3`))
	if fmt.Sprint(text.Attrs) != "[{password [hidden]} {user.Token [hidden]} {tokens 3}]" {
		t.Errorf("attrs = %v", text.Attrs)
	}
	object := parse([]byte(`{"time":"x","level":"critical","message":"a","context":{"input":{"name":"b","password":"one","list":[{"secret":["two"]}]},"api_key":"three"}}`))
	if all := fmt.Sprint(object); object.Level != "error" || strings.Contains(all, "one") || strings.Contains(all, "two") || strings.Contains(all, "three") || !strings.Contains(all, `"name": "b"`) {
		t.Errorf("entry = %s", all)
	}
}
