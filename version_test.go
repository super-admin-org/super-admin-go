package admin_test

import (
	"os"
	"regexp"
	"testing"

	admin "github.com/super-admin-org/super-admin-go"
)

// The version that the panel shows is the newest one in the changelog.
func TestTheVersionIsTheChangelogsNewest(t *testing.T) {
	changelog, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	newest := regexp.MustCompile(`(?m)^## (\d+\.\d+\.\d+)`).FindSubmatch(changelog)
	if newest == nil {
		t.Fatal("CHANGELOG.md has no version heading")
	}
	if string(newest[1]) != admin.Version {
		t.Errorf("admin.Version is %s, and the changelog's newest version is %s", admin.Version, newest[1])
	}
}
