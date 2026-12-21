// Package migrations creates Super Admin's tables. The names and columns
// match the PHP edition, and each migration skips tables that already exist,
// so a database that a PHP install created works as it is.
package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// All lists the package's migrations for app.Migrations.
var All = []db.Migration{
	{Name: "2016_01_04_173148_create_admin_tables", Run: createAdminTables},
	{Name: "2026_11_19_000000_create_admin_settings_table", Run: createSettingsTable},
	{Name: "2026_11_20_000000_add_two_factor_columns_to_admin_users_table", Run: addTwoFactorColumns},
	{Name: "2026_12_21_000000_add_is_visible_column_to_admin_menu_table", Run: addMenuVisibility},
}

func createIfMissing(ctx context.Context, table string, define func(table *schema.Blueprint)) error {
	exists, err := schema.HasTable(ctx, table)
	if err != nil || exists {
		return err
	}

	return schema.Create(ctx, table, define)
}

func createAdminTables(ctx context.Context) error {
	tables := []struct {
		name   string
		define func(table *schema.Blueprint)
	}{
		{"admin_users", func(table *schema.Blueprint) {
			table.Increments("id")
			table.String("username").Length(190).Unique()
			table.String("password").Length(60)
			table.String("name")
			table.String("avatar").Nullable()
			table.String("remember_token").Length(100).Nullable()
			table.Timestamps()
		}},
		{"admin_roles", func(table *schema.Blueprint) {
			table.Increments("id")
			table.String("name").Length(50).Unique()
			table.String("slug").Length(50).Unique()
			table.Timestamps()
		}},
		{"admin_permissions", func(table *schema.Blueprint) {
			table.Increments("id")
			table.String("name").Length(50).Unique()
			table.String("slug").Length(50).Unique()
			table.String("http_method").Nullable()
			table.Text("http_path").Nullable()
			table.Timestamps()
		}},
		{"admin_menu", func(table *schema.Blueprint) {
			table.Increments("id")
			table.Integer("parent_id").Default(0)
			table.Integer("order").Default(0)
			table.String("title").Length(50)
			table.String("icon").Length(50)
			table.String("uri").Nullable()
			table.String("permission").Nullable()
			table.Timestamps()
		}},
		{"admin_role_users", pivot("role_id", "user_id")},
		{"admin_role_permissions", pivot("role_id", "permission_id")},
		{"admin_user_permissions", pivot("user_id", "permission_id")},
		{"admin_role_menu", pivot("role_id", "menu_id")},
		{"admin_operation_log", func(table *schema.Blueprint) {
			table.Increments("id")
			table.Integer("user_id").Index()
			table.String("path")
			table.String("method").Length(10)
			table.String("ip")
			table.Text("input")
			table.Timestamps()
		}},
	}

	for _, t := range tables {
		if err := createIfMissing(ctx, t.name, t.define); err != nil {
			return err
		}
	}

	return nil
}

func pivot(first, second string) func(table *schema.Blueprint) {
	return func(table *schema.Blueprint) {
		table.Integer(first)
		table.Integer(second)
		table.Index(first, second)
		table.Timestamps()
	}
}

func createSettingsTable(ctx context.Context) error {
	return createIfMissing(ctx, "admin_settings", func(table *schema.Blueprint) {
		table.Increments("id")
		table.String("key").Length(190).Unique()
		table.Text("value").Nullable()
		table.Timestamps()
	})
}

func addMenuVisibility(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, "admin_menu", "is_visible")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, "admin_menu", func(table *schema.Blueprint) {
		table.Boolean("is_visible").Default(true)
	})
}

func addTwoFactorColumns(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, "admin_users", "two_factor_secret")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, "admin_users", func(table *schema.Blueprint) {
		table.Text("two_factor_secret").Nullable()
		table.Text("two_factor_recovery_codes").Nullable()
		table.Timestamp("two_factor_confirmed_at").Nullable()
	})
}
