# Kromeku — Feature Matrix

Legend: **CV** = complete and verified (automated evidence), **IU** = implemented but unverified externally, **PI** = partially implemented, **NI** = not implemented, **OOS** = out of scope.

Evidence types: unit test, integration test (MySQL + httptest), static/type check, build, manual code trace.

## Platform

| Feature | Status | Evidence / gap |
|---|---|---|
| Go 100% backend, no ORM | CV | `go build ./...`, 89 Go files |
| MySQL schema + migrations | CV | 17 migrations; fresh DB created by integration TestMain |
| Tenant isolation (queries + middleware) | CV | Sunset isolation tests + new WooCommerce isolation test |
| RBAC (owner/admin/member/viewer) | CV | middleware + role tests |
| API keys with method-aware scopes | CV | existing tests |
| Rate limiting | CV | `ratelimit` + middleware tests |
| Structured errors/logs, request IDs | CV | `httpx`, `observability` |
| Graceful shutdown | CV | `app`, worker close paths |
| OpenAPI documentation | PI | `docs/API_REFERENCE.md` maintained manually; no generated spec file |

## Scraper engine / adapters

| Feature | Status | Evidence / gap |
|---|---|---|
| DOM extraction | CV | winner tests + extension extractor tests |
| JSON-LD / Open Graph / meta / microdata | CV | `internal/connectors` tests |
| Shopee adapter | IU | URL item-id stamping + fixture tests; extension now reads embedded state and variants; no live marketplace test |
| Tokopedia adapter | IU | unit fixtures only |
| Shopify adapter | CV | fixture tests including variants |
| WooCommerce / WordPress source adapter | CV | fixture tests |
| Generic public product pages | CV | fixture tests |
| Custom selector sources | CV | covered by connector tests |
| Listing / search extraction | PI | extension `listing.ts` with pagination + dedupe, 4 tests; backend has no listing endpoint |
| Auto-scroll / pagination / multi-select | IU | implemented in extension; not E2E automated |
| Infinite scroll | PI | configurable auto-scroll only; no inert scroll-loop detection |
| Resume interrupted scraping | CV | persistent extension queue + recovery tests |
| Duplicate detection | CV | URL hash, external ID, SKU + tests |
| CAPTCHA/anti-bot bypass | OOS | explicitly excluded |

## Chrome extension (MV3)

| Feature | Status | Evidence |
|---|---|---|
| Popup: status, page info, scrape, progress, errors | CV | build + extractor tests |
| Content script: detection, product/listing extraction | CV | 11 extractor tests |
| Background service worker: API, retries, queue persistence | CV | api/queue tests (5), recovery |
| Options: backend URL, token, preferences | CV | typecheck + build |
| Service-worker suspension recovery | CV | stale-sending recovery test |
| Idempotency keys on submission | CV | API test asserts header |
| Permissions minimized | PI | hosts are `http(s)://*/*` because arbitrary public product pages are in scope; `activeTab` also present. Narrow via `optional_host_permissions` before store submission |
| Live Chrome run against production API | IU | not automated in CI |

## Product management

| Feature | Status | Evidence |
|---|---|---|
| List/search/filter/sort/pagination | CV | API + UI |
| Bulk select/delete/edit/duplicate/archive/restore | CV | products service tests/UI |
| Edit title/description/price/SKU/stock/category/tags/attributes/variations/images | CV | API + UI |
| Status lifecycle (imported→published→failed/archived) | PI | catalog statuses exist; publish state lives in the WooCommerce mapping, not on the product row |
| Normalization (price/currency/URL/SKU/attributes) | CV | product tests |
| History (original, changes, prices, images) | CV | product history + `product_price_history` snapshots on create/price/stock change |
| Price history API + product detail | CV | `GET /products/{id}/price-history`; integration test |
| Review queue | CV | products missing title/price/images or low quality; API + page |
| Product history retention by plan | PI | column exists; retention job not verified |

## Image processing

| Feature | Status | Evidence |
|---|---|---|
| Gallery extraction, order, featured image | CV | products service + UI |
| SSRF guard, redirect/DNS validation | CV | fetcher tests |
| MIME/signature and size limits | CV | images tests |
| Safe filenames, dedupe, bounded concurrency | CV | storage/images |
| Upload images to WooCommerce | CV | mock REST test sends `images[]`; real media sideload unverified |
| Replace/update remote images | PI | payload includes images only when `sync_images` is enabled |

## WooCommerce

| Feature | Status | Evidence |
|---|---|---|
| Store CRUD, enable/pause | CV | integration test |
| Encrypted consumer key/secret at rest | CV | integration test asserts ciphertext |
| Connection test with latency | CV | mock API 200 |
| Multiple stores per tenant | CV | schema + quota, list/mapping |
| Store URL validation (HTTPS, no credentials) | CV | unit tests |
| SSRF hardening for store hosts | CV | `guardAddress` unit tests (metadata IP, private ranges) |
| Create simple product | CV | mock API; id 501 confirmed |
| Update existing product | CV | second publish performs `PUT`, counted once |
| Draft / pending / publish | CV | status passed through payload; default per store |
| Price / sale price | CV | payload test (`regular_price`/`sale_price`) |
| Stock + stock status | CV | payload test |
| SKU, categories, tags | PI | SKU/category supported; tags not mapped |
| Variable products / variations | CV | variable parent + variations, update/delete stale; mock REST integration test; real store unverified |
| Price rules (markup + rounding) | CV | per-store markup/rounding applied to simple + variation prices |
| Image upload / featured / gallery | PI | src list sent; remote media attachment not verified |
| Bulk publish | CV | up to 500 products × 20 stores per request, queue-per-product |
| Publish to selected/all stores | CV | store_ids validated and queued |
| Schedule publishing | NI | no future `date` field exposed |
| Retry failed publishing | CV | UI re-queues; queue retries 3× with backoff |
| Product mapping ledger | CV | unique `(store, product)`, remote ID/URL/SKU/status/error |
| Category mapping | CV | mock remote categories, upsert + delete |
| Attribute/variation/brand/tag mapping | NI | category mapping only |
| Automatic category suggestions | CV | token-overlap ranking endpoint + dashboard suggestions; never auto-assigns |
| Sync price/stock/description/images | CV | per-store toggles; update payload tested |
| Sync conflict prevention | CV | remote product edited only through mapping; no blind overwrite of unmapped products |
| Verified success only | CV | mapping written after non-zero remote ID |
| Publish preflight | CV | per-product errors/warnings; invalid products are skipped, not queued |
| Adapter health | CV | success/failure per tenant+connector+host, error code, dashboard table |
| Changed-only sync | CV | sync selects mapped products whose catalog row changed since last sync |
| Auto-sync price/stock | CV | per-store toggle; mapped products queue `woo.sync` on change |
| Remote diff | CV | read-only comparison of local/remote price and stock |
| Watchlist + alerts | CV | hourly scheduled refresh, watch notifications, integration test |
| Real WooCommerce store verification | IU | requires operator credentials; mock covers protocol |

## Bulk jobs / automation

| Feature | Status | Evidence |
|---|---|---|
| Persistent MySQL queue, retries, backoff, dead letters | CV | queue/worker tests |
| Job progress/status/history/errors | CV | jobs API + UI |
| Cancellation and restart recovery | CV | recovery tests |
| Tenant + store concurrency | PI | tenant concurrency enforced; store-level concurrency relies on queue workers |
| WooCommerce jobs | CV | `woo.publish`, `woo.sync` |
| Bounded worker pool | CV | `cfg.WorkerCount` |

## SaaS / billing

| Feature | Status | Evidence |
|---|---|---|
| Register/login/logout/refresh/reset/verify | CV | auth tests |
| Invitations, users, roles | CV | governance UI/API |
| Plans, trial, grace, suspension | CV | billing lifecycle tests |
| Server-side quotas (products, jobs, sources, seats, credits, storage) | CV | quota tests |
| WooCommerce store quota | CV | `EnsureWooStoreCapacity` + integration test |
| Invoices, PDF, payment history | CV | billing |
| Payment webhook signature + idempotency | CV | payments tests |
| Midtrans/Xendit verified live | IU | provider logic + signed mock tests; no live merchant credential used |
| Admin console with real metrics | CV | platform API, no seeded demo rows in production |

## UI/UX

| Feature | Status | Evidence |
|---|---|---|
| Dashboard real data, empty/loading/error states | CV | ui-check seeded + empty workspace |
| Every nav item reaches a real page | CV | shell-check + route audit |
| WooCommerce page (stores, publish, mapping, activity) | CV | typecheck/build; backend contract tests |
| Responsive 390/768/1440 | CV | ui-check screenshots |
| PWA manifest/service worker/offline | CV | MIME fix + shell checks |
| Landing page with product-specific artwork | CV | Wan assets + build |
| Accessible modals/tables/forms | PI | keyboard/ARIA present; no full a11y audit |

## Performance / scale

| Target | Status | Evidence |
|---|---|---|
| 100k–1M+ products without RAM blowups | PI | cursor pagination, indexed tenant queries, bounded batches; **no dataset benchmark executed** |
| Million-product claim | NI | not claimed anywhere |

## Deployment

| Feature | Status | Evidence |
|---|---|---|
| Dockerfile + compose | IU | config present; not executed on this host (no Docker) |
| Env-driven config | CV | `config` |
| Backup/restore drill | CV | script + prior drill |
| CI (Go/web/extension) | CV | workflow files |

## Explicitly out of scope

Orders, sales, purchases, inventory movements, expenses, P&L, POS integration, warehouse, shipping platform, accounting, CRM, ERP. Existing code/tables are retained but removed from navigation.
