package admin

import (
	"strings"
	"testing"
)

// The expected results are what the PHP edition's Permission::shouldPassThrough
// returns for the same rows and requests.
func TestPermissionsMatchLikeThePHPEdition(t *testing.T) {
	tests := []struct {
		name                         string
		httpMethod, httpPath         string
		requestMethod, requestedPath string
		want                         bool
	}{
		{"all", "", "*", "DELETE", "/admin/auth/users/3", true},
		{"all covers the dashboard", "", "*", "GET", "/admin", true},
		{"dashboard", "GET", "/", "GET", "/admin", true},
		{"dashboard isn't a prefix", "GET", "/", "GET", "/admin/posts", false},
		{"dashboard with another method", "GET", "/", "POST", "/admin", false},
		{"one of several methods", "GET,PUT", "/auth/setting", "PUT", "/admin/auth/setting", true},
		{"none of several methods", "GET,PUT", "/auth/setting", "DELETE", "/admin/auth/setting", false},
		{"an exact path isn't a prefix", "", "/posts", "GET", "/admin/posts/3/edit", false},
		{"a wildcard covers the list", "", "/posts*", "GET", "/admin/posts", true},
		{"a wildcard covers nested paths", "", "/posts*", "PUT", "/admin/posts/3", true},
		{"a wildcard after a slash needs more", "", "/posts/*", "GET", "/admin/posts", false},
		{"a wildcard in the middle", "", "/posts/*/edit", "GET", "/admin/posts/3/edit", true},
		{"the second line", "", "/auth/roles\r\n/auth/menu", "GET", "/admin/auth/menu", true},
		{"lines that end in a newline only", "", "/auth/roles\n/auth/menu", "GET", "/admin/auth/menu", true},
		{"a line's own methods", "", "GET:/posts*", "GET", "/admin/posts", true},
		{"a line's own methods refuse others", "", "GET:/posts*", "POST", "/admin/posts", false},
		{"a line's methods replace the permission's", "DELETE", "GET,POST:/posts*", "DELETE", "/admin/posts/3", false},
		{"methods in lowercase", "get", "/posts*", "GET", "/admin/posts", true},
		{"dots aren't wildcards", "", "/a.b", "GET", "/admin/axb", false},
		{"a path without a slash never matches", "", "posts", "GET", "/admin/posts", false},
		{"a trailing slash", "", "/posts/", "GET", "/admin/posts", true},
		{"nothing at all", "", "", "DELETE", "/admin/posts/3", true},
		{"a method without a path", "GET", "", "GET", "/admin/posts", false},
		{"a method without a path allows the dashboard", "GET", "", "GET", "/admin", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			p := Permission{HTTPMethod: &test.httpMethod, HTTPPath: &test.httpPath}
			if got := p.allows("admin", test.requestMethod, test.requestedPath); got != test.want {
				t.Errorf("allows = %t, want %t", got, test.want)
			}
		})
	}
}

func TestCanReadsDirectAndRolePermissions(t *testing.T) {
	user := &User{
		Permissions: []Permission{{Slug: "direct"}},
		Roles:       []Role{{Slug: "editor", Permissions: []Permission{{Slug: "through-role"}}}},
	}
	for slug, want := range map[string]bool{"direct": true, "through-role": true, "other": false} {
		if got := user.Can(slug); got != want {
			t.Errorf("Can(%q) = %t, want %t", slug, got, want)
		}
	}
	if !(&User{Roles: []Role{{Slug: "administrator"}}}).Can("other") {
		t.Error("an administrator should have every permission")
	}
	if (*User)(nil).Can("direct") {
		t.Error("nobody should have no permissions")
	}
}

func TestTreeOfKeepsItemsWithBrokenParents(t *testing.T) {
	rows := []Menu{
		{ID: 1, Title: "Root"},
		{ID: 2, ParentID: 1, Title: "Child"},
		{ID: 3, ParentID: 2, Title: "Grandchild"},
		{ID: 4, ParentID: 99, Title: "Orphan"},
		{ID: 5, ParentID: 6, Title: "Loop A"},
		{ID: 6, ParentID: 5, Title: "Loop B"},
	}

	titles := func(tree menuTree) (list []string) {
		for _, row := range tree.rows {
			list = append(list, tree.title(row))
		}

		return list
	}
	assertEqual(t, titles(treeOf(rows, 0)), []string{"Root", "— Child", "— — Grandchild", "Orphan", "Loop A", "Loop B"})
	assertEqual(t, titles(treeOf(rows, 2)), []string{"Root", "Orphan", "Loop A", "Loop B"})
}

func assertEqual(t *testing.T, got, want []string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestAResourceCantUseThePanelsOwnPath(t *testing.T) {
	for _, slug := range []string{"auth", "auth/users"} {
		if err := NewResource[Role](slug, "Users").check(Config{}); err == nil || !strings.Contains(err.Error(), "choose another slug") {
			t.Errorf("check(%q) = %v", slug, err)
		}
	}
}
