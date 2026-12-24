package admin

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/str"
)

// Tables holds the rows of the panel's menu, roles and permissions, and of its
// accounts when Users isn't nil, as admin:export-seed writes them.
// RestoreTables puts them back.
type Tables struct {
	Permissions []Permission
	Roles       []Role
	Menu        []Menu
	// RolePermissions pairs a role's ID with a permission's ID.
	RolePermissions [][2]int64
	// RoleMenu pairs a role's ID with a menu item's ID.
	RoleMenu [][2]int64

	// Users are the admin accounts. When it is nil, RestoreTables leaves the
	// accounts as they are.
	Users []User
	// RoleUsers pairs a role's ID with an account's ID.
	RoleUsers [][2]int64
	// UserPermissions pairs an account's ID with a permission's ID.
	UserPermissions [][2]int64
}

// RestoreTables replaces the rows of the panel's menu, roles and permissions,
// and of its accounts when t.Users isn't nil, with t's, in one transaction.
// The rows keep their IDs. When t has no accounts, the accounts lose the roles
// and permissions that t doesn't have.
func RestoreTables(ctx context.Context, t Tables) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		tables := []string{"admin_role_permissions", "admin_role_menu", "admin_menu", "admin_roles", "admin_permissions"}
		if t.Users != nil {
			tables = append(tables, "admin_role_users", "admin_user_permissions", "admin_users")
		}
		for _, table := range tables {
			if _, err := db.Table(table).Delete(ctx); err != nil {
				return err
			}
		}

		if err := createAll(ctx, t.Permissions); err != nil {
			return err
		}
		if err := createAll(ctx, t.Roles); err != nil {
			return err
		}
		menu := slices.Clone(t.Menu)
		for i := range menu {
			menu[i].Roles = nil
		}
		if err := createAll(ctx, menu); err != nil {
			return err
		}
		pivots := []struct {
			table, first, second string
			pairs                [][2]int64
		}{
			{"admin_role_permissions", "role_id", "permission_id", t.RolePermissions},
			{"admin_role_menu", "role_id", "menu_id", t.RoleMenu},
		}
		if t.Users != nil {
			users := slices.Clone(t.Users)
			for i := range users {
				users[i].Roles, users[i].Permissions, users[i].Parent = nil, nil, nil
			}
			if err := createAll(ctx, users); err != nil {
				return err
			}
			pivots = append(pivots,
				struct {
					table, first, second string
					pairs                [][2]int64
				}{"admin_role_users", "role_id", "user_id", t.RoleUsers},
				struct {
					table, first, second string
					pairs                [][2]int64
				}{"admin_user_permissions", "user_id", "permission_id", t.UserPermissions},
			)
		}
		now := time.Now().UTC()
		for _, pivot := range pivots {
			rows := make([]db.Values, len(pivot.pairs))
			for i, pair := range pivot.pairs {
				rows[i] = db.Values{pivot.first: pair[0], pivot.second: pair[1], "created_at": now, "updated_at": now}
			}
			if len(rows) > 0 {
				if err := db.Table(pivot.table).Insert(ctx, rows...); err != nil {
					return err
				}
			}
		}

		if t.Users == nil {
			roles := make([]any, len(t.Roles))
			for i, role := range t.Roles {
				roles[i] = role.ID
			}
			permissions := make([]any, len(t.Permissions))
			for i, permission := range t.Permissions {
				permissions[i] = permission.ID
			}
			for table, kept := range map[[2]string][]any{
				{"admin_role_users", "role_id"}:             roles,
				{"admin_user_permissions", "permission_id"}: permissions,
			} {
				query := db.Table(table[0])
				if len(kept) > 0 {
					query = query.WhereNotIn(table[1], kept)
				}
				if _, err := query.Delete(ctx); err != nil {
					return err
				}
			}
		}

		// PostgreSQL counts IDs apart from the rows: the next one follows them.
		if db.From(ctx).Dialect() == db.Postgres {
			for _, table := range []string{"admin_permissions", "admin_roles", "admin_menu", "admin_users"} {
				if table == "admin_users" && t.Users == nil {
					continue
				}
				statement := "select setval(pg_get_serial_sequence('" + table + "', 'id'), coalesce(max(id), 0) + 1, false) from " + table
				if _, err := db.Exec(ctx, statement); err != nil {
					return err
				}
			}
		}

		return nil
	})
}

func createAll[T any](ctx context.Context, rows []T) error {
	if len(rows) == 0 {
		return nil
	}

	return model.CreateMany(ctx, rows)
}

// ExportSeedCommand writes the panel's menu, roles and permissions to a seeder
// of the application, so another database can get the same.
type ExportSeedCommand struct {
	base  string
	dir   string
	users bool
}

// Name returns the command's name.
func (*ExportSeedCommand) Name() string { return "admin:export-seed" }

// Description returns the command's summary.
func (*ExportSeedCommand) Description() string {
	return "Write the panel's menu, roles and permissions to a seeder"
}

// Arguments returns the command's arguments.
func (*ExportSeedCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "NAME", Description: "The seeder's Go name; AdminTables by default"}}
}

// Flags adds the command's options.
func (c *ExportSeedCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.dir, "dir", "database/seeders", "The `folder` of the seeders, below the application's")
	flags.BoolVar(&c.users, "users", false, "Write the admin accounts too, with their password hashes")
}

// Run writes the seeder, in place of the one it wrote before.
func (c *ExportSeedCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}
	name := "AdminTables"
	if len(out.Args) > 0 {
		name = strings.TrimSpace(out.Args[0])
	}
	if !typeNamePattern.MatchString(name) {
		return fmt.Errorf("%q isn't an exported Go name, such as AdminTables", name)
	}
	g := generator{Base: c.base}
	if _, err := g.Module(); err != nil {
		return err
	}

	var t Tables
	var err error
	if t.Permissions, err = model.Query[Permission]().OrderBy("id").Get(ctx); err != nil {
		return err
	}
	if t.Roles, err = model.Query[Role]().OrderBy("id").Get(ctx); err != nil {
		return err
	}
	if t.Menu, err = model.Query[Menu]().OrderBy("id").Get(ctx); err != nil {
		return err
	}
	if t.RolePermissions, err = pivotPairs(ctx, "admin_role_permissions", "role_id", "permission_id"); err != nil {
		return err
	}
	if t.RoleMenu, err = pivotPairs(ctx, "admin_role_menu", "role_id", "menu_id"); err != nil {
		return err
	}
	if c.users {
		if t.Users, err = model.Query[User]().OrderBy("id").Get(ctx); err != nil {
			return err
		}
		if t.RoleUsers, err = pivotPairs(ctx, "admin_role_users", "role_id", "user_id"); err != nil {
			return err
		}
		if t.UserPermissions, err = pivotPairs(ctx, "admin_user_permissions", "user_id", "permission_id"); err != nil {
			return err
		}
	}

	rel := strings.Trim(c.dir, "/") + "/" + str.Snake(name) + ".go"
	if err := g.Write(rel, seedSource(g.PackageName(c.dir, "seeders"), name, t, c.users)); err != nil {
		return err
	}
	out.Successf("The panel's tables were written to %s.", rel)
	if c.users {
		out.Warn("The seeder holds the accounts' password hashes. Keep it out of public repositories.")
	}
	out.Infof("Add seeders.%s to your seeders, then run db:seed %s. It replaces what the tables hold.", name, str.Kebab(name))

	return nil
}

// pivotPairs returns the pairs of IDs in a pivot table.
func pivotPairs(ctx context.Context, table, first, second string) ([][2]int64, error) {
	type pair struct {
		First  int64 `db:"first"`
		Second int64 `db:"second"`
	}
	rows, err := db.Table(table).Select(first+" as first", second+" as second").OrderBy(first).OrderBy(second).Get[pair](ctx)
	if err != nil {
		return nil, err
	}
	result := make([][2]int64, len(rows))
	for i, row := range rows {
		result[i] = [2]int64{row.First, row.Second}
	}

	return result, nil
}

// seedSource returns the Go source of a seeder that restores t.
func seedSource(pkg, name string, t Tables, users bool) string {
	var b strings.Builder
	text := func(field string, value *string) {
		if value != nil {
			fmt.Fprintf(&b, ", %s: new(%s)", field, strconv.Quote(*value))
		}
	}
	pairList := func(field string, list [][2]int64) {
		fmt.Fprintf(&b, "\t%s: [][2]int64{", field)
		for i, pair := range list {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "{%d, %d}", pair[0], pair[1])
		}
		b.WriteString("},\n")
	}

	b.WriteString("\tPermissions: []admin.Permission{\n")
	for _, p := range t.Permissions {
		fmt.Fprintf(&b, "\t\t{ID: %d, Name: %q, Slug: %q", p.ID, p.Name, p.Slug)
		text("HTTPMethod", p.HTTPMethod)
		text("HTTPPath", p.HTTPPath)
		b.WriteString("},\n")
	}
	b.WriteString("\t},\n\tRoles: []admin.Role{\n")
	for _, r := range t.Roles {
		fmt.Fprintf(&b, "\t\t{ID: %d, Name: %q, Slug: %q", r.ID, r.Name, r.Slug)
		if r.Level != 0 {
			fmt.Fprintf(&b, ", Level: %d", r.Level)
		}
		b.WriteString("},\n")
	}
	b.WriteString("\t},\n\tMenu: []admin.Menu{\n")
	for _, m := range t.Menu {
		fmt.Fprintf(&b, "\t\t{ID: %d, ParentID: %d, Order: %d, Title: %q, Icon: %q", m.ID, m.ParentID, m.Order, m.Title, m.Icon)
		text("URI", m.URI)
		text("Permission", m.Permission)
		if m.Hidden {
			b.WriteString(", Hidden: true")
		}
		b.WriteString("},\n")
	}
	b.WriteString("\t},\n")
	pairList("RolePermissions", t.RolePermissions)
	pairList("RoleMenu", t.RoleMenu)
	if users {
		b.WriteString("\tUsers: []admin.User{\n")
		for _, u := range t.Users {
			fmt.Fprintf(&b, "\t\t{ID: %d, Username: %q, Password: %q, Name: %q", u.ID, u.Username, u.Password, u.Name)
			text("Avatar", u.Avatar)
			if u.ParentID != nil {
				fmt.Fprintf(&b, ", ParentID: new(int64(%d))", *u.ParentID)
			}
			for _, own := range []struct {
				field string
				value *bool
			}{{"InheritPermissions", u.InheritPermissions}, {"InheritRows", u.InheritRows}, {"LimitUsers", u.LimitUsers}} {
				if own.value != nil {
					fmt.Fprintf(&b, ", %s: new(%t)", own.field, *own.value)
				}
			}
			b.WriteString("},\n")
		}
		b.WriteString("\t},\n")
		pairList("RoleUsers", t.RoleUsers)
		pairList("UserPermissions", t.UserPermissions)
	}

	accounts := "It leaves the admin accounts as they are."
	if users {
		accounts = "It replaces the admin accounts too, without their two-factor login."
	}

	return fmt.Sprintf(`// Code generated by admin:export-seed. Run the command again to replace it.

package %[1]s

import (
	"context"

	laravel "go.laravel.com"

	admin "github.com/super-admin-org/super-admin-go"
)

// %[2]s puts back the panel's menu, roles and permissions as
// admin:export-seed found them, in place of what the tables hold. %[3]s
// Run it with db:seed %[4]s.
var %[2]s = laravel.Seeder{Name: %[4]q, Run: func(ctx context.Context) error {
	return admin.RestoreTables(ctx, %[5]s)
}}

var %[5]s = admin.Tables{
%[6]s}
`, pkg, name, accounts, str.Kebab(name), str.Camel(name)+"Rows", b.String())
}

// AdminCommand lists the panel's commands.
type AdminCommand struct{}

// Name returns the command's name.
func (*AdminCommand) Name() string { return "admin" }

// Description returns the command's summary.
func (*AdminCommand) Description() string { return "List the commands of the admin panel" }

// Run prints the version and the commands.
func (*AdminCommand) Run(_ context.Context, out *console.Console) error {
	out.Linef("Super Admin for Laravel Go %s", Version)
	out.NewLine()
	var rows [][]string
	for _, command := range adminCommands(nil) {
		rows = append(rows, []string{command.Name(), command.Description()})
	}
	out.Table([]string{"Command", "What it does"}, rows)

	return nil
}

// adminCommands returns the panel's commands, for a or for listing.
func adminCommands(a *Admin) []laravel.Command {
	base := ""
	if a != nil {
		base = a.basePath
	}

	return []laravel.Command{
		&AdminCommand{},
		&InstallCommand{admin: a}, &CreateUserCommand{admin: a}, &ResetPasswordCommand{},
		&MenuCommand{admin: a}, &PermissionsCommand{admin: a}, &ImportCommand{admin: a},
		&TemplateCommand{admin: a}, &TwoFactorCommand{admin: a},
		&HierarchyCommand{admin: a}, &HistoryCommand{admin: a}, &ManualCommand{admin: a}, &RedactLogCommand{admin: a},
		&MakeCommand{base: base}, &ActionCommand{base: base}, &FormCommand{base: base},
		&ExtendCommand{base: base}, &ExportSeedCommand{base: base},
	}
}

// PermissionsCommand adds permissions for the panel's resources and pages.
type PermissionsCommand struct {
	admin *Admin
	only  string
}

// Name returns the command's name.
func (*PermissionsCommand) Name() string { return "admin:permissions" }

// Description returns the command's summary.
func (*PermissionsCommand) Description() string {
	return "Add permissions for the resources and pages: list, view, create, edit and delete"
}

// Flags adds the command's options.
func (c *PermissionsCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.only, "resources", "", "Only the resources and pages with these `slugs`, separated by commas")
}

// Run adds the permissions that don't exist yet.
func (c *PermissionsCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}
	var only []string
	for slug := range strings.SplitSeq(c.only, ",") {
		if slug = strings.Trim(strings.TrimSpace(slug), "/"); slug != "" {
			only = append(only, slug)
		}
	}
	var wanted []Permission
	for _, res := range c.admin.resources {
		if len(only) > 0 && !slices.Contains(only, res.Slug()) {
			continue
		}
		wanted = append(wanted, resourcePermissions(res)...)
	}
	for _, slug := range only {
		if !slices.ContainsFunc(c.admin.resources, func(res Resource) bool { return res.Slug() == slug }) {
			return fmt.Errorf("the panel has no resource or page %q", slug)
		}
	}
	if len(wanted) == 0 {
		out.Info("The panel has no resources or pages.")

		return nil
	}

	created := 0
	err := db.Transaction(ctx, func(ctx context.Context) error {
		for _, permission := range wanted {
			exists, err := model.Query[Permission]().WhereEq("slug", permission.Slug).Exists(ctx)
			if err != nil {
				return err
			}
			if exists {
				out.Infof("%s exists already.", permission.Slug)

				continue
			}
			if err := model.Create(ctx, &permission); err != nil {
				return err
			}
			out.Successf("%s added.", permission.Slug)
			created++
		}

		return nil
	})
	if err != nil {
		return err
	}
	if created > 0 {
		out.Infof("Added %d permissions. Give them to roles on the Roles page.", created)
	}

	return nil
}

// resourcePermissions returns the permissions of a resource or a page.
func resourcePermissions(res Resource) []Permission {
	path := "/" + res.Slug()
	if _, ok := res.(modelResource); !ok {
		return []Permission{{Name: res.Title(), Slug: res.Slug(), HTTPMethod: ptr(""), HTTPPath: ptr(path + "\r\n" + path + "/*")}}
	}
	permissions := []Permission{
		{Name: res.Title() + ": list", Slug: res.Slug() + ".list", HTTPMethod: ptr("GET"), HTTPPath: ptr(path)},
		{Name: res.Title() + ": view", Slug: res.Slug() + ".view", HTTPMethod: ptr("GET"), HTTPPath: ptr(path + "/*")},
		{Name: res.Title() + ": create", Slug: res.Slug() + ".create", HTTPMethod: ptr("POST"), HTTPPath: ptr(path)},
		{Name: res.Title() + ": edit", Slug: res.Slug() + ".edit", HTTPMethod: ptr("PUT,PATCH"), HTTPPath: ptr(path + "\r\n" + path + "/*")},
		{Name: res.Title() + ": delete", Slug: res.Slug() + ".delete", HTTPMethod: ptr("DELETE"), HTTPPath: ptr(path + "/*")},
	}
	if res, ok := res.(interface{ hasActions() bool }); ok && res.hasActions() {
		permissions = append(permissions, Permission{Name: res.(Resource).Title() + ": actions", Slug: res.(Resource).Slug() + ".actions", HTTPMethod: ptr("POST"), HTTPPath: ptr(path + "/actions/*")})
	}

	return permissions
}
