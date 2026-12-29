// Package appconfig is an extension of Super Admin with a page for settings of
// the application, which admins change in the panel and the code reads.
//
// Install it in bootstrap/app.go, then run migrate and admin:import:
//
//	admin.New(panel.Resources...).Extend(appconfig.New())
//
// Read a setting anywhere in the application:
//
//	title, err := appconfig.Get(ctx, "site.title", "My site")
//
// Each call reads the database, so a change works at once, in every process.
package appconfig

import (
	"cmp"
	"context"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
	"go.laravel.com/validation/rule"

	admin "github.com/super-admin-org/super-admin-go"
)

// masked is shown in place of a secret, as in the operation log.
const masked = "*****-filtered-out-*****"

// Setting is a setting of the application.
type Setting struct {
	ID int64 `json:"id"`
	// Name is what the code reads the setting by, such as site.title.
	Name string `json:"name"`
	// Value is stored as plain text, also when it is a secret.
	Value       *string   `json:"value"`
	Description *string   `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TableName names the settings' table, which is the PHP edition's too.
func (Setting) TableName() string { return "admin_config" }

// Get returns the value of a setting, or the fallback when there is no setting
// with the name. Without a fallback that is "". A setting without a value
// returns "".
func Get(ctx context.Context, name string, fallback ...string) (string, error) {
	rows, err := model.Query[Setting]().Where("name", "=", name).Limit(1).Get(ctx)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return cmp.Or(fallback...), nil
	}

	return text(rows[0].Value), nil
}

// All returns every setting by its name.
func All(ctx context.Context) (map[string]string, error) {
	rows, err := model.Query[Setting]().Get(ctx)
	if err != nil {
		return nil, err
	}
	settings := make(map[string]string, len(rows))
	for _, row := range rows {
		settings[row.Name] = text(row.Value)
	}

	return settings, nil
}

// Extension is the page Config. Create it with New.
type Extension struct{}

// New returns the page Config.
func New() *Extension { return &Extension{} }

// Name returns the extension's name.
func (*Extension) Name() string { return "config" }

// Register adds the page, its permission and the migration of its table.
func (*Extension) Register(panel *admin.Registrar) error {
	panel.Describe("Config", "Settings of the application, which admins change here and the code reads.")
	panel.Menu("Config", "icon-toggle-on", "config")
	panel.Permission("Admin Config", "ext.config", "/config", "/config/*")
	for page, manual := range manuals {
		panel.Manual(page, manual)
	}
	panel.App().Migrations(db.Migration{Name: "2024_01_01_000001_create_admin_config_table", Run: createTable})
	panel.Resource(settings(panel.Secret))

	return nil
}

func createTable(ctx context.Context) error {
	return schema.Create(ctx, "admin_config", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Unique()
		table.Text("value").Nullable()
		table.Text("description").Nullable()
		table.Timestamps()
	})
}

// settings is the resource of the page. secret reports whether a setting with
// the name holds a secret. Lists, detail pages and exports leave those out, and
// the form has them.
func settings(secret func(name string) bool) admin.Resource {
	value := func(s Setting) any {
		if text(s.Value) != "" && secret(s.Name) {
			return masked
		}

		return text(s.Value)
	}

	return admin.NewResource[Setting]("config", "Config").
		Grid(func(g *admin.Grid[Setting]) {
			g.Column("ID").Sortable()
			g.Column("Name").Sortable().Searchable().
				Copyable(func(s Setting) string { return "appconfig.Get(ctx, " + strconv.Quote(s.Name) + ")" }).
				Help("The button copies the code to read it")
			g.Column("Value").Display(value).Limit(80)
			g.Column("Description").Searchable().Limit(80)
			g.Column("UpdatedAt").Sortable()
			g.Filter(func(f *admin.Filter[Setting]) {
				f.Like("Name")
				f.Like("Value")
			})
			g.OrderBy("Name")
		}).
		Show(func(s *admin.Show[Setting]) {
			s.Field("ID")
			s.Field("Name")
			s.Field("Value").Display(value)
			s.Field("Description")
			s.Field("CreatedAt")
			s.Field("UpdatedAt")
		}).
		Form(func(f *admin.Form[Setting]) {
			f.Text("Name").Required().Unique().Rules(rule.Max(255)).Help("Use dots for groups, such as site.title.")
			f.Textarea("Value")
			f.Textarea("Description").Help("What the setting is for.")
		})
}

func text(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
