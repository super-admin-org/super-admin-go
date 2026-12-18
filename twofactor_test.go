package admin_test

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	admin "github.com/super-admin-org/super-admin-go"
)

const (
	twoFactorPath = "/admin/auth/two-factor"
	challengePath = "/admin/auth/two-factor/challenge"
)

// codeOf is what an authenticator app shows now for a key.
func codeOf(t *testing.T, client *laraveltest.Client, key string) string {
	t.Helper()

	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ReplaceAll(key, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha1.New, secret)
	binary.Write(mac, binary.BigEndian, date.Now(client.Context()).Unix()/30)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 15

	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[offset:])&0x7fffffff%1_000_000)
}

var (
	shownKey      = regexp.MustCompile(`<code class="select-all[^>]*>([A-Z2-7 ]+)</code>`)
	shownRecovery = regexp.MustCompile(`>([a-z2-7]{5}-[a-z2-7]{5})<`)
)

func recoveryCodesOn(page *webtest.Response) []string {
	var codes []string
	for _, match := range shownRecovery.FindAllStringSubmatch(string(page.Body), -1) {
		codes = append(codes, match[1])
	}

	return codes
}

func wrongCode(code string) string {
	if code[0] == '9' {
		return "0" + code[1:]
	}

	return string(code[0]+1) + code[1:]
}

// protect sets two-factor login up for the signed-in admin, and returns the
// key of the app and the recovery codes.
func protect(t *testing.T, client *laraveltest.Client) (key string, recovery []string) {
	t.Helper()

	client.Post(twoFactorPath, nil).AssertRedirect(twoFactorPath)
	page := client.Get(twoFactorPath).AssertOK().AssertSeeHTML("<svg").AssertSee("Setup not finished")
	match := shownKey.FindStringSubmatch(string(page.Body))
	if match == nil {
		t.Fatal("the page doesn't show the key")
	}
	done := client.Put(twoFactorPath, url.Values{"code": {codeOf(t, client, match[1])}}).AssertRedirect(twoFactorPath).AssertSee("Two-factor login is on.")
	recovery = recoveryCodesOn(done)
	if len(recovery) != 8 {
		t.Fatalf("recovery codes = %q", recovery)
	}
	// The code just used doesn't work again.
	client.Travel(time.Minute)

	return match[1], recovery
}

func answer(code string) url.Values { return url.Values{"code": {code}} }

func TestTwoFactorLoginAsksForACode(t *testing.T) {
	client := signedInPanel(t)
	key, recovery := protect(t, client)
	client.Get(twoFactorPath).AssertOK().AssertSee("8 recovery codes left").AssertDontSee(recovery[0]).AssertDontSee(key)

	phone := client.NewBrowser()
	phone.Get(challengePath).AssertRedirect("/admin/auth/login")
	logIn(phone, "root").AssertRedirect(challengePath).AssertSee("6-digit code for root")
	phone.Get("/admin").AssertRedirect("/admin/auth/login")

	code := codeOf(t, phone, key)
	phone.From(challengePath).Post(challengePath, answer(wrongCode(code))).AssertRedirect(challengePath).AssertSee("The code is not valid.")
	phone.Get("/admin").AssertRedirect("/admin/auth/login")
	phone.Post(challengePath, answer(code[:3]+" "+code[3:])).AssertRedirect("/admin")
	phone.Get("/admin").AssertOK()

	// Someone who saw the code can't use it too.
	thief := client.NewBrowser()
	logIn(thief, "root")
	thief.From(challengePath).Post(challengePath, answer(code)).AssertSee("The code is not valid.")
	thief.Get("/admin").AssertRedirect("/admin/auth/login")
}

func TestTheBootstrapClassicLoginPagesWork(t *testing.T) {
	client := signedInPanel(t)
	client.Put("/admin/auth/templates", url.Values{"template": {"bootstrap-classic"}}).AssertRedirect("/admin/auth/templates")
	key, _ := protect(t, client)

	phone := client.NewBrowser()
	phone.Get("/admin/auth/login").AssertOK().AssertSeeHTML(`class="bc-auth"`).AssertSee("Remember me")
	phone.From("/admin/auth/login").Post("/admin/auth/login", url.Values{"username": {"root"}, "password": {"wrong"}}).
		AssertRedirect("/admin/auth/login").AssertSee("These credentials do not match our records.").AssertSeeHTML(`value="root"`)

	logIn(phone, "root").AssertRedirect(challengePath).AssertSeeHTML("bc-auth").AssertSee("6-digit code for root").AssertSee("Use a recovery code")
	code := codeOf(t, phone, key)
	phone.From(challengePath).Post(challengePath, answer(wrongCode(code))).AssertRedirect(challengePath).AssertSee("The code is not valid.")
	phone.Post(challengePath, answer(code)).AssertRedirect("/admin")
	phone.Get("/admin").AssertOK()
}

func TestTheSecretAndRecoveryCodesAreStoredUnreadable(t *testing.T) {
	client := signedInPanel(t)
	key, recovery := protect(t, client)

	user := find[admin.User](t, client, "username", "root")
	if strings.Contains(*user.TwoFactorSecret, strings.ReplaceAll(key, " ", "")) || strings.Contains(*user.TwoFactorRecoveryCodes, recovery[0]) {
		t.Errorf("the database holds the secret or a recovery code as it is")
	}
}

func TestARecoveryCodeWorksOnce(t *testing.T) {
	client := signedInPanel(t)
	_, recovery := protect(t, client)
	form := url.Values{"recovery_code": {" " + strings.ToUpper(recovery[2]) + " "}}

	phone := client.NewBrowser()
	logIn(phone, "root")
	phone.Post(challengePath, form).AssertRedirect("/admin").AssertSee("7 left")

	again := client.NewBrowser()
	logIn(again, "root")
	again.From(challengePath).Post(challengePath, form).AssertSee("The recovery code is not valid.")
	again.From(challengePath).Post(challengePath, url.Values{"recovery_code": {""}, "code": {""}}).AssertRedirect(challengePath)
	again.Get("/admin").AssertRedirect("/admin/auth/login")
}

func TestWrongCodesAreLimitedPerAccount(t *testing.T) {
	client := signedInPanel(t)
	key, _ := protect(t, client)

	for i := range 5 {
		guesser := client.NewBrowser().WithIP(fmt.Sprintf("203.0.113.%d", i+1))
		logIn(guesser, "root")
		guesser.From(challengePath).Post(challengePath, answer(wrongCode(codeOf(t, client, key)))).AssertSee("The code is not valid.")
	}
	phone := client.NewBrowser()
	logIn(phone, "root").AssertRedirect(challengePath)
	phone.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin/auth/login").AssertSee("Too many wrong codes. Try again in 3 minutes.")

	client.Travel(3 * time.Minute)
	logIn(phone, "root").AssertRedirect(challengePath)
	phone.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin")
}

func TestAHalfFinishedLoginExpires(t *testing.T) {
	client := signedInPanel(t)
	key, _ := protect(t, client)
	phone := client.NewBrowser()

	logIn(phone, "root").AssertRedirect(challengePath)
	client.Travel(6 * time.Minute)
	phone.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin/auth/login").AssertSee("Your login expired.")

	logIn(phone, "root").AssertRedirect(challengePath)
	client.Command("admin:reset-password",
		laraveltest.Answer("Username", "root"),
		laraveltest.Answer("Password", "another-password"),
		laraveltest.Answer("Repeat the password", "another-password"),
	).AssertSuccessful()
	phone.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin/auth/login")
	phone.Get("/admin").AssertRedirect("/admin/auth/login")
}

func TestRememberMeWaitsForTheCode(t *testing.T) {
	client := signedInPanel(t)
	key, _ := protect(t, client)
	phone := client.NewBrowser()

	phone.Post("/admin/auth/login", url.Values{"username": {"root"}, "password": {"secret-password"}, "remember": {"1"}}).
		AssertRedirect(challengePath).AssertCookieMissing(rememberCookie)
	phone.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin").AssertCookiePresent(rememberCookie)
	client.Travel(afterSession)
	phone.Get("/admin").AssertOK()
}

func TestTurningTwoFactorOnOrOffEndsOtherSessions(t *testing.T) {
	client := signedInPanel(t)
	other := client.NewBrowser()
	logInRemembered(other)

	key, _ := protect(t, client)
	client.Get("/admin").AssertOK()
	other.Get("/admin").AssertRedirect("/admin/auth/login")

	logIn(other, "root")
	other.Post(challengePath, answer(codeOf(t, client, key))).AssertRedirect("/admin")
	client.From(twoFactorPath).Post(twoFactorPath, url.Values{"_method": {"DELETE"}, "password": {"wrong"}}).AssertSee("The password is incorrect.")
	client.Post(twoFactorPath, url.Values{"_method": {"DELETE"}, "password": {"secret-password"}}).AssertRedirect(twoFactorPath).AssertSee("Two-factor login is off.")
	client.Get("/admin").AssertOK()
	other.Get("/admin").AssertRedirect("/admin/auth/login")
	logIn(other, "root").AssertRedirect("/admin")
}

func TestASetupNeedsARightCodeAndCanBeCanceled(t *testing.T) {
	client := signedInPanel(t)

	client.Put(twoFactorPath, answer("000000")).AssertRedirect(twoFactorPath)
	client.Post(twoFactorPath, nil).AssertRedirect(twoFactorPath)
	key := shownKey.FindStringSubmatch(string(client.Get(twoFactorPath).Body))[1]
	client.From(twoFactorPath).Put(twoFactorPath, answer(wrongCode(codeOf(t, client, key)))).AssertSee("The code is not valid.")
	logIn(client.NewBrowser(), "root").AssertRedirect("/admin")

	client.Delete(twoFactorPath).AssertRedirect(twoFactorPath).AssertSee("Setup canceled.").AssertSee("Turn on two-factor")
	client.AssertDatabaseHas("admin_users", db.Values{"username": "root", "two_factor_secret": nil})
}

func TestNewRecoveryCodesReplaceTheOldOnes(t *testing.T) {
	client := signedInPanel(t)
	_, old := protect(t, client)
	path := twoFactorPath + "/recovery-codes"

	for range 5 {
		client.From(twoFactorPath).Post(path, url.Values{"password": {"wrong"}}).AssertSee("The password is incorrect.")
	}
	client.From(twoFactorPath).Post(path, url.Values{"password": {"secret-password"}}).AssertSee("Too many login attempts")
	client.Travel(time.Minute)
	page := client.Post(path, url.Values{"password": {"secret-password"}}).AssertRedirect(twoFactorPath).AssertSee("New recovery codes created.")
	codes := recoveryCodesOn(page)
	if len(codes) != 8 || codes[0] == old[0] {
		t.Fatalf("codes = %q", codes)
	}

	phone := client.NewBrowser()
	logIn(phone, "root")
	phone.From(challengePath).Post(challengePath, url.Values{"recovery_code": {old[0]}}).AssertSee("not valid")
	phone.Post(challengePath, url.Values{"recovery_code": {codes[0]}}).AssertRedirect("/admin")
}

func TestRequiredTwoFactorSendsAdminsToTheSetup(t *testing.T) {
	root := signedInPanel(t)
	editor := editorOf(t, root, "", "/events*")
	root.Put("/admin/auth/panel", url.Values{"two_factor": {"required"}}).AssertRedirect("/admin/auth/panel")

	for _, page := range []string{"/admin", "/admin/events", "/admin/auth/panel"} {
		root.Get(page).AssertRedirect(twoFactorPath)
	}
	root.WithHeader("Accept", "application/json").Get("/admin/events").AssertForbidden()
	root.Delete("/admin/events/1").AssertRedirect(twoFactorPath)

	// An admin sets it up whatever their permissions.
	editor.Get("/admin/events").AssertRedirect(twoFactorPath).AssertSee("This panel requires two-factor login.")
	protect(t, editor)
	editor.Get("/admin/events").AssertOK()
	editor.From(twoFactorPath).Post(twoFactorPath, url.Values{"_method": {"DELETE"}, "password": {"secret-password"}}).AssertSee("can't be turned off")
	root.Post("/admin/auth/logout", nil).AssertRedirect("/admin/auth/login")
}

func TestTwoFactorOffAsksNobody(t *testing.T) {
	client := signedInPanel(t)
	protect(t, client)
	client.Put("/admin/auth/panel", url.Values{"two_factor": {"off"}}).AssertRedirect("/admin/auth/panel").AssertSee("1 of 1 admins use two-factor login.")

	logIn(client.NewBrowser(), "root").AssertRedirect("/admin")
	client.Get(twoFactorPath).AssertOK().AssertSee("Two-factor login is off for this panel")
	createAdmin(t, client, "other")
	other := client.NewBrowser()
	logIn(other, "other")
	other.From(twoFactorPath).Post(twoFactorPath, nil).AssertSee("Two-factor login is off for this panel.")
}

func TestAnAdminResetsTwoFactorOfALostPhone(t *testing.T) {
	root := signedInPanel(t)
	editor := editorOf(t, root, "", "/events*")
	protect(t, editor)
	user := find[admin.User](t, root, "username", "editor")
	path := "/admin/auth/users/" + id(user.ID)

	root.Get("/admin/auth/users").AssertSeeInOrder("Two-factor", "Off", "On")
	root.Get(path + "/edit").AssertSeeHTML(`name="reset_two_factor"`)
	form := url.Values{"username": {"editor"}, "name": {"Ed Itor"}, "roles[]": {id(find[admin.Role](t, root, "slug", "editor").ID)}}
	root.Put(path, form).AssertRedirect("/admin/auth/users")
	logIn(root.NewBrowser(), "editor").AssertRedirect(challengePath)

	form.Set("reset_two_factor", "1")
	root.Put(path, form).AssertRedirect("/admin/auth/users")
	logIn(root.NewBrowser(), "editor").AssertRedirect("/admin")
	editor.Get("/admin/events").AssertRedirect("/admin/auth/login")

	// Your own needs your password, on its page.
	protect(t, root)
	own := "/admin/auth/users/" + id(find[admin.User](t, root, "username", "root").ID)
	root.Get(own + "/edit").AssertOK().AssertDontSeeHTML(`name="reset_two_factor"`)
	root.Put(own, url.Values{
		"username": {"root"}, "name": {"Root Admin"}, "reset_two_factor": {"1"},
		"roles[]": {id(find[admin.Role](t, root, "slug", "administrator").ID)},
	}).AssertRedirect("/admin/auth/users")
	logIn(root.NewBrowser(), "root").AssertRedirect(challengePath)
}

func TestTheTwoFactorCommand(t *testing.T) {
	client := signedInPanel(t)
	protect(t, client)

	client.Command("admin:two-factor").AssertSuccessful().AssertErrorOutputContains("Two-factor login is optional.").AssertOutputContains("root")
	client.Command("admin:two-factor --mode=required").AssertSuccessful()
	client.AssertDatabaseHas("admin_settings", db.Values{"key": "two_factor", "value": "required"})
	client.Command("admin:two-factor --mode=sometimes").AssertFailed()
	client.Command("admin:two-factor --reset").AssertSuccessful().AssertErrorOutputContains("now optional")
	client.AssertDatabaseCount("admin_settings", 0)
	client.Command("admin:two-factor --disable=nobody").AssertFailed()
	client.Command("admin:two-factor --disable=root").AssertSuccessful()

	client.Get("/admin").AssertRedirect("/admin/auth/login")
	logIn(client, "root").AssertRedirect("/admin")
}

func TestTheEnvironmentSetsTheTwoFactorDefaults(t *testing.T) {
	client := newPanel(t, nil, laraveltest.Env(map[string]string{"ADMIN_TWO_FACTOR": "required", "ADMIN_TITLE": "Our Panel", "ADMIN_TWO_FACTOR_ISSUER": "Acme"}))
	createAdministrator(t, client)

	logIn(client, "root").AssertRedirect("/admin")
	client.Get("/admin").AssertRedirect(twoFactorPath).AssertSee("This panel requires two-factor login.")
}

func TestInvalidSettingsStopTheStart(t *testing.T) {
	for name, value := range map[string]string{"ADMIN_TWO_FACTOR": "maybe", "ADMIN_OPERATION_LOG": "some", "ADMIN_TEMPLATE": "neon"} {
		err := startError(t, map[string]string{name: value}, admin.New())
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: err = %v", name, value, err)
		}
	}
	if err := startError(t, nil, admin.New()); err != nil {
		t.Fatal(err)
	}
}

// startError returns the error that stops an application with the panel.
func startError(t *testing.T, env map[string]string, panel *admin.Admin) error {
	t.Helper()

	for name, value := range env {
		t.Setenv(name, value)
		defer t.Setenv(name, "")
	}
	_, err := laravel.New(laravel.Options{Packages: []laravel.Package{panel}})

	return err
}

func settingOf(t *testing.T, client *laraveltest.Client, key string) string {
	t.Helper()

	row, err := model.Query[admin.Setting]().WhereEq("key", key).First(client.Context())
	if db.IsNotFound(err) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}

	return *row.Value
}
