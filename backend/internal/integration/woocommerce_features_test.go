package integration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"universalscraper/internal/domain"
	"universalscraper/internal/ids"
	"universalscraper/internal/products"
)

func TestWooCommercePricingVariantsAndPreflight(t *testing.T) {
	if dbReason != "" {
		t.Skip(dbReason)
	}
	t.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "true")

	var creates, parentUpdates, variationCreates, variationUpdates, variationDeletes int32
	var parentPayload map[string]any
	var variationPayloads []map[string]any

	woo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products":
			_, _ = io.WriteString(w, `[]`)
		case r.Method == http.MethodGet && r.URL.Path == "/wp-json/wc/v3/products/categories":
			_, _ = io.WriteString(w, `[{"id":9,"name":"Kaos Pria","slug":"kaos-pria"},{"id":10,"name":"Sepatu","slug":"sepatu"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			atomic.AddInt32(&creates, 1)
			_ = json.NewDecoder(r.Body).Decode(&parentPayload)
			_, _ = io.WriteString(w, `{"id":700,"sku":"PARENT","permalink":"https://shop.example.com/p/700","status":"draft"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/700":
			atomic.AddInt32(&parentUpdates, 1)
			_ = json.NewDecoder(r.Body).Decode(&parentPayload)
			_, _ = io.WriteString(w, `{"id":700,"sku":"PARENT","permalink":"https://shop.example.com/p/700","status":"draft"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products/700/variations":
			atomic.AddInt32(&variationCreates, 1)
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			variationPayloads = append(variationPayloads, p)
			id := 9000 + int(atomic.LoadInt32(&variationCreates))
			_, _ = io.WriteString(w, `{"id":`+strconv.Itoa(id)+`}`)
		case r.Method == http.MethodPut && len(r.URL.Path) > len("/wp-json/wc/v3/products/700/variations/"):
			atomic.AddInt32(&variationUpdates, 1)
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			variationPayloads = append(variationPayloads, p)
			_, _ = io.WriteString(w, `{"id":9001}`)
		case r.Method == http.MethodDelete && len(r.URL.Path) > len("/wp-json/wc/v3/products/700/variations/"):
			atomic.AddInt32(&variationDeletes, 1)
			_, _ = io.WriteString(w, `{"id":9001,"deleted":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"rest_no_route","message":"no route"}`)
		}
	}))
	defer woo.Close()

	s := suite.register(t)
	status, env, raw := suite.do(t, http.MethodPost, "/api/v1/woocommerce/stores", s.Token, map[string]any{
		"name": "Pricing Store", "base_url": woo.URL, "consumer_key": "ck", "consumer_secret": "cs",
		"default_status": "draft", "price_markup_pct": 25, "price_rounding": 1000,
	}, nil)
	if status != 201 {
		t.Fatalf("create store %d: %s", status, raw)
	}
	storeID := env["data"].(map[string]any)["id"].(string)

	productID := insertProduct(t, s.TenantID, "Kaos Variabel", 20000, nil, "active", 80)
	insertVariant(t, s.TenantID, productID, "m1", "KAOS-M", "Hitam, M", 20000, 2, map[string]string{"Warna": "Hitam", "Ukuran": "M"})
	insertVariant(t, s.TenantID, productID, "m2", "KAOS-L", "Putih, L", 25000, 3, map[string]string{"Warna": "Putih", "Ukuran": "L"})

	// Preflight reports a ready variable product with two variants.
	status, env, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/preflight", s.Token, map[string]any{
		"store_id": storeID, "product_ids": []string{productID},
	}, nil)
	if status != 200 {
		t.Fatalf("preflight %d: %s", status, raw)
	}
	pre := env["data"].([]any)[0].(map[string]any)
	if pre["ready"] != true || pre["variable"] != true || pre["variant_count"].(float64) != 2 {
		t.Fatalf("unexpected preflight: %v", pre)
	}

	// Queue through the API, then run the same work the worker would.
	status, env, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/publish", s.Token, map[string]any{
		"store_ids": []string{storeID}, "product_ids": []string{productID}, "status": "draft",
	}, nil)
	if status != 201 {
		t.Fatalf("queue publish %d: %s", status, raw)
	}
	if env["data"].(map[string]any)["queued"].(float64) != 1 {
		t.Fatalf("expected one queued job: %s", raw)
	}

	res, err := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if !res.Variable || res.VariantCount != 2 || res.RemoteID != 700 {
		t.Fatalf("unexpected publish result: %+v", res)
	}
	if atomic.LoadInt32(&creates) != 1 || atomic.LoadInt32(&variationCreates) != 2 {
		t.Fatalf("calls: creates=%d variationCreates=%d", creates, variationCreates)
	}
	if parentPayload["type"] != "variable" {
		t.Fatalf("parent type = %v", parentPayload["type"])
	}
	if _, exists := parentPayload["regular_price"]; exists {
		t.Fatalf("variable parent must not send regular_price: %v", parentPayload)
	}
	attrs, _ := parentPayload["attributes"].([]any)
	if len(attrs) != 2 {
		t.Fatalf("expected two parent attributes, got %v", parentPayload["attributes"])
	}
	if len(variationPayloads) != 2 {
		t.Fatalf("expected two variation payloads, got %d", len(variationPayloads))
	}
	// 20000 * 1.25 = 25000 and 25000 * 1.25 = 31250 -> rounded to 31000.
	prices := map[string]bool{}
	for _, p := range variationPayloads {
		prices[p["regular_price"].(string)] = true
	}
	if !prices["25000.00"] || !prices["31000.00"] {
		t.Fatalf("unexpected variation prices: %v", prices)
	}

	// Second publish updates the parent and the two variations, never recreates.
	if _, err := suite.app.DB.Exec(`UPDATE product_variants SET price=30000 WHERE tenant_id=? AND product_id=? AND external_id='m1'`, s.TenantID, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft"); err != nil {
		t.Fatalf("republish: %v", err)
	}
	if atomic.LoadInt32(&creates) != 1 || atomic.LoadInt32(&parentUpdates) != 1 {
		t.Fatalf("parent calls: creates=%d updates=%d", creates, parentUpdates)
	}
	if atomic.LoadInt32(&variationCreates) != 2 || atomic.LoadInt32(&variationUpdates) != 2 {
		t.Fatalf("variation calls: creates=%d updates=%d", variationCreates, variationUpdates)
	}

	// Removing one variant drops below the variable threshold; the parent is
	// updated as simple and stale remote variations are deleted.
	if _, err := suite.app.DB.Exec(`DELETE FROM product_variants WHERE tenant_id=? AND product_id=? AND external_id='m2'`, s.TenantID, productID); err != nil {
		t.Fatal(err)
	}
	if _, err := suite.app.Woo.Publish(context.Background(), s.TenantID, storeID, productID, "draft"); err != nil {
		t.Fatalf("publish after variant removal: %v", err)
	}
	if atomic.LoadInt32(&variationDeletes) < 2 {
		t.Fatalf("expected stale variations to be deleted, got %d", variationDeletes)
	}
	if parentPayload["type"] != "simple" {
		t.Fatalf("parent should switch back to simple, got %v", parentPayload["type"])
	}

	// Invalid product: preflight blocks the queue and reports why.
	invalidID := insertProduct(t, s.TenantID, "Tanpa Harga", 0, nil, "active", 80)
	status, env, raw = suite.do(t, http.MethodPost, "/api/v1/woocommerce/publish", s.Token, map[string]any{
		"store_ids": []string{storeID}, "product_ids": []string{invalidID}, "status": "draft",
	}, nil)
	if status != 201 {
		t.Fatalf("queue invalid %d: %s", status, raw)
	}
	data := env["data"].(map[string]any)
	if data["queued"].(float64) != 0 {
		t.Fatalf("invalid product must not be queued: %s", raw)
	}
	skipped := data["skipped"].([]any)
	if len(skipped) != 1 {
		t.Fatalf("expected one skipped product: %s", raw)
	}
	errorsList := skipped[0].(map[string]any)["errors"].([]any)
	if len(errorsList) == 0 {
		t.Fatalf("expected preflight errors: %v", skipped[0])
	}

	// Category suggestions rank by token overlap.
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/woocommerce/stores/"+storeID+"/category-suggestions?source_category=Kaos", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("suggestions %d: %s", status, raw)
	}
	suggestions := env["data"].([]any)
	if len(suggestions) == 0 || suggestions[0].(map[string]any)["name"] != "Kaos Pria" {
		t.Fatalf("unexpected suggestions: %s", raw)
	}
}

func TestPriceHistoryAndAdapterHealth(t *testing.T) {
	if dbReason != "" {
		t.Skip(dbReason)
	}
	s := suite.register(t)
	url := "https://fixture.example.com/product/" + ids.New()
	price1, price2 := 10000.0, 12500.0
	actor := products.Actor{Type: "user"}
	first := &domain.Product{Title: "History Product", URL: url, Price: &price1, Currency: "IDR", Connector: "generic"}
	if _, _, err := suite.app.Products.Ingest(context.Background(), s.TenantID, nil, actor, first, false); err != nil {
		t.Fatalf("ingest first: %v", err)
	}
	second := &domain.Product{Title: "History Product", URL: url, Price: &price2, Currency: "IDR", Connector: "generic"}
	res, _, err := suite.app.Products.Ingest(context.Background(), s.TenantID, nil, actor, second, false)
	if err != nil {
		t.Fatalf("ingest second: %v", err)
	}
	status, env, raw := suite.do(t, http.MethodGet, "/api/v1/products/"+res.Product.ID+"/price-history", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("price history %d: %s", status, raw)
	}
	points := env["data"].([]any)
	if len(points) < 2 {
		t.Fatalf("expected at least two price snapshots, got %d", len(points))
	}
	if points[0].(map[string]any)["price"].(float64) != 12500 {
		t.Fatalf("latest snapshot = %v", points[0])
	}

	// A manual price edit through the API must also create a snapshot.
	status, _, raw = suite.do(t, http.MethodPatch, "/api/v1/products/"+res.Product.ID, s.Token, map[string]any{"price": 13000}, nil)
	if status != 200 {
		t.Fatalf("manual price update %d: %s", status, raw)
	}
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/products/"+res.Product.ID+"/price-history", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("price history after edit %d: %s", status, raw)
	}
	points = env["data"].([]any)
	if len(points) < 3 || points[0].(map[string]any)["price"].(float64) != 13000 || points[0].(map[string]any)["reason"] != "price" {
		t.Fatalf("manual edit snapshot missing: %v", points[0])
	}

	// Adapter health is recorded for a successful extraction.
	if _, _, err := suite.app.Extract.ExtractPage(context.Background(), s.TenantID, "", "generic",
		"https://fixture.example.com/product/health", []byte(`<html><head><script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Health Item","offers":{"@type":"Offer","price":"1000","priceCurrency":"IDR"}}</script></head><body><h1>Health Item</h1></body></html>`), "text/html"); err != nil {
		t.Fatalf("extract: %v", err)
	}
	status, env, raw = suite.do(t, http.MethodGet, "/api/v1/connectors/health", s.Token, nil, nil)
	if status != 200 {
		t.Fatalf("health %d: %s", status, raw)
	}
	rows := env["data"].([]any)
	found := false
	for _, row := range rows {
		m := row.(map[string]any)
		if m["connector"] == "generic" && m["host"] == "fixture.example.com" {
			found = true
			if m["successes"].(float64) < 1 {
				t.Fatalf("unexpected health row: %v", m)
			}
		}
	}
	if !found {
		t.Fatalf("adapter health row missing: %s", raw)
	}
}

func insertProduct(t *testing.T, tenantID, title string, price float64, original *float64, status string, quality int) string {
	t.Helper()
	id := ids.New()
	url := "https://source.example.com/p/" + id
	sum := sha256.Sum256([]byte(url))
	now := time.Now().UTC()
	var orig any
	if original != nil {
		orig = *original
	}
	var priceVal any
	if price > 0 {
		priceVal = price
	}
	if _, err := suite.app.DB.Exec(`INSERT INTO products
		(id, tenant_id, connector_key, connector_version, title, slug, price, original_price, currency,
		 extraction_method, source_url, url_hash, status, quality_score, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, tenantID, "generic", "1.0.0", title, "p-"+id, priceVal, orig, "IDR", "jsonld", url,
		hex.EncodeToString(sum[:]), status, quality, now, now); err != nil {
		t.Fatal(err)
	}
	return id
}

func insertVariant(t *testing.T, tenantID, productID, external, sku, title string, price float64, stock int, attrs map[string]string) {
	t.Helper()
	raw, _ := json.Marshal(attrs)
	now := time.Now().UTC()
	if _, err := suite.app.DB.Exec(`INSERT INTO product_variants
		(id, tenant_id, product_id, external_id, sku, title, price, stock, attributes, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
		ids.New(), tenantID, productID, external, sku, title, price, stock, string(raw), now, now); err != nil {
		t.Fatal(err)
	}
}
