package admin

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cache"
	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/model"
	"go.laravel.com/rate"
	"go.laravel.com/web"
)

const (
	sessionPendingKey  = "_super_admin.two_factor"
	sessionRecoveryKey = "_super_admin.recovery_codes"
	// pendingLifetime is how long a login waits for its code.
	pendingLifetime = 5 * time.Minute
	recoveryCodes   = 8

	loginExpired = "Your login expired. Sign in again."
)

var (
	// codeLimit is how many codes an account may try, from any address: 5, and
	// then one every 3 minutes. A code has only a million values.
	codeLimit = rate.Per(5, 15*time.Minute)
	// confirmLimit is how many wrong passwords the two-factor page accepts.
	confirmLimit = rate.PerMinute(5)
)

// ProtectedByTwoFactor reports whether the admin finished setting up
// two-factor login.
func (u *User) ProtectedByTwoFactor() bool {
	return u != nil && deref(u.TwoFactorSecret) != "" && u.TwoFactorConfirmedAt != nil
}

// settingUpTwoFactor reports whether the admin has a secret to confirm.
func (u *User) settingUpTwoFactor() bool {
	return deref(u.TwoFactorSecret) != "" && u.TwoFactorConfirmedAt == nil
}

// twoFactorMode returns off, optional, or required. An error isn't "off": a
// database that fails must not let anyone in without a code.
func (a *Admin) twoFactorMode(ctx context.Context) (string, error) {
	return twoFactorChoice.current(ctx, a.cfg.TwoFactor)
}

func countProtected(ctx context.Context) (protected, accounts int, err error) {
	if accounts, err = model.Query[User]().Count(ctx); err != nil {
		return 0, 0, err
	}
	protected, err = model.Query[User]().WhereNotNull("two_factor_confirmed_at").Count(ctx)

	return protected, accounts, err
}

// twoFactorSecret returns the account's secret, or "" when no key of the
// application can read it.
func twoFactorSecret(r *web.Request, user *User) string {
	if deref(user.TwoFactorSecret) == "" {
		return ""
	}
	secret, err := crypt.DecryptString(r, *user.TwoFactorSecret)
	if err != nil {
		r.Report(fmt.Errorf("super admin: the two-factor secret of %s can't be read: %w", user.Username, err))
	}

	return secret
}

// checkCode checks a code of the authenticator app. Each code works once, so
// someone who saw it can't use it again.
func checkCode(r *web.Request, user *User, code string) (bool, error) {
	secret := twoFactorSecret(r, user)
	if secret == "" {
		return false, nil
	}
	step, ok := matchCode(secret, code, date.Now(r))
	if !ok {
		return false, nil
	}
	digest := sha256.Sum256([]byte(secret))
	key := fmt.Sprintf("super-admin-two-factor:%d:%s:%d", user.ID, hex.EncodeToString(digest[:8]), step)

	return cache.Add(r, key, true, (2*codeWindow+2)*codePeriod*time.Second)
}

// useRecoveryCode checks a recovery code and removes it.
func useRecoveryCode(ctx context.Context, user *User, code string) (bool, error) {
	code = strings.ToLower(strings.TrimSpace(code))
	hashes := recoveryHashes(user)
	i := slices.IndexFunc(hashes, func(hashed string) bool { return code != "" && hash.Check(code, hashed) })
	if i < 0 {
		return false, nil
	}
	left, err := json.Marshal(slices.Delete(hashes, i, i+1))
	if err != nil {
		return false, err
	}

	// Two logins at the same time can't use one code: only the first finds the
	// codes as they were.
	changed, err := model.Query[User]().WhereEq("id", user.ID).
		WhereEq("two_factor_recovery_codes", *user.TwoFactorRecoveryCodes).
		Update(ctx, db.Values{"two_factor_recovery_codes": string(left)})
	if err != nil || changed == 0 {
		return false, err
	}
	user.TwoFactorRecoveryCodes = ptr(string(left))

	return true, nil
}

// recoveryHashes are the hashes of the recovery codes that are left.
func recoveryHashes(user *User) []string {
	var hashes []string
	if json.Unmarshal([]byte(deref(user.TwoFactorRecoveryCodes)), &hashes) != nil {
		return nil
	}

	return hashes
}

// newRecoveryCodes returns new codes such as k7q2x-m4dzp, and their hashes as
// JSON, which is all that is stored.
func newRecoveryCodes(ctx context.Context) (codes []string, stored string, err error) {
	hashes := make([]string, recoveryCodes)
	for i := range hashes {
		random := strings.ToLower(rand.Text())
		code := random[:5] + "-" + random[5:10]
		codes = append(codes, code)
		if hashes[i], err = hash.Make(ctx, code); err != nil {
			return nil, "", err
		}
	}
	text, err := json.Marshal(hashes)

	return codes, string(text), err
}

// withoutTwoFactor are the values that turn two-factor login off.
func withoutTwoFactor() db.Values {
	return db.Values{"two_factor_secret": nil, "two_factor_recovery_codes": nil, "two_factor_confirmed_at": nil}
}

// pendingLogin is a login whose password was right and that waits for a code.
type pendingLogin struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
	Remember    bool   `json:"remember"`
	Expires     int64  `json:"expires"`
}

// askForCode reports whether the account's login needs a code, and prepares
// the session for it.
func (a *Admin) askForCode(r *web.Request, user *User, remember bool) (bool, error) {
	if !user.ProtectedByTwoFactor() {
		return false, nil
	}
	mode, err := a.twoFactorMode(r)
	if err != nil || mode == "off" {
		return false, err
	}
	signed, err := fingerprint(r, user)
	if err != nil {
		return false, err
	}
	r.Session().Regenerate()
	r.Session().Put(sessionPendingKey, pendingLogin{
		ID: strconv.FormatInt(user.ID, 10), Fingerprint: signed, Remember: remember,
		Expires: date.Now(r).Add(pendingLifetime).Unix(),
	})

	return true, nil
}

// pendingUser returns the account that the session's login waits for, or nil.
func (a *Admin) pendingUser(r *web.Request) (*User, pendingLogin, error) {
	pending, ok := r.Session().Value[pendingLogin](sessionPendingKey)
	if !ok || date.Now(r).Unix() > pending.Expires {
		r.Session().Forget(sessionPendingKey)

		return nil, pending, nil
	}
	user, err := findUser(r, pending.ID)
	if err != nil {
		return nil, pending, err
	}
	// A new password ends the login, as it ends sessions.
	matches, err := fingerprintMatches(r, user, pending.Fingerprint)
	if err != nil || !matches || !user.ProtectedByTwoFactor() {
		r.Session().Forget(sessionPendingKey)

		return nil, pending, err
	}

	return user, pending, nil
}

func (a *Admin) showChallenge(r *web.Request) *web.Response {
	if user, err := a.loggedIn(r); err != nil || user != nil {
		return cmp.Or(failed(err), web.RedirectRoute("admin.dashboard"))
	}
	user, _, err := a.pendingUser(r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return web.RedirectRoute("admin.login")
	}

	return viewPage(r, "two-factor-challenge", map[string]any{"Title": a.title(r), "Account": user.Username})
}

// failed returns the response for an error, or nil without one.
func failed(err error) *web.Response {
	if err == nil {
		return nil
	}

	return web.Fail(err)
}

// answerChallenge finishes a login with a code of the app or a recovery code.
func (a *Admin) answerChallenge(r *web.Request) *web.Response {
	var form struct {
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	user, pending, err := a.pendingUser(r)
	if err != nil {
		return web.Fail(err)
	}
	if user == nil {
		return web.RedirectRoute("admin.login").WithError("username", loginExpired)
	}

	key := "super-admin-two-factor-tries:" + pending.ID
	if _, err := rate.Attempt(r, key, codeLimit); err != nil {
		tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err)
		if !ok {
			return web.Fail(err)
		}
		r.Session().Forget(sessionPendingKey)
		minutes := int((tooMany.RetryAfter + time.Minute - 1) / time.Minute)

		return web.RedirectRoute("admin.login").
			WithError("username", fmt.Sprintf("Too many wrong codes. Try again in %d minutes.", max(minutes, 1)))
	}

	recovering := form.Code == "" && form.RecoveryCode != ""
	var passed bool
	if recovering {
		passed, err = useRecoveryCode(r, user, form.RecoveryCode)
	} else {
		passed, err = checkCode(r, user, form.Code)
	}
	switch {
	case err != nil:
		return web.Fail(err)
	case !passed && recovering:
		return web.Invalid("recovery_code", "The recovery code is not valid.")
	case !passed:
		return web.Invalid("code", wrongCode)
	}
	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}
	r.Session().Forget(sessionPendingKey)

	res := a.finishLogin(r, user, pending.Remember)
	if recovering {
		res.With("status", fmt.Sprintf("You signed in with a recovery code. %d left: create new ones under Two-factor login.", len(recoveryHashes(user))))
	}

	return res
}

const wrongCode = "The code is not valid. Check that the time on your phone is right and try again."

// requireTwoFactor sends admins without two-factor login to its setup when the
// panel requires it.
func (a *Admin) requireTwoFactor(r *web.Request, next web.Next) *web.Response {
	if CurrentUser(r).ProtectedByTwoFactor() {
		return next(r)
	}
	mode, err := a.twoFactorMode(r)
	if err != nil {
		return web.Fail(err)
	}
	if mode != "required" {
		return next(r)
	}
	if r.ExpectsJSON() {
		return web.Abortf(http.StatusForbidden, "Set up two-factor login first.")
	}

	return web.RedirectRoute("admin.two-factor")
}

// twoFactorPage is the data of the view two-factor.
type twoFactorPage struct {
	Title string
	// Mode is off, optional, or required.
	Mode    string
	Enabled bool
	// Secret and QRCode are empty unless the setup has started.
	Secret string
	QRCode template.HTML
	// RecoveryCodes are the new codes, shown once.
	RecoveryCodes []string
	CodesLeft     int
}

// Groups splits the secret into groups of 4 letters, to type it by hand.
func (p twoFactorPage) Groups() string {
	var groups []string
	for group := range slices.Chunk([]byte(p.Secret), 4) {
		groups = append(groups, string(group))
	}

	return strings.Join(groups, " ")
}

// showTwoFactor is the signed-in admin's own two-factor login.
func (a *Admin) showTwoFactor(r *web.Request) *web.Response {
	mode, err := a.twoFactorMode(r)
	if err != nil {
		return web.Fail(err)
	}
	user := CurrentUser(r)
	page := twoFactorPage{
		Title: "Two-factor login", Mode: mode, Enabled: user.ProtectedByTwoFactor(), CodesLeft: len(recoveryHashes(user)),
	}
	page.RecoveryCodes, _ = r.Session().Value[[]string](sessionRecoveryKey)
	if user.settingUpTwoFactor() && mode != "off" {
		if page.Secret = twoFactorSecret(r, user); page.Secret != "" {
			issuer := cmp.Or(a.cfg.TwoFactorIssuer, a.title(r))
			if page.QRCode, err = qrSVG(setupLink(issuer, user.Username, page.Secret)); err != nil {
				return web.Fail(err)
			}
		}
	}

	return viewPage(r, "two-factor", page)
}

func twoFactorRedirect() *web.Response { return web.RedirectRoute("admin.two-factor") }

// beginTwoFactor gives the admin a secret to scan, which works once confirmed.
func (a *Admin) beginTwoFactor(r *web.Request) *web.Response {
	user := CurrentUser(r)
	if res := a.refuseWhenOff(r); res != nil || user.ProtectedByTwoFactor() {
		return cmp.Or(res, twoFactorRedirect())
	}
	encrypted, err := crypt.EncryptString(r, newSecret())
	if err != nil {
		return web.Fail(err)
	}
	values := withoutTwoFactor()
	values["two_factor_secret"] = encrypted
	if err := model.Update(r, user, values); err != nil {
		return web.Fail(err)
	}

	return twoFactorRedirect()
}

func (a *Admin) refuseWhenOff(r *web.Request) *web.Response {
	mode, err := a.twoFactorMode(r)
	if err != nil {
		return web.Fail(err)
	}
	if mode == "off" {
		return web.Invalid("two_factor", "Two-factor login is off for this panel.")
	}

	return nil
}

// confirmTwoFactor turns two-factor login on with a first code.
func (a *Admin) confirmTwoFactor(r *web.Request) *web.Response {
	if res := a.refuseWhenOff(r); res != nil {
		return res
	}
	var form struct {
		Code string `json:"code"`
	}
	if err := r.ValidateInto(&form); err != nil {
		return web.Fail(err)
	}
	user := CurrentUser(r)
	if !user.settingUpTwoFactor() {
		return twoFactorRedirect()
	}
	if ok, err := checkCode(r, user, form.Code); err != nil || !ok {
		return cmp.Or(failed(err), web.Invalid("code", wrongCode))
	}

	codes, stored, err := newRecoveryCodes(r)
	if err != nil {
		return web.Fail(err)
	}

	return a.changeTwoFactor(r, db.Values{"two_factor_confirmed_at": date.Now(r), "two_factor_recovery_codes": stored}, codes, "Two-factor login is on.")
}

// changeTwoFactor saves the values and shows new recovery codes once. The
// account's other sessions and its remember cookies stop working when
// two-factor login goes on or off.
func (a *Admin) changeTwoFactor(r *web.Request, values db.Values, codes []string, status string) *web.Response {
	user := CurrentUser(r)
	if err := model.Update(r, user, values); err != nil {
		return web.Fail(err)
	}
	if err := keepLoggedIn(r, user.ID); err != nil {
		return web.Fail(err)
	}
	if codes != nil {
		r.Session().Flash(sessionRecoveryKey, codes)
	}

	return twoFactorRedirect().With("status", status)
}

// disableTwoFactor turns two-factor login off, or cancels a setup.
func (a *Admin) disableTwoFactor(r *web.Request) *web.Response {
	if !CurrentUser(r).ProtectedByTwoFactor() {
		return a.changeTwoFactor(r, withoutTwoFactor(), nil, "Setup canceled.")
	}
	mode, err := a.twoFactorMode(r)
	if err != nil {
		return web.Fail(err)
	}
	if mode == "required" {
		return web.Invalid("two_factor", "This panel requires two-factor login, so it can't be turned off.")
	}
	if err := confirmPassword(r); err != nil {
		return web.Fail(err)
	}

	return a.changeTwoFactor(r, withoutTwoFactor(), nil, "Two-factor login is off.")
}

// renewRecoveryCodes replaces the recovery codes.
func (a *Admin) renewRecoveryCodes(r *web.Request) *web.Response {
	if !CurrentUser(r).ProtectedByTwoFactor() {
		return twoFactorRedirect()
	}
	if err := confirmPassword(r); err != nil {
		return web.Fail(err)
	}
	codes, stored, err := newRecoveryCodes(r)
	if err != nil {
		return web.Fail(err)
	}

	return a.changeTwoFactor(r, db.Values{"two_factor_recovery_codes": stored}, codes, "New recovery codes created. The old ones no longer work.")
}

// confirmPassword checks the password that a form asks the admin for again.
func confirmPassword(r *web.Request) error {
	var form struct {
		Password string `json:"password"`
	}
	if err := r.ValidateInto(&form); err != nil {
		return err
	}
	user := CurrentUser(r)
	key := "super-admin-confirm:" + strconv.FormatInt(user.ID, 10)
	if _, err := rate.Attempt(r, key, confirmLimit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return tooMany.On("password", tooManyLogins)
		}

		return err
	}
	if !hash.Check(form.Password, user.Password) {
		return inputError("password", "The password is incorrect.")
	}

	return rate.Clear(r, key)
}
