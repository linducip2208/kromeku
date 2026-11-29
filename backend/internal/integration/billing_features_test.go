package integration_test

import (
	"net/http"
	"testing"
)

func TestAPIKeyRequiresPlanFeature(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)

	// New workspaces start on a Pro trial, which includes API access.
	status, _, raw := h.do(t, http.MethodPost, "/api/v1/api-keys", s.Token, map[string]any{
		"name": "CI key", "scopes": []string{"products:read"},
	}, nil)
	if status != 201 {
		t.Fatalf("pro api key create = %d: %s", status, raw)
	}

	h.setPlan(t, s.TenantID, "free")
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/api-keys", s.Token, map[string]any{
		"name": "Free key", "scopes": []string{"products:read"},
	}, nil)
	if status != http.StatusPaymentRequired {
		t.Fatalf("free api key create = %d, want 402: %s", status, raw)
	}

	// Listing existing keys still works after a downgrade.
	if status, _, raw := h.do(t, http.MethodGet, "/api/v1/api-keys", s.Token, nil, nil); status != 200 {
		t.Fatalf("free api key list = %d: %s", status, raw)
	}
}

func TestOwnerTransfer(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/users/invitations", owner.Token, map[string]any{
		"email": "successor-" + owner.TenantID + "@test.local", "role": "admin",
	}, nil)
	if status != 201 {
		t.Fatalf("invite = %d: %s", status, raw)
	}
	token := getMap(env, "data", "invite_token").(string)

	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/accept-invite", "", map[string]any{
		"token": token, "name": "Successor", "password": "SuccessorPassword123!",
	}, nil)
	if status != 201 {
		t.Fatalf("accept invite = %d: %s", status, raw)
	}
	successorID := getMap(env, "data", "user", "id").(string)

	status, _, raw = h.do(t, http.MethodPost, "/api/v1/users/"+successorID+"/transfer-owner", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("transfer owner = %d: %s", status, raw)
	}

	status, env, _ = h.do(t, http.MethodGet, "/api/v1/users", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("list users = %d", status)
	}
	roles := map[string]string{}
	for _, item := range env["data"].(map[string]any)["users"].([]any) {
		user := item.(map[string]any)
		roles[user["id"].(string)] = user["role"].(string)
	}
	if roles[successorID] != "owner" {
		t.Fatalf("successor role = %q, want owner", roles[successorID])
	}
	if roles[owner.UserID] != "admin" {
		t.Fatalf("previous owner role = %q, want admin", roles[owner.UserID])
	}

	// The previous owner's still-valid access token is rejected because the
	// service re-checks the stored role, not the JWT claim.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/users/"+successorID+"/transfer-owner", owner.Token, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("demoted owner transfer status = %d, want 403", status)
	}
}

func TestCheckoutAppliesConfiguredTax(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)

	previous := h.app.Cfg.TaxRatePercent
	h.app.Cfg.TaxRatePercent = 11
	defer func() { h.app.Cfg.TaxRatePercent = previous }()

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", s.Token, map[string]any{
		"plan_id": "business", "interval": "monthly", "provider": "manual",
	}, nil)
	if status != 201 && status != 200 {
		t.Fatalf("checkout = %d: %s", status, raw)
	}
	tax, _ := getMap(env, "data", "invoice", "tax").(float64)
	total, _ := getMap(env, "data", "invoice", "total").(float64)
	if tax != 87890 {
		t.Fatalf("tax = %v, want 87890 (11%% of 799000)", tax)
	}
	if total != 886890 {
		t.Fatalf("total = %v, want 886890", total)
	}
}

func TestPlatformPlanUpdate(t *testing.T) {
	h := requireSuite(t)
	token := h.platformLogin(t)

	status, _, raw := h.do(t, http.MethodPatch, "/api/v1/platform/plans/pro", token, map[string]any{
		"max_products": 4321,
	}, nil)
	if status != 200 {
		t.Fatalf("plan update = %d: %s", status, raw)
	}
	defer func() {
		_, _, _ = h.do(t, http.MethodPatch, "/api/v1/platform/plans/pro", token, map[string]any{
			"max_products": 5000,
		}, nil)
	}()

	status, env, raw := h.do(t, http.MethodGet, "/api/v1/plans", token, nil, nil)
	if status != 200 {
		t.Fatalf("plans = %d: %s", status, raw)
	}
	found := false
	for _, item := range env["data"].([]any) {
		plan := item.(map[string]any)
		if plan["id"] == "pro" {
			found = true
			if plan["max_products"].(float64) != 4321 {
				t.Fatalf("pro max_products = %v, want 4321", plan["max_products"])
			}
		}
	}
	if !found {
		t.Fatal("pro plan missing from catalogue")
	}
}
