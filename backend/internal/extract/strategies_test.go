package extract

import (
	"errors"
	"net/url"
	"testing"
)

func TestOpenGraphOnly(t *testing.T) {
	html := `<html><head>
	<title>OG Product</title>
	<meta property="og:title" content="OG Product">
	<meta property="og:description" content="An open graph only product description.">
	<meta property="og:image" content="https://shop.example.com/a.jpg">
	<meta property="product:price:amount" content="19.99">
	<meta property="product:price:currency" content="USD">
	</head><body></body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/2")
	prod, warnings, err := Build(p, Hints{})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Price == nil || *prod.Price != 19.99 {
		t.Fatalf("price = %v warnings=%v", prod.Price, warnings)
	}
	if prod.Currency != "USD" {
		t.Errorf("currency = %q", prod.Currency)
	}
	if len(prod.Images) != 1 {
		t.Errorf("images = %d", len(prod.Images))
	}
	if prod.Method != "opengraph" {
		t.Errorf("method = %q", prod.Method)
	}
}

func TestDOMFallback(t *testing.T) {
	html := `<html><head><title>DOM Product</title></head><body>
	<h1>DOM Product</h1>
	<div class="product-price">Rp 149.000</div>
	<del class="old-price">Rp 199.000</del>
	<img src="https://shop.example.com/big.jpg" width="600" height="600" alt="main">
	<div class="rating">4.8 / 5 dari 210 ulasan</div>
	<div>1.2rb terjual</div>
	<table><tr><th>Material</th><td>Cotton</td></tr></table>
	</body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/3")
	prod, _, err := Build(p, Hints{})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Price == nil || *prod.Price != 149000 {
		t.Fatalf("price = %v", prod.Price)
	}
	if prod.Currency != "IDR" {
		t.Errorf("currency = %q", prod.Currency)
	}
	if prod.OriginalPrice == nil || *prod.OriginalPrice != 199000 {
		t.Errorf("original = %v", prod.OriginalPrice)
	}
	if prod.Rating == nil || *prod.Rating != 4.8 {
		t.Errorf("rating = %v", prod.Rating)
	}
	if prod.ReviewCount == nil || *prod.ReviewCount != 210 {
		t.Errorf("reviews = %v", prod.ReviewCount)
	}
	if prod.SoldCount == nil || *prod.SoldCount != 1200 {
		t.Errorf("sold = %v", prod.SoldCount)
	}
	if prod.Attributes["Material"] != "Cotton" {
		t.Errorf("attributes = %v", prod.Attributes)
	}
	if prod.Method != "dom" {
		t.Errorf("method = %q", prod.Method)
	}
}

func TestEmbeddedNextData(t *testing.T) {
	html := `<html><head><title>Embedded</title></head><body>
	<script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"product":{
	"name":"Embedded Product","price_min":250000,"currency":"IDR","shop_name":"Embedded Shop",
	"images":[{"url":"https://shop.example.com/e1.jpg"}],"sold":321,
	"item_rating":{"rating_star":4.9,"rating_count":88},"stock":7}}}}</script>
	</body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/4")
	prod, _, err := Build(p, Hints{})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Title != "Embedded Product" {
		t.Errorf("title = %q", prod.Title)
	}
	if prod.Price == nil || *prod.Price != 250000 {
		t.Errorf("price = %v", prod.Price)
	}
	if prod.SellerName != "Embedded Shop" {
		t.Errorf("seller = %q", prod.SellerName)
	}
	if prod.SoldCount == nil || *prod.SoldCount != 321 {
		t.Errorf("sold = %v", prod.SoldCount)
	}
	if prod.Stock == nil || *prod.Stock != 7 {
		t.Errorf("stock = %v", prod.Stock)
	}
}

func TestMicrodata(t *testing.T) {
	html := `<html><head><title>Micro</title></head><body>
	<div itemscope itemtype="https://schema.org/Product">
	  <span itemprop="name">Microdata Product</span>
	  <span itemprop="sku">MD-1</span>
	  <div itemprop="offers" itemscope itemtype="https://schema.org/Offer">
	    <meta itemprop="price" content="77.50">
	    <meta itemprop="priceCurrency" content="USD">
	    <link itemprop="availability" href="https://schema.org/InStock">
	  </div>
	  <img itemprop="image" src="https://shop.example.com/md.jpg">
	  <div itemprop="aggregateRating" itemscope itemtype="https://schema.org/AggregateRating">
	    <span itemprop="ratingValue">4.2</span><span itemprop="reviewCount">19</span>
	  </div>
	</div></body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/5")
	prod, _, err := Build(p, Hints{})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Title != "Microdata Product" || prod.Price == nil || *prod.Price != 77.5 {
		t.Fatalf("microdata parse failed: %q %v", prod.Title, prod.Price)
	}
	if prod.SKU != "MD-1" || prod.StockStatus != "in_stock" {
		t.Errorf("sku/stock = %q %q", prod.SKU, prod.StockStatus)
	}
}

func TestJSONLDGraph(t *testing.T) {
	html := `<html><head><script type="application/ld+json">
	{"@context":"https://schema.org","@graph":[
	  {"@type":"WebSite","name":"Shop"},
	  {"@type":"Product","name":"Graph Product","offers":{"@type":"AggregateOffer","lowPrice":"120.00","highPrice":"150.00","priceCurrency":"EUR"}}
	]}</script></head><body></body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/6")
	prod, _, err := Build(p, Hints{})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Title != "Graph Product" {
		t.Errorf("title = %q", prod.Title)
	}
	if prod.Price == nil || *prod.Price != 120 {
		t.Errorf("price = %v", prod.Price)
	}
}

func TestNoProductData(t *testing.T) {
	p := mustParse(t, `<html><head></head><body><p>nothing here</p></body></html>`, "https://example.com/page")
	_, _, err := Build(p, Hints{})
	if !errors.Is(err, ErrNoProductData) {
		t.Fatalf("err = %v", err)
	}
}

func TestSelectorOverrides(t *testing.T) {
	html := `<html><body><div class="my-title">Custom Title</div><div class="my-price">Rp 88.000</div>
	<img class="my-img" src="https://shop.example.com/c.jpg"></body></html>`
	p := mustParse(t, html, "https://shop.example.com/p/7")
	prod, _, err := Build(p, Hints{Selectors: Selectors{
		Title:  []string{".my-title"},
		Price:  []string{".my-price"},
		Images: []string{".my-img"},
	}, Connector: "custom"})
	if err != nil {
		t.Fatal(err)
	}
	if prod.Title != "Custom Title" {
		t.Errorf("title = %q", prod.Title)
	}
	if prod.Price == nil || *prod.Price != 88000 {
		t.Errorf("price = %v", prod.Price)
	}
	if prod.Method != "selectors" {
		t.Errorf("method = %q", prod.Method)
	}
}

func TestMetaAllAndAbs(t *testing.T) {
	p := mustParse(t, `<html><head><meta property="og:image" content="/a.jpg"><meta property="og:image" content="https://cdn.example.com/b.jpg"></head></html>`, "https://shop.example.com/p/1")
	imgs := p.MetaAll("og:image")
	if len(imgs) != 2 {
		t.Fatalf("meta all = %v", imgs)
	}
	if got := p.Abs("/a.jpg"); got != "https://shop.example.com/a.jpg" {
		t.Errorf("abs = %q", got)
	}
	if got := p.Abs("javascript:alert(1)"); got != "" {
		t.Errorf("unsafe abs = %q", got)
	}
	u, _ := url.Parse("https://shop.example.com/p/1")
	if u == nil {
		t.Fatal("url parse")
	}
}
