package admin

import (
	"context"
	"html/template"
	"strings"

	"go.laravel.com/routing"
	"go.laravel.com/urls"
	"go.laravel.com/web"
)

// page is a page of widgets, made by NewPage.
type page struct {
	slug    string
	title   string
	content func(r *web.Request) (Widget, error)
}

// NewPage returns a page of widgets under /admin/<slug>. Pass it to New with
// the resources:
//
//	admin.New(posts(), admin.NewPage("reports", "Reports", reports))
//
//	func reports(r *web.Request) (admin.Widget, error) {
//		count, err := model.Query[models.Post]().Count(r)
//
//		return admin.Row{
//			admin.InfoBox{Title: "Posts", Value: count, Icon: "icon-file", URL: admin.URL(r, "posts")},
//		}, err
//	}
//
// Like every page of the panel, it needs a permission for its path.
func NewPage(slug, title string, content func(r *web.Request) (Widget, error)) Resource {
	return &page{slug, title, content}
}

func (p *page) Slug() string       { return p.slug }
func (p *page) Title() string      { return p.title }
func (p *page) icon() string       { return "icon-file-alt" }
func (p *page) check(Config) error { return checkSlug("page", p.slug) }
func (p *page) disks() []string    { return nil }

func (p *page) routes(route *routing.Router) {
	route.Get("/"+p.slug, func(r *web.Request) *web.Response { return widgetPage(r, p.title, p.content) }).Name(p.slug + ".index")
}

// widgetPage responds with a page of widgets.
func widgetPage(r *web.Request, title string, content func(r *web.Request) (Widget, error)) *web.Response {
	w, err := content(r)
	if err != nil {
		return web.Fail(err)
	}
	html, err := renderWidget(r, w)
	if err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "page", struct {
		Title   string
		Content template.HTML
	}{title, html})
}

// URL returns the link to a path of the panel, such as "posts" or
// "posts/create?status=draft".
func URL(ctx context.Context, path string) string {
	root, err := urls.Route(ctx, "admin.dashboard")
	if err != nil {
		return ""
	}

	return strings.TrimSuffix(strings.TrimSuffix(root, "/")+"/"+strings.TrimPrefix(path, "/"), "/")
}
