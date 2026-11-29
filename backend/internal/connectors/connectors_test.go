package connectors

import (
	"context"
	"fmt"
	"net/url"
	"testing"

	"universalscraper/internal/extract"
)

func parseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func mustPage(t *testing.T, html string, u *url.URL) *extract.Page {
	t.Helper()
	p, err := extract.Parse([]byte(html), "text/html; charset=utf-8", u)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRegistryBuiltin(t *testing.T) {
	r := Builtin()
	for _, key := range []string{"generic", "shopee", "tokopedia", "shopify", "woocommerce", "wordpress", "custom"} {
		if _, ok := r.Get(key); !ok {
			t.Errorf("missing connector %q", key)
		}
	}
	u := parseURL(t, "https://shopee.co.id/product/1")
	got := r.Select(u, nil)
	if got == nil || got.Key() != "shopee" {
		t.Fatalf("shopee not selected: %v", got)
	}
	u2 := parseURL(t, "https://random.example.com/x")
	if got := r.Select(u2, nil); got == nil || got.Key() != "generic" {
		t.Fatalf("generic not selected: %v", got)
	}
}

func TestShopifyVariants(t *testing.T) {
	html := `<html><head>
	<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Shopify Tee","offers":{"@type":"Offer","price":"29.00","priceCurrency":"USD"}}</script>
	<script id="ProductJson-product" type="application/json">{"variants":[{"id":123,"title":"Small","sku":"TEE-S","price":"29.00","available":true},{"id":124,"title":"Large","sku":"TEE-L","price":"31.00","available":false}]}</script>
	<link rel="canonical" href="https://shop.example.com/products/tee"></head>
	<body><h1 class="product__title">Shopify Tee</h1></body></html>`
	c := Shopify{}
	u := parseURL(t, "https://shop.example.com/products/tee")
	if !c.Detect(mustPage(t, html, u)) {
		t.Fatal("shopify not detected")
	}
	p, err := c.Extract(context.Background(), Input{URL: u, HTML: []byte(html), ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Shopify Tee" {
		t.Errorf("title = %q", p.Title)
	}
	if len(p.Variants) != 2 {
		t.Fatalf("variants = %d", len(p.Variants))
	}
	if p.Variants[0].SKU != "TEE-S" || p.Variants[1].Stock == nil || *p.Variants[1].Stock != 0 {
		t.Errorf("variants wrong: %+v", p.Variants)
	}
	if p.ExternalID != "tee" {
		t.Errorf("external id = %q", p.ExternalID)
	}
}

func TestWooCommerceDetectionAndExtraction(t *testing.T) {
	html := `<html><head><meta name="generator" content="WooCommerce 9.1"></head><body class="woocommerce-page">
	<h1 class="product_title">Woo Mug</h1>
	<p class="price"><span class="woocommerce-Price-amount">Rp 75.000</span></p>
	<div id="tab-description"><p>A sufficiently long description of the WooCommerce mug for extraction.</p></div>
	<img class="woocommerce-product-gallery__image" src="https://shop.example.com/mug.jpg">
	<span class="sku">MUG-1</span></body></html>`
	u := parseURL(t, "https://shop.example.com/product/woo-mug")
	if !(WooCommerce{}).Detect(mustPage(t, html, u)) {
		t.Fatal("woocommerce not detected")
	}
	p, err := (WooCommerce{}).Extract(context.Background(), Input{URL: u, HTML: []byte(html), ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Woo Mug" || p.Price == nil || *p.Price != 75000 {
		t.Fatalf("woo parse: %q %v", p.Title, p.Price)
	}
	if p.SKU != "MUG-1" {
		t.Errorf("sku = %q", p.SKU)
	}
}

func TestCustomConnector(t *testing.T) {
	cfg := []byte(`{"selectors":{"title":[".t"],"price":[".p"]},"currency":"IDR"}`)
	c, err := NewCustom("custom", cfg)
	if err != nil {
		t.Fatal(err)
	}
	html := `<html><body><div class="t">Custom Thing</div><div class="p">Rp 10.000</div>
	<img src="https://shop.example.com/x.jpg"></body></html>`
	u := parseURL(t, "https://custom.example.com/x")
	p, err := c.Extract(context.Background(), Input{URL: u, HTML: []byte(html), ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "Custom Thing" || p.Price == nil || *p.Price != 10000 {
		t.Fatalf("custom parse: %q %v", p.Title, p.Price)
	}
	if _, err := NewCustom("custom", []byte(`{}`)); err == nil {
		t.Fatal("empty custom config accepted")
	}
}

func TestShopeeMicroUnits(t *testing.T) {
	html := `<html><head><script type="application/ld+json">
	{"@context":"https://schema.org","@type":"Product","name":"Shopee Item","offers":{"@type":"Offer","price":"15000000000","priceCurrency":"IDR"}}
	</script></head><body><h1>Shopee Item</h1><div>Rp150.000</div></body></html>`
	u := parseURL(t, "https://shopee.co.id/product/1/2")
	p, err := (Shopee{}).Extract(context.Background(), Input{URL: u, HTML: []byte(html), ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Price == nil || *p.Price != 150000 {
		got := "nil"
		if p.Price != nil {
			got = fmt.Sprintf("%v", *p.Price)
		}
		t.Fatalf("price = %s, expected micro-unit normalization", got)
	}
}

func TestTokopediaMatch(t *testing.T) {
	if !(Tokopedia{}).Match(parseURL(t, "https://www.tokopedia.com/shop/product")) {
		t.Fatal("tokopedia URL not matched")
	}
	if (Tokopedia{}).Match(parseURL(t, "https://example.com/x")) {
		t.Fatal("tokopedia matched unrelated URL")
	}
}

func TestExtensionSubmittedHTML(t *testing.T) {
	// The same connector path is used for extension-submitted HTML (no fetch).
	html := `<html><body><h1>No Price Product</h1><img src="https://shop.example.com/a.jpg"></body></html>`
	p, err := (Generic{}).Extract(context.Background(), Input{URL: parseURL(t, "https://site.example.com/p/1"),
		HTML: []byte(html), ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "No Price Product" || p.Price != nil {
		t.Fatalf("unexpected: %q %v", p.Title, p.Price)
	}
}
