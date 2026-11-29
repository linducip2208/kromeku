// Package metrics exposes a small Prometheus-compatible text endpoint built
// from the application database. It intentionally avoids extra dependencies.
package metrics

import (
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

type Handler struct {
	db         *sql.DB
	token      string
	production bool
	requests   atomic.Int64
	started    time.Time
}

func New(db *sql.DB, token string, production bool) *Handler {
	return &Handler{db: db, token: token, production: production, started: time.Now()}
}

// Middleware counts requests; it is cheap and lock-free.
func (h *Handler) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.requests.Add(1)
			next.ServeHTTP(w, r)
		})
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.token != "" {
		provided := ""
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			provided = strings.TrimPrefix(auth, "Bearer ")
		} else {
			provided = r.URL.Query().Get("token")
		}
		if provided != h.token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	} else if h.production || !isLoopback(r.RemoteAddr) {
		// Without a token metrics are only available to a local scraper in
		// development. Production must set METRICS_TOKEN.
		http.NotFound(w, r)
		return
	}
	ctx, cancel := contextWithTimeout(r, 4*time.Second)
	defer cancel()

	var tenants, users, products, sources int64
	var jobsQueued, jobsRunning, jobsDead int64
	var oldest sql.NullInt64
	err := h.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM tenants WHERE slug <> 'system'),
		(SELECT COUNT(*) FROM users WHERE status='active'),
		(SELECT COUNT(*) FROM products WHERE deleted_at IS NULL),
		(SELECT COUNT(*) FROM sources),
		(SELECT COUNT(*) FROM jobs WHERE status='queued'),
		(SELECT COUNT(*) FROM jobs WHERE status='running'),
		(SELECT COUNT(*) FROM jobs WHERE status='dead'),
		(SELECT COALESCE(CAST(UNIX_TIMESTAMP(UTC_TIMESTAMP(3)) - UNIX_TIMESTAMP(MIN(run_at)) AS SIGNED),0) FROM jobs WHERE status='queued')`).
		Scan(&tenants, &users, &products, &sources, &jobsQueued, &jobsRunning, &jobsDead, &oldest)
	if err != nil {
		http.Error(w, "metrics unavailable", http.StatusServiceUnavailable)
		return
	}

	var b strings.Builder
	metric := func(name, help, typ string, value int64) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n%s %d\n", name, help, name, typ, name, value)
	}
	metric("usc_tenants_total", "Active non-system tenants", "gauge", tenants)
	metric("usc_users_active_total", "Active users", "gauge", users)
	metric("usc_products_total", "Live products", "gauge", products)
	metric("usc_sources_total", "Configured sources", "gauge", sources)
	metric("usc_http_requests_total", "Requests served by this process", "counter", h.requests.Load())
	fmt.Fprintf(&b, "# HELP usc_jobs Job counts by status\n# TYPE usc_jobs gauge\n")
	fmt.Fprintf(&b, "usc_jobs{status=\"queued\"} %d\n", jobsQueued)
	fmt.Fprintf(&b, "usc_jobs{status=\"running\"} %d\n", jobsRunning)
	fmt.Fprintf(&b, "usc_jobs{status=\"dead\"} %d\n", jobsDead)
	metric("usc_queue_oldest_seconds", "Age of the oldest queued job", "gauge", oldest.Int64)
	metric("usc_uptime_seconds", "Process uptime", "counter", int64(time.Since(h.started).Seconds()))

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func isLoopback(remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
