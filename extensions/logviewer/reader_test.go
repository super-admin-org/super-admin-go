package logviewer

import (
	"fmt"
	"strings"
	"testing"
)

// readAll follows the offsets to the start of the text.
func readAll(t *testing.T, text string, choose filter, limit int64) []string {
	t.Helper()

	var messages []string
	for before := int64(len(text)); before > 0; {
		found, err := readBack(strings.NewReader(text), before, choose, 7, limit)
		if err != nil {
			t.Fatal(err)
		}
		if found.next >= before {
			t.Fatalf("no progress at %d", before)
		}
		for _, e := range found.entries {
			messages = append(messages, e.Message)
		}
		before = found.next
	}

	return messages
}

func TestReadBackTakesEveryLineOnce(t *testing.T) {
	// Lines of many lengths, so that chunks end at every place in them.
	var text strings.Builder
	var want []string
	for i := range 4000 {
		line := fmt.Sprintf("%d %s", i, strings.Repeat("ক", i%300))
		want = append([]string{line}, want...)
		text.WriteString(line + "\n")
	}
	if text.Len() < 3*chunkSize {
		t.Fatal("the text has too few chunks")
	}

	for _, limit := range []int64{scanLimit, chunkSize} {
		got := readAll(t, text.String(), filter{}, limit)
		if len(got) != len(want) {
			t.Fatalf("%d lines with the limit %d, want %d", len(got), limit, len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("line %d differs with the limit %d", i, limit)
			}
		}
	}
	// The last line may lack its end.
	if got := readAll(t, "a\r\n\nb", filter{}, scanLimit); fmt.Sprint(got) != "[b a]" {
		t.Errorf("got %q", got)
	}
}

func TestASearchStopsAtTheLimit(t *testing.T) {
	text := "needle\n" + strings.Repeat("hay\n", chunkSize)
	found, err := readBack(strings.NewReader(text), int64(len(text)), filter{search: "needle"}, 7, chunkSize)
	if err != nil || !found.partly || found.next == 0 || len(found.entries) != 0 {
		t.Errorf("found = %+v, %v", found, err)
	}
	if got := readAll(t, text, filter{search: "NEEDLE"}, chunkSize); len(got) != 1 {
		t.Errorf("got %q", got)
	}
	// A line longer than the limit is cut, not waited for.
	if got := readAll(t, strings.Repeat("x", 3*chunkSize), filter{}, chunkSize); len(got) != 3 {
		t.Errorf("%d pieces, want 3", len(got))
	}
}

func TestOtherLinesStayAsTheyAre(t *testing.T) {
	for _, line := range []string{
		"panic: oops", "{", `{"a":1}`, "time=", "time=x", `time=x level=INFO msg="open`, "time=x level=INFO", "time=x level=INFO msg=a b",
		"[2026-01-01 10:00:00] local.ERROR: PHP", "\xff\xfe",
	} {
		e := parse([]byte(line))
		if e.Level != "" && e.Message == "" || e.Level == "" && len(e.Attrs) > 0 {
			t.Errorf("parse(%q) = %+v", line, e)
		}
	}
	if e := parse([]byte(`time=x level=WARN+2 msg="" g.k="v w"`)); e.Level != "warning" || len(e.Attrs) != 1 || e.Attrs[0] != (attr{"g.k", "v w"}) {
		t.Errorf("e = %+v", e)
	}
}
