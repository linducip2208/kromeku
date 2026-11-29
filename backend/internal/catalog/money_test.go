package catalog

import (
	"testing"

	"universalscraper/internal/domain"
)

func TestParsePrice(t *testing.T) {
	cases := []struct {
		in     string
		want   float64
		cur    string
		wantOK bool
	}{
		{"Rp 1.234.567", 1234567, "IDR", true},
		{"Rp149.000", 149000, "IDR", true},
		{"Rp 25.000 - Rp 30.000", 25000, "IDR", true},
		{"$19.99", 19.99, "USD", true},
		{"US$ 1,299.00", 1299, "USD", true},
		{"1.234,56 €", 1234.56, "EUR", true},
		{"1,299", 1299, "", true},
		{"IDR 25.000", 25000, "IDR", true},
		{"¥ 12,000", 12000, "JPY", true},
		{"not a price", 0, "", false},
		{"", 0, "", false},
	}
	for _, c := range cases {
		got, cur, ok := ParsePrice(c.in)
		if ok != c.wantOK {
			t.Errorf("ParsePrice(%q) ok=%v want %v", c.in, ok, c.wantOK)
			continue
		}
		if !ok {
			continue
		}
		if got != c.want {
			t.Errorf("ParsePrice(%q) = %v, want %v", c.in, got, c.want)
		}
		if c.cur != "" && cur != c.cur {
			t.Errorf("ParsePrice(%q) currency = %q, want %q", c.in, cur, c.cur)
		}
	}
}

func TestCanonicalURL(t *testing.T) {
	in := "HTTPS://Shop.Example.com:443/product/abc/?utm_source=newsletter&spm=123&b=2&a=1#reviews"
	canonical, hash, err := CanonicalURL(in)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://shop.example.com/product/abc?a=1&b=2"
	if canonical != want {
		t.Fatalf("canonical = %q, want %q", canonical, want)
	}
	_, hash2, _ := CanonicalURL("https://shop.example.com/product/abc?a=1&b=2&fbclid=zzz")
	if hash != hash2 {
		t.Fatal("tracking parameters affected the identity hash")
	}
	if len(hash) != 64 {
		t.Fatalf("hash length = %d", len(hash))
	}
	if _, _, err := CanonicalURL("javascript:alert(1)"); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
}

func TestNormalizeProductQuality(t *testing.T) {
	price := 149000.0
	orig := 199000.0
	p := &domain.Product{
		Title:         "  Fixture   Product ",
		URL:           "https://example.com/p/1?utm_source=x",
		Price:         &price,
		OriginalPrice: &orig,
		Currency:      "IDR",
		Description:   "A long enough description for the quality score to count it.",
		Brand:         "Brand",
		Category:      "Home > Kitchen",
		SellerName:    "Seller",
		SKU:           "SKU-1",
		Images: []domain.Image{
			{URL: "https://example.com/1.jpg"},
			{URL: "https://example.com/1.jpg"},
			{URL: "data:image/png;base64,xx"},
		},
	}
	n, err := Normalize(p)
	if err != nil {
		t.Fatal(err)
	}
	if n.Product.Title != "Fixture Product" {
		t.Errorf("title not cleaned: %q", n.Product.Title)
	}
	if len(n.Product.Images) != 1 {
		t.Errorf("images not deduplicated: %d", len(n.Product.Images))
	}
	if n.QualityScore < 75 {
		t.Errorf("quality score too low: %d (missing %v)", n.QualityScore, n.MissingFields)
	}
	if n.URLHash == "" || n.Slug != "fixture-product" {
		t.Errorf("identity wrong: %q %q", n.URLHash, n.Slug)
	}
	if n.DiscountPct == nil || *n.DiscountPct != 25.13 {
		t.Errorf("discount = %v", n.DiscountPct)
	}
}

func TestNormalizeRejectsMissingTitle(t *testing.T) {
	if _, err := Normalize(&domain.Product{URL: "https://example.com/x"}); err == nil {
		t.Fatal("expected error for missing title")
	}
}

func TestNormalizeDropsImpossibleOriginalPrice(t *testing.T) {
	price, orig := 100.0, 50.0
	n, err := Normalize(&domain.Product{Title: "Thing", URL: "https://a.example/x", Price: &price, OriginalPrice: &orig, Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if n.Product.OriginalPrice != nil {
		t.Fatal("original price lower than price should be dropped")
	}
}

func TestSlugify(t *testing.T) {
	if got := Slugify("  Kaos Polos / Cotton 30s  "); got != "kaos-polos-cotton-30s" {
		t.Errorf("slug = %q", got)
	}
}
