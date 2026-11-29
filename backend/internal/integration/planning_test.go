package integration_test

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestPlanningCampaignScheduleAndTasks(t *testing.T) {
	h := requireSuite(t)
	owner := h.register(t)

	status, env, raw := h.do(t, http.MethodPost, "/api/v1/products", owner.Token,
		productPayload("Planned Product", "https://fixture.example.com/planned-"+owner.TenantID), nil)
	if status != 201 {
		t.Fatalf("product = %d: %s", status, raw)
	}
	productID := getMap(env, "data", "product", "id").(string)
	storeID := h.insertStore(t, owner.TenantID, "planning-store-"+owner.TenantID)

	// Campaign CRUD + membership.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/planning/campaigns", owner.Token, map[string]any{
		"name": "12.12 Flash Sale", "status": "active", "description": "Year-end push",
	}, nil)
	if status != 201 {
		t.Fatalf("campaign = %d: %s", status, raw)
	}
	campaignID := getMap(env, "data", "id").(string)

	status, _, raw = h.do(t, http.MethodPost, "/api/v1/planning/campaigns/"+campaignID+"/products", owner.Token, map[string]any{
		"product_ids": []string{productID},
	}, nil)
	if status != 201 {
		t.Fatalf("campaign product = %d: %s", status, raw)
	}
	status, env, raw = h.do(t, http.MethodGet, "/api/v1/planning/campaigns/"+campaignID, owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("campaign detail = %d: %s", status, raw)
	}
	products := getMap(env, "data", "products").([]any)
	if len(products) != 1 {
		t.Fatalf("campaign products = %d, want 1", len(products))
	}

	// Scheduling works on a paid plan.
	runAt := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/planning/schedules", owner.Token, map[string]any{
		"product_id": productID, "store_id": storeID, "campaign_id": campaignID, "run_at": runAt,
	}, nil)
	if status != 201 {
		t.Fatalf("schedule = %d: %s", status, raw)
	}
	scheduleID := getMap(env, "data", "id").(string)

	status, env, raw = h.do(t, http.MethodGet, "/api/v1/planning/schedules", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("schedules = %d: %s", status, raw)
	}
	if n := len(env["data"].([]any)); n != 1 {
		t.Fatalf("schedules = %d, want 1", n)
	}

	status, env, raw = h.do(t, http.MethodGet, "/api/v1/planning/summary", owner.Token, nil, nil)
	if status != 200 {
		t.Fatalf("summary = %d: %s", status, raw)
	}
	if scheduled, _ := getMap(env, "data", "scheduled").(float64); scheduled != 1 {
		t.Fatalf("summary scheduled = %v, want 1", scheduled)
	}

	// The dispatcher claims a due item. The product may fail preflight (it has
	// no category/image mapping) but it must never stay "scheduled".
	if _, err := h.app.DB.Exec(`UPDATE publish_schedules SET run_at=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 1 MINUTE) WHERE id=?`, scheduleID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Planning.DispatchDue(context.Background()); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	var dispatchStatus string
	if err := h.app.DB.QueryRow(`SELECT status FROM publish_schedules WHERE id=?`, scheduleID).Scan(&dispatchStatus); err != nil {
		t.Fatal(err)
	}
	if dispatchStatus == "scheduled" {
		t.Fatal("due schedule was not claimed by the dispatcher")
	}

	// A queued item can be canceled; a failed item can also be rescheduled first.
	switch dispatchStatus {
	case "queued":
		status, _, raw = h.do(t, http.MethodPatch, "/api/v1/planning/schedules/"+scheduleID, owner.Token, map[string]any{
			"status": "canceled",
		}, nil)
		if status != 200 {
			t.Fatalf("cancel queued schedule = %d: %s", status, raw)
		}
	case "failed":
		status, _, raw = h.do(t, http.MethodPatch, "/api/v1/planning/schedules/"+scheduleID, owner.Token, map[string]any{
			"run_at": time.Now().UTC().Add(3 * time.Hour).Format(time.RFC3339),
		}, nil)
		if status != 200 {
			t.Fatalf("reschedule = %d: %s", status, raw)
		}
		status, _, raw = h.do(t, http.MethodPatch, "/api/v1/planning/schedules/"+scheduleID, owner.Token, map[string]any{
			"status": "canceled",
		}, nil)
		if status != 200 {
			t.Fatalf("cancel failed schedule = %d: %s", status, raw)
		}
	case "done":
		// Already published by the dispatcher; nothing left to cancel.
	default:
		t.Fatalf("unexpected dispatch status %q", dispatchStatus)
	}

	// Tasks can be created, assigned and completed.
	status, env, raw = h.do(t, http.MethodPost, "/api/v1/planning/tasks", owner.Token, map[string]any{
		"title": "Review flash sale prices", "priority": "high", "assignee_id": owner.UserID,
	}, nil)
	if status != 201 {
		t.Fatalf("task = %d: %s", status, raw)
	}
	taskID := getMap(env, "data", "id").(string)
	status, _, raw = h.do(t, http.MethodPatch, "/api/v1/planning/tasks/"+taskID, owner.Token, map[string]any{
		"status": "done",
	}, nil)
	if status != 200 {
		t.Fatalf("complete task = %d: %s", status, raw)
	}

	// Free plan can still use campaigns and tasks but not scheduling.
	h.setPlan(t, owner.TenantID, "free")
	status, _, raw = h.do(t, http.MethodPost, "/api/v1/planning/schedules", owner.Token, map[string]any{
		"product_id": productID, "store_id": storeID, "run_at": runAt,
	}, nil)
	if status != http.StatusPaymentRequired {
		t.Fatalf("free schedule = %d, want 402: %s", status, raw)
	}
}
