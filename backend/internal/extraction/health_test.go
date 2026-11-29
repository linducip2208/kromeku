package extraction

import (
	"errors"
	"testing"

	"universalscraper/internal/connectors"
)

func TestErrorCodeClassification(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{errors.New("Shopee returned an anti-bot challenge"), "challenge"},
		{errors.New("upstream returned 429 Too Many Requests"), "rate_limited"},
		{connectors.ErrSiteRequiresBrowser, "requires_browser"},
		{errors.New("no_product_data: page unsupported"), "no_product_data"},
		{errors.New("fetch_failed: Could not fetch the target page"), "fetch_failed"},
		{errors.New("unexpected connector failure"), "extraction_failed"},
	}
	for _, tc := range cases {
		if got := ErrorCode(tc.err); got != tc.want {
			t.Fatalf("ErrorCode(%q) = %q, want %q", tc.err, got, tc.want)
		}
	}
	if got := ErrorCode(nil); got != "" {
		t.Fatalf("ErrorCode(nil) = %q", got)
	}
}
