package connectors

import (
	"context"
	"net/url"
	"testing"
	"time"
)

func TestShopeeItemIDFromURL(t *testing.T) {
	cases := map[string]string{
		"https://shopee.co.id/Kaos-Premium-i.98765.123456": "123456",
		"https://shopee.co.id/product/98765/654321":        "654321",
		"https://shopee.co.id/search?keyword=kaos":         "",
	}
	for raw, want := range cases {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := shopeeItemID(u); got != want {
			t.Fatalf("shopeeItemID(%s) = %q, want %q", raw, got, want)
		}
	}
}

func TestShopeeExtractStampsExternalID(t *testing.T) {
	html := `<html><head>
	<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Kaos Shopee","offers":{"@type":"Offer","price":"150000","priceCurrency":"IDR"}}</script>
	</head><body><h1>Kaos Shopee</h1><div>Rp150.000</div></body></html>`
	u, _ := url.Parse("https://shopee.co.id/Kaos-Shopee-i.111.222")
	p, err := (Shopee{}).Extract(context.Background(), Input{
		URL: u, HTML: []byte(html), ContentType: "text/html", FetchedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if p.ExternalID != "222" {
		t.Fatalf("external id = %q, want 222", p.ExternalID)
	}
	if p.Title != "Kaos Shopee" {
		t.Fatalf("title = %q", p.Title)
	}
}
