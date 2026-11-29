package integration_test

import (
	"net/http"
	"strings"
	"testing"
)

func linkToken(rawURL, path string) string {
	marker := path + "?token="
	idx := strings.Index(rawURL, marker)
	if idx < 0 {
		return ""
	}
	return rawURL[idx+len(marker):]
}

func TestLegalConfigIsPublic(t *testing.T) {
	h := requireSuite(t)
	status, env, raw := h.do(t, http.MethodGet, "/api/v1/legal", "", nil, nil)
	if status != 200 {
		t.Fatalf("legal config: %d %s", status, raw)
	}
	if name := getMap(env, "data", "entity_name"); name != "PT Test Commerce" {
		t.Fatalf("entity_name = %v", name)
	}
	if days := getMap(env, "data", "retention_days"); days != float64(14) {
		t.Fatalf("retention_days = %v", days)
	}
	if contact := getMap(env, "data", "contact_email"); contact != "legal@test.local" {
		t.Fatalf("contact_email = %v", contact)
	}
}

func TestPasswordResetAndEmailVerification(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)

	// A new registration starts unverified.
	status, env, raw := h.do(t, http.MethodGet, "/api/v1/auth/me", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("me: %d %s", status, raw)
	}
	if verified := getMap(env, "data", "session", "user", "email_verified"); verified != false {
		t.Fatalf("new account should be unverified, got %v", verified)
	}

	// Unknown addresses must not be distinguishable from known ones.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]any{
		"email": "nobody-" + s.Email,
	}, nil)
	if status != 200 {
		t.Fatalf("forgot unknown: %d %s", status, raw)
	}
	if _, leaked := env["data"].(map[string]any)["reset_url"]; leaked {
		t.Fatal("reset link leaked for unknown address")
	}

	// Known address returns the delivery result and, outside production, the link.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/forgot-password", "", map[string]any{"email": s.Email}, nil)
	if status != 200 {
		t.Fatalf("forgot: %d %s", status, raw)
	}
	resetURL, _ := getMap(env, "data", "reset_url").(string)
	token := linkToken(resetURL, "/reset-password")
	if token == "" {
		t.Fatalf("missing dev reset link: %s", raw)
	}

	// Only the digest is stored.
	var stored string
	if err := h.app.DB.QueryRow(`SELECT token_hash FROM password_reset_tokens WHERE user_id = ? ORDER BY created_at DESC LIMIT 1`, s.UserID).Scan(&stored); err != nil {
		t.Fatalf("read reset hash: %v", err)
	}
	if stored == token || strings.Contains(stored, token) {
		t.Fatal("raw reset token stored in database")
	}

	// Weak passwords are rejected before the token is consumed.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]any{
		"token": token, "new_password": "short",
	}, nil)
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("weak password status = %d", status)
	}

	status, _, raw = h.do(t, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]any{
		"token": token, "new_password": "BrandNewPassword456!",
	}, nil)
	if status != 200 {
		t.Fatalf("reset: %d %s", status, raw)
	}
	// Single use.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/reset-password", "", map[string]any{
		"token": token, "new_password": "AnotherPassword789!",
	}, nil)
	if status != 400 {
		t.Fatalf("token reuse status = %d", status)
	}

	// Old credentials no longer work; the new password does.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!",
	}, nil)
	if status != 401 {
		t.Fatalf("old password still accepted: %d", status)
	}
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "BrandNewPassword456!",
	}, nil)
	if status != 200 {
		t.Fatalf("login with new password: %d %s", status, raw)
	}
	newToken := getMap(env, "data", "access_token").(string)

	// Email verification: resend, verify, and confirm the flag flips.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/verification/resend", newToken, nil, nil)
	if status != 200 {
		t.Fatalf("resend: %d %s", status, raw)
	}
	verifyURL, _ := getMap(env, "data", "verify_url").(string)
	verifyToken := linkToken(verifyURL, "/verify-email")
	if verifyToken == "" {
		t.Fatalf("missing verify link: %s", raw)
	}
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]any{"token": verifyToken}, nil)
	if status != 200 {
		t.Fatalf("verify: %d %s", status, raw)
	}
	status, env, _ = h.do(t, http.MethodGet, "/api/v1/auth/me", newToken, nil, nil)
	if verified := getMap(env, "data", "session", "user", "email_verified"); verified != true {
		t.Fatalf("email_verified after verify = %v", verified)
	}
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/verify-email", "", map[string]any{"token": verifyToken}, nil)
	if status != 400 {
		t.Fatalf("verification token reuse status = %d", status)
	}
}
