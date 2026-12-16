package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCodesMatchTheStandard(t *testing.T) {
	// The test vectors of RFC 6238, cut to 6 digits.
	secret := secretEncoding.EncodeToString([]byte("12345678901234567890"))
	for seconds, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		got, err := codeAt(secret, seconds/codePeriod)
		if err != nil || got != want {
			t.Errorf("code at %d = %q, %v, want %q", seconds, got, err, want)
		}
	}
}

func TestACodeIsAcceptedAroundItsTime(t *testing.T) {
	secret := newSecret()
	now := time.Unix(1_800_000_000, 0)
	for offset, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		step := now.Unix()/codePeriod + offset
		code, err := codeAt(secret, step)
		if err != nil {
			t.Fatal(err)
		}
		got, ok := matchCode(secret, code[:3]+" "+code[3:], now)
		if ok != want || ok && got != step {
			t.Errorf("a code %d steps away: %v, want %v", offset, ok, want)
		}
	}
	for _, code := range []string{"", "12345", "1234567", "abcdef"} {
		if _, ok := matchCode(secret, code, now); ok {
			t.Errorf("accepted %q", code)
		}
	}
	if _, ok := matchCode("not base32!", "000000", now); ok {
		t.Error("accepted a code for a broken secret")
	}
}

func TestQRCodesAreThoseOfThePHPEdition(t *testing.T) {
	for _, test := range []struct {
		text    string
		version int
		digest  string
	}{
		{"A", 1, "2092585037e9da5651bc5530c31a5a1faebf5717f680e96bd47ad1394a60eeed"},
		{
			"otpauth://totp/Super%20Admin:admin?secret=JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP&issuer=Super%20Admin&algorithm=SHA1&digits=6&period=30",
			8, "6362ce2f9ca158b1f7df89292371c3df4aec2efcd28b87184a97a55c778c6a95",
		},
		{strings.Repeat("long text 0123456789 ", 40), 23, "2d72519d8ad8d2c66fb3c06c1b31ffddbe9d7720c8baabd9c64e99d4c0a9508e"},
	} {
		qr, err := newQRCode(test.text)
		if err != nil {
			t.Fatal(err)
		}
		var modules strings.Builder
		for _, row := range qr.dark {
			for _, dark := range row {
				if dark {
					modules.WriteByte('1')
				} else {
					modules.WriteByte('0')
				}
			}
		}
		digest := sha256.Sum256([]byte(modules.String()))
		if got := hex.EncodeToString(digest[:]); qr.version != test.version || got != test.digest {
			t.Errorf("version %d, digest %s for %.20s", qr.version, got, test.text)
		}
	}

	if _, err := newQRCode(strings.Repeat("x", 3000)); err == nil {
		t.Error("a text that is too long gives no error")
	}
}

func TestTheSetupLinkKeepsNamesReadable(t *testing.T) {
	link := setupLink("Café & Co", "ada lovelace", "ABC")
	if strings.Contains(link, "+") {
		t.Errorf("apps show the plus sign of %s", link)
	}
	parsed, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Scheme != "otpauth" || parsed.Host != "totp" || parsed.Path != "/Café & Co:ada lovelace" ||
		parsed.Query().Get("secret") != "ABC" || parsed.Query().Get("issuer") != "Café & Co" {
		t.Errorf("link = %s", link)
	}
}
