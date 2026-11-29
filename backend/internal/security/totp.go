package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- SHA-1 is mandated by RFC 6238 TOTP and required for authenticator interoperability
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// TOTP implements RFC 6238 (SHA-1, 6 digits, 30-second period), the format
// supported by Google Authenticator, 1Password, Authy and similar apps.
const (
	totpPeriod = 30
	totpDigits = 6
)

var totpEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret returns a 160-bit base32 secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return totpEncoding.EncodeToString(buf), nil
}

// NormalizeTOTPSecret accepts lowercase/grouped secrets from user input.
func NormalizeTOTPSecret(secret string) string {
	secret = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	secret = strings.TrimRight(secret, "=")
	return secret
}

// TOTPCode computes the code for an instant.
func TOTPCode(secret string, at time.Time) (string, error) {
	secret = NormalizeTOTPSecret(secret)
	key, err := totpEncoding.DecodeString(secret)
	if err != nil || len(key) == 0 {
		return "", fmt.Errorf("invalid TOTP secret")
	}
	sec := at.Unix()
	if sec < 0 {
		return "", fmt.Errorf("invalid TOTP time")
	}
	counter := uint64(sec / totpPeriod)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[offset])&0x7f)<<24 |
		uint32(sum[offset+1])<<16 |
		uint32(sum[offset+2])<<8 |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < totpDigits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", totpDigits, code%mod), nil
}

// VerifyTOTP checks the code with a symmetric window (1 = ±30 seconds).
func VerifyTOTP(secret, code string, at time.Time, window int) bool {
	code = strings.TrimSpace(strings.ReplaceAll(code, " ", ""))
	if len(code) != totpDigits {
		return false
	}
	if window < 0 {
		window = 0
	}
	for offset := -window; offset <= window; offset++ {
		candidate, err := TOTPCode(secret, at.Add(time.Duration(offset*totpPeriod)*time.Second))
		if err != nil {
			continue
		}
		if hmac.Equal([]byte(candidate), []byte(code)) {
			return true
		}
	}
	return false
}

// OTPAuthURL builds the provisioning URI for authenticator apps.
func OTPAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	params := url.Values{}
	params.Set("secret", NormalizeTOTPSecret(secret))
	params.Set("issuer", issuer)
	params.Set("algorithm", "SHA1")
	params.Set("digits", strconv.Itoa(totpDigits))
	params.Set("period", strconv.Itoa(totpPeriod))
	return "otpauth://totp/" + label + "?" + params.Encode()
}

// NewRecoveryCode returns a human-friendly one-time recovery code.
func NewRecoveryCode() string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf)
	raw := strings.ToUpper(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf))
	if len(raw) >= 8 {
		return raw[:4] + "-" + raw[4:8]
	}
	return raw
}
