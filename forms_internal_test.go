package admin

import (
	"strings"
	"testing"

	"go.laravel.com/web"
)

type memo struct {
	Title string
	Tags  []string
}

func TestFormPageMistakesStopTheApplication(t *testing.T) {
	handle := func(*web.Request, memo) (string, error) { return "", nil }
	done := func(*web.Request, Steps) (string, error) { return "", nil }
	title := func(f *Form[memo]) { f.Text("Title") }

	for want, page := range map[string]Resource{
		"without a slash":        NewForm("/notes", "Notes", FormPage[memo]{Form: title, Handle: handle}),
		"needs Form and Handle":  NewForm("notes", "Notes", FormPage[memo]{Form: title}),
		`no field "Titel"`:       NewForm("notes", "Notes", FormPage[memo]{Form: func(f *Form[memo]) { f.Text("Titel") }, Handle: handle}),
		"two steps or more":      NewSteps("join", "Join", done, Step("a", "A", title)),
		"two steps with the key": NewSteps("join", "Join", done, Step("a", "A", title), Step("a", "B", title)),
		"lowercase letters":      NewSteps("join", "Join", done, Step("A", "A", title), Step("b", "B", title)),
		`the step "b" of the steps page "join" has no title`: NewSteps("join", "Join", done, Step("a", "A", title), Step("b", "", title)),
	} {
		if err := page.check(Config{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want %q", err, want)
		}
	}
}

func TestFileSizes(t *testing.T) {
	for bytes, want := range map[float64]string{0: "0 B", 1023: "1023 B", 1024: "1 KB", 1536: "1.5 KB", 5 << 20: "5 MB", 1 << 50: "1024 TB"} {
		if got := fileSize(bytes); got != want {
			t.Errorf("fileSize(%v) = %q, want %q", bytes, got, want)
		}
	}
}
