// Package admin is Super Admin (super-admin, superadmin) for Laravel Go: an
// admin panel with its own login, menu, and CRUD pages built from your models.
//
// Install it in bootstrap/app.go:
//
//	Packages: []laravel.Package{
//		admin.New(admin.NewResource[models.Post]("posts", "Posts")),
//	},
package admin

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/super-admin-org/super-admin-go/migrations"
)

// Version is the package version shown in the panel.
const Version = "0.5.0"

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
	// UploadDisk is the storage disk that uploads go to unless a field names
	// another one (ADMIN_UPLOAD_DISK, default "public").
	UploadDisk string
	// UploadLimit is the size of the largest form with files that the panel
	// accepts, in megabytes (ADMIN_UPLOAD_LIMIT, default 16).
	UploadLimit int64
	// Template is the look of the panel until an admin chooses another one
	// (ADMIN_TEMPLATE, default "tailwind-light").
	Template string
	// TwoFactor is who needs a code to log in: "off", "optional", or
	// "required" (ADMIN_TWO_FACTOR, default "optional"). The panel's settings
	// can change it.
	TwoFactor string
	// TwoFactorIssuer is the panel's name in authenticator apps
	// (ADMIN_TWO_FACTOR_ISSUER, default the panel's title).
	TwoFactorIssuer string
	// OperationLog is which requests the operation log keeps: "all",
	// "changes", or "off" (ADMIN_OPERATION_LOG, default "all"). The panel's
	// settings can change it.
	OperationLog string
	// Manual is whether the pages show their user manual: "show" or "hide"
	// (ADMIN_MANUAL, default "show"). The panel's settings can change it.
	Manual string
	// ManualLanguage is the language of the user manual: "english",
	// "bangla", or "both" (ADMIN_MANUAL_LANGUAGE, default "english"). The
	// panel's settings can change it.
	ManualLanguage string
	// ManualSuperAdmin and ManualProject are whether the panel's own pages and
	// the application's show their manual: "show" or "hide"
	// (ADMIN_MANUAL_SUPER_ADMIN, default "show", and ADMIN_MANUAL_PROJECT,
	// default "hide"). The panel's settings can change them.
	ManualSuperAdmin, ManualProject string
	// Hierarchy holds the switches of the user hierarchy: enable, permissions,
	// rows and users (ADMIN_HIERARCHY, default "off", and
	// ADMIN_HIERARCHY_PERMISSIONS, ADMIN_HIERARCHY_ROWS and
	// ADMIN_HIERARCHY_USERS, default "on"). The Users page can change them.
	Hierarchy map[string]bool
	// HierarchyRoot is the ID of the account at the top of the hierarchy
	// (ADMIN_HIERARCHY_ROOT, default 1).
	HierarchyRoot int64
	// History is whether the panel keeps the changes that admins make
	// (ADMIN_HISTORY, default "on").
	History bool
	// TrashDisk is the private storage disk that deleted uploads move to, so
	// that a rollback can put them back (ADMIN_HISTORY_TRASH_DISK, default
	// "local"). It is empty when the application has no such disk.
	TrashDisk string
	// SensitiveFields are more names of inputs and columns that the operation
	// log and the change history mask (ADMIN_SENSITIVE_FIELDS, separated by
	// commas).
	SensitiveFields []string

	// slugs are the slugs of the resources by model, for links between them.
	slugs map[reflect.Type]string
}

// slug returns the slug of a model's resource, or "" when it has none.
func (cfg Config) slug(model reflect.Type) string { return cfg.slugs[model] }

// Admin is the admin panel package. Create it with New.
type Admin struct {
	cfg       Config
	resources []Resource
	// widgets is nil for the default dashboard.
	widgets func(r *web.Request) (Widget, error)
	// navbar returns the widgets of the top bar, and is nil without any.
	navbar func(ctx context.Context) (Navbar, error)

	// base is the package's own template, and templates the application's.
	base      *panelTemplate
	builtIn   []*panelTemplate
	templates []*panelTemplate
	// extensions are the ones that Extend got, and installed what they added.
	extensions []Extension
	installed  []*Registrar
	log        *ResourceOf[OperationLog]
	changes    *ResourceOf[ChangeRecord]
	// owners are the owner columns of the models with OwnedBy.
	owners map[reflect.Type]*field
	// tracked are the models whose changes the history keeps, by table, and
	// extraTracked those that Track got.
	tracked      map[string]Tracked
	extraTracked []Tracked
	// secrets are the inputs that the logs mask.
	secrets map[string]bool
	// basePath is the application's folder, where the generators write.
	basePath string
	// ownManuals are the application's manuals, and manuals those of every
	// page, which manualIndex finds by page.
	ownManuals  []pageManual
	manuals     []pageManual
	manualIndex map[string]int
}

// New returns the admin panel with the given resources and pages.
func New(resources ...Resource) *Admin {
	return &Admin{resources: resources}
}

// Dashboard replaces the dashboard's cards, which count the rows of every
// resource, with widgets:
//
//	admin.New(posts()).Dashboard(func(r *web.Request) (admin.Widget, error) {
//		return admin.Text("Welcome, " + admin.CurrentUser(r).Name), nil
//	})
func (a *Admin) Dashboard(content func(r *web.Request) (Widget, error)) *Admin {
	a.widgets = content

	return a
}

// Navbar is what the top bar shows besides the admin's menu: Left after the
// button of the side menu, and Right before the admin's name.
type Navbar struct {
	Left, Right []Widget
}

// Navbar adds widgets to the top bar of every page, such as a link or a
// search form:
//
//	admin.New(posts()).Navbar(func(ctx context.Context) (admin.Navbar, error) {
//		return admin.Navbar{Right: []admin.Widget{admin.HTML(`<a href="/" class="glass-btn glass-btn-secondary text-sm">Website</a>`)}}, nil
//	})
//
// ctx is the request's context, which CurrentUser and URL take.
func (a *Admin) Navbar(build func(ctx context.Context) (Navbar, error)) *Admin {
	a.navbar = build

	return a
}

// Register installs the panel's routes, views, assets, migrations, and
// commands in the application.
func (a *Admin) Register(app *laravel.Registrar) error {
	env := app.Env()
	a.cfg = Config{
		Prefix: strings.Trim(lookup(env, "ADMIN_PREFIX", "admin"), "/"),
		Title:  lookup(env, "ADMIN_TITLE", "Super Admin"),

		UploadDisk:      lookup(env, "ADMIN_UPLOAD_DISK", "public"),
		Template:        lookup(env, "ADMIN_TEMPLATE", baseTemplate),
		TwoFactorIssuer: lookup(env, "ADMIN_TWO_FACTOR_ISSUER", ""),
	}
	limit := lookup(env, "ADMIN_UPLOAD_LIMIT", "16")
	var err error
	if a.cfg.UploadLimit, err = strconv.ParseInt(limit, 10, 32); err != nil || a.cfg.UploadLimit < 1 {
		return fmt.Errorf("super admin: ADMIN_UPLOAD_LIMIT is a number of megabytes, such as 16, not %q", limit)
	}
	if a.cfg.TwoFactor, err = twoFactorChoice.lookup("ADMIN_TWO_FACTOR", lookup(env, "ADMIN_TWO_FACTOR", "optional")); err != nil {
		return err
	}
	if a.cfg.OperationLog, err = logChoice.lookup("ADMIN_OPERATION_LOG", lookup(env, "ADMIN_OPERATION_LOG", "all")); err != nil {
		return err
	}
	if a.cfg.Manual, err = manualChoice.lookup("ADMIN_MANUAL", lookup(env, "ADMIN_MANUAL", "show")); err != nil {
		return err
	}
	if a.cfg.ManualLanguage, err = manualLanguageChoice.lookup("ADMIN_MANUAL_LANGUAGE", lookup(env, "ADMIN_MANUAL_LANGUAGE", "english")); err != nil {
		return err
	}
	if a.cfg.ManualSuperAdmin, err = manualSuperAdminChoice.lookup("ADMIN_MANUAL_SUPER_ADMIN", lookup(env, "ADMIN_MANUAL_SUPER_ADMIN", "show")); err != nil {
		return err
	}
	if a.cfg.ManualProject, err = manualProjectChoice.lookup("ADMIN_MANUAL_PROJECT", lookup(env, "ADMIN_MANUAL_PROJECT", "hide")); err != nil {
		return err
	}
	if err := a.configureTracking(env); err != nil {
		return err
	}
	if err := a.checkManuals(); err != nil {
		return err
	}

	if err := a.registerExtensions(app); err != nil {
		return fmt.Errorf("super admin: %w", err)
	}
	a.cfg.slugs = map[reflect.Type]string{}
	for _, res := range a.allResources() {
		if res, ok := res.(modelResource); ok && a.cfg.slugs[res.model()] == "" {
			a.cfg.slugs[res.model()] = res.Slug()
		}
	}

	a.log = a.logs()
	if err := a.log.check(a.cfg); err != nil {
		return fmt.Errorf("super admin: %w", err)
	}
	a.secrets = map[string]bool{}
	for _, name := range a.cfg.SensitiveFields {
		a.secrets[name] = true
	}
	a.owners = map[reflect.Type]*field{}
	passwords := slices.Clone(a.cfg.SensitiveFields)
	seen := map[string]bool{}
	for _, res := range a.allResources() {
		if err := res.check(a.cfg); err != nil {
			return fmt.Errorf("super admin: %w", err)
		}
		if res, ok := res.(interface{ secretInputs() []string }); ok {
			for _, name := range res.secretInputs() {
				a.secrets[strings.ToLower(name)] = true
			}
		}
		if res, ok := res.(interface{ passwordInputs() []string }); ok {
			passwords = append(passwords, res.passwordInputs()...)
		}
		if err := a.collectOwner(res); err != nil {
			return fmt.Errorf("super admin: %w", err)
		}
		if seen[res.Slug()] {
			return fmt.Errorf("super admin: two resources or pages use the slug %q", res.Slug())
		}
		seen[res.Slug()] = true
	}

	a.collectManuals()
	a.changes = a.changeHistory()
	if err := a.changes.check(a.cfg); err != nil {
		return fmt.Errorf("super admin: %w", err)
	}
	if a.cfg.History {
		app.Listeners(a.trackAll()...)
	}
	// A password that a form sends back after a mistake isn't kept.
	app.Errors(web.Errors{DontFlash: passwords})

	viewFiles, err := fs.Sub(views, "views")
	if err != nil {
		return err
	}
	assetFiles, err := fs.Sub(dist, "dist")
	if err != nil {
		return err
	}

	if err := a.registerTemplates(app, viewFiles, assetFiles); err != nil {
		return fmt.Errorf("super admin: %w", err)
	}
	app.ViewFuncs(a.viewFuncs)
	app.Migrations(migrations.All...)
	a.basePath = app.Config().App.BasePath
	app.Commands(adminCommands(a)...)
	app.Web(a.routes)

	return nil
}

func (a *Admin) routes(route *routing.Router, cfg *config.Config) {
	a.checkDisks(cfg)

	// An upload's size counts in its form, with the other fields.
	limits := web.Limits{Uploads: a.cfg.UploadLimit << 20}
	route.Prefix("/" + a.cfg.Prefix).Name("admin.").Limits(limits).Middleware(web.MiddlewareFunc(a.prepare)).Group(func(route *routing.Router) {
		route.Get("/auth/login", a.showLogin).Name("login")
		route.Post("/auth/login", a.login).Name("login.attempt")
		route.Get("/auth/two-factor/challenge", a.showChallenge).Name("two-factor.challenge")
		route.Post("/auth/two-factor/challenge", a.answerChallenge).Name("two-factor.answer")

		route.Middleware(web.MiddlewareFunc(a.authenticate), web.MiddlewareFunc(a.logOperation)).Group(func(route *routing.Router) {
			route.Post("/auth/logout", a.logout).Name("logout")

			// Every admin may protect their own account, whatever their
			// permissions: the panel can require it.
			route.Get("/auth/two-factor", a.showTwoFactor).Name("two-factor")
			route.Post("/auth/two-factor", a.beginTwoFactor).Name("two-factor.begin")
			route.Put("/auth/two-factor", a.confirmTwoFactor).Name("two-factor.confirm")
			route.Delete("/auth/two-factor", a.disableTwoFactor).Name("two-factor.disable")
			route.Post("/auth/two-factor/recovery-codes", a.renewRecoveryCodes).Name("two-factor.recovery-codes")

			route.Middleware(web.MiddlewareFunc(a.requireTwoFactor), web.MiddlewareFunc(a.authorize)).Group(func(route *routing.Router) {
				route.Get("/", a.dashboard).Name("dashboard")
				route.Get("/auth/setting", a.showSetting).Name("setting")
				route.Put("/auth/setting", a.saveSetting).Name("setting.update")
				a.users().routes(route)
				route.Put("/auth/users/hierarchy", a.saveHierarchy).Name("auth.users.hierarchy")
				a.roles().routes(route)
				a.permissions().routes(route)
				a.menus().routes(route)
				route.Put("/auth/menu", a.saveMenuOrder).Name("auth.menu.order")
				route.Put("/auth/menu/{id}/visibility", a.saveMenuVisibility).Name("auth.menu.visibility")
				a.logRoutes(route)
				a.historyRoutes(route)
				route.Get("/auth/templates", a.showTemplates).Name("auth.templates.index")
				route.Put("/auth/templates", a.saveTemplate).Name("auth.templates.update")
				route.Delete("/auth/templates", a.resetTemplate).Name("auth.templates.destroy")
				route.Get("/auth/panel", a.showPanel).Name("panel")
				route.Put("/auth/panel", a.savePanel).Name("panel.update")

				for _, res := range a.allResources() {
					res.routes(route)
				}
				if len(a.installed) > 0 {
					route.Get("/auth/extensions", a.showExtensions).Name("auth.extensions.index")
					route.Post("/auth/extensions/{extension}", a.importExtension).Name("auth.extensions.import")
					a.extensionRoutes(route)
				}
			})
		})
	})
}

// checkDisks stops the application when an upload would go to a disk that
// doesn't exist. The disks aren't known before the routes.
func (a *Admin) checkDisks(cfg *config.Config) {
	disks := map[string]string{a.cfg.UploadDisk: "ADMIN_UPLOAD_DISK"}
	if a.cfg.History && disks[a.cfg.TrashDisk] == "" {
		disks[a.cfg.TrashDisk] = "ADMIN_HISTORY_TRASH_DISK"
	}
	for _, res := range a.allResources() {
		for _, disk := range res.disks() {
			if disks[disk] == "" {
				disks[disk] = fmt.Sprintf("resource %q", res.Slug())
			}
		}
	}
	for disk, user := range disks {
		if _, ok := cfg.Filesystems.Disks[disk]; !ok {
			if user == "ADMIN_HISTORY_TRASH_DISK" && disk == defaultTrashDisk {
				// Without the usual private disk, deleted uploads are gone.
				a.cfg.TrashDisk = ""

				continue
			}
			panic(fmt.Sprintf("super admin: %s uses the storage disk %q, which the application doesn't have", user, disk))
		}
	}
}

// defaultTrashDisk is the private disk that a new application has, and
// trashDirectory the PHP edition's folder on it.
const (
	defaultTrashDisk = "local"
	trashDirectory   = "admin-trash"
)

// configureTracking reads the settings of the hierarchy, the history, and the
// secrets.
func (a *Admin) configureTracking(env *config.Env) error {
	onOff := func(name, fallback string) (bool, error) {
		value := lookup(env, name, fallback)
		on, ok := parseSwitch(value)
		if !ok {
			return false, fmt.Errorf("super admin: %s is on or off, not %q", name, value)
		}

		return on, nil
	}
	var err error
	a.cfg.Hierarchy = map[string]bool{}
	for _, s := range hierarchySwitches {
		fallback := "on"
		if s.name == "enable" {
			fallback = "off"
		}
		if a.cfg.Hierarchy[s.name], err = onOff(s.env, fallback); err != nil {
			return err
		}
	}
	root := lookup(env, "ADMIN_HIERARCHY_ROOT", "1")
	if a.cfg.HierarchyRoot, err = strconv.ParseInt(root, 10, 64); err != nil {
		return fmt.Errorf("super admin: ADMIN_HIERARCHY_ROOT is the ID of an admin account, not %q", root)
	}
	if a.cfg.History, err = onOff("ADMIN_HISTORY", "on"); err != nil {
		return err
	}
	a.cfg.TrashDisk = lookup(env, "ADMIN_HISTORY_TRASH_DISK", defaultTrashDisk)
	a.cfg.SensitiveFields = sensitiveFields(lookup(env, "ADMIN_SENSITIVE_FIELDS", ""))

	return nil
}

// collectOwner adds the owner column of a resource's model.
func (a *Admin) collectOwner(res Resource) error {
	owned, ok := res.(ownedResource)
	if !ok || owned.owner() == nil {
		return nil
	}
	t, f := owned.model(), owned.owner()
	if known := a.owners[t]; known != nil && known.Column != f.Column {
		return fmt.Errorf("resource %q: %s is OwnedBy %q in another resource", res.Slug(), t, known.Name)
	}
	a.owners[t] = f

	return nil
}

func lookup(env *config.Env, name, fallback string) string {
	if value, ok := env.Lookup(name); ok && value != "" {
		return value
	}

	return fallback
}
