package admin

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/validation/rule"
	"go.laravel.com/view"
	"go.laravel.com/web"
)

// baseTemplate is the package's own template. The others fall back to it.
const baseTemplate = "tailwind-light"

// builtInTemplates are the package's other templates, a folder each.
//
//go:embed templates
var builtInTemplates embed.FS

// panelTemplate is a look of the panel: views, stylesheets, and scripts.
type panelTemplate struct {
	Name        string            `json:"-"`
	Label       string            `json:"label"`
	Description string            `json:"description"`
	Framework   string            `json:"framework"`
	Extends     string            `json:"extends"`
	Swatches    map[string]string `json:"swatches"`
	CSS         []string          `json:"css"`
	JS          []string          `json:"js"`

	files fs.FS
	// lineage is the template and the ones it extends, without the base.
	lineage []*panelTemplate
	// views is how many of the panel's views the template changes.
	views int
}

// namespace is the name of the template's views and assets.
func (t *panelTemplate) namespace() string {
	if t.Name == baseTemplate {
		return "admin"
	}

	return "admin-" + t.Name
}

// Template adds a look that admins can choose under Admin > Templates. files
// holds a template.json and any of:
//
//   - views with the names of the panel's own, such as login.html and
//     partials/header.html, which replace them
//   - a folder assets, with the stylesheets and scripts that template.json
//     lists under css and js
//
// The panel uses its own view where the template has none, so a template can
// be a single stylesheet. A mistake stops the application at startup.
func (a *Admin) Template(name string, files fs.FS) *Admin {
	a.templates = append(a.templates, &panelTemplate{Name: name, files: files})

	return a
}

var (
	templateName  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	templateColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
)

// allTemplates returns the base template, the package's others, and those of
// the application.
func (a *Admin) allTemplates() []*panelTemplate {
	return slices.Concat([]*panelTemplate{a.base}, a.builtIn, a.templates)
}

func (a *Admin) findTemplate(name string) *panelTemplate {
	all := a.allTemplates()
	if i := slices.IndexFunc(all, func(t *panelTemplate) bool { return t.Name == name }); i >= 0 {
		return all[i]
	}

	return nil
}

// registerTemplates installs the views and assets of every template.
func (a *Admin) registerTemplates(app *laravel.Registrar, views, assets fs.FS) error {
	a.base = &panelTemplate{
		Name: baseTemplate, Label: "Tailwind Light", Framework: "tailwind",
		Description: "Frosted-glass cards and a dark sidebar, built with Tailwind CSS.",
		Swatches:    map[string]string{"sidebar": "#0f172a", "header": "#ffffff", "background": "#eef2ff", "primary": "#3b82f6"},
		files:       views,
	}
	app.Views("admin", views)
	app.Assets("admin", assets)

	// An application may register its packages more than once, as tests do.
	a.builtIn = nil
	folders, err := fs.ReadDir(builtInTemplates, "templates")
	if err != nil {
		return err
	}
	for _, folder := range folders {
		files, err := fs.Sub(builtInTemplates, "templates/"+folder.Name())
		if err != nil {
			return err
		}
		a.builtIn = append(a.builtIn, &panelTemplate{Name: folder.Name(), files: files})
	}

	others := slices.Concat(a.builtIn, a.templates)
	for i, t := range others {
		if t.Name == baseTemplate || slices.ContainsFunc(others[:i], func(other *panelTemplate) bool { return other.Name == t.Name }) {
			return fmt.Errorf("two templates are named %q", t.Name)
		}
		if err := t.read(); err != nil {
			return fmt.Errorf("template %q: %w", t.Name, err)
		}
	}
	for _, t := range others {
		if err := a.registerTemplate(app, t); err != nil {
			return fmt.Errorf("template %q: %w", t.Name, err)
		}
	}
	if a.findTemplate(a.cfg.Template) == nil {
		return fmt.Errorf("ADMIN_TEMPLATE names the template %q, which isn't installed", a.cfg.Template)
	}

	return nil
}

// read reads the template's template.json.
func (t *panelTemplate) read() error {
	if !templateName.MatchString(t.Name) {
		return errors.New("the name has lowercase letters, digits, and dashes, such as dark-blue")
	}
	if t.files == nil {
		return errors.New("it has no files")
	}
	manifest, err := fs.ReadFile(t.files, "template.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(manifest, t); err != nil {
		return fmt.Errorf("template.json: %w", err)
	}
	if t.Label == "" {
		t.Label = headline(strings.ReplaceAll(t.Name, "-", " "))
	}
	for name, color := range t.Swatches {
		if !templateColor.MatchString(color) {
			return fmt.Errorf("template.json: the swatch %s is a color such as #3b82f6, not %q", name, color)
		}
	}
	for _, file := range append(slices.Clone(t.CSS), t.JS...) {
		if isLink(file) {
			continue
		}
		if _, err := fs.Stat(t.files, "assets/"+file); err != nil {
			return fmt.Errorf("template.json lists %q, which isn't in the folder assets", file)
		}
	}

	return nil
}

func (a *Admin) registerTemplate(app *laravel.Registrar, t *panelTemplate) error {
	// An application may register its packages more than once, as tests do.
	t.lineage = nil
	for next := t; next != a.base; {
		if slices.Contains(t.lineage, next) {
			return errors.New("it extends itself")
		}
		t.lineage = append(t.lineage, next)
		if next.Extends == "" {
			break
		}
		parent := a.findTemplate(next.Extends)
		if parent == nil {
			return fmt.Errorf("it extends %q, which isn't installed", next.Extends)
		}
		next = parent
	}

	views, err := t.allViews(a.base)
	if err != nil {
		return err
	}
	app.Views(t.namespace(), views)
	if info, err := fs.Stat(t.files, "assets"); err == nil && info.IsDir() {
		assets, err := fs.Sub(t.files, "assets")
		if err != nil {
			return err
		}
		app.Assets(t.namespace(), assets)
	}

	return nil
}

// allViews returns the base's views with those of the template in their place.
// They refer to each other by namespace, so the base's become the template's.
func (t *panelTemplate) allViews(base *panelTemplate) (fs.FS, error) {
	views := map[string][]byte{}
	var own int
	for _, source := range append([]*panelTemplate{base}, reversed(t.lineage)...) {
		own = 0
		err := fs.WalkDir(source.files, ".", func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && name == "assets" {
				return fs.SkipDir
			}
			if entry.IsDir() || !strings.HasSuffix(name, ".html") {
				return nil
			}
			text, err := fs.ReadFile(source.files, name)
			own++
			views[name] = bytes.ReplaceAll(text, []byte("admin::"), []byte(t.namespace()+"::"))

			return err
		})
		if err != nil {
			return nil, err
		}
	}
	t.views = own

	// A zip archive in memory is the standard library's simplest fs.FS.
	var archive bytes.Buffer
	w := zip.NewWriter(&archive)
	for name, text := range views {
		file, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := file.Write(text); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}

	return zip.NewReader(bytes.NewReader(archive.Bytes()), int64(archive.Len()))
}

func reversed[T any](items []T) []T {
	items = slices.Clone(items)
	slices.Reverse(items)

	return items
}

// assetURLs returns the links to the template's stylesheets or scripts, with
// those of the templates it extends first.
func (t *panelTemplate) assetURLs(ctx context.Context, files func(t *panelTemplate) []string) []string {
	var urls []string
	for _, source := range reversed(t.lineage) {
		for _, file := range files(source) {
			if !isLink(file) {
				file = view.VendorAsset(ctx, source.namespace(), file)
			}
			urls = append(urls, file)
		}
	}

	return urls
}

// template is the look of the request: the one an admin chose, or else
// ADMIN_TEMPLATE.
func (a *Admin) template(ctx context.Context) *panelTemplate {
	if len(a.allTemplates()) > 1 {
		// The panel still shows without the choice.
		name, _ := setting(ctx, templateSetting)
		if t := a.findTemplate(name); t != nil {
			return t
		}
	}

	return a.findTemplate(a.cfg.Template)
}

// viewName returns the name of one of the panel's views in the look of the
// request.
func viewName(ctx context.Context, name string) string {
	if p, ok := ctx.Value(panelKey{}).(*panel); ok {
		return p.admin.template(ctx).namespace() + "::" + name
	}

	return "admin::" + name
}

// viewPage responds with one of the panel's pages.
func viewPage(r *web.Request, name string, data any) *web.Response {
	return web.View(viewName(r, name), data)
}

// templateCard is a template on the page that lists them.
type templateCard struct {
	*panelTemplate
	Active bool
	// Default is whether ADMIN_TEMPLATE names the template.
	Default bool
	// Views is how many of the panel's views the template changes.
	Views int
}

// Swatch returns a color of the template's preview.
func (c templateCard) Swatch(name string) string {
	if color := c.Swatches[name]; color != "" {
		return color
	}

	return map[string]string{"sidebar": "#1f2937", "header": "#ffffff", "background": "#f3f4f6", "primary": "#3b82f6"}[name]
}

// showTemplates lists the templates.
func (a *Admin) showTemplates(r *web.Request) *web.Response {
	stored, err := setting(r, templateSetting)
	if err != nil {
		return web.Fail(err)
	}
	active := a.template(r)
	var cards []templateCard
	for _, t := range a.allTemplates() {
		cards = append(cards, templateCard{t, t == active, t.Name == a.cfg.Template, t.views})
	}

	return viewPage(r, "templates", map[string]any{
		"Title": "Templates", "Templates": cards, "Stored": a.findTemplate(stored) != nil,
	})
}

// saveTemplate switches the panel to another template.
func (a *Admin) saveTemplate(r *web.Request) *web.Response {
	var form struct {
		Template string `json:"template"`
	}
	if err := r.ValidateInto(&form, rule.Field(&form.Template, rule.Required)); err != nil {
		return web.Fail(err)
	}
	chosen := a.findTemplate(form.Template)
	if chosen == nil {
		return web.Invalid("template", "This template isn't installed.")
	}
	if err := saveSetting(r, templateSetting, chosen.Name); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.auth.templates.index").With("status", "Template switched to "+chosen.Label+".")
}

// resetTemplate returns to the template of ADMIN_TEMPLATE.
func (a *Admin) resetTemplate(r *web.Request) *web.Response {
	if err := saveSetting(r, templateSetting, ""); err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.auth.templates.index").
		With("status", "Template reset to "+a.findTemplate(a.cfg.Template).Label+".")
}
