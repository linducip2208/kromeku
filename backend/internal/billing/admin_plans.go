package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"universalscraper/internal/apperr"
)

// PlanUpdate is the editable part of a plan. Nil fields are left unchanged.
// Prices are in the plan's existing currency; currency and plan id are fixed.
type PlanUpdate struct {
	PriceMonthly    *float64 `json:"price_monthly"`
	PriceYearly     *float64 `json:"price_yearly"`
	MaxProducts     *int     `json:"max_products"`
	MaxJobsPerMonth *int     `json:"max_jobs_per_month"`
	MaxSources      *int     `json:"max_sources"`
	MaxWooStores    *int     `json:"max_woocommerce_stores"`
	MaxSeats        *int     `json:"max_seats"`
	MonthlyCredits  *int     `json:"monthly_credits"`
	MaxConcurrent   *int     `json:"max_concurrent_jobs"`
	APIRateLimit    *int     `json:"api_rate_limit"`
	StorageMB       *int     `json:"storage_mb"`
	Features        []string `json:"features"`
	IsPublic        *bool    `json:"is_public"`
}

// AllPlans lists the complete catalogue, including plans hidden from checkout.
func (s *Service) AllPlans(ctx context.Context) ([]Plan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, tier, price_monthly, price_yearly, currency,
		max_products, max_jobs_per_month, max_sources, max_woocommerce_stores, max_seats, monthly_credits,
		max_concurrent_jobs, api_rate_limit, storage_mb, features, is_public
		FROM plans ORDER BY sort_order ASC, price_monthly ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Plan{}
	for rows.Next() {
		var p Plan
		var features []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.Tier, &p.PriceMonthly, &p.PriceYearly, &p.Currency,
			&p.MaxProducts, &p.MaxJobsPerMonth, &p.MaxSources, &p.MaxWooStores, &p.MaxSeats, &p.MonthlyCredits,
			&p.MaxConcurrent, &p.APIRateLimit, &p.StorageMB, &features, &p.IsPublic); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(features, &p.Features)
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdatePlan edits the catalogue. Existing subscribers keep their current
// limits until their plan is reactivated; the entitlement cache is flushed so
// new reads see the change immediately.
func (s *Service) UpdatePlan(ctx context.Context, id string, in PlanUpdate) (*Plan, error) {
	sets := make([]string, 0, 14)
	args := make([]any, 0, 15)
	addInt := func(column string, v *int, min int) error {
		if v == nil {
			return nil
		}
		if *v < min {
			return apperr.InvalidField(strings.ReplaceAll(column, "_", "-"), fmt.Sprintf("must be at least %d", min))
		}
		sets = append(sets, column+"=?")
		args = append(args, *v)
		return nil
	}
	if in.PriceMonthly != nil {
		if *in.PriceMonthly < 0 {
			return nil, apperr.InvalidField("price-monthly", "must not be negative")
		}
		sets = append(sets, "price_monthly=?")
		args = append(args, *in.PriceMonthly)
	}
	if in.PriceYearly != nil {
		if *in.PriceYearly < 0 {
			return nil, apperr.InvalidField("price-yearly", "must not be negative")
		}
		sets = append(sets, "price_yearly=?")
		args = append(args, *in.PriceYearly)
	}
	for _, field := range []struct {
		column string
		value  *int
		min    int
	}{
		{"max_products", in.MaxProducts, 1},
		{"max_jobs_per_month", in.MaxJobsPerMonth, 1},
		{"max_sources", in.MaxSources, 1},
		{"max_woocommerce_stores", in.MaxWooStores, 1},
		{"max_seats", in.MaxSeats, 1},
		{"monthly_credits", in.MonthlyCredits, 1},
		{"max_concurrent_jobs", in.MaxConcurrent, 1},
		{"api_rate_limit", in.APIRateLimit, 1},
		{"storage_mb", in.StorageMB, 1},
	} {
		if err := addInt(field.column, field.value, field.min); err != nil {
			return nil, err
		}
	}
	if in.Features != nil {
		clean := make([]string, 0, len(in.Features))
		seen := map[string]bool{}
		for _, feature := range in.Features {
			feature = strings.TrimSpace(feature)
			if feature == "" || seen[feature] {
				continue
			}
			if len(feature) > 60 {
				return nil, apperr.InvalidField("features", "feature keys must be at most 60 characters")
			}
			seen[feature] = true
			clean = append(clean, feature)
		}
		if len(clean) == 0 {
			return nil, apperr.InvalidField("features", "at least one feature is required")
		}
		encoded, _ := json.Marshal(clean)
		sets = append(sets, "features=?")
		args = append(args, string(encoded))
	}
	if in.IsPublic != nil {
		sets = append(sets, "is_public=?")
		args = append(args, *in.IsPublic)
	}
	if len(sets) == 0 {
		return s.Plan(ctx, id)
	}
	args = append(args, id)
	res, err := s.db.ExecContext(ctx, `UPDATE plans SET `+strings.Join(sets, ", ")+` WHERE id=?`, args...) // #nosec G202 -- fixed column fragments
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, apperr.NotFound("plan")
	}
	s.InvalidateAll()
	return s.Plan(ctx, id)
}

// InvalidateAll flushes every cached entitlement, used after a catalogue edit.
func (s *Service) InvalidateAll() {
	s.cache.Range(func(key, _ any) bool {
		s.cache.Delete(key)
		return true
	})
}
