package integration_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"universalscraper/internal/security"
)

func TestTwoFactorInvoicePDFAndShipping(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)

	status, env, raw := h.do(t, http.MethodGet, "/api/v1/auth/2fa", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("2fa status: %d %s", status, raw)
	}
	if enabled := getMap(env, "data", "enabled"); enabled != false {
		t.Fatalf("2FA unexpectedly enabled: %v", enabled)
	}

	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/2fa/setup", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("2fa setup: %d %s", status, raw)
	}
	secret := getMap(env, "data", "secret").(string)
	code, err := security.TOTPCode(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/2fa/enable", s.Token, map[string]any{"code": code}, nil)
	if status != 200 {
		t.Fatalf("2fa enable: %d %s", status, raw)
	}
	codes := getMap(env, "data", "recovery_codes").([]any)
	if len(codes) != 8 {
		t.Fatalf("recovery codes = %d", len(codes))
	}
	recovery := codes[0].(string)

	// Password alone is no longer sufficient.
	status, env, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!",
	}, nil)
	if status != 401 || getMap(env, "error", "code") != "totp_required" {
		t.Fatalf("login without 2FA status=%d code=%v", status, getMap(env, "error", "code"))
	}
	// Wrong code fails.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!", "totp_code": "000000",
	}, nil)
	if status != 401 {
		t.Fatalf("invalid 2fa login status = %d", status)
	}
	// Valid TOTP succeeds.
	code, _ = security.TOTPCode(secret, time.Now().UTC())
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!", "totp_code": code,
	}, nil)
	if status != 200 {
		t.Fatalf("2fa login: %d %s", status, raw)
	}
	newToken := getMap(env, "data", "access_token").(string)
	// Recovery code also succeeds once.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!", "totp_code": recovery,
	}, nil)
	if status != 200 {
		t.Fatalf("recovery login status = %d", status)
	}
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!", "totp_code": recovery,
	}, nil)
	if status != 401 {
		t.Fatalf("reused recovery code status = %d", status)
	}

	// Disable with password + current TOTP.
	code, _ = security.TOTPCode(secret, time.Now().UTC())
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/auth/2fa/disable", newToken, map[string]any{
		"password": "TestPassword123!", "code": code,
	}, nil)
	if status != 200 {
		t.Fatalf("2fa disable: %d %s", status, raw)
	}
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": s.Email, "password": "TestPassword123!",
	}, nil)
	if status != 200 {
		t.Fatalf("login after disabling 2FA status = %d", status)
	}

	// Invoice PDF.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", s.Token, map[string]any{
		"plan_id": "business", "interval": "monthly", "provider": "manual",
	}, nil)
	if status != 201 {
		t.Fatalf("checkout: %d %s", status, raw)
	}
	invoiceID := getMap(env, "data", "invoice", "id").(string)
	status, _, pdf := h.doRaw(http.MethodGet, "/api/v1/invoices/"+invoiceID+"/pdf", s.Token)
	if status != 200 {
		t.Fatalf("invoice pdf status = %d", status)
	}
	if !strings.HasPrefix(string(pdf), "%PDF") || len(pdf) < 1000 {
		t.Fatalf("invoice pdf invalid: %d bytes", len(pdf))
	}

	// Shipping tracking.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/stores", s.Token, map[string]any{
		"name": "Shipping Store", "platform": "offline", "currency": "IDR",
	}, nil)
	if status != 201 {
		t.Fatalf("store: %d %s", status, raw)
	}
	storeID := getMap(env, "data", "id").(string)
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/orders", s.Token, map[string]any{
		"store_id": storeID, "order_no": "SHIP-" + s.TenantID, "status": "paid",
		"items": []map[string]any{{"sku": "SHIP-1", "title": "Ship item", "qty": 1, "unit_price": 10000}},
	}, nil)
	if status != 201 {
		t.Fatalf("order: %d %s", status, raw)
	}
	orderID := getMap(env, "data", "id").(string)
	status, env, raw = h.do(t, http.MethodPatch, "/api/v1/orders/"+orderID+"/shipping", s.Token, map[string]any{
		"carrier": "JNE", "tracking_number": "JNE123456", "tracking_url": "https://track.example.com/JNE123456", "status": "shipped",
	}, nil)
	if status != 200 {
		t.Fatalf("shipping: %d %s", status, raw)
	}
	if carrier := getMap(env, "data", "carrier"); carrier != "JNE" {
		t.Fatalf("carrier = %v", carrier)
	}
	if shipped := getMap(env, "data", "shipped_at"); shipped == nil {
		t.Fatal("shipped_at not set")
	}
}
