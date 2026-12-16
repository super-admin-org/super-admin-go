package admin

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"runtime"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func (a *Admin) viewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"adminUser":    func() *User { return CurrentUser(ctx) },
		"adminTitle":   func() string { return a.title(ctx) },
		"adminVersion": func() string { return Version },
		"adminMenu":    func() ([]MenuItem, error) { return a.menu(ctx) },
		"adminURL":     a.url,
		"adminInitial": func() string { return initial(CurrentUser(ctx)) },
		"adminAvatar":  func() string { return a.avatarURL(ctx, CurrentUser(ctx)) },
		"adminStyles": func() []string {
			// A template may restyle the extensions, so it comes last.
			return append(a.extensionAssets(ctx, func(e *Registrar) []string { return e.styles }),
				a.template(ctx).assetURLs(ctx, func(t *panelTemplate) []string { return t.CSS })...)
		},
		"adminScripts": func() []string {
			return append(a.extensionAssets(ctx, func(e *Registrar) []string { return e.scripts }),
				a.template(ctx).assetURLs(ctx, func(t *panelTemplate) []string { return t.JS })...)
		},
		"adminCan": func(method, link string) bool { return a.mayFollow(CurrentUser(ctx), method, link) },
	}
}

// initial returns the first letter of the admin's name, for an account without
// a picture.
func initial(user *User) string {
	if user == nil {
		return ""
	}
	for _, letter := range user.Name {
		return strings.ToUpper(string(letter))
	}

	return ""
}

// mayFollow reports whether the admin may send a request with the method to a
// link, so views can leave out the buttons that would be refused.
func (a *Admin) mayFollow(user *User, method, link string) bool {
	target, err := url.Parse(link)

	return err == nil && a.mayOpen(user, method, target.Path)
}

func (a *Admin) url(path string) string {
	path = strings.Trim(path, "/")
	if path == "" {
		return "/" + a.cfg.Prefix
	}

	return "/" + a.cfg.Prefix + "/" + path
}

type dashboardResource struct {
	Title string
	Slug  string
	Count int
}

func (a *Admin) dashboard(r *web.Request) *web.Response {
	if a.widgets != nil {
		return widgetPage(r, "Dashboard", a.widgets)
	}

	resources := make([]dashboardResource, 0)
	for _, res := range a.allResources() {
		res, ok := res.(modelResource)
		if !ok || !a.mayOpen(CurrentUser(r), http.MethodGet, a.url(res.Slug())) {
			continue
		}
		count, err := res.count(r)
		if err != nil {
			return web.Fail(err)
		}
		resources = append(resources, dashboardResource{Title: res.Title(), Slug: res.Slug(), Count: count})
	}

	return viewPage(r, "dashboard", map[string]any{
		"Resources": resources,
		"Laravel":   laravel.Version,
		"Go":        runtime.Version(),
	})
}
