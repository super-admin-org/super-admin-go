package admin

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/cookie"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// The panel keeps its own session keys and remember cookie. The framework's
// auth.Session stores every user type under the same "_auth.web.id" key and
// "remember_web" cookie, so an application user with ID 5 would otherwise be
// read as admin user 5.
const (
	sessionUserKey     = "_super_admin.id"
	sessionPasswordKey = "_super_admin.fingerprint"
	sessionIntendedKey = "_super_admin.intended"
	rememberCookie     = "super_admin_remember"
	failedLogin        = "These credentials do not match our records."
	tooManyLogins      = "Too many login attempts. Please try again in :seconds seconds."
)

// loginLimit is how many failed logins one IP address gets for one account.
var loginLimit = rate.PerMinute(5)

type userKey struct{}

// CurrentUser returns the admin user who is logged in, with their roles and
// permissions, or nil outside the panel's authenticated routes.
func CurrentUser(ctx context.Context) *User {
	user, _ := ctx.Value(userKey{}).(*User)

	return user
}

func (a *Admin) authenticate(r *web.Request, next web.Next) *web.Response {
	user, err := a.loggedIn(r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		if r.Method == http.MethodGet {
			r.Session().Put(sessionIntendedKey, r.URL.RequestURI())
		}

		return forgetStaleCookie(r, web.RedirectRoute("admin.login"))
	}

	if err := model.Load(r, user, "roles.permissions", "permissions"); err != nil {
		return web.Fail(err)
	}
	if err := a.place(r, user); err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
}

// loggedIn returns the admin the session names, or else the one the remember
// cookie names, or nil.
func (a *Admin) loggedIn(r *web.Request) (*User, error) {
	user, err := a.sessionUser(r)
	if err != nil || user != nil {
		return user, err
	}

	return a.rememberedUser(r)
}

func (a *Admin) sessionUser(r *web.Request) (*User, error) {
	id, ok := r.Session().Value[string](sessionUserKey)
	if !ok || id == "" {
		return nil, nil
	}

	user, err := findUser(r, id)
	if err != nil {
		return nil, err
	}
	stored, _ := r.Session().Value[string](sessionPasswordKey)
	matches, err := fingerprintMatches(r, user, stored)
	if err != nil {
		return nil, err
	}
	if !matches {
		r.Session().Forget(sessionUserKey, sessionPasswordKey)

		return nil, nil
	}

	return user, nil
}

// remembered is the remember cookie's value, which the framework encrypts.
type remembered struct {
	ID          string `json:"id"`
	Token       string `json:"token"`
	Fingerprint string `json:"fingerprint"`
}

// rememberedUser logs in the admin the remember cookie names, if its token and
// the account's password are still the ones it was made with.
func (a *Admin) rememberedUser(r *web.Request) (*User, error) {
	sent, err := r.Cookie(rememberCookie)
	if err != nil {
		return nil, nil
	}
	var value remembered
	if json.Unmarshal([]byte(sent.Value), &value) != nil {
		return nil, nil
	}

	user, err := findUser(r, value.ID)
	if err != nil || user == nil || user.RememberToken == nil || *user.RememberToken == "" {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(*user.RememberToken), []byte(value.Token)) != 1 {
		return nil, nil
	}
	matches, err := fingerprintMatches(r, user, value.Fingerprint)
	if err != nil || !matches {
		return nil, err
	}

	if err := startSession(r, user); err != nil {
		return nil, err
	}

	return user, nil
}

// forgetStaleCookie removes a remember cookie that didn't log anyone in.
func forgetStaleCookie(r *web.Request, res *web.Response) *web.Response {
	if _, err := r.Cookie(rememberCookie); err == nil {
		res.WithCookie(cookie.Forget(rememberCookie))
	}

	return res
}

func (a *Admin) showLogin(r *web.Request) *web.Response {
	user, err := a.loggedIn(r)
	if err != nil {
		return web.Fail(err)
	}
	if user != nil {
		return web.RedirectRoute("admin.dashboard")
	}

	return forgetStaleCookie(r, viewPage(r, "login", map[string]any{"Title": a.title(r)}))
}

func (a *Admin) login(r *web.Request) *web.Response {
	var form struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	if err := r.ValidateInto(&form,
		rule.Field(&form.Username, rule.Required, rule.Max(190)),
		rule.Field(&form.Password, rule.Required),
	); err != nil {
		return web.Fail(err)
	}

	var user *User
	found, err := model.Query[User]().WhereEq("username", form.Username).First(r)
	switch {
	case err == nil:
		user = &found
	case !db.IsNotFound(err):
		return web.Fail(err)
	}

	// Attempts count per account where there is one: a database may treat
	// "admin" and "Ádmin" as the same username, which would give every
	// spelling its own limit.
	key := "super-admin-login:name:" + strings.ToLower(form.Username) + "|" + r.IP()
	hashed := ""
	if user != nil {
		key = "super-admin-login:id:" + strconv.FormatInt(user.ID, 10) + "|" + r.IP()
		hashed = user.Password
	}
	if _, err := rate.Attempt(r, key, loginLimit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("username", tooManyLogins))
		}

		return web.Fail(err)
	}

	// CheckLogin takes as long for a missing account as for a wrong password.
	if !hash.From(r).CheckLogin(form.Password, hashed) {
		return web.Invalid("username", failedLogin)
	}
	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}
	asks, err := a.askForCode(r, user, form.Remember)
	if err != nil {
		return web.Fail(err)
	}
	if asks {
		return web.RedirectRoute("admin.two-factor.challenge")
	}

	return a.finishLogin(r, user, form.Remember)
}

// finishLogin signs the admin in and goes to the page they asked for.
func (a *Admin) finishLogin(r *web.Request, user *User, stay bool) *web.Response {
	if err := startSession(r, user); err != nil {
		return web.Fail(err)
	}

	res := web.RedirectRoute("admin.dashboard")
	if intended, ok := r.Session().Pull[string](sessionIntendedKey); ok && intended != "" {
		res = web.Redirect(intended)
	}
	if !stay {
		return res
	}

	remember, err := newRememberCookie(r, user)
	if err != nil {
		return web.Fail(err)
	}

	return res.WithCookie(remember)
}

func (a *Admin) logout(r *web.Request) *web.Response {
	// A new token ends the account's remember cookies on every device.
	if err := saveRememberToken(r, CurrentUser(r), newToken()); err != nil {
		return web.Fail(err)
	}
	session := r.Session()
	session.Forget(sessionUserKey, sessionPasswordKey)
	session.Regenerate()

	return forgetStaleCookie(r, web.RedirectRoute("admin.login"))
}

// startSession gives the session a new ID, so one an attacker planted stops
// working, and stores the admin in it.
func startSession(r *web.Request, user *User) error {
	signed, err := fingerprint(r, user)
	if err != nil {
		return err
	}
	session := r.Session()
	session.Regenerate()
	session.Put(sessionUserKey, strconv.FormatInt(user.ID, 10))
	session.Put(sessionPasswordKey, signed)

	return nil
}

func newRememberCookie(r *web.Request, user *User) (*http.Cookie, error) {
	// Devices share the account's token, so a new login keeps the others.
	if user.RememberToken == nil || *user.RememberToken == "" {
		if err := saveRememberToken(r, user, newToken()); err != nil {
			return nil, err
		}
	}
	signed, err := fingerprint(r, user)
	if err != nil {
		return nil, err
	}
	value, err := json.Marshal(remembered{
		ID:          strconv.FormatInt(user.ID, 10),
		Token:       *user.RememberToken,
		Fingerprint: signed,
	})
	if err != nil {
		return nil, err
	}

	return cookie.Forever(rememberCookie, string(value)), nil
}

func saveRememberToken(ctx context.Context, user *User, token string) error {
	_, err := model.Query[User]().WhereEq("id", user.ID).Update(ctx, db.Values{
		"remember_token": token,
		"updated_at":     db.Raw("updated_at"),
	})
	if err == nil {
		user.RememberToken = &token
	}

	return err
}

func newToken() string { return rand.Text() + rand.Text() }

// findUser returns the admin with the ID, or nil.
func findUser(ctx context.Context, id string) (*User, error) {
	user, err := model.Find[User](ctx, id)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &user, nil
}

// fingerprint signs the password hash, and since when two-factor login is on,
// with the application's key. It ties a session or remember cookie to them, so
// changing either ends the account's other logins.
func fingerprint(ctx context.Context, user *User) (string, error) {
	encrypter, err := crypt.From(ctx)
	if err != nil {
		return "", err
	}

	return sign(encrypter.Keys()[0], user), nil
}

// fingerprintMatches accepts a signature from any of the application's keys,
// so logins survive a key rotation.
func fingerprintMatches(ctx context.Context, user *User, signature string) (bool, error) {
	if user == nil {
		return false, nil
	}
	encrypter, err := crypt.From(ctx)
	if err != nil {
		return false, err
	}
	for _, key := range encrypter.Keys() {
		if hmac.Equal([]byte(sign(key, user)), []byte(signature)) {
			return true, nil
		}
	}

	return false, nil
}

func sign(key []byte, user *User) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("super-admin|" + strconv.FormatInt(user.ID, 10) + "|" + user.Password))
	if user.ProtectedByTwoFactor() {
		mac.Write([]byte("|" + strconv.FormatInt(user.TwoFactorConfirmedAt.Unix(), 10)))
	}

	return hex.EncodeToString(mac.Sum(nil))
}
