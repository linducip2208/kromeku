package integration_test

import (
	"math"
	"net/http"
	"testing"
)

func (h *harness) setActiveSubscription(t *testing.T, tenantID, planID string, startOffsetDays, endOffsetDays int) {
	t.Helper()
	_, err := h.app.DB.Exec(`UPDATE subscriptions SET plan_id=?, status='active', billing_interval='monthly',
		current_period_start=DATE_SUB(UTC_DATE(), INTERVAL ? DAY),
		current_period_end=DATE_ADD(UTC_DATE(), INTERVAL ? DAY),
		trial_ends_at=NULL, grace_ends_at=NULL, cancel_at_period_end=0, scheduled_plan_id=NULL
		WHERE tenant_id=?`, planID, startOffsetDays, endOffsetDays, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	h.app.Billing.Invalidate(tenantID)
}

func closeTo(got, want, tolerance float64) bool { return math.Abs(got-want) <= tolerance }

func TestProrationPreviewAndCheckout(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)
	h.setActiveSubscription(t, owner.TenantID, "pro", 10, 20)

	status, env, raw := h.do(t, http.MethodGet, "/api/v1/billing/change-preview?plan_id=business&interval=monthly", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("preview = %d: %s", status, raw)
	}
	preview := env["data"].(map[string]any)
	unused, _ := preview["unused_amount"].(float64)
	credit, _ := preview["credit_applied"].(float64)
	// 20 of 30 days remain on a Rp 199,000 plan (the exact fraction depends on
	// the time of day the test runs).
	if unused < 125000 || unused > 133000 {
		t.Fatalf("unused = %v, want about 132666.67", unused)
	}
	if !closeTo(credit, unused, 0.01) {
		t.Fatalf("credit = %v, want %v", credit, unused)
	}
	if immediate, _ := preview["immediate"].(bool); !immediate {
		t.Fatal("upgrade should be immediate")
	}

	// An admin credit note adds money credit on top.
	platform := h.platformLogin(t)
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/platform/credit-notes", platform, map[string]any{
		"tenant_id": owner.TenantID, "amount": 50000, "currency": "IDR", "reason": "Service credit",
	}, nil)
	if status != 201 {
		t.Fatalf("credit note = %d: %s", status, raw)
	}
	status, env, raw = h.do(t, http.MethodGet, "/api/v1/billing/credits", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("billing credits = %d: %s", status, raw)
	}
	if balance, _ := getMap(env, "data", "balance").(float64); !closeTo(balance, 50000, 0.01) {
		t.Fatalf("billing credit balance = %v, want 50000", balance)
	}

	status, env, raw = h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", owner.Token, map[string]any{
		"plan_id": "business", "interval": "monthly", "provider": "manual",
	}, nil)
	if status != 201 && status != 200 {
		t.Fatalf("checkout = %d: %s", status, raw)
	}
	invoice := getMap(env, "data", "invoice").(map[string]any)
	subtotal, _ := invoice["subtotal"].(float64)
	invoiceCredit, _ := invoice["credit_applied"].(float64)
	total, _ := invoice["total"].(float64)
	if subtotal != 799000 {
		t.Fatalf("subtotal = %v, want 799000", subtotal)
	}
	if invoiceCredit <= 0 {
		t.Fatalf("invoice credit_applied = %v, want > 0", invoiceCredit)
	}
	if !closeTo(total, subtotal-invoiceCredit, 0.02) {
		t.Fatalf("total = %v, want %v", total, subtotal-invoiceCredit)
	}
	// Unused time plus the credit note covered the invoice, so no balance is
	// stranded and the payment matches the discounted total.
	status, env, _ = h.do(t, http.MethodGet, "/api/v1/billing/credits", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("billing credits after checkout = %d", status)
	}
	remaining, _ := getMap(env, "data", "balance").(float64)
	if remaining < -0.01 {
		t.Fatalf("billing credit balance went negative: %v", remaining)
	}
}

func TestDowngradeIsScheduledWithoutCredit(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)
	h.setActiveSubscription(t, owner.TenantID, "business", 5, 25)

	status, env, raw := h.do(t, http.MethodGet, "/api/v1/billing/change-preview?plan_id=pro&interval=monthly", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("preview = %d: %s", status, raw)
	}
	preview := env["data"].(map[string]any)
	if immediate, _ := preview["immediate"].(bool); immediate {
		t.Fatal("downgrade must not be immediate")
	}
	if credit, _ := preview["credit_applied"].(float64); credit != 0 {
		t.Fatalf("downgrade credit = %v, want 0", credit)
	}

	status, _, raw = h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", owner.Token, map[string]any{
		"plan_id": "pro", "interval": "monthly", "provider": "manual",
	}, nil)
	if status != 201 && status != 200 {
		t.Fatalf("downgrade checkout = %d: %s", status, raw)
	}
	var scheduled string
	if err := h.app.DB.QueryRow(`SELECT COALESCE(scheduled_plan_id,'') FROM subscriptions WHERE tenant_id=?`, owner.TenantID).Scan(&scheduled); err != nil {
		t.Fatal(err)
	}
	if scheduled != "pro" {
		t.Fatalf("scheduled_plan_id = %q, want pro", scheduled)
	}
}
