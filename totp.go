package admin

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// The codes are those of RFC 6238 that authenticator apps show: HMAC-SHA1, 6
// digits, and a new one every 30 seconds.
const (
	codePeriod = 30
	codeDigits = 6
	// codeWindow is how many codes before and after the current one are
	// accepted, for a phone whose clock is off.
	codeWindow = 1
)

var secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// newSecret returns a random secret of 160 bits, as RFC 4226 recommends.
func newSecret() string {
	secret := make([]byte, 20)
	rand.Read(secret)

	return secretEncoding.EncodeToString(secret)
}

// codeAt returns the secret's code for a time step.
func codeAt(secret string, step int64) (string, error) {
	key, err := secretEncoding.DecodeString(secret)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	number := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff

	return fmt.Sprintf("%0*d", codeDigits, number%1_000_000), nil
}

// matchCode returns the time step that a code belongs to, when it is one of
// those accepted at the time.
func matchCode(secret, code string, now time.Time) (step int64, ok bool) {
	code = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}

		return r
	}, code)

	current := now.Unix() / codePeriod
	for step := current - codeWindow; step <= current+codeWindow; step++ {
		want, err := codeAt(secret, step)
		if err != nil {
			return 0, false
		}
		if hmac.Equal([]byte(want), []byte(code)) {
			return step, true
		}
	}

	return 0, false
}

// setupLink is the link that an authenticator app reads from the QR code.
func setupLink(issuer, account, secret string) string {
	query := url.Values{
		"secret": {secret}, "issuer": {issuer}, "algorithm": {"SHA1"},
		"digits": {fmt.Sprint(codeDigits)}, "period": {fmt.Sprint(codePeriod)},
	}

	// Apps show a plus sign as it is, so a space is %20.
	return "otpauth://totp/" + url.PathEscape(issuer) + ":" + url.PathEscape(account) + "?" +
		strings.ReplaceAll(query.Encode(), "+", "%20")
}
