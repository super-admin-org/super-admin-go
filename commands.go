package admin

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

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
		if err := seedPermissions(ctx, out); err != nil {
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
		if created == 0 {
			out.Info("The menu already has items.")

			return nil
		}
		out.Successf("Created %d menu items.", created)

		return nil
	})
}

// seedPermissions creates the permissions the PHP edition starts with.
func seedPermissions(ctx context.Context, out *console.Console) error {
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
type CreateUserCommand struct{}

// Name returns the command's name.
func (*CreateUserCommand) Name() string { return "admin:create-user" }

// Description returns the command's summary.
func (*CreateUserCommand) Description() string { return "Create an admin account" }

// Run asks for the account's details and creates it with its roles.
func (*CreateUserCommand) Run(ctx context.Context, out *console.Console) error {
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
		user := User{Username: username, Password: password, Name: name}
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
