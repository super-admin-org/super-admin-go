package logviewer

import (
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	// analyzeLimit is how much of the end of a file the summary covers.
	analyzeLimit = 2 << 20
	// groupLimit is how many different messages the summary tells apart.
	groupLimit = 4000
	// issueLimit and activityLimit are how many of them the page shows.
	issueLimit    = 8
	activityLimit = 6
	// keyLimit is how much of a message tells it from others, in bytes.
	keyLimit = 400
)

// summary is what the end of a log file says.
type summary struct {
	// Total is the number of entries with a level, and Alerts the number of
	// errors and warnings among them.
	Total  int
	Alerts int
	counts map[string]int
	// Issues are the errors and warnings, equal ones together: errors first,
	// then the most frequent. IssueCount includes those left out.
	Issues     []*group
	IssueCount int
	// Activity is the same for the info and debug entries.
	Activity      []*group
	ActivityCount int
	// Scanned and Size are amounts such as 2.0 MB. Partly is whether only the
	// end of the file was read.
	Scanned string
	Size    string
	Partly  bool
	// First and Last are the times of the first and the last entry.
	First string
	Last  string
	// Levels link to the entries of each level, and the first to all.
	Levels []levelLink
}

type levelLink struct {
	Name   string
	Badge  string
	Count  int
	URL    string
	Active bool
}

// group is entries with the same level and text.
type group struct {
	// entry is the latest of them.
	entry
	Count int
	First string
	// Text is the message without the statement, which SQL has.
	Text string
	// Error is the text of the attribute error, and Type the error's Go type.
	Error string
	Type  string
	// Location is the file and line that reported the error.
	Location string
	SQL      string
	// Origin is what the application was doing, such as GET /posts.
	Origin []string
	Fix    Fix
	// Known is whether a rule recognized the error.
	Known bool

	// at is the number of the latest entry's line.
	at int
}

// analyzer finds the issues of a file.
type analyzer struct {
	// base is the application's folder.
	base string
	// rules are the application's own, which count before the built-in ones.
	rules []rule
}

func (v *viewer) summarize(name string) (*summary, error) {
	file, err := os.Open(filepath.Join(v.dir, name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}

	return v.analyzer.analyze(file, info.Size(), analyzeLimit)
}

// analyze reads the last bytes of a file, at most limit.
func (a *analyzer) analyze(file io.ReaderAt, size, limit int64) (*summary, error) {
	length := min(size, limit)
	text := make([]byte, length)
	// The file may have been emptied since its size was read.
	n, err := file.ReadAt(text, size-length)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}

	s := &summary{counts: map[string]int{}, Scanned: humanSize(length), Size: humanSize(size), Partly: length < size}
	lines := strings.Split(string(text[:n]), "\n")
	if s.Partly {
		// The first line lacks its start.
		lines = lines[1:]
	}

	groups := map[string]*group{}
	var crash *group
	for i, line := range lines {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		e := parse([]byte(line))
		if e.Level != "" {
			g := s.add(groups, e, i)
			crash = nil
			if g != nil && isCrash(line) {
				g.Attrs = []attr{{Key: "stack"}}
				crash = g
			}

			continue
		}
		// The stack of a crash follows it on lines of its own.
		if crash != nil && len(crash.Attrs[0].Value) < shownLimit {
			crash.Attrs[0].Value += line + "\n"
		}
	}
	a.finish(s, groups)

	return s, nil
}

// add counts an entry in its group. It returns the group, or nil when there
// are too many.
func (s *summary) add(groups map[string]*group, e entry, at int) *group {
	s.Total++
	s.counts[e.Level]++
	if e.Time != "" {
		s.First, s.Last = cmp.Or(s.First, e.Time), e.Time
	}
	if e.alert() {
		s.Alerts++
	}

	key := keyOf(e)
	g := groups[key]
	if g == nil {
		if len(groups) == groupLimit {
			return nil
		}
		g = &group{First: e.Time}
		groups[key] = g
	}
	g.entry, g.at = e, at
	g.Count++

	return g
}

// finish chooses the groups to show and explains the issues among them.
func (a *analyzer) finish(s *summary, groups map[string]*group) {
	for _, g := range groups {
		if g.alert() {
			s.Issues = append(s.Issues, g)
		} else {
			s.Activity = append(s.Activity, g)
		}
	}
	slices.SortFunc(s.Issues, func(a, b *group) int {
		return cmp.Or(cmp.Compare(a.Level, b.Level), cmp.Compare(b.Count, a.Count), cmp.Compare(b.at, a.at))
	})
	slices.SortFunc(s.Activity, func(a, b *group) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(b.at, a.at))
	})
	s.IssueCount, s.ActivityCount = len(s.Issues), len(s.Activity)
	s.Issues = s.Issues[:min(issueLimit, len(s.Issues))]
	s.Activity = s.Activity[:min(activityLimit, len(s.Activity))]
	for _, g := range s.Issues {
		a.explain(g)
	}
}

// alert reports whether the entry is an issue.
func (e entry) alert() bool { return e.Level == "error" || e.Level == "warning" }

// explain fills what the page shows of an issue.
func (a *analyzer) explain(g *group) {
	fields := map[string]string{}
	for _, at := range g.Attrs {
		fields[at.Key] = at.Value
	}

	g.Text, g.SQL = cutSQL(g.Message)
	var sql string
	g.Error, sql = cutSQL(fields["error"])
	g.SQL = cmp.Or(g.SQL, sql, fields["sql"])
	g.Type = fields["type"]
	g.Location = a.locate(fields["location"], fields["stack"])
	if fields["method"] != "" && fields["path"] != "" {
		g.Origin = append(g.Origin, fields["method"]+" "+fields["path"])
	}
	for _, key := range []string{"job", "command", "task"} {
		if fields[key] != "" {
			g.Origin = append(g.Origin, key+" "+fields[key])
		}
	}
	g.Fix, g.Known = a.solve(g.Level, g.Text+"\n"+g.Error+"\n"+g.Type)
}

// locate shortens the file and line of an error. It prefers the first file of
// the application in the stack to a file of a package.
func (a *analyzer) locate(location, stack string) string {
	if short, ok := a.inApp(location); ok {
		return short
	}
	for line := range strings.Lines(stack) {
		if !strings.HasPrefix(line, "\t") {
			continue
		}
		file, _, _ := strings.Cut(strings.TrimSpace(line), " +0x")
		if short, ok := a.inApp(file); ok {
			return short
		}
		location = cmp.Or(location, file)
	}
	location = filepath.ToSlash(location)
	if _, module, ok := strings.Cut(location, "/pkg/mod/"); ok {
		return module
	}

	return location
}

// inApp returns the path of a file below the application's folder.
func (a *analyzer) inApp(file string) (string, bool) {
	file = filepath.ToSlash(file)
	base := strings.TrimSuffix(filepath.ToSlash(a.base), "/") + "/"
	// Windows writes the letter of a drive in both cases.
	if a.base == "" || len(file) <= len(base) || !strings.EqualFold(file[:len(base)], base) {
		return "", false
	}

	return file[len(base):], true
}

// cutSQL splits the statement from the error of a query, which the framework
// writes as "message (SQL: statement)".
func cutSQL(message string) (before, sql string) {
	before, sql, _ = strings.Cut(message, " (SQL: ")

	return before, strings.TrimSuffix(sql, ")")
}

// varying are the parts of a message that differ between two entries about the
// same thing.
var varying = []struct {
	pattern *regexp.Regexp
	name    string
}{
	{regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), "<id>"},
	{regexp.MustCompile(`[\w.+-]+@[\w-]+\.[\w.-]+`), "<email>"},
	{regexp.MustCompile(`(^|[\s(=:])'[^'\n]{1,120}'`), "$1<text>"},
	// A name in double quotes, such as a constraint's, tells issues apart, but
	// other texts don't.
	{regexp.MustCompile(`"[^"\n]{0,120}[^\w."\n][^"\n]{0,120}"`), "<text>"},
	{regexp.MustCompile(`\b0x[0-9a-fA-F]+\b`), "<hex>"},
	{regexp.MustCompile(`\d+`), "#"},
}

// filePath finds the path of a file or an address. It's the same issue with
// another file, but a request with another path is another activity.
var filePath = regexp.MustCompile(`(?:\b[A-Za-z]:)?(?:[\\/][\w.~%+@-]+){2,}`)

// keyOf returns what the entries of a group have in common.
func keyOf(e entry) string {
	message, _ := cutSQL(e.Message)
	fields, texts := []string{e.Level}, []string{message}
	for _, at := range e.Attrs {
		switch at.Key {
		case "error":
			text, _ := cutSQL(at.Value)
			texts = append(texts, text)
		case "location", "type", "status":
			fields = append(fields, at.Value)
		}
	}
	for _, text := range texts {
		text = strings.ToValidUTF8(text[:min(keyLimit, len(text))], "")
		if e.alert() {
			text = filePath.ReplaceAllString(text, "<path>")
		}
		for _, v := range varying {
			text = v.pattern.ReplaceAllString(text, v.name)
		}
		fields = append(fields, text)
	}

	return strings.Join(fields, "\x00")
}
