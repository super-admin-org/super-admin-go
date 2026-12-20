// Package logviewer is an extension of Super Admin that shows the log files in
// storage/logs, sums up their errors, and suggests how to solve them. Install
// it in bootstrap/app.go and run admin:import:
//
//	admin.New(posts()).Extend(logviewer.New())
//
// The application writes log files when LOG_CHANNEL has the daily channel.
package logviewer

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	admin "github.com/super-admin-org/super-admin-go"
)

//go:embed views
var views embed.FS

// Extension is the log viewer. Create it with New.
type Extension struct {
	suggestions []suggestion
	noSummary   bool
}

// New returns the log viewer.
func New() *Extension { return &Extension{} }

// Suggest adds advice of the application's own to the summary. The pattern is a
// regular expression that is compared with the message, the text and the Go
// type of an error, without regard to case. These rules count before the ones
// of the extension, in the order they're added:
//
//	logviewer.New().Suggest("courier api", logviewer.Fix{
//		Title: "The courier doesn't answer",
//		Cause: "Their service is down most Fridays.",
//		Steps: []string{"Look at their status page.", "Retry the failed jobs."},
//	})
func (e *Extension) Suggest(pattern string, fix Fix) *Extension {
	e.suggestions = append(e.suggestions, suggestion{pattern, fix})

	return e
}

// WithoutSummary leaves the summary out, so the page shows only the entries.
func (e *Extension) WithoutSummary() *Extension {
	e.noSummary = true

	return e
}

// Name returns the extension's name.
func (*Extension) Name() string { return "log-viewer" }

// Register adds the page, its menu item, and its permission.
func (e *Extension) Register(panel *admin.Registrar) error {
	files, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	cfg := panel.App().Config()
	v := &viewer{
		dir:    cfg.App.StoragePath("logs"),
		writes: slices.ContainsFunc(cfg.Log.Channels, func(c config.LogChannel) bool { return c.Name == "daily" }),
	}
	if !e.noSummary {
		base, err := filepath.Abs(cfg.App.BasePath)
		if err != nil {
			return err
		}
		v.analyzer = &analyzer{base: base}
		for _, s := range e.suggestions {
			r, err := newRule(s.pattern, s.fix)
			if err != nil {
				return err
			}
			v.analyzer.rules = append(v.analyzer.rules, r)
		}
	}

	panel.Describe("Log viewer", "Reads the log files in storage/logs, sums up their errors, and suggests how to solve them.")
	panel.Menu("Log viewer", "icon-exclamation-triangle", "logs")
	panel.Permission("Logs", "ext.log-viewer", "/logs", "/logs/*")
	panel.Manual("logs", manual)
	panel.Manual("logs/show", manual)
	panel.Views(files)
	panel.Routes(func(route *routing.Router) {
		route.Get("/logs", v.index).Name("index")
		route.Get("/logs/{file}", v.show).Name("show")
		route.Get("/logs/{file}/download", v.download).Name("download")
		route.Delete("/logs/{file}", v.destroy).Name("destroy")
	})

	return nil
}

// viewer answers the requests.
type viewer struct {
	dir string
	// writes is whether the application writes log files at all.
	writes bool
	// analyzer is nil without the summary.
	analyzer *analyzer
}

// logFile is a file of the folder.
type logFile struct {
	Name     string
	Size     string
	Modified string
	URL      string
	Active   bool

	modified time.Time
}

// files returns the log files, the latest first. Folders, links to other
// places, and files with another extension aren't log files.
func (v *viewer) files() ([]logFile, error) {
	entries, err := os.ReadDir(v.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var files []logFile
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		// Windows lists an old size for a file that is being written.
		info, err := os.Stat(filepath.Join(v.dir, entry.Name()))
		if errors.Is(err, fs.ErrNotExist) {
			// The daily channel deletes old files at any time.
			continue
		}
		if err != nil {
			return nil, err
		}
		files = append(files, logFile{
			Name: entry.Name(), Size: humanSize(info.Size()),
			Modified: info.ModTime().Format("2006-01-02 15:04"), modified: info.ModTime(),
		})
	}
	slices.SortStableFunc(files, func(a, b logFile) int { return b.modified.Compare(a.modified) })

	return files, nil
}

// known reports whether the request names one of the log files. The name is
// compared with the folder's list, so it can't lead out of the folder.
func known(files []logFile, name string) bool {
	return slices.ContainsFunc(files, func(f logFile) bool { return f.Name == name })
}

// page is the data of the view index.
type page struct {
	Files []logFile
	// File is the name of the open file, or "" without files.
	File    string
	Today   bool
	Writes  bool
	Entries []entry
	Level   string
	Levels  []string
	Search  string
	// Latest, Older, and Download are links. Older is empty at the start of
	// the file.
	Latest   string
	Older    string
	Download string
	// Partly is whether the search stopped before the start of the file.
	Partly bool
	// Summary is nil when it's turned off, on older pages, and for a file
	// without entries.
	Summary *summary
}

func (v *viewer) index(r *web.Request) *web.Response {
	files, err := v.files()
	if err != nil {
		return web.Fail(err)
	}
	if len(files) == 0 {
		return admin.Page(r, "Log viewer", admin.View{Name: "admin-ext-log-viewer::index", Data: page{Writes: v.writes}})
	}

	return v.open(r, files, files[0].Name)
}

func (v *viewer) show(r *web.Request) *web.Response {
	files, err := v.files()
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("file")
	if !known(files, name) {
		return web.Abort(http.StatusNotFound)
	}

	return v.open(r, files, name)
}

// open shows entries of a file, the latest first.
func (v *viewer) open(r *web.Request, files []logFile, name string) *web.Response {
	query := r.URL.Query()
	p := page{
		Files: files, File: name, Today: name == todaysFile(), Writes: v.writes,
		Level: query.Get("level"), Levels: levels, Search: strings.TrimSpace(query.Get("q")),
	}
	if !slices.Contains(levels, p.Level) {
		p.Level = ""
	}
	before := int64(-1)
	if text := query.Get("before"); text != "" {
		offset, err := strconv.ParseInt(text, 10, 64)
		if err != nil || offset < 0 {
			return web.Abort(http.StatusNotFound)
		}
		before = offset
	}

	result, err := v.read(name, before, filter{level: p.Level, search: p.Search})
	if errors.Is(err, fs.ErrNotExist) {
		return web.Abort(http.StatusNotFound)
	}
	if err != nil {
		return web.Fail(err)
	}
	p.Entries, p.Partly = result.entries, result.partly

	address := admin.URL(r, "logs/"+url.PathEscape(name))
	link := func(before int64) string {
		values := url.Values{}
		if p.Level != "" {
			values.Set("level", p.Level)
		}
		if p.Search != "" {
			values.Set("q", p.Search)
		}
		if before > 0 {
			values.Set("before", strconv.FormatInt(before, 10))
		}
		if len(values) == 0 {
			return address
		}

		return address + "?" + values.Encode()
	}
	p.Latest, p.Download = link(0), address+"/download"
	if result.next > 0 {
		p.Older = link(result.next)
	}
	if v.analyzer != nil && before < 0 {
		if p.Summary, err = v.summarize(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return web.Fail(err)
		}
		if p.Summary != nil && p.Summary.Total == 0 {
			p.Summary = nil
		}
	}
	if s := p.Summary; s != nil {
		s.Levels = []levelLink{{Name: "all", Badge: "bg-secondary", Count: s.Total, URL: address + "#entries", Active: p.Level == ""}}
		for _, level := range levels {
			if s.counts[level] > 0 {
				s.Levels = append(s.Levels, levelLink{level, entry{Level: level}.Badge(), s.counts[level], address + "?level=" + level + "#entries", p.Level == level})
			}
		}
	}
	for i, f := range p.Files {
		p.Files[i].URL = admin.URL(r, "logs/"+url.PathEscape(f.Name))
		p.Files[i].Active = f.Name == name
	}

	return admin.Page(r, "Log viewer", admin.View{Name: "admin-ext-log-viewer::index", Data: p})
}

func (v *viewer) download(r *web.Request) *web.Response {
	files, err := v.files()
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("file")
	if !known(files, name) {
		return web.Abort(http.StatusNotFound)
	}

	return web.Download(filepath.Join(v.dir, name), name)
}

// destroy deletes a file. It empties today's, which the application holds
// open: after a deletion its next entries would be lost.
func (v *viewer) destroy(r *web.Request) *web.Response {
	files, err := v.files()
	if err != nil {
		return web.Fail(err)
	}
	name := r.PathValue("file")
	if !known(files, name) {
		return web.Abort(http.StatusNotFound)
	}

	status := "Deleted " + name + "."
	if name == todaysFile() {
		status = "Emptied " + name + "."
		err = os.Truncate(filepath.Join(v.dir, name), 0)
	} else {
		err = os.Remove(filepath.Join(v.dir, name))
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.log-viewer.index").With("status", status)
}

// todaysFile is the name of the file that the daily channel writes to.
func todaysFile() string { return "laravel-" + time.Now().Format(time.DateOnly) + ".log" }

func humanSize(bytes int64) string {
	switch {
	case bytes < 1<<10:
		return strconv.FormatInt(bytes, 10) + " B"
	case bytes < 1<<20:
		return strconv.FormatFloat(float64(bytes)/(1<<10), 'f', 1, 64) + " KB"
	case bytes < 1<<30:
		return strconv.FormatFloat(float64(bytes)/(1<<20), 'f', 1, 64) + " MB"
	}

	return strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 1, 64) + " GB"
}

// manual is the user manual of the log viewer's page.
var manual = admin.Manual{
	Title:   "Log viewer",
	English: "Read the application's log files, see a summary of their problems with the ways to solve them, and find entries.",
	Bangla:  "অ্যাপ্লিকেশনের লগ ফাইল পড়ুন, সমস্যাগুলোর সারাংশ ও সমাধানের উপায় দেখুন, এবং এন্ট্রি খুঁজুন।",
	Steps: []admin.ManualStep{
		{Target: `[data-manual="files"]`, English: "Choose a log file on the left. The newest one opens first.", Bangla: "বাঁ দিক থেকে একটি লগ ফাইল বেছে নিন। সবচেয়ে নতুনটি প্রথমে খোলে।"},
		{Target: `[data-manual="summary"]`, English: "Read the summary: the problems found, how often, and how to solve them.", Bangla: "সারাংশ পড়ুন: কী সমস্যা পাওয়া গেছে, কতবার, এবং কীভাবে সমাধান করবেন।"},
		{Target: `[data-manual="search"]`, English: "Choose a level or type words to find entries.", Bangla: "এন্ট্রি খুঁজতে লেভেল বেছে নিন বা শব্দ লিখুন।"},
		{Target: `[data-manual="download"]`, English: "Press Download to save the file, for example to send it to a developer.", Bangla: "ফাইলটি সেভ করতে Download চাপুন, যেমন ডেভেলপারকে পাঠানোর জন্য।"},
		{Target: `[data-manual="delete"]`, English: "Delete an old file, or empty today's file.", Bangla: "পুরনো ফাইল মুছুন, বা আজকের ফাইল খালি করুন।"},
	},
	Docs: "log-viewer",
}
