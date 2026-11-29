// Package catalog implements universal product normalization: URL and price
// canonicalization, field cleanup, quality scoring and duplicate signals.
package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"universalscraper/internal/domain"
)

// Tracking parameters that never affect product identity. Marketplace share
// links routinely carry these, so they are stripped before hashing.
var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true, "utm_content": true,
	"utm_term": true, "utm_id": true, "utm_name": true, "utm_reader": true,
	"gclid": true, "fbclid": true, "msclkid": true, "yclid": true, "igshid": true,
	"spm": true, "spm_id_from": true, "scm": true, "share_from": true, "shareby": true,
	"ref": true, "referrer": true, "source": true, "campaign": true, "affiliate_id": true,
	"aff_id": true, "clickid": true, "tracking_id": true, "si": true,
	"shopeetracker": true, "is_from_login": true, "smtt": true, "pdp_market": true,
}

// CanonicalURL returns a stable identity URL and its SHA-256 digest.
func CanonicalURL(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", fmt.Errorf("empty url")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("parse url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", "", fmt.Errorf("unsupported scheme %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", "", fmt.Errorf("missing host")
	}
	host = strings.TrimSuffix(host, ".")
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	auth := host
	if port != "" {
		auth = host + ":" + port
	}
	path := u.EscapedPath()
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		path = "/"
	}
	q := u.Query()
	for k := range q {
		lk := strings.ToLower(k)
		if trackingParams[lk] || strings.HasPrefix(lk, "utm_") {
			delete(q, k)
		}
	}
	// Sort keys for a deterministic query string.
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		vals := q[k]
		sort.Strings(vals)
		for _, v := range vals {
			if sb.Len() > 0 {
				sb.WriteByte('&')
			}
			sb.WriteString(url.QueryEscape(k))
			sb.WriteByte('=')
			sb.WriteString(url.QueryEscape(v))
		}
	}
	canonical := u.Scheme + "://" + auth + path
	if sb.Len() > 0 {
		canonical += "?" + sb.String()
	}
	sum := sha256.Sum256([]byte(canonical))
	return canonical, hex.EncodeToString(sum[:]), nil
}

var slugInvalid = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify produces a URL-safe slug capped at 200 characters.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) && r < 128, unicode.IsDigit(r) && r < 128:
			b.WriteRune(r)
		case unicode.IsSpace(r) || r == '-' || r == '_' || r == '/' || r == '.':
			b.WriteByte('-')
		}
	}
	out := slugInvalid.ReplaceAllString(b.String(), "-")
	out = strings.Trim(out, "-")
	if len(out) > 200 {
		out = strings.Trim(out[:200], "-")
	}
	if out == "" {
		out = "product"
	}
	return out
}

// CleanText collapses whitespace, normalizes NBSP and trims control characters.
func CleanText(s string) string {
	s = strings.ReplaceAll(s, "\u00a0", " ")
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// Normalize cleans a product and computes identity, quality and completeness.
func Normalize(p *domain.Product) (*domain.Normalized, error) {
	if strings.TrimSpace(p.Title) == "" {
		return nil, fmt.Errorf("product title is required")
	}
	cp := *p
	cp.Title = CleanText(cp.Title)
	if len(cp.Title) > 500 {
		cp.Title = strings.TrimSpace(cp.Title[:500])
	}
	cp.Description = strings.TrimSpace(p.Description)
	if len(cp.Description) > 60000 {
		cp.Description = cp.Description[:60000]
	}
	cp.SKU = strings.TrimSpace(cp.SKU)
	cp.ExternalID = strings.TrimSpace(cp.ExternalID)
	cp.Brand = CleanText(cp.Brand)
	cp.Category = CleanText(cp.Category)
	cp.SellerName = CleanText(cp.SellerName)
	cp.StockStatus = strings.ToLower(strings.TrimSpace(cp.StockStatus))
	cp.Currency = NormalizeCurrency(cp.Currency, cp.Price)
	cp.Images = cleanImages(cp.Images)
	cp.Attributes = cleanAttributes(cp.Attributes)
	cp.Variants = cleanVariants(cp.Variants)
	if cp.ExtractedAt.IsZero() {
		cp.ExtractedAt = nowUTC()
	}
	canonical, hash, err := CanonicalURL(cp.URL)
	if err != nil {
		return nil, err
	}
	cp.URL = canonical
	if cp.Price != nil {
		v := roundCurrency(*cp.Price, cp.Currency)
		cp.Price = &v
	}
	if cp.OriginalPrice != nil {
		v := roundCurrency(*cp.OriginalPrice, cp.Currency)
		cp.OriginalPrice = &v
	}
	if cp.Price != nil && cp.OriginalPrice != nil && *cp.OriginalPrice < *cp.Price {
		// A "discount" that is higher than the price is a data error; keep the
		// price and drop the unreliable original price.
		cp.OriginalPrice = nil
	}
	if cp.Rating != nil {
		r := *cp.Rating
		if r < 0 || r > 5 {
			cp.Rating = nil
		}
	}
	score, missing := QualityScore(&cp)
	discount := cp.Discount()
	return &domain.Normalized{
		Product:       cp,
		CanonicalURL:  canonical,
		URLHash:       hash,
		Slug:          Slugify(cp.Title),
		QualityScore:  score,
		MissingFields: missing,
		DiscountPct:   discount,
	}, nil
}

func cleanImages(in []domain.Image) []domain.Image {
	seen := map[string]bool{}
	out := make([]domain.Image, 0, len(in))
	for _, img := range in {
		u := strings.TrimSpace(img.URL)
		if u == "" || strings.HasPrefix(u, "data:") || !strings.HasPrefix(u, "http") {
			continue
		}
		if seen[u] {
			continue
		}
		seen[u] = true
		img.URL = u
		img.Position = len(out)
		out = append(out, img)
		if len(out) >= 30 {
			break
		}
	}
	return out
}

func cleanAttributes(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range in {
		k = CleanText(k)
		v = CleanText(v)
		if k == "" || v == "" || len(k) > 190 || len(v) > 1000 {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	if len(out) > 60 {
		keys := make([]string, 0, len(out))
		for k := range out {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		trimmed := map[string]string{}
		for _, k := range keys[:60] {
			trimmed[k] = out[k]
		}
		return trimmed
	}
	return out
}

func cleanVariants(in []domain.Variant) []domain.Variant {
	out := make([]domain.Variant, 0, len(in))
	for _, v := range in {
		v.Title = CleanText(v.Title)
		v.SKU = strings.TrimSpace(v.SKU)
		if v.Attributes != nil {
			v.Attributes = cleanAttributes(v.Attributes)
		}
		if v.Title == "" && v.SKU == "" && v.ExternalID == "" {
			continue
		}
		if v.Price != nil {
			x := round2Local(*v.Price)
			v.Price = &x
		}
		out = append(out, v)
		if len(out) >= 200 {
			break
		}
	}
	return out
}

// QualityScore returns 0..100 and the list of missing important fields.
// Weights sum to exactly 100.
func QualityScore(p *domain.Product) (int, []string) {
	type check struct {
		name   string
		weight int
		ok     bool
	}
	checks := []check{
		{"title", 15, len(p.Title) >= 3},
		{"price", 20, p.Price != nil && *p.Price > 0},
		{"url", 15, p.URL != ""},
		{"images", 10, len(p.Images) > 0},
		{"description", 10, len(p.Description) >= 30},
		{"currency", 5, p.Currency != ""},
		{"sku_or_external_id", 5, p.SKU != "" || p.ExternalID != ""},
		{"brand", 5, p.Brand != ""},
		{"category", 5, p.Category != ""},
		{"stock", 3, p.Stock != nil || p.StockStatus != ""},
		{"rating", 2, p.Rating != nil},
		{"seller", 3, p.SellerName != ""},
		{"attributes_or_variants", 2, len(p.Attributes) > 0 || len(p.Variants) > 0},
	}
	score := 0
	missing := []string{}
	for _, c := range checks {
		if c.ok {
			score += c.weight
		} else {
			missing = append(missing, c.name)
		}
	}
	return score, missing
}

func nowUTC() (t time.Time) { return time.Now().UTC() }

func round2Local(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }
