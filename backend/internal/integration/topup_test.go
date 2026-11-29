package integration_test

import (
	"net/http"
	"testing"
)

func TestCreditTopUpAddsCreditsAfterVerifiedPayment(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)

	status, env, raw := h.do(t, http.MethodGet, "/api/v1/billing/addons", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("addons = %d: %s", status, raw)
	}
	if n := len(env["data"].([]any)); n < 1 {
		t.Fatalf("addons = %d, want at least 1", n)
	}

	status, env, raw = h.do(t, http.MethodGet, "/api/v1/subscriptions", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("subscription = %d: %s", status, raw)
	}
	before, _ := getMap(env, "data", "credits_balance").(float64)

	status, env, raw = h.do(t, http.MethodPost, "/api/v1/billing/addons/checkout", owner.Token, map[string]any{
		"addon_id": "credits_5k", "quantity": 2, "provider": "manual",
	}, nil)
	if status != 201 {
		t.Fatalf("addon checkout = %d: %s", status, raw)
	}
	invoice := getMap(env, "data", "invoice").(map[string]any)
	paymentID := getMap(env, "data", "payment", "id").(string)
	if invoice["total"].(float64) != 198000 {
		t.Fatalf("addon total = %v, want 198000", invoice["total"])
	}

	platform := h.platformLogin(t)
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/platform/payments/"+paymentID+"/verify", platform, map[string]any{
		"tenant_id": owner.TenantID, "evidence": "TRX-TOPUP-1",
	}, nil)
	if status != 200 {
		t.Fatalf("verify top-up = %d: %s", status, raw)
	}

	status, env, raw = h.do(t, http.MethodGet, "/api/v1/subscriptions", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("subscription after = %d: %s", status, raw)
	}
	after, _ := getMap(env, "data", "credits_balance").(float64)
	if after-before < 10000 {
		t.Fatalf("credits balance %v -> %v, want +10000", before, after)
	}
}
