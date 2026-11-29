package integration_test

import (
	"net/http"
	"testing"
)

func TestScopedCredentialsAndRBAC(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)

	// Create a read-only API key.
	status, env, raw := h.do(t, http.MethodPost, "/api/v1/api-keys", owner.Token, map[string]any{
		"name": "Read only", "scopes": []string{"products:read"}, "expires_in_days": 30,
	}, nil)
	if status != 201 {
		t.Fatalf("create api key: %d %s", status, raw)
	}
	apiKey := getMap(env, "data", "token").(string)

	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/products", apiKey, nil, nil); status != 200 {
		t.Fatalf("scoped key read status = %d", status)
	}
	status, env, _ = h.do(t, http.MethodPost, "/api/v1/products", apiKey, productPayload("Scoped Write", "https://fixture.example.com/scoped-"+owner.TenantID), nil)
	if status != 403 {
		t.Fatalf("scoped key write status = %d, want 403", status)
	}
	if code := getMap(env, "error", "code"); code != "insufficient_scope" {
		t.Fatalf("scope error code = %v", code)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/analytics/overview", apiKey, nil, nil); status != 403 {
		t.Fatalf("unscoped analytics status = %d", status)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/subscriptions", apiKey, nil, nil); status != 403 {
		t.Fatalf("api key reached billing: %d", status)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/users", apiKey, nil, nil); status != 403 {
		t.Fatalf("api key listed users: %d", status)
	}

	// Extension token is scoped to the extension surface, not billing/users.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/extension/sessions", "", map[string]any{
		"email": owner.Email, "password": "TestPassword123!", "device_label": "RBAC test", "browser": "Chrome",
	}, nil)
	if status != 201 {
		t.Fatalf("extension login: %d %s", status, raw)
	}
	extToken := getMap(env, "data", "token").(string)
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/extension/me", extToken, nil, nil); status != 200 {
		t.Fatalf("extension me: %d", status)
	}
	if status, _, _ := h.do(t, http.MethodPost, "/api/v1/products", extToken, productPayload("Ext Token", "https://fixture.example.com/ext-"+owner.TenantID), nil); status != 201 {
		t.Fatalf("extension product write: %d", status)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/subscriptions", extToken, nil, nil); status != 403 {
		t.Fatalf("extension token reached billing: %d", status)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/users", extToken, nil, nil); status != 403 {
		t.Fatalf("extension token listed users: %d", status)
	}

	// Viewer role: read-only catalog access, no writes, no admin endpoints.
	viewerEmail := "viewer-" + owner.TenantID + "@test.local"
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/users", owner.Token, map[string]any{
		"name": "Viewer User", "email": viewerEmail, "password": "ViewerPass123!", "role": "viewer",
	}, nil)
	if status != 201 {
		t.Fatalf("create viewer: %d %s", status, raw)
	}
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": viewerEmail, "password": "ViewerPass123!",
	}, nil)
	if status != 200 {
		t.Fatalf("viewer login: %d %s", status, raw)
	}
	viewerToken := getMap(env, "data", "access_token").(string)
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/products", viewerToken, nil, nil); status != 200 {
		t.Fatalf("viewer read status = %d", status)
	}
	if status, _, _ := h.do(t, http.MethodPost, "/api/v1/products", viewerToken, productPayload("Viewer Write", "https://fixture.example.com/viewer-"+owner.TenantID), nil); status != 403 {
		t.Fatalf("viewer write status = %d", status)
	}
	if status, _, _ := h.do(t, http.MethodPost, "/api/v1/sources", viewerToken, map[string]any{"name": "Nope", "connector": "generic", "base_url": "https://nope.example.com"}, nil); status != 403 {
		t.Fatalf("viewer source write status = %d", status)
	}
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/analytics/overview", viewerToken, nil, nil); status != 200 {
		t.Fatalf("viewer analytics status = %d", status)
	}
	if status, _, _ := h.do(t, http.MethodPost, "/api/v1/users/invitations", viewerToken, map[string]any{"email": "x@test.local", "role": "viewer"}, nil); status != 403 {
		t.Fatalf("viewer invite status = %d", status)
	}
}
