export const JSONLD_PRODUCT_HTML = `<!doctype html><html><head>
<title>Fixture Product</title>
<meta property="og:image" content="https://fixture.example.com/og.jpg">
<script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Fixture Product","description":"A fixture product used to test extraction pipelines end to end.","sku":"FIX-001","brand":{"@type":"Brand","name":"Fixture Brand"},"category":"Home > Kitchen","image":["https://fixture.example.com/main.jpg","https://fixture.example.com/side.jpg"],
"offers":{"@type":"Offer","price":"149000","priceCurrency":"IDR","availability":"https://schema.org/InStock","seller":{"@type":"Organization","name":"Fixture Seller"}},
"aggregateRating":{"@type":"AggregateRating","ratingValue":"4.7","reviewCount":"128"}}
</script></head><body><h1>Fixture Product</h1><span>Rp 149.000</span><div>4.7 / 5 dari 128 ulasan</div><div>500 terjual</div></body></html>`;

export const DOM_PRODUCT_HTML = `<html><head><title>DOM Product</title></head><body>
<h1>DOM Product</h1>
<div class="product-price">Rp 149.000</div>
<del class="old-price">Rp 199.000</del>
<img src="https://shop.example.com/big.jpg" width="600" height="600" alt="main">
<img src="https://shop.example.com/icon.png" width="24" height="24" alt="icon">
<div class="rating">4.8 / 5 dari 210 ulasan</div>
<div>1.2rb terjual</div>
<table><tr><th>Material</th><td>Cotton</td></tr></table>
</body></html>`;

export const LISTING_HTML = `<html><head><title>Catalog</title></head><body>
<nav class="breadcrumb"><a>Home</a><a>Catalog</a></nav>
<div class="grid">
  ${[1, 2, 3, 4, 5, 6]
    .map(
      (i) => `<article class="product-card">
        <a href="/product/item-${i}"><img src="https://shop.example.com/p${i}.jpg" alt="Product ${i}"></a>
        <h3 class="product-name"><a href="/product/item-${i}">Product ${i}</a></h3>
        <span class="price">Rp ${(i * 25000).toLocaleString("id-ID")}</span>
      </article>`,
    )
    .join("")}
</div>
<div class="pagination"><a href="?page=2" rel="next">Next</a></div>
</body></html>`;

export const SHOPEE_HTML = `<html><head><script type="application/ld+json">
{"@context":"https://schema.org","@type":"Product","name":"Shopee Item","offers":{"@type":"Offer","price":"15000000000","priceCurrency":"IDR"}}
</script></head><body><h1>Shopee Item</h1><div>Rp150.000</div></body></html>`;

export const SHOPIFY_HTML = `<html><head>
<script type="application/ld+json">{"@context":"https://schema.org","@type":"Product","name":"Shopify Tee","offers":{"@type":"Offer","price":"29.00","priceCurrency":"USD"}}</script>
<script id="ProductJson-product" type="application/json">{"variants":[{"id":123,"title":"Small","sku":"TEE-S","price":"29.00","available":true},{"id":124,"title":"Large","sku":"TEE-L","price":"31.00","available":false}]}</script>
</head><body><h1 class="product__title">Shopify Tee</h1></body></html>`;

export const UNSUPPORTED_HTML = `<html><head><title>Nothing</title></head><body><p>Just an article.</p></body></html>`;
