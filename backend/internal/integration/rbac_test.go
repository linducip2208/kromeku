package integration_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"universalscraper/internal/ids"
)

func (h *harness) createMember(t *testing.T, tenantSession session, role, email, password string) {
	t.Helper()
	status, _, raw := h.do(t, http.MethodPost, "/api/v1/users", tenantSession.Token, map[string]any{
		"name": "Member " + role, "email": email, "password": password, "role": role,
	}, nil)
	if status != 201 {
		t.Fatalf("create %s = %d: %s", role, status, raw)
	}
}

func (h *harness) loginAs(t *testing.T, email, password string) string {
	t.Helper()
	status, env, raw := h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": email, "password": password,
	}, nil)
	if status != 200 {
		t.Fatalf("login %s = %d: %s", email, status, raw)
	}
	return getMap(env, "data", "access_token").(string)
}

func TestRolePermissionMatrix(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	managerEmail := "manager-" + suffix + "@test.local"
	h.createMember(t, owner, "manager", managerEmail, "ManagerPassword123!")
	managerToken := h.loginAs(t, managerEmail, "ManagerPassword123!")

	// Managers do not publish by default.
	status, _, raw := h.do(t, http.MethodPost, "/api/v1/woocommerce/publish", managerToken, map[string]any{
		"store_ids": []string{"missing"}, "product_ids": []string{"missing"}, "status": "draft",
	}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("manager publish before grant = %d, want 403: %s", status, raw)
	}

	// The owner grants publish:execute to the manager.
	status, env, raw := h.do(t, http.MethodGet, "/api/v1/roles", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("list roles = %d: %s", status, raw)
	}
	var managerPerms []string
	for _, item := range env["data"].([]any) {
		role := item.(map[string]any)
		if role["key"] == "manager" {
			for _, p := range role["permissions"].([]any) {
				managerPerms = append(managerPerms, p.(string))
			}
		}
	}
	if len(managerPerms) == 0 {
		t.Fatal("manager role missing or empty")
	}
	managerPerms = append(managerPerms, "publish:execute")
	status, _, raw = h.do(t, http.MethodPatch, "/api/v1/roles/manager", owner.Token, map[string]any{
		"permissions": managerPerms,
	}, nil)
	if status != 200 {
		t.Fatalf("grant publish = %d: %s", status, raw)
	}

	// The permission now passes the gate; the request fails later because the
	// store does not exist, which proves authorization succeeded.
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/woocommerce/publish", managerToken, map[string]any{
		"store_ids": []string{"missing"}, "product_ids": []string{"missing"}, "status": "draft",
	}, nil)
	if status == http.StatusForbidden {
		t.Fatalf("manager publish after grant still forbidden: %s", raw)
	}

	// Owner is immutable.
	status, _, _ = h.do(t, http.MethodPatch, "/api/v1/roles/owner", owner.Token, map[string]any{
		"permissions": []string{"products:read"},
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("owner role edit = %d, want 409", status)
	}

	// An admin can lose member management, and only the owner retains recovery.
	adminEmail := "admin-" + suffix + "@test.local"
	h.createMember(t, owner, "admin", adminEmail, "AdminPassword123!")
	adminToken := h.loginAs(t, adminEmail, "AdminPassword123!")

	status, _, raw = h.do(t, http.MethodPatch, "/api/v1/roles/admin", adminToken, map[string]any{
		"permissions": []string{"products:read", "billing:manage"},
	}, nil)
	if status != 200 {
		t.Fatalf("narrow admin = %d: %s", status, raw)
	}
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/users/invitations", adminToken, map[string]any{
		"email": "blocked-" + suffix + "@test.local", "role": "viewer",
	}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("narrowed admin invite = %d, want 403: %s", status, raw)
	}
	// Owner always passes.
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/users/invitations", owner.Token, map[string]any{
		"email": "allowed-" + suffix + "@test.local", "role": "viewer",
	}, nil)
	if status != 201 {
		t.Fatalf("owner invite = %d: %s", status, raw)
	}
}

func (h *harness) insertStore(t *testing.T, tenantID, name string) string {
	t.Helper()
	id := ids.New()
	_, err := h.app.DB.Exec(`INSERT INTO woocommerce_stores
		(id, tenant_id, name, base_url, consumer_key, consumer_secret, status, verify_ssl, api_version,
		 sync_price, sync_stock, sync_description, sync_images, default_status, created_at, updated_at)
		VALUES (?,?,?,?,?,?,'active',0,'wc/v3',1,1,0,0,'draft',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
		id, tenantID, name, "https://"+name+".example.test", "test-key", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStoreAccessScope(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())

	storeA := h.insertStore(t, owner.TenantID, "store-a-"+suffix)
	storeB := h.insertStore(t, owner.TenantID, "store-b-"+suffix)

	analystEmail := "analyst-" + suffix + "@test.local"
	h.createMember(t, owner, "analyst", analystEmail, "AnalystPassword123!")
	analystToken := h.loginAs(t, analystEmail, "AnalystPassword123!")

	// Without grants the analyst sees every store (historical behaviour).
	status, env, raw := h.do(t, http.MethodGet, "/api/v1/woocommerce/stores", analystToken, nil, nil)
	if status != 200 {
		t.Fatalf("stores before grant = %d: %s", status, raw)
	}
	if n := len(env["data"].([]any)); n != 2 {
		t.Fatalf("stores before grant = %d, want 2", n)
	}

	// Narrow the analyst to store A only.
	status, _, raw = h.do(t, http.MethodPut, "/api/v1/woocommerce/stores/"+storeA+"/access", owner.Token, map[string]any{
		"user_id": h.userIDByEmail(t, owner.TenantID, analystEmail), "level": "publish",
	}, nil)
	if status != 200 {
		t.Fatalf("grant store access = %d: %s", status, raw)
	}
	status, env, raw = h.do(t, http.MethodGet, "/api/v1/woocommerce/stores", analystToken, nil, nil)
	if status != 200 {
		t.Fatalf("stores after grant = %d: %s", status, raw)
	}
	list := env["data"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["id"] != storeA {
		t.Fatalf("restricted store list = %v, want only %s", list, storeA)
	}

	// Store B is now denied.
	status, _, raw = h.do(t, http.MethodGet, "/api/v1/woocommerce/stores/"+storeB, analystToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("store B read = %d, want 403: %s", status, raw)
	}
	// Publishing to store B is denied before any remote call.
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/woocommerce/publish", analystToken, map[string]any{
		"store_ids": []string{storeB}, "product_ids": []string{"x"}, "status": "draft",
	}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("store B publish = %d, want 403: %s", status, raw)
	}
}

func (h *harness) userIDByEmail(t *testing.T, tenantID, email string) string {
	t.Helper()
	var id string
	if err := h.app.DB.QueryRow(`SELECT id FROM users WHERE tenant_id=? AND email=?`, tenantID, email).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}
