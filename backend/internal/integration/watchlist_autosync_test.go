package integration_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"universalscraper/internal/domain"
	"universalscraper/internal/products"
)

func TestAutoSyncWatchlistAndRemoteDiff(t *testing.T) {
	if dbReason != "" {
		t.Skip(dbReason)
	}
	t.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "true")

	woo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `{"id":990,"sku":"WATCH-1","permalink":"https://shop.example.com/p/990","status":"draft"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/990":
			_, _ = io.WriteString(w, `{"id":990,"sku":"WATCH-1","permalink":"https://shop.example.com/p/990","status":"draft"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products/990":
			_, _ = io.WriteString(w, `{"id":990,"name":"Watched","regular_price":"99999.00","sale_price":"","stock_quantity":1,"stock_status":"instock","status":"publish","permalink":"https://shop.example.com/p/990"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"rest_no_route","message":"no route"}`)
		}
	}))
	defer woo.Close()

	s := suite.register(t)
	status, env, raw := suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores", s.Token, map[string]any{
		"name": "Watch Store", "base_url": woo.URL, "consumer_key": "ck", "consumer_secret": "cs",
		"default_status": "draft", "auto_sync": true,
	}, nil)
	if status != 201 {
		t.Fatalf("create store %d: %s", status, raw)
	}
	storeID := env["data"].(map[string]any)["id"].(string)
	productID := insertProduct(t, s.TenantID, "Watched Product", 20000, nil, "active", 80)
	var productURL string
	if err := suite.app.DB.QueryRow(`SELECT source_url FROM products WHERE id=?`, productID).Scan(&productURL); err != nil {
		t.Fatal(err)
	}
	if _, err := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft"); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// Watch through the API.
	status, env, raw = suite.do(t, http.MethodPut, "/api/v1/products/"+productID+"/watch", s.Token, map[string]any{
		"interval_hours": 1, "enabled": true,
	}, nil)
	if status != 200 {
		t.Fatalf("watch %d: %s", status, raw)
	}
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/watchlist", s.Token, nil, nil)
	if status != 200 || len(env["data"].([]any)) != 1 {
		t.Fatalf("watchlist %d: %s", status, raw)
	}

	// Change price/stock via normal ingestion; the hook must notify and queue an
	// auto-sync for the mapped store.
	price := 21000.0
	stock := 4
	_, _, err := suite.app.Products.Ingest(context.Background(), s.TenantID, nil,
		products.Actor{Type: "user"},
		&domain.Product{Title: "Watched Product", URL: productURL, Price: &price, Stock: &stock, Currency: "IDR", Connector: "generic"}, false)
	if err != nil {
		t.Fatalf("ingest change: %v", err)
	}

	notified, synced := false, false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && (!notified || !synced) {
		var notifications, jobs int
		_ = suite.app.DB.QueryRow(`SELECT COUNT(*) FROM notifications WHERE tenant_id=? AND kind='watch'`, s.TenantID).Scan(&notifications)
		_ = suite.app.DB.QueryRow(`SELECT COUNT(*) FROM jobs WHERE tenant_id=? AND type='woo.sync'`, s.TenantID).Scan(&jobs)
		notified = notifications > 0
		synced = jobs > 0
		if !notified || !synced {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !notified {
		t.Fatal("expected a watch notification")
	}
	if !synced {
		t.Fatal("expected an auto-sync job")
	}

	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/watchlist", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("watchlist %d: %s", status, raw)
	}
	watch := env["data"].([]any)[0].(map[string]any)
	if watch["last_price"].(float64) != 21000 || watch["last_stock"].(float64) != 4 {
		t.Fatalf("watch snapshot not refreshed: %v", watch)
	}

	// Diff shows the local/remote differences without writing.
	status, env, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/diff", s.Token, map[string]any{
		"store_id": storeID, "product_ids": []string{productID},
	}, nil)
	if status != 200 {
		t.Fatalf("diff %d: %s", status, raw)
	}
	diff := env["data"].([]any)[0].(map[string]any)
	changes, _ := diff["changes"].([]any)
	if !containsString(changes, "price") || !containsString(changes, "stock") {
		t.Fatalf("expected price and stock changes, got %v", changes)
	}

	// Due returns the watch once its interval has elapsed.
	if _, err := suite.app.DB.Exec(`UPDATE product_watches SET last_checked_at=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 3 HOUR) WHERE tenant_id=? AND product_id=?`, s.TenantID, productID); err != nil {
		t.Fatal(err)
	}
	due, err := suite.app.Watch.Due(context.Background(), 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range due {
		if d.ProductID == productID && d.TenantID == s.TenantID && d.URL != "" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected the watch to be due")
	}
}

func containsString(values []any, want string) bool {
	for _, value := range values {
		if s, ok := value.(string); ok && s == want {
			return true
		}
	}
	return false
}
