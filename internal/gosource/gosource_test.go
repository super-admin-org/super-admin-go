package gosource

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const listFile = `package panel

// Resources are the panel's resources.
var Resources = []string{
	"a",
	"b", // the second
	"c",
}
`

func TestAddingToAndRemovingFromAList(t *testing.T) {
	dir := Dir{Base: t.TempDir()}
	if err := os.WriteFile(filepath.Join(dir.Base, "list.go"), []byte(listFile), 0o644); err != nil {
		t.Fatal(err)
	}

	added, err := dir.AddTo("list.go", "Resources", `"d",`, "")
	if err != nil || !strings.Contains(string(added.Contents), "\t\"c\",\n\t\"d\",\n}") {
		t.Fatalf("added = %s, err = %v", added.Contents, err)
	}
	if err := dir.Save(added); err != nil {
		t.Fatal(err)
	}
	again, err := dir.AddTo("list.go", "Resources", `"d",`, "")
	if err != nil || string(again.Contents) != string(added.Contents) {
		t.Errorf("adding twice changed the list: %s, %v", again.Contents, err)
	}

	for entry, want := range map[string]string{
		`"b",`: "\t\"a\",\n\t\"c\",\n\t\"d\",\n}",
		`"d",`: "\t\"b\", // the second\n\t\"c\",\n}",
		`"a",`: "{\n\t\"b\", // the second",
	} {
		removed, found, err := dir.RemoveFrom("list.go", "Resources", entry)
		if err != nil || !found || !strings.Contains(string(removed.Contents), want) {
			t.Errorf("removing %s: %s, %v, %v", entry, removed.Contents, found, err)
		}
	}
	if _, found, err := dir.RemoveFrom("list.go", "Resources", `"x",`); found || err != nil {
		t.Errorf("an entry that isn't there was found: %v", err)
	}
	if _, found, err := dir.RemoveFrom("missing.go", "Resources", `"a",`); found || err != nil {
		t.Errorf("a missing file had the entry: %v", err)
	}
	if _, _, err := dir.RemoveFrom("list.go", "Other", `"a",`); err == nil {
		t.Error("a missing variable was accepted")
	}
}
