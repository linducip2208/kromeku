package httpapi

import (
	"math"
	"net/http"
	"sync"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter is an in-process token bucket limiter keyed by client identity.
// It protects a single API instance; deployments with multiple instances must
// front the API with a shared limiter (see docs/SECURITY.md).
type RateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	rate      float64
	burst     float64
	lastSweep time.Time
}

func NewRateLimiter(ratePerSecond float64, burst int) *RateLimiter {
	if ratePerSecond <= 0 {
		ratePerSecond = 20
	}
	if burst <= 0 {
		burst = 60
	}
	return &RateLimiter{buckets: map[string]*bucket{}, rate: ratePerSecond, burst: float64(burst), lastSweep: time.Now()}
}

func (l *RateLimiter) Allow(key string, now time.Time) (bool, float64) {
	return l.AllowN(key, 1, now)
}

func (l *RateLimiter) AllowN(key string, n float64, now time.Time) (bool, float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) > 5*time.Minute {
		for k, b := range l.buckets {
			if now.Sub(b.last) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
		l.lastSweep = now
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.rate)
		b.last = now
	}
	if b.tokens >= n {
		b.tokens -= n
		return true, b.tokens
	}
	return false, b.tokens
}

func (l *RateLimiter) SetRate(rate float64, burst float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if rate > 0 {
		l.rate = rate
	}
	if burst > 0 {
		l.burst = burst
	}
}

// RateLimit applies a per-IP limit before authentication.
func (l *RateLimiter) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := "ip:" + ClientIP(r)
			if ok, _ := l.Allow(key, time.Now()); !ok {
				w.Header().Set("Retry-After", "1")
				httpx.Fail(w, r, apperr.ErrRateLimited)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// TenantRateLimit applies the plan's API rate limit once a principal is known.
func (l *RateLimiter) TenantMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := identity.From(r.Context())
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			if limit, burst := APIRateFor(r, p); limit > 0 {
				key := "tenant:" + p.TenantID
				if !allowWith(l, key, limit, burst) {
					w.Header().Set("Retry-After", "1")
					httpx.Fail(w, r, apperr.ErrRateLimited)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// PlanRateProvider lets the app supply per-plan limits without importing billing here.
var planRateFromContext func(r *http.Request, p *identity.Principal) (float64, float64)

// SetPlanRateProvider installs the plan-aware limiter lookup (called during wiring).
func SetPlanRateProvider(fn func(r *http.Request, p *identity.Principal) (float64, float64)) {
	planRateFromContext = fn
}

func APIRateFor(r *http.Request, p *identity.Principal) (float64, float64) {
	if planRateFromContext == nil {
		return 0, 0
	}
	return planRateFromContext(r, p)
}

// perKey allows a different rate per tenant by using one limiter per key with
// the configured burst. The bucket still lives in the shared map.
func allowWith(l *RateLimiter, key string, rate, burst float64) bool {
	l.mu.Lock()
	b, ok := l.buckets[key]
	now := time.Now()
	if !ok {
		b = &bucket{tokens: burst, last: now}
		l.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens = math.Min(burst, b.tokens+elapsed*rate)
		b.last = now
	}
	if b.tokens >= 1 {
		b.tokens--
		l.mu.Unlock()
		return true
	}
	l.mu.Unlock()
	return false
}
