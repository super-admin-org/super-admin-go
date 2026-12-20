package admin

import "testing"

func TestManualPageNamesThePageOfARoute(t *testing.T) {
	for uri, want := range map[string]string{
		"/admin":                      "dashboard",
		"/admin/":                     "dashboard",
		"/admin/auth/users":           "auth/users",
		"/admin/auth/users/create":    "auth/users/form",
		"/admin/auth/users/{id}/edit": "auth/users/form",
		"/admin/auth/logs/{id}":       "auth/logs/show",
		"/admin/logs/{file}":          "logs/show",
		"/admin/auth/two-factor":      "auth/two-factor",
		"/admin/helpers/routes":       "helpers/routes",
		"/admin/create":               "create",
		"/administration/users":       "",
		"/elsewhere":                  "",
	} {
		if got := manualPage(uri, "admin"); got != want {
			t.Errorf("manualPage(%q) = %q, want %q", uri, got, want)
		}
	}
	if got := manualPage("/back/office/posts/{id}", "back/office"); got != "posts/show" {
		t.Errorf("a prefix with a slash: %q", got)
	}
}

func TestBanglaFallsBackToEnglish(t *testing.T) {
	if got := manualTexts("bangla", "Save.", ""); len(got) != 1 || got[0] != (manualText{"bn", "Save."}) {
		t.Errorf("bangla = %v", got)
	}
	if got := manualTexts("both", "Save.", ""); len(got) != 1 {
		t.Errorf("both without Bangla = %v", got)
	}
	if got := manualTexts("both", "Save.", "সেভ।"); len(got) != 2 || got[1].Lang != "bn" {
		t.Errorf("both = %v", got)
	}
}
