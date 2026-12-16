// Package admin is Super Admin for Laravel Go: an admin panel with its own
// login, menu, and CRUD pages built from your models.
//
// Install it in bootstrap/app.go:
//
//	Packages: []laravel.Package{
//		admin.New(admin.NewResource[models.Post]("posts", "Posts")),
//	},
package admin

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/super-admin-org/super-admin-go/migrations"
)

// Version is the package version shown in the panel.
const Version = "0.0.1-spike"

//go:embed views
var views embed.FS

//go:embed dist
var dist embed.FS

// Config holds the settings an application chooses through its environment.
type Config struct {
	// Prefix is the URL path the panel lives under (ADMIN_PREFIX, default "admin").
	Prefix string
	// Title is the name shown in the sidebar and the browser tab (ADMIN_TITLE).
	Title string
}

// Admin is the admin panel package. Create it with New.
type Admin struct {
	cfg       Config
	resources []Resource
}

// New returns the admin panel with the given resources.
func New(resources ...Resource) *Admin {
	return &Admin{resources: resources}
}

// Register installs the panel's routes, views, assets, migrations, and
// commands in the application.
func (a *Admin) Register(app *laravel.Registrar) error {
	env := app.Env()
	a.cfg = Config{
		Prefix: strings.Trim(lookup(env, "ADMIN_PREFIX", "admin"), "/"),
		Title:  lookup(env, "ADMIN_TITLE", "Super Admin"),
	}

	seen := map[string]bool{}
	for _, res := range a.resources {
		if err := res.check(); err != nil {
			return fmt.Errorf("super admin: %w", err)
		}
		if seen[res.Slug()] {
			return fmt.Errorf("super admin: two resources use the slug %q", res.Slug())
		}
		seen[res.Slug()] = true
	}

	viewFiles, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	assetFiles, err := fs.Sub(dist, "dist")
	if err != nil {
		return err
	}

	app.Views("admin", viewFiles)
	app.Assets("admin", assetFiles)
	app.ViewFuncs(a.viewFuncs)
	app.Migrations(migrations.All...)
	app.Commands(&InstallCommand{admin: a}, &CreateUserCommand{}, &ResetPasswordCommand{})
	app.Web(a.routes)

	return nil
}

func (a *Admin) routes(route *routing.Router, _ *config.Config) {
	route.Prefix("/" + a.cfg.Prefix).Name("admin.").Group(func(route *routing.Router) {
		route.Get("/auth/login", a.showLogin).Name("login")
		route.Post("/auth/login", a.login).Name("login.attempt")

		route.Middleware(web.MiddlewareFunc(a.authenticate)).Group(func(route *routing.Router) {
			route.Post("/auth/logout", a.logout).Name("logout")

			route.Middleware(web.MiddlewareFunc(a.authorize)).Group(func(route *routing.Router) {
				route.Get("/", a.dashboard).Name("dashboard")
				route.Get("/auth/setting", a.showSetting).Name("setting")
				route.Put("/auth/setting", a.saveSetting).Name("setting.update")
				a.users().routes(route)
				a.roles().routes(route)
				a.permissions().routes(route)
				a.menus().routes(route)

				for _, res := range a.resources {
					res.routes(route)
				}
			})
		})
	})
}

func lookup(env *config.Env, name, fallback string) string {
	if value, ok := env.Lookup(name); ok && value != "" {
		return value
	}

	return fallback
}
