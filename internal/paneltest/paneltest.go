// Package paneltest starts a panel for the tests of the extensions.
package paneltest

import (
	"cmp"
	"net/url"
	"os"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

const password = "secret-password"

// New starts an application with the extensions installed and returns it with
// an administrator logged in. It uses SQLite in memory unless
// ADMIN_TEST_DATABASE_URL names another database. options may add commands, a
// schedule and migrations, and env environment variables.
func New(t *testing.T, options laravel.Options, env map[string]string, extensions ...admin.Extension) *laraveltest.Client {
	t.Helper()

	options.Packages = []laravel.Package{admin.New().Extend(extensions...)}
	options.Migrations = append([]db.Migration{{Name: "2026_12_16_000000_create_cache_tables", Run: cache.CreateTables}}, options.Migrations...)
	options.Drivers = []db.Driver{sqlite.Driver, postgres.Driver, mysql.Driver}
	client := laraveltest.New(t, options, laraveltest.Env(map[string]string{
		"DATABASE_URL":   cmp.Or(os.Getenv("ADMIN_TEST_DATABASE_URL"), "sqlite::memory:"),
		"SESSION_DRIVER": "memory",
		"CACHE_STORE":    "memory",
		"BCRYPT_ROUNDS":  "4",
	}), laraveltest.Env(env), laraveltest.RefreshDatabase)

	// admin:install gives the role to the accounts that exist before it.
	createUser(t, client, "root")
	client.Command("admin:install").AssertSuccessful()
	LogIn(client, "root")

	return client
}

// Editor returns a browser with an admin logged in who has one permission, for
// the paths.
func Editor(t *testing.T, client *laraveltest.Client, paths string) *laraveltest.Client {
	t.Helper()

	user := createUser(t, client, "editor")
	permission := admin.Permission{Name: "Editor", Slug: "editor", HTTPPath: &paths}
	if err := model.Create(client.Context(), &permission); err != nil {
		t.Fatal(err)
	}
	if err := model.Attach(client.Context(), &user, "permissions", permission.ID); err != nil {
		t.Fatal(err)
	}
	browser := client.NewBrowser()
	LogIn(browser, "editor")

	return browser
}

func createUser(t *testing.T, client *laraveltest.Client, username string) admin.User {
	t.Helper()

	hashed, err := hash.Make(client.Context(), password)
	if err != nil {
		t.Fatal(err)
	}
	user := admin.User{Username: username, Password: hashed, Name: username}
	if err := model.Create(client.Context(), &user); err != nil {
		t.Fatal(err)
	}

	return user
}

// LogIn logs an account of this package in.
func LogIn(client *laraveltest.Client, username string) {
	client.Post("/admin/auth/login", url.Values{"username": {username}, "password": {password}}).AssertRedirect("/admin")
}
