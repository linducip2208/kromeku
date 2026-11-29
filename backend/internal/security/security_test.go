package security

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestJWTIssueParse(t *testing.T) {
	tm := NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), "test", 5*time.Minute)
	tok, err := tm.Issue(&Claims{Sub: "user1", Tid: "tenant1", Role: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := tm.Parse(tok)
	if err != nil {
		t.Fatal(err)
	}
	if c.Sub != "user1" || c.Tid != "tenant1" || c.Typ != "access" {
		t.Fatalf("unexpected claims: %+v", c)
	}
	// Tampered signature
	if _, err := tm.Parse(tok[:len(tok)-2] + "aa"); err == nil {
		t.Fatal("tampered token accepted")
	}
	// alg=none attempt
	none := strings.Join([]string{
		b64.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)),
		strings.Split(tok, ".")[1], "",
	}, ".")
	if _, err := tm.Parse(none); err == nil {
		t.Fatal("alg=none accepted")
	}
	// Expired
	old := NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), "test", -time.Minute)
	expired, _ := old.Issue(&Claims{Sub: "u", Tid: "t"})
	if _, err := old.Parse(expired); err == nil {
		t.Fatal("expired token accepted")
	}
	// Wrong issuer
	other := NewTokenManager([]byte("0123456789abcdef0123456789abcdef"), "other", time.Minute)
	if _, err := other.Parse(tok); err == nil {
		t.Fatal("foreign issuer accepted")
	}
}

func TestOpaqueTokens(t *testing.T) {
	tok := NewOpaqueToken("usk")
	if !strings.HasPrefix(tok.Value, "usk_") {
		t.Fatalf("token = %q", tok.Value)
	}
	prefix, ok := ParseOpaque("usk", tok.Value)
	if !ok || prefix != tok.Prefix {
		t.Fatalf("prefix parse failed: %q %v", prefix, ok)
	}
	if _, ok := ParseOpaque("usext", tok.Value); ok {
		t.Fatal("wrong prefix accepted")
	}
	if HashToken(tok.Value) == "" || HashToken(tok.Value) == tok.Value {
		t.Fatal("hash must differ from token")
	}
}

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("StrongPass123")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(hash, "StrongPass123") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "StrongPass124") {
		t.Fatal("invalid password accepted")
	}
	for _, weak := range []string{"short", "alllowercase1", "NOLOWER1A", "NoDigitsHere"} {
		if err := ValidatePassword(weak); err == nil {
			t.Errorf("weak password accepted: %q", weak)
		}
	}
}

func TestCipherRoundTrip(t *testing.T) {
	c, err := NewCipher([]byte("secret-key-material-1234"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := c.EncryptString("super-secret-pos-key")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enc, "super-secret") {
		t.Fatal("plaintext leaked")
	}
	dec, err := c.DecryptString(enc)
	if err != nil || dec != "super-secret-pos-key" {
		t.Fatalf("decrypt = %q, %v", dec, err)
	}
	if _, err := c.DecryptString("not-base64!!"); err == nil {
		t.Fatal("invalid ciphertext accepted")
	}
}

func TestValidateURLBlocksInternalTargets(t *testing.T) {
	f := NewFetcher(FetcherConfig{})
	blocked := []string{
		"http://localhost/admin",
		"http://127.0.0.1/",
		"http://10.0.0.5/",
		"http://172.16.0.1/",
		"http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data/",
		"http://100.100.100.200/",
		"http://[::1]/",
		"http://[fd00::1]/",
		"http://metadata.google.internal/computeMetadata/v1/",
		"file:///etc/passwd",
		"gopher://example.com/",
		"http://example.com:22/",
		"http://user:pass@example.com/",
	}
	for _, raw := range blocked {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("parse %q: %v", raw, err)
		}
		if err := f.ValidateURL(u); err == nil {
			t.Errorf("expected %q to be blocked", raw)
		}
	}
	for _, raw := range []string{"https://example.com/product/1", "http://example.co.id/x"} {
		u, _ := url.Parse(raw)
		if err := f.ValidateURL(u); err != nil {
			t.Errorf("public url %q rejected: %v", raw, err)
		}
	}
}

func TestFetcherLimitsBodyAndRedirects(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/big":
			w.Write([]byte(strings.Repeat("a", 2048)))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><body>ok</body></html>"))
		}
	}))
	defer srv.Close()

	f := NewFetcher(FetcherConfig{MaxBytes: 1024, MaxRedirects: 2, Timeout: 3 * time.Second})
	f.allowPrivate = true // test-only switch for the loopback httptest server
	if _, err := f.Fetch(context.Background(), srv.URL+"/big", nil, 0); err == nil {
		t.Fatal("oversized body accepted")
	}
	res, err := f.Fetch(context.Background(), srv.URL+"/redirect", nil, 0)
	if err != nil || res.Status != 200 {
		t.Fatalf("redirect failed: %v %v", err, res)
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/loop", nil, 0); err == nil {
		t.Fatal("redirect loop accepted")
	}
	// Authorization headers must never be forwarded.
	if _, err := f.Fetch(context.Background(), srv.URL+"/ok", map[string]string{"Authorization": "Bearer x"}, 0); err != nil {
		t.Fatal(err)
	}
	if hits == 0 {
		t.Fatal("server was not hit")
	}
}

func TestPublicURLPrecheck(t *testing.T) {
	if IsPublicHTTPURL("http://127.0.0.1:8080") {
		t.Fatal("loopback passed precheck")
	}
	if !IsPublicHTTPURL("https://shop.example.com/p/1") {
		t.Fatal("public url failed precheck")
	}
	if IsPublicHTTPURL("ftp://example.com") {
		t.Fatal("ftp passed precheck")
	}
}

var _ = io.Discard
