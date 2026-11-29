package billing

import (
	"context"
	"math"
)

// HasFeature reports whether the tenant's current plan includes a feature.
// It is the enforcement point for plan entitlements; the billing cache keeps
// the lookup cheap on hot paths.
func (s *Service) HasFeature(ctx context.Context, tenantID, feature string) (bool, error) {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return false, err
	}
	return e.HasFeature(feature), nil
}

// taxLines applies the configured tax rate (TAX_RATE_PERCENT) to a subtotal.
// Tax is added on top of the plan price, matching Indonesian PPN invoices.
// With no rate configured the invoice stays tax-free.
func (s *Service) taxLines(subtotal float64) (tax, total float64) {
	rate := 0.0
	if s.cfg != nil {
		rate = s.cfg.TaxRatePercent
	}
	if rate < 0 {
		rate = 0
	}
	if rate > 100 {
		rate = 100
	}
	tax = math.Round(subtotal*rate) / 100
	total = math.Round((subtotal+tax)*100) / 100
	return tax, total
}
