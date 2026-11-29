package integration_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"universalscraper/internal/app"
	"universalscraper/internal/config"
	"universalscraper/internal/database"
	"universalscraper/internal/security"
)

const testDB = "universal_scraper_test"

var (
	rootDSN  = envOr("TEST_MYSQL_DSN", "root@tcp(127.0.0.1:3306)/")
	testDSN  = "root@tcp(127.0.0.1:3306)/" + testDB + "?parseTime=true&loc=UTC&charset=utf8mb4&timeout=10s"
	suite    *harness
	dbReason string
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

type harness struct {
	t      *testing.T
	app    *app.App
	server *httptest.Server
}

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := sql.Open("mysql", rootDSN)
	if err != nil {
		dbReason = err.Error()
		os.Exit(m.Run())
	}
	if err := admin.PingContext(ctx); err != nil {
		dbReason = "test MySQL not reachable: " + err.Error()
		admin.Close()
		os.Exit(m.Run())
	}
	if _, err := admin.ExecContext(ctx, "DROP DATABASE IF EXISTS "+testDB); err != nil {
		dbReason = err.Error()
		_ = admin.Close()
		os.Exit(m.Run())
	}
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+testDB+" CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci"); err != nil {
		dbReason = err.Error()
		_ = admin.Close()
		os.Exit(m.Run())
	}
	admin.Close()

	cfg := testConfig()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, err := app.New(ctx, cfg, log)
	if err != nil {
		dbReason = "app init: " + err.Error()
		os.Exit(m.Run())
	}
	suite = &harness{app: a, server: httptest.NewServer(a.Handler())}
	code := m.Run()
	suite.server.Close()
	_ = a.Close()
	os.Exit(code)
}

func testConfig() *config.Config {
	dir, _ := os.MkdirTemp("", "usc-test-storage-*")
	return &config.Config{
		Env: "test", HTTPAddr: ":0", PublicURL: "http://127.0.0.1",
		DatabaseDSN: testDSN, DBMaxOpen: 10, DBMaxIdle: 5,
		JWTSecret: []byte("integration-test-secret-32-bytes-minimum"), JWTIssuer: "universal-scraper-test",
		AccessTTL: 30 * time.Minute, RefreshTTL: 24 * time.Hour, ExtTokenTTL: 24 * time.Hour,
		CORSOrigins: []string{"http://localhost:5173"}, RateRPS: 1000, RateBurst: 1000, LoginPerMin: 100,
		WorkerCount: 2, TenantConc: 2, StorageDir: dir,
		FetchTimeout: 5 * time.Second, FetchMaxByte: 1 << 20, FetchMaxRedir: 2,
		ServeWeb: false, WebDir: filepath.Join(dir, "web"), MaxUploadMB: 10, LogLevel: "error",
		EncryptionKey: []byte("integration-encryption-key-32bytes"), AutoMigrate: true,
		PaymentProviders:   map[string]string{"hmac_webhook_secret": "test-webhook-secret"},
		PlatformAdminEmail: "platform@test.local", PlatformAdminPassword: "PlatformAdmin123!",
		PlatformTenantName: "Platform Test",
		LegalEntityName:    "PT Test Commerce", LegalEntityAddress: "Jl. Test 1, Jakarta",
		LegalContactEmail: "legal@test.local", LegalJurisdiction: "Indonesia", LegalRetentionDays: 14,
	}
}

func requireSuite(t *testing.T) *harness {
	t.Helper()
	if suite == nil {
		t.Skip("integration database unavailable: " + dbReason)
	}
	return suite
}

// ------------------------------------------------------------------- client --

func (h *harness) do(t *testing.T, method, path, token string, body any, headers map[string]string) (int, map[string]any, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var envelope map[string]any
	_ = json.Unmarshal(raw, &envelope)
	return resp.StatusCode, envelope, raw
}

func (h *harness) doRaw(method, path, token string) (int, []byte, []byte) {
	req, err := http.NewRequest(method, h.server.URL+path, nil)
	if err != nil {
		panic(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.server.Client().Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw, raw
}

func (h *harness) postRaw(path string, body []byte, headers http.Header) (int, map[string]any, []byte) {
	req, err := http.NewRequest(http.MethodPost, h.server.URL+path, bytes.NewReader(body))
	if err != nil {
		panic(err)
	}
	for k := range headers {
		req.Header.Set(k, headers.Get(k))
	}
	resp, err := h.server.Client().Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var envelope map[string]any
	_ = json.Unmarshal(raw, &envelope)
	return resp.StatusCode, envelope, raw
}

func newReader(b []byte) io.Reader { return bytes.NewReader(b) }

type session struct {
	Token    string
	TenantID string
	UserID   string
	Email    string
}

func (h *harness) register(t *testing.T) session {
	t.Helper()
	email := fmt.Sprintf("user-%d-%d@test.local", time.Now().UnixNano(), os.Getpid())
	status, env, raw := h.do(t, http.MethodPost, "/api/v1/auth/register", "", map[string]any{
		"organization_name": "Test Workspace " + email,
		"name":              "Test Owner",
		"email":             email,
		"password":          "TestPassword123!",
	}, nil)
	if status != 201 {
		t.Fatalf("register %d: %s", status, raw)
	}
	data := env["data"].(map[string]any)
	user := data["user"].(map[string]any)
	tenant := data["tenant"].(map[string]any)
	return session{Token: data["access_token"].(string), TenantID: tenant["id"].(string),
		UserID: user["id"].(string), Email: email}
}

func (h *harness) platformLogin(t *testing.T) string {
	t.Helper()
	status, env, raw := h.do(t, http.MethodPost, "/api/v1/auth/login", "", map[string]any{
		"email": "platform@test.local", "password": "PlatformAdmin123!",
	}, nil)
	if status != 200 {
		t.Fatalf("platform login %d: %s", status, raw)
	}
	return env["data"].(map[string]any)["access_token"].(string)
}

func (h *harness) setPlan(t *testing.T, tenantID, planID string) {
	t.Helper()
	if _, err := h.app.DB.Exec(`UPDATE subscriptions SET plan_id=? WHERE tenant_id=?`, planID, tenantID); err != nil {
		t.Fatal(err)
	}
	h.app.Billing.Invalidate(tenantID)
}

func (h *harness) setCreditBalance(t *testing.T, tenantID string, balance int64) {
	t.Helper()
	_, err := h.app.DB.Exec(`INSERT INTO credit_accounts (tenant_id, balance, lifetime_granted, lifetime_used, updated_at)
		VALUES (?, ?, 0, 0, UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE balance=?`, tenantID, balance, balance)
	if err != nil {
		t.Fatal(err)
	}
}

func (h *harness) createTinyPlan(t *testing.T) {
	t.Helper()
	_, err := h.app.DB.Exec(`INSERT INTO plans (id, name, tier, price_monthly, price_yearly, currency,
		max_products, max_jobs_per_month, max_sources, max_seats, monthly_credits, max_concurrent_jobs,
		api_rate_limit, storage_mb, features, is_public, sort_order, created_at)
		VALUES ('tiny','Tiny','free',0,0,'IDR',1,1,1,1,1,1,10,64,'[]',0,99,UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE name='Tiny'`)
	if err != nil {
		t.Fatal(err)
	}
}

func productPayload(title, url string) map[string]any {
	return map[string]any{
		"title": title, "url": url, "price": 100000, "currency": "IDR",
		"sku": "SKU-" + title, "connector": "generic", "extraction_method": "jsonld",
		"images": []map[string]any{{"url": "https://fixture.example.com/" + title + ".jpg"}},
	}
}

func getMap(m map[string]any, path ...string) any {
	var cur any = m
	for _, key := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = mm[key]
	}
	return cur
}

// ------------------------------------------------------------------ webhook --

func signedWebhook(secret string, payload map[string]any) ([]byte, http.Header) {
	body, _ := json.Marshal(payload)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(body)
	h := http.Header{}
	h.Set("X-Signature", "t="+ts+",v1="+hex.EncodeToString(mac.Sum(nil)))
	h.Set("Content-Type", "application/json")
	return body, h
}

var _ = database.Migrations
var _ = security.ErrBlockedTarget
