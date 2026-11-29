package security

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRFC6238Vector(t *testing.T) {
	// RFC 6238 SHA-1 test secret (ASCII "12345678901234567890"), truncated to 6 digits.
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	at := time.Unix(59, 0).UTC()
	code, err := TOTPCode(secret, at)
	if err != nil {
		t.Fatal(err)
	}
	if code != "287082" {
		t.Fatalf("code = %s, want 287082", code)
	}
	if !VerifyTOTP(secret, code, at, 1) {
		t.Fatal("valid code rejected")
	}
	if !VerifyTOTP(secret, code, at.Add(-30*time.Second), 1) {
		t.Fatal("previous-window code rejected")
	}
	if VerifyTOTP(secret, "000000", at, 0) {
		t.Fatal("invalid code accepted")
	}
	if VerifyTOTP(strings.ToLower(secret), "28708A", at, 0) {
		t.Fatal("malformed code accepted")
	}
}

func TestTOTPProvisioningURL(t *testing.T) {
	url := OTPAuthURL("Universal Scraper", "ayu@example.com", "JBSWY3DPEHPK3PXP")
	if !strings.HasPrefix(url, "otpauth://totp/") {
		t.Fatalf("url = %q", url)
	}
	for _, want := range []string{"secret=JBSWY3DPEHPK3PXP", "issuer=Universal+Scraper", "digits=6", "period=30"} {
		if !strings.Contains(url, want) {
			t.Errorf("missing %q in %q", want, url)
		}
	}
}

func TestRecoveryCodeShape(t *testing.T) {
	code := NewRecoveryCode()
	if len(code) != 9 || code[4] != '-' {
		t.Fatalf("code = %q", code)
	}
}
