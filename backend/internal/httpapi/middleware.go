// Package httpapi wires middleware and HTTP concerns around the domain modules.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/observability"
)

// Authenticator resolves a bearer token into a principal.
type Authenticator interface {
	Authenticate(ctx context.Context, token string) (*identity.Principal, error)
}

// AccessChecker enforces tenant lifecycle state (suspension, expiry, grace).
type AccessChecker interface {
	CheckTenantAccess(ctx context.Context, tenantID, method, path string) error
}

type ctxKeyRequestID struct{}

func GetRequestID(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID{}).(string); ok {
		return v
	}
	return ""
}

// RequestID assigns or propagates a request id used in logs and responses.
func RequestID() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
			if id == "" || len(id) > 64 {
				b := make([]byte, 12)
				_, _ = rand.Read(b)
				id = hex.EncodeToString(b)
			}
			w.Header().Set("X-Request-ID", id)
			ctx := context.WithValue(r.Context(), ctxKeyRequestID{}, id)
			ctx = httpx.WithRequestID(ctx, id)
			l := observability.Logger(ctx).With("request_id", id)
			ctx = observability.WithLogger(ctx, l)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Logger logs one structured line per request.
func Logger() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w}
			next.ServeHTTP(sw, r)
			if sw.status == 0 {
				sw.status = http.StatusOK
			}
			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"status", sw.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"bytes", sw.bytes,
				"ip", ClientIP(r),
			}
			if p, ok := identity.From(r.Context()); ok {
				attrs = append(attrs, "tenant_id", p.TenantID, "user_id", p.UserID, "actor", p.ActorType)
			}
			l := observability.Logger(r.Context())
			if sw.status >= 500 {
				l.Error("request", attrs...)
			} else if sw.status >= 400 {
				l.Warn("request", attrs...)
			} else {
				l.Info("request", attrs...)
			}
		})
	}
}

func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered", "panic", rec, "stack", string(debug.Stack()),
						"path", r.URL.Path, "request_id", httpx.RequestID(r))
					httpx.Fail(w, r, apperr.New(http.StatusInternalServerError, "internal_error", "An unexpected error occurred"))
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders applies conservative headers to every response.
func SecurityHeaders() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
			if r.TLS != nil {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

type CORSConfig struct {
	AllowedOrigins []string
	AllowedHeaders []string
	MaxAge         time.Duration
}

func CORS(cfg CORSConfig) func(http.Handler) http.Handler {
	allowed := map[string]bool{}
	wildcard := false
	for _, o := range cfg.AllowedOrigins {
		if o == "*" {
			wildcard = true
		}
		allowed[strings.ToLower(strings.TrimRight(o, "/"))] = true
	}
	headers := strings.Join(cfg.AllowedHeaders, ", ")
	if headers == "" {
		headers = "Authorization, Content-Type, Idempotency-Key, X-Request-ID, X-Tenant-ID"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" {
				if wildcard || allowed[strings.ToLower(strings.TrimRight(origin, "/"))] {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", headers)
					w.Header().Set("Access-Control-Expose-Headers", "X-Request-ID, X-Total-Count")
					if cfg.MaxAge > 0 {
						w.Header().Set("Access-Control-Max-Age", strconvI(int(cfg.MaxAge.Seconds())))
					}
				}
			}
			if r.Method == http.MethodOptions {
				if origin != "" && !wildcard && !allowed[strings.ToLower(strings.TrimRight(origin, "/"))] {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// BodyLimit caps request bodies (uploads use their own larger limit).
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if maxBytes > 0 && r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

type authCtxKey struct{}

// Auth authenticates using a JWT, API key or extension token.
// When optional is true, invalid credentials do not fail the request.
func Auth(a Authenticator, access AccessChecker, optional bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw := bearer(r)
			if raw == "" {
				if optional {
					next.ServeHTTP(w, r)
					return
				}
				httpx.Fail(w, r, apperr.ErrUnauthorized)
				return
			}
			p, err := a.Authenticate(r.Context(), raw)
			if err != nil {
				if optional {
					next.ServeHTTP(w, r)
					return
				}
				httpx.Fail(w, r, apperr.ErrUnauthorized)
				return
			}
			// Platform support access: only platform admins may select a tenant.
			if p.ActorType == "user" && p.Role == "platform_admin" {
				if tid := strings.TrimSpace(r.Header.Get("X-Tenant-ID")); tid != "" && tid != p.TenantID {
					p.TenantID = tid
				}
			}
			ctx := identity.With(r.Context(), p)
			ctx = observability.WithLogger(ctx, observability.Logger(ctx).With("tenant_id", p.TenantID, "user_id", p.UserID))
			r = r.WithContext(ctx)
			if access != nil && p.Role != "platform_admin" {
				if err := access.CheckTenantAccess(r.Context(), p.TenantID, r.Method, r.URL.Path); err != nil {
					httpx.Fail(w, r, err)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h == "" {
		return ""
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

// RequireScope enforces a credential scope for machine tokens.
func RequireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !identity.HasScope(r.Context(), scope) {
				httpx.Fail(w, r, apperr.New(http.StatusForbidden, "insufficient_scope", "This credential lacks the required scope: "+scope))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireScopeForMethod requires the read scope for safe methods and the write
// scope for mutating methods, so a scoped key cannot escalate by method.
func RequireScopeForMethod(readScope, writeScope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scope := writeScope
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				scope = readScope
			}
			if !identity.HasScope(r.Context(), scope) {
				httpx.Fail(w, r, apperr.New(http.StatusForbidden, "insufficient_scope", "This credential lacks the required scope: "+scope))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// UserActorOnly rejects machine credentials for endpoints that manage the
// account itself (users, billing, organization, API keys, settings).
func UserActorOnly() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := identity.From(r.Context())
			if !ok || (p.ActorType != "user" && p.Role != "platform_admin") {
				httpx.Fail(w, r, apperr.New(http.StatusForbidden, "user_session_required",
					"This endpoint requires an interactive user session"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// UserOrExtensionOnly allows interactive users and browser-extension tokens
// (the extension needs its own context and token-management endpoints) while
// still rejecting API keys.
func UserOrExtensionOnly() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := identity.From(r.Context())
			if !ok || (p.ActorType != "user" && p.ActorType != "extension" && p.Role != "platform_admin") {
				httpx.Fail(w, r, apperr.New(http.StatusForbidden, "user_session_required",
					"This endpoint requires a user or extension session"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireRole enforces an interactive role. Owners always pass.
func RequireRole(roles ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !identity.HasRole(r.Context(), roles...) {
				httpx.Fail(w, r, apperr.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequirePermission allows the request when the principal holds any of the
// listed permission keys. Owners and platform admins hold "*" and pass every
// check. It is the preferred replacement for RequireRole on product surfaces.
func RequirePermission(perms ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for _, p := range perms {
				if identity.HasScope(r.Context(), p) {
					next.ServeHTTP(w, r)
					return
				}
			}
			httpx.Fail(w, r, apperr.New(http.StatusForbidden, "insufficient_permission",
				"This action requires one of: "+strings.Join(perms, ", ")))
		})
	}
}

// RequirePlatformAdmin guards the platform console endpoints.
func RequirePlatformAdmin() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := identity.From(r.Context())
			if !ok || p.Role != "platform_admin" {
				httpx.Fail(w, r, apperr.ErrForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// WriteError allows handlers/tests to emit the standard error envelope.
func WriteError(w http.ResponseWriter, r *http.Request, err error) { httpx.Fail(w, r, err) }

// IsContextCanceled reports client disconnects so they can be logged quietly.
func IsContextCanceled(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func ClientIP(r *http.Request) string {
	host := r.RemoteAddr
	if i := strings.LastIndex(host, ":"); i > 0 {
		host = strings.Trim(host[:i], "[]")
	}
	return host
}

func strconvI(n int) string {
	if n == 0 {
		return "0"
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
