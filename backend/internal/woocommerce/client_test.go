package woocommerce

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// The mock store listens on loopback, which is blocked in production.
	_ = os.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "true")
	os.Exit(m.Run())
}

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, "wc/v3", "ck_test", "cs_test", true)
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	return client
}

func TestNewClientValidatesURL(t *testing.T) {
	cases := []struct{ name, url, key, secret string }{
		{"plain http external", "http://shop.example.com", "k", "s"},
		{"missing scheme", "shop.example.com", "k", "s"},
		{"credentials in url", "https://user:pass@shop.example.com", "k", "s"},
		{"empty key", "https://shop.example.com", "", "s"},
		{"empty secret", "https://shop.example.com", "k", ""},
	}
	for _, tc := range cases {
		if _, err := NewClient(tc.url, "wc/v3", tc.key, tc.secret, true); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}
	if _, err := NewClient("http://127.0.0.1:8080", "wc/v3", "k", "s", true); err != nil {
		t.Fatalf("loopback http should be allowed: %v", err)
	}
}

func TestPingSendsBasicAuth(t *testing.T) {
	var gotAuth string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/wp-json/wc/v3/products" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if r.URL.Query().Get("per_page") != "1" {
			t.Errorf("expected per_page=1, got %s", r.URL.Query().Get("per_page"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[]`)
	})
	if err := client.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	user, pass, ok := basicAuth(gotAuth)
	if !ok || user != "ck_test" || pass != "cs_test" {
		t.Fatalf("unexpected basic auth: %q", gotAuth)
	}
}

func TestCreateAndUpdateProduct(t *testing.T) {
	var createBody map[string]any
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/wp-json/wc/v3/products":
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			_, _ = io.WriteString(w, `{"id":42,"sku":"SKU-1","permalink":"https://shop.example.com/p/42","status":"draft"}`)
		case r.Method == http.MethodPut && r.URL.Path == "/wp-json/wc/v3/products/42":
			_, _ = io.WriteString(w, `{"id":42,"sku":"SKU-1","permalink":"https://shop.example.com/p/42","status":"publish"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	created, err := client.CreateProduct(context.Background(), map[string]any{"name": "Test", "type": "simple"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID != 42 || createBody["name"] != "Test" {
		t.Fatalf("unexpected create result: %+v body=%v", created, createBody)
	}
	updated, err := client.UpdateProduct(context.Background(), 42, map[string]any{"status": "publish"})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Status != "publish" {
		t.Fatalf("expected publish status, got %q", updated.Status)
	}
}

func TestCreateProductRejectsMissingID(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":0}`)
	})
	if _, err := client.CreateProduct(context.Background(), map[string]any{"name": "x"}); err == nil {
		t.Fatal("expected error when WooCommerce returns no id")
	}
}

func TestAPIErrorIsSurfaced(t *testing.T) {
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":"woocommerce_rest_cannot_view","message":"Sorry, you cannot list resources."}`)
	})
	err := client.Ping(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %T", err)
	}
	if apiErr.Status != 401 || apiErr.Code != "woocommerce_rest_cannot_view" {
		t.Fatalf("unexpected api error: %+v", apiErr)
	}
}

func TestCategoriesPaginates(t *testing.T) {
	page := 0
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		page++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-WP-TotalPages", "2")
		if page == 1 {
			_, _ = io.WriteString(w, `[{"id":1,"name":"Clothing","slug":"clothing"}]`)
			return
		}
		_, _ = io.WriteString(w, `[{"id":2,"name":"Shoes","slug":"shoes"}]`)
	})
	categories, err := client.Categories(context.Background())
	if err != nil {
		t.Fatalf("categories: %v", err)
	}
	if len(categories) != 2 || categories[1].Name != "Shoes" {
		t.Fatalf("unexpected categories: %+v", categories)
	}
}

func TestBuildPayloadMapsProductFields(t *testing.T) {
	product := &productRow{
		ID: "p1", Title: "Dress", Description: "A long description", SKU: "SKU-1",
		Price:    sql.NullFloat64{Float64: 80000, Valid: true},
		Original: sql.NullFloat64{Float64: 100000, Valid: true},
		Stock:    sql.NullInt64{Int64: 0, Valid: true},
		Currency: "IDR", Category: "Clothing",
	}
	payload := buildPayload(product, []string{"https://cdn.example.com/a.jpg"}, 7, true, "draft", nil, false, nil)
	if payload["regular_price"] != "100000.00" || payload["sale_price"] != "80000.00" {
		t.Fatalf("unexpected prices: %v / %v", payload["regular_price"], payload["sale_price"])
	}
	if payload["stock_status"] != "outofstock" {
		t.Fatalf("expected outofstock, got %v", payload["stock_status"])
	}
	cats, ok := payload["categories"].([]map[string]any)
	if !ok || len(cats) != 1 || cats[0]["id"] != int64(7) {
		t.Fatalf("unexpected categories: %v", payload["categories"])
	}
	images, ok := payload["images"].([]map[string]any)
	if !ok || len(images) != 1 || images[0]["src"] != "https://cdn.example.com/a.jpg" {
		t.Fatalf("unexpected images: %v", payload["images"])
	}
}

func TestBuildPayloadRespectsSyncFlags(t *testing.T) {
	product := &productRow{
		Title: "Dress", Description: "desc",
		Price:       sql.NullFloat64{Float64: 10, Valid: true},
		Stock:       sql.NullInt64{Int64: 5, Valid: true},
		StockStatus: "in_stock",
	}
	store := &Store{SyncPrice: false, SyncStock: false, SyncDescription: false, SyncImages: false}
	payload := buildPayload(product, []string{"https://cdn.example.com/a.jpg"}, 0, false, "publish", store, true, nil)
	for _, key := range []string{"regular_price", "sale_price", "manage_stock", "stock_quantity", "stock_status", "description", "short_description", "images"} {
		if _, exists := payload[key]; exists {
			t.Fatalf("key %q should be omitted when sync is disabled", key)
		}
	}
	if payload["name"] != "Dress" || payload["status"] != "publish" {
		t.Fatalf("core fields must still be sent: %v", payload)
	}
}

func TestGuardAddressBlocksSSRFTargets(t *testing.T) {
	blocked := []string{"169.254.169.254", "0.0.0.0", "224.0.0.1", "fe80::1"}
	for _, ip := range blocked {
		if err := guardAddress(ip, true); err == nil {
			t.Fatalf("%s should be blocked even with private hosts allowed", ip)
		}
	}
	if err := guardAddress("127.0.0.1", false); err == nil {
		t.Fatal("loopback should be blocked when private hosts are disabled")
	}
	if err := guardAddress("10.0.0.5", false); err == nil {
		t.Fatal("private range should be blocked by default")
	}
	if err := guardAddress("10.0.0.5", true); err != nil {
		t.Fatalf("private range should be allowed when opted in: %v", err)
	}
	if err := guardAddress("93.184.216.34", false); err != nil {
		t.Fatalf("public address should be allowed: %v", err)
	}
}

func TestNewClientRequiresHTTPSWithoutPrivateOptIn(t *testing.T) {
	t.Setenv("WOOCOMMERCE_ALLOW_PRIVATE_HOSTS", "false")
	if _, err := NewClient("http://127.0.0.1:8080", "wc/v3", "k", "s", true); err == nil {
		t.Fatal("plain http must be rejected without the local opt-in")
	}
	if _, err := NewClient("http://169.254.169.254", "wc/v3", "k", "s", true); err == nil {
		t.Fatal("metadata endpoint must be rejected")
	}
}

func TestBuildPayloadOmitsEmptyStatusForSync(t *testing.T) {
	product := &productRow{Title: "Dress", Description: "desc", StockStatus: "in_stock"}
	payload := buildPayload(product, nil, 0, false, "", nil, true, nil)
	if _, exists := payload["status"]; exists {
		t.Fatal("sync payload must not change the remote status")
	}
	if payload["name"] != "Dress" {
		t.Fatalf("name missing: %v", payload)
	}
}

func TestTruncateAndMoney(t *testing.T) {
	if got := truncate(strings.Repeat("a", 10), 4); got != "aaaa" {
		t.Fatalf("truncate = %q", got)
	}
	if got := money(12.5); got != "12.50" {
		t.Fatalf("money = %q", got)
	}
}

func basicAuth(header string) (string, string, bool) {
	const prefix = "Basic "
	if !strings.HasPrefix(header, prefix) {
		return "", "", false
	}
	raw, err := base64.StdEncoding.DecodeString(header[len(prefix):])
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(string(raw), ":", 2)
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}
