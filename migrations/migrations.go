// Package migrations creates Super Admin's tables. The names and columns
// match the PHP edition, and each migration skips tables that already exist,
// so a database that a PHP install created works as it is.
package migrations

import (
	"context"
	"slices"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// All lists the package's migrations for app.Migrations.
var All = []db.Migration{
	{Name: "2016_01_04_173148_create_admin_tables", Run: createAdminTables},
	{Name: "2026_11_19_000000_create_admin_settings_table", Run: createSettingsTable},
	{Name: "2026_11_20_000000_add_two_factor_columns_to_admin_users_table", Run: addTwoFactorColumns},
	{Name: "2026_12_21_000000_add_is_visible_column_to_admin_menu_table", Run: addMenuVisibility},
	{Name: "2026_12_23_000000_create_admin_change_history_table", Run: createHistoryTable},
	{Name: "2026_12_23_000001_add_hierarchy_to_admin_tables", Run: addHierarchy},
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

func createHistoryTable(ctx context.Context) error {
	return createIfMissing(ctx, "admin_change_history", func(table *schema.Blueprint) {
		table.BigIncrements("id")
		table.String("batch").Length(36).Index()
		table.BigInteger("user_id").Nullable().Index()
		table.String("user_name").Nullable()
		table.String("ip").Length(45).Nullable()
		table.String("path").Nullable()
		table.String("action").Length(20)
		table.String("subject_type").Length(190)
		table.String("subject_id").Length(190).Nullable()
		table.String("relation").Length(100).Nullable()
		table.LongText("old_values").Nullable()
		table.LongText("new_values").Nullable()
		table.BigInteger("rollback_of").Nullable()
		table.Timestamp("rolled_back_at").Nullable()
		table.Timestamp("created_at").Nullable().Index()
		table.Index("subject_type", "subject_id")
	})
}

// addHierarchy gives the accounts a parent and the roles a level. It places
// the accounts that exist below the first one, as the PHP edition does.
func addHierarchy(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, "admin_roles", "level")
	if err != nil {
		return err
	}
	if !exists {
		if err := schema.Alter(ctx, "admin_roles", func(table *schema.Blueprint) { table.Integer("level").Default(0) }); err != nil {
			return err
		}
	}
	for _, column := range []string{"inherit_permissions", "inherit_rows", "limit_users"} {
		exists, err := schema.HasColumn(ctx, "admin_users", column)
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := schema.Alter(ctx, "admin_users", func(table *schema.Blueprint) { table.Boolean(column).Nullable() }); err != nil {
			return err
		}
	}
	if exists, err = schema.HasColumn(ctx, "admin_users", "parent_id"); err != nil || exists {
		return err
	}
	if err := schema.Alter(ctx, "admin_users", func(table *schema.Blueprint) { table.BigInteger("parent_id").Nullable().Index() }); err != nil {
		return err
	}

	// The root is account 1, or the first administrator when it isn't one.
	administrators, err := db.Table("admin_role_users").
		Join("admin_roles", "admin_roles.id", "=", "admin_role_users.role_id").
		Join("admin_users", "admin_users.id", "=", "admin_role_users.user_id").
		Where("admin_roles.slug", "=", "administrator").
		OrderBy("admin_users.id").
		Pluck[int64](ctx, "admin_users.id")
	if err != nil || len(administrators) == 0 {
		return err
	}
	root := administrators[0]
	if slices.Contains(administrators, 1) {
		root = 1
	}
	_, err = db.Table("admin_users").Where("id", "<>", root).Update(ctx, db.Values{"parent_id": root})

	return err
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
