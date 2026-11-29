package woocommerce

import (
	"math"

	"universalscraper/internal/apperr"
)

var roundingOptions = map[int]bool{0: true, 1: true, 10: true, 50: true, 100: true, 500: true, 1000: true, 5000: true, 10000: true}

func validateMarkup(v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < -90 || v > 1000 {
		return apperr.InvalidField("price_markup_pct", "markup must be between -90 and 1000 percent")
	}
	return nil
}

func validateRounding(v int) error {
	if !roundingOptions[v] {
		return apperr.InvalidField("price_rounding", "rounding must be 0, 1, 10, 50, 100, 500, 1000, 5000 or 10000")
	}
	return nil
}

func priceRule(markup *float64, rounding *int) (float64, int, error) {
	m, r := 0.0, 0
	if markup != nil {
		m = *markup
	}
	if rounding != nil {
		r = *rounding
	}
	if err := validateMarkup(m); err != nil {
		return 0, 0, err
	}
	if err := validateRounding(r); err != nil {
		return 0, 0, err
	}
	return m, r, nil
}

// applyPriceRule applies the store's markup and rounding to a source price.
func applyPriceRule(value float64, store *Store) float64 {
	if store == nil || value <= 0 {
		return value
	}
	value *= 1 + store.PriceMarkupPct/100
	if store.PriceRounding > 0 {
		step := float64(store.PriceRounding)
		value = math.Round(value/step) * step
	}
	return math.Round(value*100) / 100
}

// storePrices converts a source price pair into WooCommerce regular/sale prices.
func storePrices(price float64, original *float64, store *Store) (float64, *float64) {
	salePrice := applyPriceRule(price, store)
	if original == nil || *original <= price {
		return salePrice, nil
	}
	regular := applyPriceRule(*original, store)
	if regular <= salePrice {
		return salePrice, nil
	}
	return regular, &salePrice
}

func ptr(v float64) *float64 { return &v }
