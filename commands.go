package admin

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"unicode/utf8"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

const administratorSlug = "administrator"

// InstallCommand creates the first admin account, the Administrator role, the
// default permissions, and the default menu.
type InstallCommand struct {
	admin *Admin
}

// Name returns the command's name.
func (*InstallCommand) Name() string { return "admin:install" }

// Description returns the command's summary.
func (*InstallCommand) Description() string {
	return "Create the first admin account (admin / admin), role, permissions and menu"
}

// Run seeds what is missing. Running it again changes nothing.
func (c *InstallCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := c.admin.seedPermissions(ctx, out); err != nil {
			return err
		}
		if err := seedRole(ctx, out); err != nil {
			return err
		}
		if err := seedUser(ctx, out); err != nil {
			return err
		}

		created, err := c.admin.seedMenu(ctx)
		if err != nil {
			return err
		}
		if len(created) == 0 {
			out.Info("The menu already has items.")

			return nil
		}
		out.Successf("Created %d menu items.", len(created))

		return nil
	})
}

// seedPermissions creates the permissions the PHP edition starts with, and
// those of the extensions.
func (a *Admin) seedPermissions(ctx context.Context, out *console.Console) error {
	count, err := model.Query[Permission]().Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		out.Info("The permissions already exist.")

		return nil
	}

	permissions := []Permission{
		{Name: "All permission", Slug: "*", HTTPMethod: ptr(""), HTTPPath: ptr("*")},
		{Name: "Dashboard", Slug: "dashboard", HTTPMethod: ptr("GET"), HTTPPath: ptr("/")},
		{Name: "Login", Slug: "auth.login", HTTPMethod: ptr(""), HTTPPath: ptr("/auth/login\r\n/auth/logout")},
		{Name: "User setting", Slug: "auth.setting", HTTPMethod: ptr("GET,PUT"), HTTPPath: ptr("/auth/setting")},
		{Name: "Auth management", Slug: "auth.management", HTTPMethod: ptr(""), HTTPPath: ptr("/auth/roles\r\n/auth/permissions\r\n/auth/menu\r\n/auth/logs\r\n/auth/templates")},
	}
	for _, e := range a.installed {
		permissions = append(permissions, e.permissions...)
	}
	if err := model.CreateMany(ctx, permissions); err != nil {
		return err
	}
	out.Successf("Created %d permissions.", len(permissions))

	return nil
}

// seedRole creates the Administrator role when there are no roles. Accounts
// that exist by then had full access without one, so they get the role.
func seedRole(ctx context.Context, out *console.Console) error {
	count, err := model.Query[Role]().Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		out.Info("The roles already exist.")

		return nil
	}

	role := Role{Name: "Administrator", Slug: administratorSlug}
	if err := model.Create(ctx, &role); err != nil {
		return err
	}
	all, err := model.Query[Permission]().WhereEq("slug", "*").First(ctx)
	if err == nil {
		err = model.Attach(ctx, &role, "permissions", all.ID)
	}
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	out.Success("Created the Administrator role.")

	users, err := model.Query[User]().Get(ctx)
	if err != nil {
		return err
	}
	for _, user := range users {
		if err := model.Attach(ctx, &user, "roles", role.ID); err != nil {
			return err
		}
		out.Infof("Gave the Administrator role to %s.", user.Username)
	}

	return nil
}

func seedUser(ctx context.Context, out *console.Console) error {
	count, err := model.Query[User]().Count(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		out.Info("An admin account already exists.")

		return nil
	}

	password, err := hash.Make(ctx, "admin")
	if err != nil {
		return err
	}
	user := User{Username: "admin", Password: password, Name: "Administrator"}
	if err := model.Create(ctx, &user); err != nil {
		return err
	}
	// A new panel starts with the user hierarchy on. One that has accounts
	// keeps working as it did.
	if err := saveSetting(ctx, hierarchySwitches[0].key(), "1"); err != nil {
		return err
	}
	role, err := model.Query[Role]().WhereEq("slug", administratorSlug).First(ctx)
	if err == nil {
		err = model.Attach(ctx, &user, "roles", role.ID)
	}
	if err != nil && !db.IsNotFound(err) {
		return err
	}
	out.Success("Created the admin account: admin / admin. Change its password under User setting.")

	return nil
}

// CreateUserCommand asks for a new admin account's details and creates it.
type CreateUserCommand struct {
	admin *Admin
}

// Name returns the command's name.
func (*CreateUserCommand) Name() string { return "admin:create-user" }

// Description returns the command's summary.
func (*CreateUserCommand) Description() string { return "Create an admin account" }

// Run asks for the account's details and creates it with its roles.
func (c *CreateUserCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	username, err := askForNewUsername(ctx, out)
	if err != nil {
		return err
	}
	password, err := askForPassword(ctx, out)
	if err != nil {
		return err
	}
	name, err := out.Ask(ctx, "Name to display", console.Default(username), console.Validate(atMost(255)))
	if err != nil {
		return err
	}

	roles, err := model.Query[Role]().OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	var roleIDs []int64
	if len(roles) > 0 {
		items := make([]console.Item[int64], len(roles))
		for i, role := range roles {
			items[i] = console.Item[int64]{Value: role.ID, Label: role.Name}
		}
		if roleIDs, err = out.MultiSelect(ctx, "Roles", items, console.Required()); err != nil {
			return err
		}
	}

	err = db.Transaction(ctx, func(ctx context.Context) error {
		// The account goes below the one at the top of the user hierarchy.
		parent, err := c.admin.rootAccount(ctx)
		if err != nil {
			return err
		}
		user := User{Username: username, Password: password, Name: name, ParentID: parent}
		if err := model.Create(ctx, &user); err != nil {
			return err
		}
		if len(roleIDs) == 0 {
			return nil
		}

		return model.Attach(ctx, &user, "roles", roleIDs...)
	})
	if err != nil {
		return err
	}
	out.Successf("Created the admin account %s.", username)

	return nil
}

// ResetPasswordCommand sets a new password for an admin account.
type ResetPasswordCommand struct{}

// Name returns the command's name.
func (*ResetPasswordCommand) Name() string { return "admin:reset-password" }

// Description returns the command's summary.
func (*ResetPasswordCommand) Description() string {
	return "Set a new password for an admin account"
}

// Run asks for the account and its new password. The account's sessions and
// remember cookies stop working, because they are tied to the old password.
func (*ResetPasswordCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	var user User
	for {
		username, err := out.Ask(ctx, "Username", console.Required())
		if err != nil {
			return err
		}
		user, err = model.Query[User]().WhereEq("username", username).First(ctx)
		if err == nil {
			break
		}
		if !db.IsNotFound(err) {
			return err
		}
		out.Errorf("There is no admin account %q.", username)
	}

	password, err := askForPassword(ctx, out)
	if err != nil {
		return err
	}
	if err := model.Update(ctx, &user, db.Values{"password": password}); err != nil {
		return err
	}
	out.Successf("Changed the password of %s.", user.Username)

	return nil
}

// MenuCommand adds the pages that the menu lacks.
type MenuCommand struct {
	admin  *Admin
	dryRun bool
}

// Name returns the command's name.
func (*MenuCommand) Name() string { return "admin:menu" }

// Description returns the command's summary.
func (*MenuCommand) Description() string {
	return "Add the resources and pages that are missing from the menu"
}

// Flags adds the command's options.
func (c *MenuCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.dryRun, "dry-run", false, "Show the items it would add, and add none")
}

// errDryRun rolls back the transaction of a dry run.
var errDryRun = errors.New("dry run")

// Run adds the missing items at the end and leaves the others as they are.
func (c *MenuCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	var created []string
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := menuRows(ctx)
		if err != nil {
			return err
		}
		if created, err = c.admin.fillMenu(ctx, rows, true); err == nil && c.dryRun {
			err = errDryRun
		}

		return err
	})
	if err != nil && !errors.Is(err, errDryRun) {
		return err
	}
	if len(created) == 0 {
		out.Info("The menu already links to every page.")

		return nil
	}
	if c.dryRun {
		out.Infof("It would add to the menu: %s.", strings.Join(created, ", "))

		return nil
	}
	out.Successf("Added to the menu: %s.", strings.Join(created, ", "))

	return nil
}

// ImportCommand adds the menu items and permissions of the extensions.
type ImportCommand struct {
	admin *Admin
}

// Name returns the command's name.
func (*ImportCommand) Name() string { return "admin:import" }

// Description returns the command's summary.
func (*ImportCommand) Description() string {
	return "Add the menu items and permissions of the extensions, or of one"
}

// Arguments returns the command's arguments.
func (*ImportCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "extension", Description: "The extension to import"}}
}

// Run adds what is missing. Running it again changes nothing.
func (c *ImportCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	extensions := c.admin.installed
	if len(out.Args) > 0 {
		e := c.admin.findExtension(out.Args[0])
		if e == nil {
			return fmt.Errorf("there is no extension %q: add it with Extend in bootstrap/app.go first", out.Args[0])
		}
		extensions = []*Registrar{e}
	}
	if len(extensions) == 0 {
		out.Info("The panel has no extensions. Add one with Extend in bootstrap/app.go.")

		return nil
	}
	for _, e := range extensions {
		items, permissions, err := e.load(ctx)
		if err != nil {
			return err
		}
		if items+permissions == 0 {
			out.Infof("%s: %s", e.title, imported(items, permissions))
		} else {
			out.Successf("%s: %s", e.title, imported(items, permissions))
		}
	}

	return nil
}

// TemplateCommand lists the panel's templates and switches between them.
type TemplateCommand struct {
	admin *Admin
	reset bool
}

// Name returns the command's name.
func (*TemplateCommand) Name() string { return "admin:template" }

// Description returns the command's summary.
func (*TemplateCommand) Description() string { return "List the panel's templates, or switch to one" }

// Arguments returns the command's arguments.
func (*TemplateCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "name", Description: "The template to switch to"}}
}

// Flags adds the command's options.
func (c *TemplateCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.reset, "reset", false, "Return to the template of ADMIN_TEMPLATE")
}

// Run lists the templates when it gets no name.
func (c *TemplateCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	a := c.admin
	if c.reset {
		if err := saveSetting(ctx, templateSetting, ""); err != nil {
			return err
		}
		out.Successf("Template reset to %s.", a.cfg.Template)

		return nil
	}
	if len(out.Args) > 0 {
		chosen := a.findTemplate(out.Args[0])
		if chosen == nil {
			return fmt.Errorf("there is no template %q: run `laravel admin:template` for the list", out.Args[0])
		}
		if err := saveSetting(ctx, templateSetting, chosen.Name); err != nil {
			return err
		}
		out.Successf("Template switched to %s.", chosen.Name)

		return nil
	}

	active := a.template(ctx)
	var rows [][]string
	for _, t := range a.allTemplates() {
		status := ""
		if t == active {
			status = "active"
		}
		rows = append(rows, []string{t.Name, t.Label, t.Framework, status})
	}

	out.Table([]string{"Name", "Label", "Framework", "Status"}, rows)

	return nil
}

// TwoFactorCommand shows and changes who needs a code to log in.
type TwoFactorCommand struct {
	admin   *Admin
	mode    string
	reset   bool
	disable string
}

// Name returns the command's name.
func (*TwoFactorCommand) Name() string { return "admin:two-factor" }

// Description returns the command's summary.
func (*TwoFactorCommand) Description() string {
	return "Show two-factor login, change its mode, or reset an account that lost its phone"
}

// Flags adds the command's options.
func (c *TwoFactorCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.mode, "mode", "", "Set the mode: off, optional, or required")
	flags.BoolVar(&c.reset, "reset", false, "Return to the mode of ADMIN_TWO_FACTOR")
	flags.StringVar(&c.disable, "disable", "", "Turn two-factor login off for the account with this username")
}

// Run shows the mode and the accounts unless an option changes something.
func (c *TwoFactorCommand) Run(ctx context.Context, out *console.Console) error {
	if err := requireTables(ctx); err != nil {
		return err
	}

	switch {
	case c.disable != "":
		user, err := model.Query[User]().WhereEq("username", c.disable).First(ctx)
		if db.IsNotFound(err) {
			return fmt.Errorf("there is no admin account %q", c.disable)
		}
		if err != nil {
			return err
		}
		if err := model.Update(ctx, &user, withoutTwoFactor()); err != nil {
			return err
		}
		out.Successf("Turned two-factor login off for %s.", user.Username)

		return nil
	case c.reset:
		c.mode = ""
	case c.mode == "":
		return c.status(ctx, out)
	case !twoFactorChoice.has(c.mode):
		return fmt.Errorf("the mode is %s, not %q", strings.Join(twoFactorChoice.values(), ", "), c.mode)
	}
	if err := saveSetting(ctx, twoFactorSetting, c.mode); err != nil {
		return err
	}
	out.Successf("Two-factor login is now %s.", cmp.Or(c.mode, c.admin.cfg.TwoFactor))

	return nil
}

func (c *TwoFactorCommand) status(ctx context.Context, out *console.Console) error {
	mode, err := c.admin.twoFactorMode(ctx)
	if err != nil {
		return err
	}
	out.Infof("Two-factor login is %s.", mode)

	users, err := model.Query[User]().OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	rows := make([][]string, len(users))
	for i, user := range users {
		status := "off"
		if user.ProtectedByTwoFactor() {
			status = "on"
		}
		rows[i] = []string{user.Username, user.Name, status}
	}

	out.Table([]string{"Username", "Name", "Two-factor"}, rows)

	return nil
}

func askForNewUsername(ctx context.Context, out *console.Console) (string, error) {
	for {
		username, err := out.Ask(ctx, "Username", console.Required(), console.Validate(atMost(190)))
		if err != nil {
			return "", err
		}
		taken, err := model.Query[User]().WhereEq("username", username).Count(ctx)
		if err != nil {
			return "", err
		}
		if taken == 0 {
			return username, nil
		}
		out.Errorf("The username %q is already taken.", username)
	}
}

// askForPassword asks twice until both answers match, and returns the hash.
func askForPassword(ctx context.Context, out *console.Console) (string, error) {
	for {
		password, err := out.Secret(ctx, "Password", console.Required(), console.Validate(func(password string) error {
			if len(password) > hash.MaxBytes {
				//lint:ignore ST1005 The console shows it as a sentence.
				return fmt.Errorf("Use at most %d bytes.", hash.MaxBytes)
			}

			return nil
		}))
		if err != nil {
			return "", err
		}
		confirmation, err := out.Secret(ctx, "Repeat the password")
		if err != nil {
			return "", err
		}
		if password == confirmation {
			return hash.Make(ctx, password)
		}
		out.Error("The passwords don't match.")
	}
}

func atMost(characters int) func(string) error {
	return func(answer string) error {
		if utf8.RuneCountInString(answer) > characters {
			//lint:ignore ST1005 The console shows it as a sentence.
			return fmt.Errorf("Use at most %d characters.", characters)
		}

		return nil
	}
}

func requireTables(ctx context.Context) error {
	exists, err := schema.HasTable(ctx, "admin_users")
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("the admin tables are missing: run `laravel migrate` first")
	}

	return nil
}

func ptr[T any](v T) *T { return &v }
