package security

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"universalscraper/internal/ids"
)

// Claims are the JWT claims issued to interactive users.
type Claims struct {
	Sub    string   `json:"sub"`
	Tid    string   `json:"tid"`
	Role   string   `json:"role"`
	Email  string   `json:"email"`
	Name   string   `json:"name"`
	Scopes []string `json:"scopes,omitempty"`
	Typ    string   `json:"typ"`
	Iss    string   `json:"iss"`
	Iat    int64    `json:"iat"`
	Exp    int64    `json:"exp"`
	Jti    string   `json:"jti"`
}

type TokenManager struct {
	secret []byte
	issuer string
	ttl    time.Duration
	now    func() time.Time
}

func NewTokenManager(secret []byte, issuer string, ttl time.Duration) *TokenManager {
	return &TokenManager{secret: secret, issuer: issuer, ttl: ttl, now: time.Now}
}

var b64 = base64.RawURLEncoding

// Issue creates a signed HS256 access token.
func (m *TokenManager) Issue(p *Claims) (string, error) {
	now := m.now().UTC()
	header := b64.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p.Typ = "access"
	p.Iss = m.issuer
	p.Iat = now.Unix()
	p.Exp = now.Add(m.ttl).Unix()
	p.Jti = ids.New()
	payload, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	signing := header + "." + b64.EncodeToString(payload)
	return signing + "." + b64.EncodeToString(m.sign(signing)), nil
}

// Parse validates signature, algorithm, issuer and expiry.
func (m *TokenManager) Parse(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("malformed token")
	}
	headerRaw, err := b64.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("malformed token header")
	}
	var header struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerRaw, &header); err != nil {
		return nil, errors.New("malformed token header")
	}
	if header.Alg != "HS256" {
		return nil, fmt.Errorf("unsupported token algorithm")
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("malformed signature")
	}
	expected := m.sign(parts[0] + "." + parts[1])
	if subtle.ConstantTimeCompare(sig, expected) != 1 {
		return nil, errors.New("invalid token signature")
	}
	payloadRaw, err := b64.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("malformed payload")
	}
	var c Claims
	if err := json.Unmarshal(payloadRaw, &c); err != nil {
		return nil, errors.New("malformed claims")
	}
	if c.Iss != m.issuer {
		return nil, errors.New("invalid token issuer")
	}
	if c.Exp == 0 || m.now().Unix() >= c.Exp {
		return nil, errors.New("token expired")
	}
	if c.Iat > m.now().Add(5*time.Minute).Unix() {
		return nil, errors.New("token issued in the future")
	}
	if c.Sub == "" || c.Tid == "" {
		return nil, errors.New("token missing subject")
	}
	return &c, nil
}

func (m *TokenManager) TTL() time.Duration { return m.ttl }

func (m *TokenManager) sign(s string) []byte {
	h := hmacSHA256(m.secret, []byte(s))
	return h
}

// Opaque tokens are used for API keys, extension tokens and refresh tokens.
// Format: <prefix>_<keyPrefix>_<secret>. Only a SHA-256 digest is persisted.
type OpaqueToken struct {
	Value    string
	Prefix   string
	Hash     string
	Fragment string
}

func NewOpaqueToken(prefix string) OpaqueToken {
	frag := ids.Secret(24)
	kp := strings.ToLower(ids.Secret(6))
	value := prefix + "_" + kp + "_" + frag
	return OpaqueToken{Value: value, Prefix: kp, Hash: HashToken(value), Fragment: frag}
}

func HashToken(v string) string {
	sum := sha256.Sum256([]byte(v))
	return hex.EncodeToString(sum[:])
}

// ParseOpaque validates shape and returns the lookup prefix.
func ParseOpaque(prefix, token string) (string, bool) {
	if !strings.HasPrefix(token, prefix+"_") {
		return "", false
	}
	rest := strings.TrimPrefix(token, prefix+"_")
	parts := strings.Split(rest, "_")
	if len(parts) != 2 || len(parts[0]) < 6 || len(parts[1]) < 16 {
		return "", false
	}
	return parts[0], true
}
