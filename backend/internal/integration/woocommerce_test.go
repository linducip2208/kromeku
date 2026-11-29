package integration_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"universalscraper/internal/ids"
)

// TestWooCommercePublishFlow exercises store creation, connection test,
// category mapping, quota enforcement, tenant isolation and the
// create-then-update publishing path against a mock WooCommerce API.
func TestWooCommercePublishFlow(t *testing.T) {
	if dbReason != "" {
		t.Skip(dbReason)
	}
	t.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "true")
	var creates, updates int32
	var lastCreate map[string]any

	woo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products/categories":
			_, _ = io.WriteString(w, `[{"id":9,"name":"Clothing","slug":"clothing"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			atomic.AddInt32(&creates, 1)
			_ = json.NewDecoder(r.Body).Decode(&lastCreate)
			_, _ = io.WriteString(w, `{"id":501,"sku":"SKU-WOO","permalink":"https://shop.example.com/p/501","status":"draft"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/501":
			atomic.AddInt32(&updates, 1)
			_, _ = io.WriteString(w, `{"id":501,"sku":"SKU-WOO","permalink":"https://shop.example.com/p/501","status":"publish"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"rest_no_route","message":"no route"}`)
		}
	}))
	defer woo.Close()

	s := suite.register(t)

	// Store creation with credentials goes through the API.
	status, env, raw := suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores", s.Token, map[string]any{
		"name":             "Mock Store",
		"base_url":         woo.URL,
		"consumer_key":     "ck_live_test",
		"consumer_secret":  "cs_live_test",
		"default_status":   "draft",
		"verify_ssl":       true,
		"sync_price":       true,
		"sync_stock":       true,
		"sync_description": true,
		"sync_images":      true,
	}, nil)
	if status != 201 {
		t.Fatalf("create store %d: %s", status, raw)
	}
	store := env["data"].(map[string]any)
	storeID := store["id"].(string)
	if _, leaked := store["consumer_key"]; leaked {
		t.Fatalf("consumer key must not be returned: %s", raw)
	}
	if _, leaked := store["consumer_secret"]; leaked {
		t.Fatalf("consumer secret must not be returned: %s", raw)
	}

	// Verify the secret is encrypted at rest, not stored in plain text.
	var stored string
	if err := suite.app.DB.QueryRow(`SELECT consumer_secret FROM woocommerce_stores WHERE id=?`, storeID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "cs_live_test" || len(stored) < 20 {
		t.Fatalf("consumer secret does not look encrypted")
	}

	// Connection test hits the mock API.
	status, _, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores/"+storeID+"/test", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("connection test %d: %s", status, raw)
	}

	// Category list from the remote store.
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/woocommerce/stores/"+storeID+"/categories", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("categories %d: %s", status, raw)
	}
	cats := env["data"].([]any)
	if len(cats) != 1 {
		t.Fatalf("expected 1 remote category, got %d", len(cats))
	}

	// Category mapping.
	status, _, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores/"+storeID+"/mappings", s.Token, map[string]any{
		"source_category": "Clothing", "remote_category_id": 9, "remote_category_name": "Clothing",
	}, nil)
	if status != 201 {
		t.Fatalf("map category %d: %s", status, raw)
	}

	// Insert a product for this tenant.
	productID := ids.New()
	url := "https://source.example.com/p/" + productID
	sum := sha256.Sum256([]byte(url))
	now := time.Now().UTC()
	if _, err := suite.app.DB.Exec(`INSERT INTO products
		(id, tenant_id, connector_key, connector_version, title, slug, description, sku, price, original_price,
		 currency, stock, stock_status, extraction_method, source_url, url_hash, status, quality_score, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		productID, s.TenantID, "generic", "1.0.0", "Woo Test Dress", "woo-test-dress-"+productID,
		"A dress description", "SKU-WOO", 80000, 100000, "IDR", 0, "out_of_stock", "jsonld", url,
		hex.EncodeToString(sum[:]), "active", 80, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := suite.app.DB.Exec(`INSERT INTO categories (id, tenant_id, name, slug, created_at)
		VALUES (?,?,?,?,?) ON DUPLICATE KEY UPDATE name=VALUES(name)`,
		ids.New(), s.TenantID, "Clothing", "clothing", now); err != nil {
		t.Fatal(err)
	}
	if _, err := suite.app.DB.Exec(`UPDATE products SET category_id=(
		SELECT id FROM categories WHERE tenant_id=? AND name='Clothing' LIMIT 1) WHERE id=?`, s.TenantID, productID); err != nil {
		t.Fatal(err)
	}

	// Queue a publish. The worker is not running inside the test harness, so the
	// direct service call below performs the same work the worker would.
	status, _, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/publish", s.Token, map[string]any{
		"store_ids": []string{storeID}, "product_ids": []string{productID}, "status": "draft",
	}, nil)
	if status != 201 {
		t.Fatalf("queue publish %d: %s", status, raw)
	}

	res, err := suite.app.Woo.Publish(t.Context(), s.TenantID, storeID, productID, "draft")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if res.RemoteID != 501 || res.Updated {
		t.Fatalf("unexpected first publish result: %+v", res)
	}
	if !res.CategoryMapped {
		t.Fatalf("expected category to be mapped")
	}
	if atomic.LoadInt32(&creates) != 1 {
		t.Fatalf("expected 1 create call, got %d", creates)
	}
	if lastCreate["regular_price"] != "100000.00" || lastCreate["sale_price"] != "80000.00" {
		t.Fatalf("unexpected price payload: %v / %v", lastCreate["regular_price"], lastCreate["sale_price"])
	}
	images, _ := lastCreate["images"].([]any)
	if len(images) != 0 {
		t.Fatalf("product has no images, expected none")
	}
	categoryPayload, _ := lastCreate["categories"].([]any)
	if len(categoryPayload) != 1 {
		t.Fatalf("expected mapped category in payload, got %v", lastCreate["categories"])
	}

	// Republish updates the mapped remote product instead of creating another.
	res, err = suite.app.Woo.Publish(t.Context(), s.TenantID, storeID, productID, "publish")
	if err != nil {
		t.Fatalf("republish: %v", err)
	}
	if !res.Updated {
		t.Fatalf("expected update on second publish")
	}
	if atomic.LoadInt32(&creates) != 1 || atomic.LoadInt32(&updates) != 1 {
		t.Fatalf("unexpected remote calls: creates=%d updates=%d", creates, updates)
	}

	// Activity feed reports the mapping.
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/woocommerce/products?store_id="+storeID, s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("activity %d: %s", status, raw)
	}
	list := env["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("expected 1 product mapping, got %d", len(list))
	}
	if list[0].(map[string]any)["status"] != "updated" {
		t.Fatalf("expected updated status, got %v", list[0])
	}

	// Sync only queues products that changed since the last successful sync.
	if _, err := suite.app.DB.Exec(`UPDATE products SET price=81000, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, productID); err != nil {
		t.Fatal(err)
	}
	status, env, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/sync", s.Token, map[string]any{
		"store_ids": []string{storeID},
	}, nil)
	if status != 201 {
		t.Fatalf("queue sync %d: %s", status, raw)
	}
	if queued := env["data"].(map[string]any)["queued"].(float64); queued != 1 {
		t.Fatalf("expected 1 mapped product queued for sync, got %v", queued)
	}

	// Tenant isolation: another tenant sees nothing.
	other := suite.register(t)
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/woocommerce/stores", other.Token, nil, nil)
	if status != 200 {
		t.Fatalf("other tenant list %d: %s", status, raw)
	}
	if len(env["data"].([]any)) != 0 {
		t.Fatalf("tenant isolation failed: other tenant sees stores")
	}
	status, _, _ = suite.do(t, http.MethodGet, "/api/v1/woocommerce/stores/"+storeID, other.Token, nil, nil)
	if status != 404 {
		t.Fatalf("expected 404 for foreign store, got %d", status)
	}
	status, _, _ = suite.do(t, http.MethodPost, "/api/v1/woocommerce/publish", other.Token, map[string]any{
		"store_ids": []string{storeID}, "product_ids": []string{productID}, "status": "draft",
	}, nil)
	if status == 201 {
		t.Fatalf("foreign tenant must not publish to another tenant's store")
	}

	// Free plan allows one store; a second one is rejected by the quota.
	suite.setPlan(t, s.TenantID, "free")
	status, _, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores", s.Token, map[string]any{
		"name": "Second Store", "base_url": woo.URL, "consumer_key": "ck2", "consumer_secret": "cs2",
	}, nil)
	if status != 402 {
		t.Fatalf("expected 402 quota error, got %d: %s", status, raw)
	}
}
