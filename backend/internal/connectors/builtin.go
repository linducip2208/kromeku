package connectors

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"universalscraper/internal/domain"
)

// Builtin returns the registry populated with every bundled connector.
func Builtin() *Registry {
	r := NewRegistry()
	r.MustRegister(Generic{})
	r.MustRegister(Shopee{})
	r.MustRegister(Tokopedia{})
	r.MustRegister(Shopify{})
	r.MustRegister(WooCommerce{})
	r.MustRegister(WordPress{})
	r.MustRegister(placeholderCustom{})
	return r
}

// placeholderCustom exposes the custom connector in /connectors so the
// dashboard can offer it, while requiring per-source configuration to run.
type placeholderCustom struct{}

func (placeholderCustom) Key() string           { return "custom" }
func (placeholderCustom) Name() string          { return "Custom Website" }
func (placeholderCustom) Version() string       { return "1.0.0" }
func (placeholderCustom) Priority() int         { return 200 }
func (placeholderCustom) Match(u *url.URL) bool { return false }

func (placeholderCustom) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	return nil, errors.New("custom connector must be configured on a source first")
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

func fmtSscan(s string, f *float64) (int, error) {
	var x float64
	var err error
	x, err = parseFloat(s)
	if err != nil {
		return 0, err
	}
	*f = x
	return 1, nil
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
