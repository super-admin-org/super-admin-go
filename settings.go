package admin

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Setting is a choice made in the panel, in admin_settings. It replaces the
// value of the application's environment.
type Setting struct {
	ID        int64      `json:"id"`
	Key       string     `json:"key"`
	Value     *string    `json:"value"`
	CreatedAt *time.Time `json:"created_at"`
	UpdatedAt *time.Time `json:"updated_at"`
}

// TableName keeps the table name the PHP edition uses.
func (Setting) TableName() string { return "admin_settings" }

// The PHP edition uses the keys of the template and of two-factor login too.
const (
	titleSetting     = "title"
	templateSetting  = "template"
	twoFactorSetting = "two_factor"
	logSetting       = "operation_log"
)

type panelKey struct{}

// panel is what the pages of one request share.
type panel struct {
	admin *Admin
	// page is the key of the page's manual.
	page string
	// settings loads admin_settings once for each request.
	settings func() (map[string]string, error)
	// limited is whether the signed-in admin reaches only the rows of owners.
	limited bool
	owners  []int64
	// request, ip and batch are what the change history keeps of the request.
	request string
	ip      string
	batch   func() string
}

// prepare gives the request its panel.
func (a *Admin) prepare(r *web.Request, next web.Next) *web.Response {
	p := &panel{admin: a, page: manualPage(r.Route().URI, a.cfg.Prefix)}
	p.request, p.ip = r.Method+" "+strings.Trim(r.URL.Path, "/"), r.IP()
	p.batch = sync.OnceValue(func() string { return uuid.New().String() })
	ctx := context.WithValue(r.Context(), panelKey{}, p)
	p.settings = sync.OnceValues(func() (map[string]string, error) { return loadSettings(ctx) })

	return next(r.WithContext(ctx))
}

func loadSettings(ctx context.Context) (map[string]string, error) {
	rows, err := model.Query[Setting]().Get(ctx)
	settings := make(map[string]string, len(rows))
	for _, row := range rows {
		settings[row.Key] = deref(row.Value)
	}

	return settings, err
}

// setting returns the stored value of a key, or "".
func setting(ctx context.Context, key string) (string, error) {
	load := func() (map[string]string, error) { return loadSettings(ctx) }
	if p, ok := ctx.Value(panelKey{}).(*panel); ok {
		load = p.settings
	}
	settings, err := load()

	return settings[key], err
}

// saveSetting stores the value of a key, or forgets it when value is empty.
func saveSetting(ctx context.Context, key, value string) error {
	if value == "" {
		stored, err := model.Query[Setting]().WhereEq("key", key).First(ctx)
		if db.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}

		return model.Delete(ctx, &stored)
	}
	_, _, err := model.UpdateOrCreate[Setting](ctx, db.Values{"key": key}, db.Values{"value": value})

	return err
}

// choice is a setting with a few values. The environment sets the default.
type choice struct {
	key     string
	label   string
	help    string
	options []Option
}

var (
	twoFactorChoice = choice{
		key: twoFactorSetting, label: "Two-factor login",
		help: "Asks for a code from an authenticator app after the password.",
		options: []Option{
			{Value: "off", Label: "Off: never ask for a code"},
			{Value: "optional", Label: "Optional: ask the admins who turned it on"},
			{Value: "required", Label: "Required: every admin must set it up"},
		},
	}
	logChoice = choice{
		key: logSetting, label: "Operation log",
		help: "Which requests of admins the operation log keeps.",
		options: []Option{
			{Value: "all", Label: "All: every page and every change"},
			{Value: "changes", Label: "Changes: only what saves or deletes something"},
			{Value: "off", Label: "Off: nothing"},
		},
	}
)

func (c choice) has(value string) bool {
	return slices.ContainsFunc(c.options, func(o Option) bool { return o.Value == value })
}

func (c choice) values() []string {
	values := make([]string, len(c.options))
	for i, option := range c.options {
		values[i] = option.Value.(string)
	}

	return values
}

// current returns the value to use: the stored one, or else the default.
func (c choice) current(ctx context.Context, fallback string) (string, error) {
	value, err := setting(ctx, c.key)
	if c.has(value) {
		return value, err
	}

	return fallback, err
}

func (c choice) field(stored, fallback string) formField {
	if !c.has(stored) {
		stored = ""
	}

	return formField{
		Name: c.key, Label: c.label, Input: "select", Value: stored, Help: c.help,
		Options: append([]Option{{Value: "", Label: "Default (" + fallback + ")"}}, c.options...),
	}
}

// title is the panel's name.
func (a *Admin) title(ctx context.Context) string {
	// A page without the database still has a name.
	if title, err := setting(ctx, titleSetting); err == nil && title != "" {
		return title
	}

	return a.cfg.Title
}

// panelPage is the data of the view panel.
type panelPage struct {
	Title  string
	Fields []formField
	// Protected of the Accounts use two-factor login.
	Protected int
	Accounts  int
}

// showPanel is the settings of the whole panel.
func (a *Admin) showPanel(r *web.Request) *web.Response {
	settings, err := loadSettings(r)
	if err != nil {
		return web.Fail(err)
	}
	page := panelPage{Title: "Panel settings", Fields: []formField{
		{
			Name: titleSetting, Label: "Name", Input: "text", Value: settings[titleSetting], Placeholder: a.cfg.Title,
			Help: "Shown in the sidebar, on the login page, and in the browser tab. Leave empty for the default.",
		},
		twoFactorChoice.field(settings[twoFactorSetting], a.cfg.TwoFactor),
		logChoice.field(settings[logSetting], a.cfg.OperationLog),
	}}
	page.Fields = append(page.Fields, a.manualFields(settings)...)
	if page.Protected, page.Accounts, err = countProtected(r); err != nil {
		return web.Fail(err)
	}

	return viewPage(r, "panel", page)
}

func (a *Admin) savePanel(r *web.Request) *web.Response {
	var form struct {
		Title          string   `json:"title"`
		TwoFactor      string   `json:"two_factor"`
		OperationLog   string   `json:"operation_log"`
		Manual         string   `json:"manual"`
		ManualLanguage string   `json:"manual_language"`
		SuperAdmin     string   `json:"manual_super_admin"`
		Project        string   `json:"manual_project"`
		ManualHidden   []string `json:"manual_hidden"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Title, rule.Max(60)),
		rule.Field(&form.TwoFactor, rule.In(twoFactorChoice.values()...)),
		rule.Field(&form.OperationLog, rule.In(logChoice.values()...)),
		rule.Field(&form.Manual, rule.In(manualChoice.values()...)),
		rule.Field(&form.ManualLanguage, rule.In(manualLanguageChoice.values()...)),
		rule.Field(&form.SuperAdmin, rule.In(manualSuperAdminChoice.values()...)),
		rule.Field(&form.Project, rule.In(manualProjectChoice.values()...)),
	); err != nil {
		return web.Fail(err)
	}

	err := db.Transaction(r, func(ctx context.Context) error {
		for key, value := range map[string]string{
			titleSetting: form.Title, twoFactorSetting: form.TwoFactor, logSetting: form.OperationLog,
			manualSetting: form.Manual, manualLanguageSetting: form.ManualLanguage,
			manualSuperAdminSetting: storedSwitch(form.SuperAdmin), manualProjectSetting: storedSwitch(form.Project),
			manualHiddenSetting: a.keepPages(form.ManualHidden),
		} {
			if err := saveSetting(ctx, key, value); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return web.Fail(err)
	}

	return web.RedirectRoute("admin.panel").With("status", "Panel settings saved.")
}

// lookup checks the default that the environment variable name sets.
func (c choice) lookup(name, value string) (string, error) {
	value = strings.ToLower(value)
	if !c.has(value) {
		return "", fmt.Errorf("super admin: %s is %s, not %q", name, strings.Join(c.values(), ", "), value)
	}

	return value, nil
}
