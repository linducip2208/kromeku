package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWooCommerceLockAndUnpublish(t *testing.T) {
	if dbReason != "" {
		t.Skip(dbReason)
	}
	t.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "true")
	var lastStatus string

	woo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `{"id":880,"sku":"LOCK-1","permalink":"https://shop.example.com/p/880","status":"draft"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/880":
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			if s, ok := payload["status"].(string); ok {
				lastStatus = s
			}
			_, _ = io.WriteString(w, `{"id":880,"sku":"LOCK-1","permalink":"https://shop.example.com/p/880","status":"draft"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"rest_no_route","message":"no route"}`)
		}
	}))
	defer woo.Close()

	s := suite.register(t)
	status, env, raw := suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores", s.Token, map[string]any{
		"name": "Lock Store", "base_url": woo.URL, "consumer_key": "ck", "consumer_secret": "cs",
		"default_status": "draft",
	}, nil)
	if status != 201 {
		t.Fatalf("create store %d: %s", status, raw)
	}
	storeID := env["data"].(map[string]any)["id"].(string)
	productID := insertProduct(t, s.TenantID, "Lock Product", 15000, nil, "active", 80)

	if _, err := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft"); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// Hold the advisory lock on a separate connection; a concurrent publish must
	// fail with the lock code instead of creating a duplicate remote product.
	lockName := "woo:" + storeID + ":" + productID
	conn, err := suite.app.DB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got int
	if err := conn.QueryRowContext(context.Background(), `SELECT GET_LOCK(?, 0)`, lockName).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("could not acquire test lock: %d", got)
	}
	_, lockErr := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft")
	_, _ = conn.ExecContext(context.Background(), `SELECT RELEASE_LOCK(?)`, lockName)
	_ = conn.Close()
	if lockErr == nil {
		t.Fatal("expected publish to fail while the product/store lock is held")
	}

	status, _, raw = suite.do(t, http.MethodPost,
		"/api/v1/woocommerce/stores/"+storeID+"/products/"+productID+"/unpublish", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("unpublish %d: %s", status, raw)
	}
	if lastStatus != "draft" {
		t.Fatalf("remote status = %q, want draft", lastStatus)
	}
	var mapStatus string
	if err := suite.app.DB.QueryRow(`SELECT status FROM woocommerce_product_map WHERE store_id=? AND product_id=?`, storeID, productID).Scan(&mapStatus); err != nil {
		t.Fatal(err)
	}
	if mapStatus != "unpublished" {
		t.Fatalf("map status = %q", mapStatus)
	}
}
