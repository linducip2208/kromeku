# Connector Development

A connector turns one public product page into the universal product schema. Connectors are versioned, registered adapters with no access to tenant credentials or private endpoints.

## 1. Interface

`backend/internal/connectors/connectors.go`:

```go
type Input struct {
    URL         *url.URL
    HTML        []byte
    ContentType string
    SourceID    string
    Config      json.RawMessage // source-specific rules (custom connector)
    FetchedAt   time.Time
}

type Connector interface {
    Key() string
    Name() string
    Version() string
    Priority() int                 // higher wins when several match
    Match(u *url.URL) bool         // URL-level suitability
    Extract(ctx context.Context, in Input) (*domain.Product, error)
}

// Optional: identify a platform from page content.
type Detector interface {
    Detect(p *extract.Page) bool
}
```

Rules:

- Return `extract.ErrNoProductData` when the page genuinely has no product.
- Return `connectors.ErrSiteRequiresBrowser` when the site needs a rendered DOM.
- Do not fetch private APIs, bypass challenges, or read cookies.
- Do not update the database; persistence is the extraction service's job.
- Stamp `Connector`, `Method`, `ExtractedAt`, `Warnings`.

## 2. Extraction primitives

`internal/extract` provides:

| Function | Purpose |
|---|---|
| `Parse(body, contentType, url)` | charset-aware HTML parse |
| `Page.Meta / MetaAll` | Open Graph and meta tags |
| `Page.JSONLD()` | parsed `application/ld+json` documents |
| `Page.JSONIslands()` | `application/json` blobs (excluding Shopify variants) |
| `Page.Select` | cascadia CSS selectors |
| `Build(page, Hints{Selectors…})` | full merge pipeline and quality input |
| `WalkJSON`, `Str`, `Num`, `Obj`, `Arr` | defensive JSON traversal |
| `Page.Abs` | safe absolute URL resolution |

Merge precedence inside `Build`: custom selectors → JSON-LD → microdata → embedded JSON → Open Graph → DOM heuristics.

## 3. Adding a Go adapter

1. Create `internal/connectors/mysite.go`:

```go
package connectors

type MySite struct{}

func (MySite) Key() string     { return "mysite" }
func (MySite) Name() string    { return "My Site" }
func (MySite) Version() string { return "1.0.0" }
func (MySite) Priority() int   { return 80 }

func (MySite) Match(u *url.URL) bool {
    return strings.Contains(u.Hostname(), "mysite.com")
}

func (MySite) Detect(p *extract.Page) bool {
    return p != nil && strings.Contains(p.HTML, "mysite-app")
}

func (MySite) Extract(ctx context.Context, in Input) (*domain.Product, error) {
    sel := extract.Selectors{
        Title:  []string{"h1[data-testid=title]", "h1"},
        Price:  []string{"[data-testid=price]"},
        Images: []string{"[data-testid=gallery] img"},
    }
    p, err := extractProduct(in, sel, "mysite")
    if err != nil {
        return nil, err
    }
    // Adapter-only normalization (only with an authoritative source, e.g. a
    // visible formatted price confirming a unit conversion).
    return p, nil
}
```

2. Register it in `internal/connectors/builtin.go`:

```go
func Builtin() *Registry {
    r := NewRegistry()
    r.MustRegister(Generic{})
    r.MustRegister(MySite{}) // add
    …
}
```

3. Add a fixture test in `internal/connectors/connectors_test.go` using synthetic HTML.
4. Update `docs/FEATURES.md` and the capability list in `capabilitiesFor`.
5. Run `go test ./internal/connectors/...`.

Priority guidance: site adapters 60–100, WordPress 20, generic 0, custom 200.

## 4. Custom connector (no deploy)

A tenant can create a source with `"connector":"custom"` and a JSON config:

```json
{
  "selectors": {
    "title": ["h1.product-title", "[itemprop=name]"],
    "price": [".product-price", "[data-price]"],
    "originalPrice": ["del.price", ".compare-at"],
    "description": ["#description", ".product-details"],
    "images": [".gallery img", "img.product"],
    "brand": [".brand-name"],
    "category": [".breadcrumb a"],
    "seller": [".seller-name"],
    "sku": [".sku"],
    "stock": [".stock-status"],
    "rating": ["[itemprop=ratingValue]"],
    "reviewCount": [".reviews"],
    "soldCount": [".sold"],
    "attributes": ["table.specs tr"],
    "externalId": ["[data-product-id]"],
    "productLink": ["a.product-card"]
  },
  "currency": "IDR",
  "notes": "optional"
}
```

Rules:

- At least one of title/price/images selectors is required.
- Invalid selectors are ignored at runtime; they are validated structurally on save.
- JSON-LD/OG/DOM fallbacks still run, so selectors only need to cover what the site hides.
- The same rule shape is accepted by the extension (`hosts` + selectors), so a domain can be supported in both places.

## 5. Detection and selection

`Registry.Select(url, page)`:

1. A connector whose `Detect(page)` returns true gets `priority + 100`.
2. A connector whose `Match(url)` is true gets `priority + 10`.
3. Highest score wins; generic (priority 0, matches all http(s)) is the fallback.
4. An explicit source connector overrides detection (except `auto`).
5. `custom` is instantiated from the source config; it is not globally registered.

## 6. Versioning

- Bump `Version()` for behaviour changes that affect extracted fields.
- Products store `connector_key` and `connector_version` at ingestion time.
- Keep old versions readable; no destructive re-extraction is performed automatically.

## 7. Tests and fixtures

Use synthetic HTML; never require a live marketplace in CI:

```go
func TestMySite(t *testing.T) {
    html := `<html>…</html>`
    u, _ := url.Parse("https://mysite.com/product/1")
    p, err := (MySite{}).Extract(context.Background(), Input{
        URL: u, HTML: []byte(html), ContentType: "text/html",
    })
    …
}
```

Cover:

- full fixture (JSON-LD + DOM),
- missing price (must still return a product with a warning),
- malformed JSON-LD,
- currency/unit normalization,
- unsupported page returns `ErrNoProductData`,
- host matching and content detection.

## 8. Extraction quality guidelines

- Never invent a price or stock value.
- Prefer structured data over CSS classes that change every deploy.
- Normalize relative URLs, remove tracking parameters (handled by `catalog.Normalize`).
- Reject non-product pages; a false positive pollutes the catalog.
- Attach a warning whenever a value was inferred (e.g. currency from TLD).
- Do not parse or reuse session tokens, cookies or hidden account data.
