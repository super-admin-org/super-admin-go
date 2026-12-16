package admin_test

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	admin "github.com/super-admin-org/super-admin-go"
)

const (
	rememberCookie = "super_admin_remember"
	afterSession   = 30 * 24 * time.Hour
)

func logInRemembered(client *laraveltest.Client) {
	client.Post("/admin/auth/login", url.Values{
		"username": {"root"}, "password": {"secret-password"}, "remember": {"1"},
	}).AssertRedirect("/admin").AssertCookiePresent(rememberCookie)
}

func TestLoginWithoutRememberMeEndsWithTheSession(t *testing.T) {
	client := newPanel(t, nil)
	createAdmin(t, client, "root")

	logIn(client, "root").AssertRedirect("/admin").AssertCookieMissing(rememberCookie)
	client.Travel(afterSession)

	client.Get("/admin").AssertRedirect("/admin/auth/login")
}

func TestRememberMeOutlivesTheSession(t *testing.T) {
	client := newPanel(t, nil)
	createAdministrator(t, client)
	logInRemembered(client)

	client.Travel(afterSession)

	client.Get("/admin").AssertOK().AssertSee("Root Admin")
	client.Travel(afterSession)
	client.Get("/admin/auth/login").AssertRedirect("/admin")
}

func TestLogoutEndsRememberMeOnEveryDevice(t *testing.T) {
	client := newPanel(t, nil)
	createAdmin(t, client, "root")
	logInRemembered(client)
	phone := client.NewBrowser()
	logInRemembered(phone)

	client.Post("/admin/auth/logout", nil).AssertRedirect("/admin/auth/login").AssertCookieExpired(rememberCookie)
	client.Travel(afterSession)

	client.Get("/admin").AssertRedirect("/admin/auth/login")
	phone.Get("/admin").AssertRedirect("/admin/auth/login").AssertCookieExpired(rememberCookie)
}

func TestANewPasswordEndsSessionsAndRememberMe(t *testing.T) {
	client := newPanel(t, nil)
	createAdministrator(t, client)
	logInRemembered(client)
	client.Get("/admin").AssertOK()

	client.Command("admin:reset-password",
		laraveltest.Answer("Username", "root"),
		laraveltest.Answer("Password", "another-password"),
		laraveltest.Answer("Repeat the password", "another-password"),
	).AssertSuccessful()

	client.Get("/admin").AssertRedirect("/admin/auth/login")
}

func TestAForgedRememberCookieIsRefused(t *testing.T) {
	client := newPanel(t, nil)
	createAdmin(t, client, "root")
	logInRemembered(client.NewBrowser())

	for _, value := range []string{
		"nonsense",
		`{"id":"1","token":"","fingerprint":""}`,
		`{"id":"1","token":"guess","fingerprint":"guess"}`,
		`{"id":"99","token":"guess","fingerprint":"guess"}`,
	} {
		client.NewBrowser().WithCookie(rememberCookie, value).Get("/admin").AssertRedirect("/admin/auth/login")
	}
}

func TestLoginIsThrottledPerAccountAndAddress(t *testing.T) {
	client := newPanel(t, nil)
	createAdmin(t, client, "root")
	createAdmin(t, client, "other")
	wrong := url.Values{"username": {"root"}, "password": {"wrong"}}

	for range 5 {
		client.From("/admin/auth/login").Post("/admin/auth/login", wrong).AssertSee("These credentials do not match")
	}
	client.From("/admin/auth/login").Post("/admin/auth/login", wrong).AssertSee("Too many login attempts")
	logIn(client, "root").AssertSessionMissing("_super_admin.id")

	logIn(client.NewBrowser(), "other").AssertRedirect("/admin")
	logIn(client.NewBrowser().WithIP("203.0.113.9"), "root").AssertRedirect("/admin")

	client.Travel(time.Minute)
	logIn(client, "root").AssertRedirect("/admin")
}

func TestInstallSeedsTheAccountRolePermissionsAndMenu(t *testing.T) {
	client := newPanel(t, nil)

	client.Command("admin:install").AssertSuccessful().AssertErrorOutputContains("admin / admin")
	client.Command("admin:install").AssertSuccessful().AssertErrorOutputContains("already exist")

	client.AssertDatabaseCount("admin_users", 1).
		AssertDatabaseCount("admin_roles", 1).
		AssertDatabaseCount("admin_permissions", 5).
		AssertDatabaseCount("admin_role_users", 1).
		AssertDatabaseCount("admin_role_permissions", 1).
		AssertDatabaseCount("admin_menu", 10).
		AssertDatabaseCount("admin_role_menu", 1)

	user, err := model.Query[admin.User]().With("roles.permissions").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(user.Roles) != 1 || user.Roles[0].Slug != "administrator" {
		t.Fatalf("roles = %+v", user.Roles)
	}
	if got := user.Roles[0].Permissions; len(got) != 1 || got[0].Slug != "*" {
		t.Errorf("permissions = %+v", got)
	}
}

func TestInstallGivesTheNewRoleToExistingAccounts(t *testing.T) {
	client := newPanel(t, nil)
	user := createAdmin(t, client, "root")

	client.Command("admin:install").AssertSuccessful()

	role, err := model.Query[admin.Role]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseCount("admin_users", 1).
		AssertDatabaseHas("admin_role_users", db.Values{"user_id": user.ID, "role_id": role.ID})
}

func TestCreateUserAsksAgainUntilTheAnswersAreValid(t *testing.T) {
	client := newPanel(t, nil)
	client.Command("admin:install").AssertSuccessful()

	client.Command("admin:create-user",
		laraveltest.Answer("Username", "admin"),
		laraveltest.Answer("Username", "editor"),
		laraveltest.Answer("Password", "first-try"),
		laraveltest.Answer("Repeat the password", "a-typo"),
		laraveltest.Answer("Password", "secret-password"),
		laraveltest.Answer("Repeat the password", "secret-password"),
		laraveltest.Answer("Name to display", "Ed Itor"),
		laraveltest.Answer("Roles", "Administrator"),
	).AssertSuccessful().
		AssertErrorOutputContains("already taken").
		AssertErrorOutputContains("don't match").
		AssertErrorOutputContains("Created the admin account editor.")

	user, err := model.Query[admin.User]().WhereEq("username", "editor").With("roles").First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	if user.Name != "Ed Itor" || len(user.Roles) != 1 || !hash.Check("secret-password", user.Password) {
		t.Errorf("user = %+v", user)
	}
	logIn(client, "editor").AssertRedirect("/admin")
}

func TestResetPasswordAsksAgainForAnUnknownAccount(t *testing.T) {
	client := newPanel(t, nil)
	createAdmin(t, client, "root")

	client.Command("admin:reset-password",
		laraveltest.Answer("Username", "nobody"),
		laraveltest.Answer("Username", "root"),
		laraveltest.Answer("Password", "another-password"),
		laraveltest.Answer("Repeat the password", "another-password"),
	).AssertSuccessful().AssertErrorOutputContains("There is no admin account")

	client.Post("/admin/auth/login", url.Values{"username": {"root"}, "password": {"another-password"}}).AssertRedirect("/admin")
}
