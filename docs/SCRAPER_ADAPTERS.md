# Scraper adapters

The extraction engine is modular. A connector implements a small interface and is registered once; the fetcher, normalization, deduplication and persistence are shared.

## 1. Interface

```go
type Connector interface {
    Key() string
    Name() string
    Version() string
    Priority() int
    Match(*url.URL) bool
    Extract(context.Context, Input) (*domain.Product, error)
}
```

`Input` carries the URL, HTML, content type, source config and fetch timestamp. A connector returns a `domain.Product`; optional fields are pointers so missing data stays unknown instead of becoming zero.

## 2. Bundled coverage

| Key | Platform | Version | Priority | Live verification |
|---|---|---|---|---|
| `shopee` | Shopee (ID/MY/SG/PH/TH/VN/TW/BR/MX) | 1.0.0 | 90 | Fixture only |
| `tokopedia` | Tokopedia | 1.0.0 | 90 | Fixture only |
| `shopify` | Shopify storefronts | 1.0.0 | 70 | Fixture, variants |
| `woocommerce` | WooCommerce storefronts (as a source) | 1.0.0 | 60 | Fixture |
| `wordpress` | WordPress product/article pages | 1.0.0 | 20 | Fixture |
| `generic` | Any public HTTP(S) product page | 1.0.0 | 0 | Fixture |
| `custom` | Tenant CSS selector rules | 1.0.0 | 200 | Per source |

Extraction strategies, in priority order: custom selectors → JSON-LD → microdata → embedded JSON → Open Graph → DOM heuristics.

## 3. Shopee specifics

- The backend stamps `external_product_id` from both URL shapes (`-i.shop.item` and `/product/shop/item`).
- Anti-bot challenge pages are detected and returned as an actionable error; they are never bypassed.
- Prices exposed in 1/100000 units are rescaled only when a visible `Rp ...` amount confirms the result.
- The Chrome extension reads the embedded product state for richer variants, seller, rating and sold count.
- Per-host pacing delays Shopee fetches inside one API process (1.2 s) and Tokopedia (0.8 s). This is not a distributed rate limiter.

## 4. Adding an adapter

1. Create `backend/internal/connectors/<name>.go` implementing `Connector`.
2. Register it in `builtin.go` with a stable key and version.
3. Add fixtures under `internal/connectors` covering: normal product, missing fields, variant product, challenge/unavailable page, URL matching.
4. Document supported fields and known gaps in this table.
5. Bump `Version()` when extraction behavior changes; stored products keep the connector version used at extraction time.

Tenant-specific selectors can be shipped without a deploy through the `custom` connector.

## 5. Failure taxonomy

| Code | Meaning | Operator action |
|---|---|---|
| `challenge` | CAPTCHA / anti-bot / verification page | Open the page normally or use the extension; do not automate around it |
| `rate_limited` | Upstream 429 / too many requests | Wait and retry |
| `requires_browser` | Content only exists after client rendering | Use the Chrome extension |
| `requires_login` | Page needs an authenticated session | Not supported |
| `layout_changed` | Page loaded but expected fields disappeared | Update adapter/selectors |
| `no_product_data` | No product data on the page | Check the URL |
| `fetch_failed` | Network/DNS/TLS failure | Check host/connectivity |
| `unsupported_site` | No connector matches | Add a source/adapter |

Health is recorded per tenant, connector and host in `adapter_health` and shown on the Connectors page.

## 6. Compliance boundaries

- Public pages only; no login, paywall, CAPTCHA or anti-bot bypass.
- No private marketplace endpoints or stolen cookies.
- Respect site terms and local law; the operator chooses which pages to fetch.
