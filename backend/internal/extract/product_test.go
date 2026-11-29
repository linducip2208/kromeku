package extract

import (
	"net/url"
	"testing"
	"time"
)

const fixtureProductHTML = `<!doctype html><html><head>
<title>Fixture Product</title>
<meta property="og:title" content="Fixture Product">
<meta property="og:description" content="A fixture product used to test extraction pipelines.">
<meta property="og:image" content="https://fixture.example.com/img/main.jpg">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Fixture Product","description":"A fixture product used to test extraction pipelines.","sku":"FIX-001","brand":{"@type":"Brand","name":"Fixture Brand"},"category":"Home > Kitchen","image":["https://fixture.example.com/img/main.jpg","https://fixture.example.com/img/side.jpg"],
"offers":{"@type":"Offer","price":"149000","priceCurrency":"IDR","availability":"https://schema.org/InStock","seller":{"@type":"Organization","name":"Fixture Seller"}},
"aggregateRating":{"@type":"AggregateRating","ratingValue":"4.7","reviewCount":"128"}}
</script></head><body><h1>Fixture Product</h1><span>Rp 149.000</span><div>4.7 / 5 dari 128 ulasan</div><div>500 terjual</div><footer>Fixture Seller</footer></body></html>`

func mustParse(t *testing.T, html, raw string) *Page {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse([]byte(html), "text/html; charset=utf-8", u)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestJSONLDProduct(t *testing.T) {
	p := mustParse(t, fixtureProductHTML, "https://fixture.example.com/product/fixture")
	prod, warnings, err := Build(p, Hints{Connector: "generic", Now: time.Now().UTC()})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if prod.Title != "Fixture Product" {
		t.Errorf("title = %q", prod.Title)
	}
	if prod.Price == nil || *prod.Price != 149000 {
		t.Fatalf("price = %v (warnings: %v)", prod.Price, warnings)
	}
	if prod.Currency != "IDR" {
		t.Errorf("currency = %q", prod.Currency)
	}
	if prod.Brand != "Fixture Brand" {
		t.Errorf("brand = %q", prod.Brand)
	}
	if prod.SellerName != "Fixture Seller" {
		t.Errorf("seller = %q", prod.SellerName)
	}
	if len(prod.Images) != 2 {
		t.Errorf("images = %d", len(prod.Images))
	}
	if prod.Rating == nil || *prod.Rating != 4.7 {
		t.Errorf("rating = %v", prod.Rating)
	}
	if prod.ReviewCount == nil || *prod.ReviewCount != 128 {
		t.Errorf("reviews = %v", prod.ReviewCount)
	}
	if prod.Method != "jsonld" {
		t.Errorf("method = %q", prod.Method)
	}
	if prod.Warnings == nil {
		// warnings may be empty; appended by connector layer
	}
}
