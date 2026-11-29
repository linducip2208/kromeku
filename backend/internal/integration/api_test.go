package integration_test

import (
	"net/http"
	"testing"
	"time"

	"universalscraper/internal/queue"
)

func TestAuthTenantIsolation(t *testing.T) {
	h := requireSuite(t)
	a := h.register(t)
	b := h.register(t)

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/products", a.Token, productPayload("Isolated Product", "https://fixture.example.com/isolated-"+a.TenantID), nil)
	if status != 201 {
		t.Fatalf("ingest: %d %s", status, raw)
	}
	productID := getMap(env, "data", "product", "id").(string)

	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/products/"+productID, b.Token, nil, nil); status != 404 {
		t.Fatalf("cross-tenant read status = %d, want 404", status)
	}
	if status, _, _ := h.do(t, http.MethodPatch, "/api/v1/products/"+productID, b.Token, map[string]any{"price": 1}, nil); status != 404 {
		t.Fatalf("cross-tenant write status = %d, want 404", status)
	}
	status, env, _ = h.do(t, http.MethodGet, "/api/v1/products", b.Token, nil, nil)
	if status != 200 {
		t.Fatalf("list failed: %d", status)
	}
	if list, ok := env["data"].([]any); ok && len(list) != 0 {
		t.Fatalf("tenant B sees %d products from tenant A", len(list))
	}
	// A can read its own product.
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/products/"+productID, a.Token, nil, nil); status != 200 {
		t.Fatalf("owner read failed: %d", status)
	}
}

func TestProductDedupeAndHistory(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)
	payload := productPayload("Dedupe Product", "https://fixture.example.com/dedupe-"+s.TenantID)

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/products", s.Token, payload, nil)
	if status != 201 {
		t.Fatalf("first ingest: %d %s", status, raw)
	}
	firstID := getMap(env, "data", "product", "id").(string)
	if created, _ := getMap(env, "data", "created").(bool); !created {
		t.Fatal("first ingest should report created=true")
	}

	status, env, raw = h.do(t, http.MethodPost, "/api/v1/products", s.Token, payload, nil)
	if status != 200 {
		t.Fatalf("second ingest status: %d %s", status, raw)
	}
	if created, _ := getMap(env, "data", "created").(bool); created {
		t.Fatal("duplicate URL created a second product")
	}
	if id := getMap(env, "data", "product", "id").(string); id != firstID {
		t.Fatalf("duplicate URL produced a different id")
	}

	// Same SKU, different URL -> flagged duplicate, never silently merged.
	second := payload
	second["url"] = "https://fixture.example.com/dedupe-other-" + s.TenantID
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/products", s.Token, second, nil)
	if status != 201 {
		t.Fatalf("sku duplicate ingest: %d %s", status, raw)
	}
	if dup := getMap(env, "data", "duplicate_of"); dup != firstID {
		t.Fatalf("duplicate_of = %v, want %s", dup, firstID)
	}

	status, env, _ = h.do(t, http.MethodPatch, "/api/v1/products/"+firstID, s.Token, map[string]any{"price": 90000, "stock": 4}, nil)
	if status != 200 {
		t.Fatalf("update failed: %d", status)
	}
	status, env, raw = h.do(t, http.MethodGet, "/api/v1/products/"+firstID+"/history", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("history: %d %s", status, raw)
	}
	entries := env["data"].([]any)
	foundPrice := false
	for _, e := range entries {
		m := e.(map[string]any)
		if m["change_type"] == "price" {
			foundPrice = true
		}
	}
	if !foundPrice {
		t.Fatalf("price change not recorded in history: %v", entries)
	}
}

func TestQuotaEnforcement(t *testing.T) {
	h := requireSuite(t)
	h.createTinyPlan(t)

	// Product quota.
	s := h.register(t)
	h.setPlan(t, s.TenantID, "tiny")
	h.setCreditBalance(t, s.TenantID, 50)
	status, _, raw := h.do(t, http.MethodPost, "/api/v1/products", s.Token, productPayload("Quota One", "https://fixture.example.com/q1-"+s.TenantID), nil)
	if status != 201 {
		t.Fatalf("first product: %d %s", status, raw)
	}
	status, env, _ := h.do(t, http.MethodPost, "/api/v1/products", s.Token, productPayload("Quota Two", "https://fixture.example.com/q2-"+s.TenantID), nil)
	if status != 402 {
		t.Fatalf("second product status = %d, want 402", status)
	}
	if code := getMap(env, "error", "code"); code != "quota_exceeded" {
		t.Fatalf("error code = %v", code)
	}

	// Credit enforcement.
	c := h.register(t)
	h.setPlan(t, c.TenantID, "tiny")
	h.setCreditBalance(t, c.TenantID, 0)
	status, env, _ = h.do(t, http.MethodPost, "/api/v1/products", c.Token, productPayload("No Credits", "https://fixture.example.com/nc-"+c.TenantID), nil)
	if status != 402 {
		t.Fatalf("no-credit status = %d, want 402", status)
	}
	if code := getMap(env, "error", "code"); code != "insufficient_credits" {
		t.Fatalf("error code = %v", code)
	}

	// Job quota: max_jobs_per_month = 1, submitting 2 URLs is rejected atomically.
	j := h.register(t)
	h.setPlan(t, j.TenantID, "tiny")
	h.setCreditBalance(t, j.TenantID, 100)
	status, env, _ = h.do(t, http.MethodPost, "/api/v1/extractions/batch", j.Token, map[string]any{
		"urls": []string{"https://fixture.example.com/a", "https://fixture.example.com/b"},
	}, nil)
	if status != 402 {
		t.Fatalf("batch over quota status = %d, want 402", status)
	}
	if code := getMap(env, "error", "code"); code != "quota_exceeded" {
		t.Fatalf("batch error code = %v", code)
	}

	// Seat quota.
	status, env, _ = h.do(t, http.MethodPost, "/api/v1/users/invitations", s.Token, map[string]any{
		"email": "extra-" + s.TenantID + "@test.local", "role": "analyst",
	}, nil)
	if status != 402 {
		t.Fatalf("seat quota status = %d, want 402", status)
	}

	// Source quota.
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/sources", s.Token, map[string]any{
		"name": "Source One", "connector": "generic", "base_url": "https://one.example.com",
	}, nil)
	if status != 201 {
		t.Fatalf("first source status = %d", status)
	}
	status, _, _ = h.do(t, http.MethodPost, "/api/v1/sources", s.Token, map[string]any{
		"name": "Source Two", "connector": "generic", "base_url": "https://two.example.com",
	}, nil)
	if status != 402 {
		t.Fatalf("second source status = %d, want 402", status)
	}
}

func TestSubscriptionCheckoutAndWebhook(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", s.Token, map[string]any{
		"plan_id": "business", "interval": "monthly", "provider": "hmac",
	}, nil)
	if status != 201 {
		t.Fatalf("checkout: %d %s", status, raw)
	}
	number := getMap(env, "data", "invoice", "number").(string)
	total := getMap(env, "data", "invoice", "total").(float64)

	// Unsigned / invalid signature must be rejected.
	badBody := []byte(`{"event_id":"bad","invoice_number":"` + number + `","status":"succeeded","amount":1,"currency":"IDR"}`)
	req, _ := http.NewRequest(http.MethodPost, h.server.URL+"/api/v1/webhooks/payments/hmac", newReader(badBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature", "t=1,v1=deadbeef")
	resp, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("invalid signature status = %d, want 401", resp.StatusCode)
	}

	// Valid payment activates the plan and grants credits.
	payload := map[string]any{
		"event_id": "evt-" + s.TenantID, "invoice_number": number, "provider_ref": "trx-1",
		"status": "succeeded", "amount": total, "currency": "IDR", "method": "va",
	}
	body, headers := signedWebhook("test-webhook-secret", payload)
	status, env, raw = h.postRaw("/api/v1/webhooks/payments/hmac", body, headers)
	if status != 200 {
		t.Fatalf("webhook: %d %s", status, raw)
	}
	status, env, raw = h.do(t, http.MethodGet, "/api/v1/subscriptions", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("subscriptions: %d %s", status, raw)
	}
	if plan := getMap(env, "data", "entitlements", "plan_id"); plan != "business" {
		t.Fatalf("plan = %v, want business", plan)
	}
	if st := getMap(env, "data", "subscription", "status"); st != "active" {
		t.Fatalf("subscription status = %v", st)
	}

	// Replay is idempotent.
	status, env, _ = h.postRaw("/api/v1/webhooks/payments/hmac", body, headers)
	if status != 200 {
		t.Fatalf("replay status = %d", status)
	}
	if st := getMap(env, "data", "status"); st != "already_processed" {
		t.Fatalf("replay status = %v", st)
	}

	// Amount mismatch is rejected and does not mark the invoice paid.
	m := h.register(t)
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/subscriptions/checkout", m.Token, map[string]any{
		"plan_id": "pro", "interval": "monthly", "provider": "hmac",
	}, nil)
	if status != 201 {
		t.Fatalf("checkout2: %d %s", status, raw)
	}
	number2 := getMap(env, "data", "invoice", "number").(string)
	payload2 := map[string]any{"event_id": "evt-mismatch-" + m.TenantID, "invoice_number": number2,
		"status": "succeeded", "amount": 1.0, "currency": "IDR"}
	body2, headers2 := signedWebhook("test-webhook-secret", payload2)
	status, _, _ = h.postRaw("/api/v1/webhooks/payments/hmac", body2, headers2)
	if status != 422 {
		t.Fatalf("mismatch status = %d, want 422", status)
	}
	status, env, _ = h.do(t, http.MethodGet, "/api/v1/invoices", m.Token, nil, nil)
	list := env["data"].([]any)
	if len(list) > 0 && list[0].(map[string]any)["status"] == "paid" {
		t.Fatal("invoice marked paid despite amount mismatch")
	}
}

func TestPlatformSuspensionEnforced(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)
	admin := h.platformLogin(t)

	status, _, raw := h.do(t, http.MethodPost, "/api/v1/platform/tenants/"+s.TenantID+"/suspend", admin, map[string]any{"reason": "policy review"}, nil)
	if status != 200 {
		t.Fatalf("suspend: %d %s", status, raw)
	}
	status, env, _ := h.do(t, http.MethodPost, "/api/v1/products", s.Token, productPayload("Suspended", "https://fixture.example.com/sus-"+s.TenantID), nil)
	if status != 403 {
		t.Fatalf("suspended write status = %d, want 403", status)
	}
	if code := getMap(env, "error", "code"); code != "tenant_suspended" {
		t.Fatalf("error code = %v", code)
	}
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/platform/tenants/"+s.TenantID+"/reactivate", admin, nil, nil)
	if status != 200 {
		t.Fatalf("reactivate: %d %s", status, raw)
	}
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/products", s.Token, productPayload("Reactivated", "https://fixture.example.com/react-"+s.TenantID), nil)
	if status != 201 {
		t.Fatalf("post-reactivation ingest: %d %s", status, raw)
	}
	// Tenant members cannot reach the platform console.
	if status, _, _ := h.do(t, http.MethodGet, "/api/v1/platform/stats", s.Token, nil, nil); status != 403 {
		t.Fatalf("tenant accessed platform console: %d", status)
	}
}

func TestQueueClaimRetryCancel(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)
	ctx := t.Context()

	job1, _, err := h.app.Queue.Enqueue(ctx, queue.EnqueueInput{TenantID: s.TenantID, Type: "test.job", Payload: map[string]any{"n": 1}, MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	job2, _, err := h.app.Queue.Enqueue(ctx, queue.EnqueueInput{TenantID: s.TenantID, Type: "test.job", Payload: map[string]any{"n": 2}, MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := h.app.Queue.Claim(ctx, "test-worker", []string{"default"}, 1)
	if err != nil || claimed == nil {
		t.Fatalf("first claim: %v %v", claimed, err)
	}
	second, err := h.app.Queue.Claim(ctx, "test-worker", []string{"default"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if second != nil {
		t.Fatalf("tenant concurrency limit not enforced: claimed %s", second.ID)
	}
	if err := h.app.Queue.Complete(ctx, claimed.ID, map[string]any{"ok": true}); err != nil {
		t.Fatal(err)
	}
	next, err := h.app.Queue.Claim(ctx, "test-worker", []string{"default"}, 1)
	if err != nil || next == nil {
		t.Fatalf("claim after complete: %v %v", next, err)
	}
	if next.ID != job1.ID && next.ID != job2.ID {
		t.Fatalf("unexpected job id %s", next.ID)
	}
	status, retryAt := h.app.Queue.Fail(ctx, next, errTest)
	if status != "queued" || !retryAt.After(time.Now()) {
		t.Fatalf("fail/backoff wrong: %s %v", status, retryAt)
	}
	job, err := h.app.Queue.Get(ctx, s.TenantID, next.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.Attempts != 1 || job.LastError == nil {
		t.Fatalf("job attempt/error not recorded: %+v", job)
	}
	if err := h.app.Queue.Cancel(ctx, s.TenantID, next.ID); err != nil {
		t.Fatal(err)
	}
	job, _ = h.app.Queue.Get(ctx, s.TenantID, next.ID)
	if job.Status != "canceled" {
		t.Fatalf("cancel status = %s", job.Status)
	}
}

var errTest = jsonError("test failure")

type jsonError string

func (e jsonError) Error() string { return string(e) }

func TestLifecycleTrialAndRenewal(t *testing.T) {
	h := requireSuite(t)
	s := h.register(t)
	ctx := t.Context()

	// Force the trial to have expired.
	_, err := h.app.DB.ExecContext(ctx, `UPDATE subscriptions SET status='trialing', plan_id='pro',
		trial_ends_at=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 1 DAY) WHERE tenant_id=?`, s.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	h.app.Billing.Invalidate(s.TenantID)
	if _, err := h.app.Billing.RunLifecycle(ctx); err != nil {
		t.Fatal(err)
	}
	status, env, _ := h.do(t, http.MethodGet, "/api/v1/subscriptions", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("subscriptions: %d", status)
	}
	if plan := getMap(env, "data", "entitlements", "plan_id"); plan != "free" {
		t.Fatalf("trial downgrade plan = %v, want free", plan)
	}

	// Active subscription past its period creates exactly one renewal invoice.
	r := h.register(t)
	_, err = h.app.DB.ExecContext(ctx, `UPDATE subscriptions SET status='active', plan_id='pro',
		current_period_end=DATE_SUB(CURRENT_DATE, INTERVAL 1 DAY), cancel_at_period_end=0, scheduled_plan_id=NULL,
		grace_ends_at=NULL WHERE tenant_id=?`, r.TenantID)
	if err != nil {
		t.Fatal(err)
	}
	h.app.Billing.Invalidate(r.TenantID)
	if _, err := h.app.Billing.RunLifecycle(ctx); err != nil {
		t.Fatal(err)
	}
	status, env, _ = h.do(t, http.MethodGet, "/api/v1/subscriptions", r.Token, nil, nil)
	if st := getMap(env, "data", "subscription", "status"); st != "past_due" {
		t.Fatalf("renewal status = %v, want past_due", st)
	}
	_, env, _ = h.do(t, http.MethodGet, "/api/v1/invoices", r.Token, nil, nil)
	invoices := env["data"].([]any)
	openCount := 0
	for _, inv := range invoices {
		if inv.(map[string]any)["status"] == "open" {
			openCount++
		}
	}
	if openCount != 1 {
		t.Fatalf("open invoices = %d, want 1", openCount)
	}
	// Idempotent replay.
	if _, err := h.app.Billing.RunLifecycle(ctx); err != nil {
		t.Fatal(err)
	}
	_, env, _ = h.do(t, http.MethodGet, "/api/v1/invoices", r.Token, nil, nil)
	invoices2 := env["data"].([]any)
	open2 := 0
	for _, inv := range invoices2 {
		if inv.(map[string]any)["status"] == "open" {
			open2++
		}
	}
	if open2 != openCount {
		t.Fatalf("lifecycle created duplicate invoices: %d -> %d", openCount, open2)
	}
}
