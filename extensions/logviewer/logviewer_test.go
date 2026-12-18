package logviewer_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/laraveltest"

	admin "github.com/super-admin-org/super-admin-go"
	"github.com/super-admin-org/super-admin-go/extensions/logviewer"
	"github.com/super-admin-org/super-admin-go/internal/paneltest"
)

var today = "laravel-" + time.Now().Format(time.DateOnly) + ".log"

// openLogs starts a panel whose application has the files in storage/logs.
func openLogs(t *testing.T, files map[string]string, extension ...admin.Extension) (*laraveltest.Client, string) {
	t.Helper()

	base := t.TempDir()
	dir := filepath.Join(base, "storage", "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if len(extension) == 0 {
		extension = []admin.Extension{logviewer.New()}
	}
	client := paneltest.New(t, laravel.Options{}, map[string]string{"APP_BASE_PATH": base, "LOG_CHANNEL": "stderr,daily"}, extension...)

	return client, dir
}

func TestTheLogViewerReadsWhatTheFrameworkWrites(t *testing.T) {
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "x.log")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			var handler slog.Handler = slog.NewTextHandler(file, &slog.HandlerOptions{Level: slog.LevelDebug})
			if format == "json" {
				// The framework's names for the keys and levels.
				handler = slog.NewJSONHandler(file, &slog.HandlerOptions{Level: slog.LevelDebug, ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
					if a.Key == slog.MessageKey {
						a.Key = "message"
					}
					if a.Key == slog.LevelKey {
						a.Value = slog.StringValue(map[slog.Level]string{slog.LevelWarn: "warning", slog.LevelError: "error"}[a.Value.Any().(slog.Level)])
					}

					return a
				}})
			}
			logger := slog.New(handler)
			logger.ErrorContext(context.Background(), "Payment <failed>: \"no\" = money", "error", errors.New("line one\nline two"), "order", 7, "key with space", "a=b")
			logger.Warn("Slow")
			file.Close()
			text, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			client, _ := openLogs(t, map[string]string{"x.log": string(text)})
			client.Get("/admin/logs/x.log").AssertOK().
				AssertSee(`Payment <failed>: "no" = money`).AssertSeeHTML("line one\nline two").AssertSee("key with space").AssertSee("a=b").
				AssertSeeHTML(`badge bg-danger shrink-0">error`).AssertSeeHTML(`badge bg-warning shrink-0">warning`).
				AssertSee(time.Now().Format("2006-01-02")).AssertDontSee("msg=").AssertDontSee(`"message"`)
		})
	}
}

func TestTheLogViewerShowsTheLatestFileAndEntriesFirst(t *testing.T) {
	client, dir := openLogs(t, map[string]string{
		"old.log": "time=2026-01-01T10:00:00Z level=INFO msg=ancient\n", "new.log": "time=2026-02-01T10:00:00+06:00 level=INFO msg=first\nplain <text>\n\ntime=2026-02-01T10:00:01+06:00 level=INFO msg=second\n",
		"notes.txt": "private", ".gitignore": "*",
	})
	for name, hours := range map[string]int{"old.log": -48, "new.log": 48} {
		at := time.Now().Add(time.Duration(hours) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}

	page := client.Get("/admin/logs").AssertOK().AssertTitle("Log viewer | Super Admin").AssertSee("old.log").AssertSee("plain <text>").
		AssertSee("2026-02-01 10:00:00 +06:00").AssertDontSee("ancient").AssertDontSee("notes.txt").AssertDontSee("daily channel").AssertDontSee("Older <")
	_, body, _ := strings.Cut(string(page.Body), `id="entries"`)
	if strings.Index(body, "second") > strings.Index(body, "plain &lt;text&gt;") || strings.Index(body, "plain &lt;text&gt;") > strings.Index(body, "first") {
		t.Error("the entries aren't in order")
	}
	client.Get("/admin/logs/old.log").AssertOK().AssertSee("ancient")
}

func TestTheLogViewerSearchesAndPages(t *testing.T) {
	var text strings.Builder
	for i := range 120 {
		level := "INFO"
		if i%40 == 0 {
			level = "ERROR"
		}
		fmt.Fprintf(&text, "time=2026-02-01T10:00:00Z level=%s msg=\"Entry %03d.\"\n", level, i)
	}
	client, _ := openLogs(t, map[string]string{"x.log": text.String()})

	seen := map[string]int{}
	path, pages := "/admin/logs/x.log", 0
	for path != "" {
		pages++
		body := string(client.Get(path).AssertOK().Body)
		for i := range 120 {
			name := fmt.Sprintf("Entry %03d.", i)
			if strings.Contains(body, name) {
				seen[name]++
			}
		}
		path = ""
		if _, rest, ok := strings.Cut(body, `/admin/logs/x.log?before=`); ok {
			offset, _, _ := strings.Cut(rest, `"`)
			path = "/admin/logs/x.log?before=" + offset
		}
	}
	if pages != 3 || len(seen) != 120 {
		t.Errorf("%d pages with %d entries, want 3 with 120", pages, len(seen))
	}
	for name, times := range seen {
		if times != 1 {
			t.Errorf("%s is on %d pages", name, times)
		}
	}

	client.Get("/admin/logs/x.log?level=error").AssertOK().AssertSee("Entry 000.").AssertSee("Entry 080.").AssertDontSee("Entry 081.")
	client.Get("/admin/logs/x.log?q=" + url.QueryEscape("entry 01")).AssertOK().AssertSee("Entry 019.").AssertDontSee("Entry 020.")
	client.Get("/admin/logs/x.log?q=nothing").AssertOK().AssertSee("No entry matches.")
	client.Get("/admin/logs/x.log?before=99999999").AssertOK().AssertSee("Entry 119.")
	client.Get("/admin/logs/x.log?before=-1").AssertNotFound()
	client.Get("/admin/logs/x.log?before=x").AssertNotFound()
}

func TestTheSummaryExplainsTheErrors(t *testing.T) {
	var text strings.Builder
	for i := range 3 {
		fmt.Fprintf(&text, "time=2026-02-01T10:00:0%dZ level=ERROR msg=\"SQL logic error: no such table: <posts> (1) (SQL: select * from posts where id = ?)\" method=GET path=/posts/%d type=*db.QueryError request_id=r%d\n", i, i, i)
	}
	text.WriteString("time=2026-02-01T10:00:04Z level=WARN msg=\"Courier API: Closed\"\n")
	for i := range 60 {
		fmt.Fprintf(&text, "time=2026-02-01T10:00:05Z level=INFO msg=\"GET /posts/%d 200\" status=200\n", i)
	}
	files := map[string]string{"x.log": text.String(), "quiet.log": "time=2026-02-01T10:00:00Z level=INFO msg=fine\n", "plain.log": "hello\n", "empty.log": ""}
	client, _ := openLogs(t, files, logviewer.New().Suggest("courier api", logviewer.Fix{Title: "The courier is closed", Cause: "It's Friday.", Steps: []string{"Wait <a day>."}, Commands: []string{"go home"}}))

	page := client.Get("/admin/logs/x.log").AssertOK().
		AssertSee("whole file").AssertSee("4 errors and warnings in 2 different issues.").
		AssertSeeHTML(`/admin/logs/x.log?level=error#entries`).AssertSee("all 64").AssertSee("error 3").AssertSee("warning 1").AssertSee("info 60").AssertDontSee("debug 0").
		AssertSee("A table is missing").AssertSee("laravel migrate:status").AssertSee("GET /posts/2").AssertSee("select * from posts where id = ?").AssertSee("The latest of 3 entries.").
		AssertSee("The courier is closed").AssertSee("Wait <a day>.").AssertSee("go home").AssertDontSee("general advice").
		AssertSee("Info and debug activity: 1 message")
	if body := string(page.Body); strings.Contains(body, "<posts>") || strings.Index(body, "A table is missing") > strings.Index(body, "The courier is closed") {
		t.Error("the issues aren't escaped or in order")
	}

	// The summary stays while the list is filtered, but not on older pages.
	client.Get("/admin/logs/x.log?level=info").AssertOK().AssertSee("A table is missing").AssertSeeHTML(`aria-current="true">info 60`)
	client.Get("/admin/logs/x.log?before=200").AssertOK().AssertDontSee("How to fix").AssertDontSee("Summary")

	client.Get("/admin/logs/quiet.log").AssertOK().AssertSee("No errors or warnings.").AssertDontSee("How to fix")
	client.Get("/admin/logs/plain.log").AssertOK().AssertDontSee("Summary")
	client.Get("/admin/logs/empty.log").AssertOK().AssertDontSee("Summary").AssertSee("No entries.")
}

// One panel per test: a second panel on a shared database would wait for the
// first one's transaction.
func TestWithoutSummaryShowsOnlyTheEntries(t *testing.T) {
	client, _ := openLogs(t, map[string]string{"x.log": "time=2026-02-01T10:00:04Z level=WARN msg=\"Courier API: Closed\"\n"}, logviewer.New().WithoutSummary())
	client.Get("/admin/logs/x.log?level=warning").AssertOK().AssertDontSee("Summary").AssertSee("Courier API: Closed")
}

func TestAWrongPatternStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{Packages: []laravel.Package{admin.New().Extend(logviewer.New().Suggest("(", logviewer.Fix{Title: "Broken"}))}})
	if err == nil || !strings.Contains(err.Error(), `the pattern of the suggestion "Broken"`) {
		t.Errorf("err = %v", err)
	}
}

func TestTheLogViewerStaysInItsFolder(t *testing.T) {
	client, dir := openLogs(t, map[string]string{"x.log": "x\n", "notes.txt": "private\n"})
	secret := filepath.Join(filepath.Dir(dir), "secret.log")
	if err := os.WriteFile(secret, []byte("private\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.log"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Windows lets only some accounts make links.
	linked := os.Symlink(secret, filepath.Join(dir, "link.log")) == nil

	for _, name := range []string{"notes.txt", "missing.log", "folder.log", "..%2fsecret.log", "..%5csecret.log", "%2e%2e%2fsecret.log", "X.LOG"} {
		client.Get("/admin/logs/" + name).AssertNotFound()
		client.Get("/admin/logs/" + name + "/download").AssertNotFound()
		client.Delete("/admin/logs/" + name).AssertNotFound()
	}
	if linked {
		client.Get("/admin/logs/link.log").AssertNotFound()
	} else {
		t.Log("this account can't make links, so they weren't tested")
	}
	if _, err := os.Stat(secret); err != nil {
		t.Error(err)
	}
}

func TestTheLogViewerDownloadsAndDeletes(t *testing.T) {
	client, dir := openLogs(t, map[string]string{"x.log": "hello\n", today: "busy\n"})

	download := client.Get("/admin/logs/x.log/download").AssertOK()
	if string(download.Body) != "hello\n" || !strings.Contains(download.Header.Get("Content-Disposition"), `attachment`) {
		t.Errorf("download = %q, %v", download.Body, download.Header)
	}

	client.Get("/admin/logs/x.log").AssertSee("Delete this file?")
	client.Delete("/admin/logs/x.log").AssertRedirect("/admin/logs").AssertSee("Deleted x.log.")
	if _, err := os.Stat(filepath.Join(dir, "x.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file is still there: %v", err)
	}

	// The application keeps today's file open.
	client.Get("/admin/logs/" + today).AssertSee("Empty this file?")
	client.Delete("/admin/logs/" + today).AssertRedirect("/admin/logs").AssertSee("Emptied " + today + ".")
	text, err := os.ReadFile(filepath.Join(dir, today))
	if err != nil || strings.Contains(string(text), "busy") {
		t.Errorf("today's file = %q, %v", text, err)
	}
}

func TestTheLogViewerNeedsAPermission(t *testing.T) {
	client, dir := openLogs(t, map[string]string{"x.log": "hello\n"})

	reader := paneltest.Editor(t, client, "GET:/logs\nGET:/logs/*")
	reader.Get("/admin/logs/x.log").AssertOK().AssertSee("hello").AssertDontSee("Delete this file?")
	reader.Delete("/admin/logs/x.log").AssertForbidden()
	if _, err := os.Stat(filepath.Join(dir, "x.log")); err != nil {
		t.Error(err)
	}
}

func TestTheLogViewerExplainsWhenThereAreNoFiles(t *testing.T) {
	client := paneltest.New(t, laravel.Options{}, map[string]string{"APP_BASE_PATH": t.TempDir(), "LOG_CHANNEL": "stderr"}, logviewer.New())

	client.Get("/admin/logs").AssertOK().AssertSee("No log files yet.").AssertSee("LOG_CHANNEL=stderr,daily")
	client.Get("/admin/logs/x.log").AssertNotFound()
}
