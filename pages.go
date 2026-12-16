package admin

import (
	"context"
	"html/template"
	"net/http"
	"runtime"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/web"
)

func (a *Admin) viewFuncs(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"adminUser":    func() *User { return CurrentUser(ctx) },
		"adminTitle":   func() string { return a.cfg.Title },
		"adminVersion": func() string { return Version },
		"adminMenu":    func() ([]MenuItem, error) { return a.menu(ctx) },
		"adminURL":     a.url,
	}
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
	resources := make([]dashboardResource, 0, len(a.resources))
	for _, res := range a.resources {
		if !a.mayOpen(CurrentUser(r), http.MethodGet, a.url(res.Slug())) {
			continue
		}
		count, err := res.count(r)
		if err != nil {
			return web.Fail(err)
		}
		resources = append(resources, dashboardResource{Title: res.Title(), Slug: res.Slug(), Count: count})
	}

	return web.View("admin::dashboard", map[string]any{
		"Resources": resources,
		"Laravel":   laravel.Version,
		"Go":        runtime.Version(),
	})
}
