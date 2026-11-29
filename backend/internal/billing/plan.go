package billing

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
)

// FreePlanLimits mirror the seeded 'free' plan. They are used only when a
// tenant has no subscription row at all; entitlements otherwise always come
// from the database plan catalogue.
const (
	FreeMaxProducts     = 100
	FreeMaxJobsPerMonth = 500
	FreeMaxSources      = 1
	FreeMaxWooStores    = 1
	FreeMaxSeats        = 2
	FreeMonthlyCredits  = 500
	FreeMaxConcurrent   = 1
	FreeAPIRateLimit    = 10
	FreeStorageMB       = 512
)

type Entitlements struct {
	TenantID        string     `json:"tenant_id"`
	TenantStatus    string     `json:"tenant_status"`
	PlanID          string     `json:"plan_id"`
	PlanName        string     `json:"plan_name"`
	Tier            string     `json:"tier"`
	Status          string     `json:"status"`
	BillingInterval string     `json:"billing_interval"`
	MaxProducts     int        `json:"max_products"`
	MaxJobsPerMonth int        `json:"max_jobs_per_month"`
	MaxSources      int        `json:"max_sources"`
	MaxWooStores    int        `json:"max_woocommerce_stores"`
	MaxSeats        int        `json:"max_seats"`
	MonthlyCredits  int        `json:"monthly_credits"`
	MaxConcurrent   int        `json:"max_concurrent_jobs"`
	APIRateLimit    int        `json:"api_rate_limit"`
	StorageMB       int        `json:"storage_mb"`
	Features        []string   `json:"features"`
	TrialEndsAt     *time.Time `json:"trial_ends_at,omitempty"`
	PeriodEnd       *time.Time `json:"current_period_end,omitempty"`
	GraceEndsAt     *time.Time `json:"grace_ends_at,omitempty"`
	InGrace         bool       `json:"in_grace"`
	Suspended       bool       `json:"suspended"`
}

func (e *Entitlements) HasFeature(name string) bool {
	for _, f := range e.Features {
		if f == name || f == "*" {
			return true
		}
	}
	return false
}

func freeEntitlements(tenantID, tenantStatus, status string) *Entitlements {
	return &Entitlements{
		TenantID:        tenantID,
		TenantStatus:    tenantStatus,
		PlanID:          "free",
		PlanName:        "Free",
		Tier:            "free",
		Status:          status,
		BillingInterval: "monthly",
		MaxProducts:     FreeMaxProducts,
		MaxJobsPerMonth: FreeMaxJobsPerMonth,
		MaxSources:      FreeMaxSources,
		MaxWooStores:    FreeMaxWooStores,
		MaxSeats:        FreeMaxSeats,
		MonthlyCredits:  FreeMonthlyCredits,
		MaxConcurrent:   FreeMaxConcurrent,
		APIRateLimit:    FreeAPIRateLimit,
		StorageMB:       FreeStorageMB,
		Features:        []string{"chrome_extension", "generic_connectors", "csv_export"},
	}
}

// ForTenant returns effective entitlements, enforcing trial expiry, grace
// periods and cancellation at period end. Results are cached for 15 seconds.
func (s *Service) ForTenant(ctx context.Context, tenantID string) (*Entitlements, error) {
	if v, ok := s.cache.Load(tenantID); ok {
		if ce, ok := v.(cacheEntry); ok && time.Since(ce.at) < 15*time.Second {
			return ce.e, nil
		}
	}
	e, err := s.loadEntitlements(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	s.cache.Store(tenantID, cacheEntry{e: e, at: time.Now()})
	return e, nil
}

func (s *Service) loadEntitlements(ctx context.Context, tenantID string) (*Entitlements, error) {
	const q = `
SELECT t.status, COALESCE(t.plan,'free'),
       s.status, s.plan_id, s.billing_interval, s.trial_ends_at, s.current_period_end, s.grace_ends_at,
       p.name, p.tier, p.max_products, p.max_jobs_per_month, p.max_sources, p.max_woocommerce_stores, p.max_seats,
       p.monthly_credits, p.max_concurrent_jobs, p.api_rate_limit, p.storage_mb, p.features
FROM tenants t
LEFT JOIN subscriptions s ON s.tenant_id = t.id
LEFT JOIN plans p ON p.id = COALESCE(s.plan_id, 'free')
WHERE t.id = ?`
	var (
		tenantStatus, tenantPlan        string
		subStatus, subPlan, subInterval sql.NullString
		trialEnds, periodEnd, graceEnd  sql.NullTime
		planName, tier                  sql.NullString
		maxProducts, maxJobs, maxSrc    sql.NullInt64
		maxWoo, maxSeats, credits       sql.NullInt64
		maxConc, apiRate, storageMB     sql.NullInt64
		featuresRaw                     []byte
	)
	err := s.db.QueryRowContext(ctx, q, tenantID).Scan(
		&tenantStatus, &tenantPlan,
		&subStatus, &subPlan, &subInterval, &trialEnds, &periodEnd, &graceEnd,
		&planName, &tier, &maxProducts, &maxJobs, &maxSrc, &maxWoo, &maxSeats,
		&credits, &maxConc, &apiRate, &storageMB, &featuresRaw,
	)
	if err == sql.ErrNoRows {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("load entitlements: %w", err)
	}
	e := freeEntitlements(tenantID, tenantStatus, "free")
	if tenantStatus == "suspended" || tenantStatus == "closed" {
		e.Suspended = true
	}
	if !subStatus.Valid {
		return e, nil
	}
	now := s.clock()
	e.Status = subStatus.String
	e.PlanID = subPlan.String
	if subInterval.Valid {
		e.BillingInterval = subInterval.String
	}
	if planName.Valid {
		e.PlanName = planName.String
	}
	if tier.Valid {
		e.Tier = tier.String
	}
	if trialEnds.Valid {
		t := trialEnds.Time.UTC()
		e.TrialEndsAt = &t
	}
	if periodEnd.Valid {
		t := periodEnd.Time.UTC()
		e.PeriodEnd = &t
	}
	if graceEnd.Valid {
		t := graceEnd.Time.UTC()
		e.GraceEndsAt = &t
	}
	paid := func() {
		e.MaxProducts = intOr(maxProducts, FreeMaxProducts)
		e.MaxJobsPerMonth = intOr(maxJobs, FreeMaxJobsPerMonth)
		e.MaxSources = intOr(maxSrc, FreeMaxSources)
		e.MaxWooStores = intOr(maxWoo, FreeMaxWooStores)
		e.MaxSeats = intOr(maxSeats, FreeMaxSeats)
		e.MonthlyCredits = intOr(credits, FreeMonthlyCredits)
		e.MaxConcurrent = intOr(maxConc, FreeMaxConcurrent)
		e.APIRateLimit = intOr(apiRate, FreeAPIRateLimit)
		e.StorageMB = intOr(storageMB, FreeStorageMB)
		e.Features = decodeFeatures(featuresRaw)
	}
	switch e.Status {
	case "active", "past_due", "canceled", "trialing":
		paid()
	default:
		return e, nil
	}
	switch e.Status {
	case "trialing":
		if e.TrialEndsAt != nil && now.After(*e.TrialEndsAt) {
			return withStatus(e, "expired"), nil
		}
	case "past_due":
		if e.GraceEndsAt != nil && now.After(*e.GraceEndsAt) {
			return withStatus(e, "expired"), nil
		}
		e.InGrace = true
	case "canceled":
		if e.PeriodEnd != nil && now.After(*e.PeriodEnd) {
			return withStatus(e, "expired"), nil
		}
	}
	_ = tenantPlan
	return e, nil
}

// withStatus falls back to the free plan while retaining historical dates.
func withStatus(e *Entitlements, status string) *Entitlements {
	f := freeEntitlements(e.TenantID, e.TenantStatus, status)
	f.TrialEndsAt = e.TrialEndsAt
	f.PeriodEnd = e.PeriodEnd
	f.GraceEndsAt = e.GraceEndsAt
	f.Suspended = e.Suspended
	return f
}

func intOr(v sql.NullInt64, def int) int {
	if !v.Valid {
		return def
	}
	return int(v.Int64)
}

func decodeFeatures(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

// CheckTenantAccess blocks suspended tenants and enforces plan expiry.
func (s *Service) CheckTenantAccess(ctx context.Context, tenantID, method, path string) error {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	if e.Suspended {
		return apperr.New(http.StatusForbidden, "tenant_suspended", "This workspace is suspended. Contact support.")
	}
	if e.Status == "expired" && method != http.MethodGet && !billingPath(path) {
		return apperr.New(http.StatusPaymentRequired, "subscription_inactive",
			"Your subscription has expired. Renew your plan to resume write operations.")
	}
	return nil
}

func billingPath(path string) bool {
	for _, p := range []string{"/api/v1/auth/", "/api/v1/subscriptions", "/api/v1/invoices", "/api/v1/plans", "/api/v1/usage", "/api/v1/settings"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// RateFor powers plan-aware API rate limiting.
func (s *Service) RateFor(ctx context.Context, tenantID string) (float64, float64) {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil || e.APIRateLimit <= 0 {
		return 0, 0
	}
	rate := float64(e.APIRateLimit)
	burst := rate * 3
	if burst < 20 {
		burst = 20
	}
	return rate, burst
}
