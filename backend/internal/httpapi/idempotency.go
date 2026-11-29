package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

// IdempotencyStore persists request/response pairs for replay.
type IdempotencyStore interface {
	GetIdempotent(ctx context.Context, tenantID, key, method, path string) (status int, body []byte, reqHash string, err error)
	SaveIdempotent(ctx context.Context, tenantID, key, method, path, reqHash string, status int, body []byte) error
}

// Idempotent replays successful mutating requests bearing an Idempotency-Key.
// It is opt-in per request and always tenant scoped.
func Idempotent(store IdempotencyStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
				next.ServeHTTP(w, r)
				return
			}
			key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
			if key == "" || len(key) > 160 {
				next.ServeHTTP(w, r)
				return
			}
			p, ok := identity.From(r.Context())
			if !ok {
				httpx.Fail(w, r, apperr.ErrUnauthorized)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
			if err != nil {
				httpx.Fail(w, r, apperr.ErrPayloadTooLarge)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			sum := sha256.Sum256(body)
			reqHash := hex.EncodeToString(sum[:])

			status, stored, storedHash, err := store.GetIdempotent(r.Context(), p.TenantID, key, r.Method, r.URL.Path)
			if err == nil && status > 0 {
				if storedHash != reqHash {
					httpx.Fail(w, r, apperr.New(http.StatusConflict, "idempotency_key_reused",
						"This Idempotency-Key was already used with a different request body"))
					return
				}
				w.Header().Set("Idempotent-Replayed", "true")
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(status)
				_, _ = w.Write(stored) // #nosec G705 -- raw JSON replay with an explicit JSON content type
				return
			}

			rec := &captureWriter{ResponseWriter: w, max: 1 << 20}
			next.ServeHTTP(rec, r)
			if rec.status >= 200 && rec.status < 300 {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = store.SaveIdempotent(ctx, p.TenantID, key, r.Method, r.URL.Path, reqHash, rec.status, rec.buf.Bytes())
			}
		})
	}
}

type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
	max    int
}

func (c *captureWriter) WriteHeader(code int) {
	if c.status == 0 {
		c.status = code
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *captureWriter) Write(b []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	if c.buf.Len() < c.max {
		remaining := c.max - c.buf.Len()
		if remaining > len(b) {
			remaining = len(b)
		}
		c.buf.Write(b[:remaining])
	}
	return c.ResponseWriter.Write(b)
}

func (c *captureWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// JSONError writes an error without exposing internal details.
func JSONError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "bad_request", "message": msg}})
}
