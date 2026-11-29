# Feature Inventory

> **Historical scope note** — sections 5 (orders/P&L/POS) are out of the current product navigation. The canonical feature matrix is [KROMEKU_FEATURE_MATRIX](KROMEKU_FEATURE_MATRIX.md).


Legend: **Implemented** = code path, persistence, authorization and tests/verification exist. **Partial** = a real slice exists but a named sub-feature is missing. **Not implemented** = explicitly absent.

## 1. Platform & tenancy

| Feature | Status | Notes |
|---|---|---|
| Tenant registration | Implemented | Creates tenant, owner, Pro trial subscription, 2,000 trial credits, welcome notification in one transaction |
| Tenant onboarding | Implemented | Tracked `onboarding_step`, checklist page, completion endpoint; not a fake progress bar |
| Organization profile | Implemented | Name, legal name, tax ID, phone, address, currency, timezone |
| Multiple users per tenant | Implemented | Owner/admin/manager/analyst/viewer; seat quota enforced |
| Invitations | Implemented | Single-use hashed token, 7-day expiry, revoke, accept page; emailed when SMTP is configured |
| RBAC | Implemented | Role → scope map enforced by middleware on every route group |
| Tenant data isolation | Implemented | Tenant ID from principal only; cross-tenant access returns 404; integration tests |
| Platform super admin | Implemented | Bootstrapped from env; platform console, tenant suspension/reactivation, plan override, payments |
| Feature entitlements | Implemented | Plan rows drive every quota; no client-side-only checks |
| Tenant suspension | Implemented | Blocks all non-platform authenticated requests with `tenant_suspended`; tested |
| Central audit logs | Implemented | Auth, products, sources, stores, commerce, billing, platform actions; tenant + entity indexes |

## 2. Authentication & credentials

| Feature | Status | Notes |
|---|---|---|
| 2FA / TOTP | Implemented | RFC 6238, encrypted secret, ±30s window, 8 single-use recovery codes, login enforcement, enable/disable with password, dashboard + extension login support |
| Password recovery | Implemented | Uniform forgot-password response, 256-bit single-use token stored as SHA-256, 30-minute expiry, all sessions and extension tokens revoked on reset |
| Email verification | Implemented | Tokens + resend endpoint, dashboard banner, invitations and bootstrap admin auto-verified |
| Legal pages | Implemented | `/terms` and `/privacy` served by the dashboard; entity, address, contact, jurisdiction and retention come from `LEGAL_*` env vars at runtime |
| Commercial license | Implemented | Proprietary `LICENSE`; redistribution/resale requires a written agreement |
| Password hashing | Implemented | bcrypt cost 12; password policy (10+, upper/lower/digit) |
| JWT access tokens | Implemented | HS256, issuer, expiry, constant-time signature check, alg confusion rejected |
| Refresh rotation | Implemented | Hashed refresh tokens, rotation on use, revoke on password change/logout |
| Scoped API keys | Implemented | Prefix + SHA-256, explicit scopes, expiry, revoke, last-used |
| Extension tokens | Implemented | Per-device, revocable, expiry, role-derived scopes (never exceed user) |
| Rate limiting | Partial | In-process token bucket per IP and tenant plan, plus a **MySQL-backed shared limiter for login and password-reset attempts** (migration 0012). General API throttling still needs a gateway when running multiple instances |
| 2FA / SSO | Partial | TOTP + recovery codes implemented and tested; SSO/SAML/SCIM not implemented |
| Email delivery | Implemented | SMTP invitations with STARTTLS/implicit TLS when configured; one-time link still returned as fallback |
| Monitoring metrics | Implemented | Prometheus text endpoint `/metrics` with DB-derived gauges; token or loopback-only access |

## 3. Extraction

| Feature | Status | Notes |
|---|---|---|
| Chrome extension extraction | Implemented | DOM, JSON-LD, microdata, Open Graph, embedded JSON, adapters |
| Backend direct extraction | Implemented | SSRF-safe fetch; works for server-rendered stores |
| Connectors | Implemented | Shopee, Tokopedia, Shopify, WooCommerce, WordPress, Generic, Custom |
| Connector registry & versions | Implemented | Priority, content detection, per-source custom selectors |
| Page type detection | Implemented | Product, listing, search, store, category, unsupported; pagination/infinite-scroll/lazy-image signals |
| Single extraction | Implemented | Sync session + product persistence + credit consumption |
| Preview extraction | Implemented | Normalizes without persistence; returns quality and missing fields |
| Batch extraction | Implemented | Up to 200 URLs, atomic credit + job quota consumption, session counters |
| Extraction sessions | Implemented | Pause/resume/cancel, progress counters, job listing |
| Job status & retries | Implemented | Backoff, dead letters, manual retry/cancel, stale recovery |
| Image processing queue | Implemented | Optional mirroring, content-type/size checks, storage quota, local paths |
| Marketplace bot bypass | Not implemented (by design) | Challenges are reported; never circumvented |
| JavaScript-rendered pages | Extension only | Backend returns `requires_browser` when no server-rendered data exists |

## 4. Product catalog

| Feature | Status | Notes |
|---|---|---|
| Universal schema | Implemented | Title, description, URL, IDs, SKU, price/original/currency, stock, images, variants, attributes, category/brand/seller, ratings, sold count, shipping, provenance, quality |
| URL canonicalization | Implemented | Tracking parameters removed, deterministic query ordering, SHA-256 identity |
| Price normalization | Implemented | IDR/USD/EUR and other formats; zero-decimal currency rounding |
| Field cleaning | Implemented | Whitespace, control chars, image filtering/dedupe, HTML stripping |
| Quality score | Implemented | Weighted 0–100 plus missing-field list |
| Duplicate detection | Implemented | Canonical URL merge, source+external ID merge, SKU duplicate flag |
| Manual merge | Implemented | Move images, archive duplicate, history entry |
| Change history | Implemented | Created/updated/price/stock/status/merge entries |
| Categories/brands/sellers | Implemented | Tenant CRUD, auto-create from extraction, category paths |
| Product variants | Implemented | Per-product rows with price/stock/attributes |
| Variant images | Not implemented | Images are product-level |
| Bulk actions | Implemented | Archive, activate, delete (soft), max 500/request |

## 5. Commerce

| Feature | Status | Notes |
|---|---|---|
| Stores | Implemented | Marketplace/web/offline/POS channels, currency/timezone |
| Orders | Implemented | Line items, totals, COGS from inventory cost, status-driven stock movements |
| Purchases | Implemented | Supplier receipts, moving-average cost, receive/cancel with reversal |
| Sales | Implemented | Gross/net/COGS/fees, line items, inventory out |
| Inventory | Implemented | Per-store SKU stock, reservations, reorder points, immutable movements |
| Expenses | Implemented | Categories, dates, P&L inclusion |
| Profit & loss | Implemented | Revenue, COGS, gross, fees, expenses, net, margin, daily series |
| POS integrations | Out of scope | CRUD + encrypted credentials + connection status. No provider-specific live order/stock sync worker |
| Shipping & fulfillment | Out of scope (legacy) | Carrier, tracking number/URL, shipped/delivered timestamps, tracking UI; shipment labels/rates remain external |
| Tax engine | Not implemented | Tax is a manual amount field |
| Marketplace order sync | Not implemented | Orders can be recorded under any channel; no marketplace API sync |
| Scheduled product re-sync | Implemented | Daily job re-queues products older than the configured `sync_interval_hours` (50/tenant/day), consuming credits through the batch path |

### WooCommerce publishing (current product focus)

| Feature | Status | Notes |
|---|---|---|
| Stores & credentials | Implemented | Multi-store per tenant, AES-GCM encrypted consumer key/secret, connection test |
| Simple product create/update | Implemented | Official `wc/v3`, create once then update in place |
| Variable product publishing | Implemented | Parent attributes + variation create/update/delete; mock REST integration test |
| Preflight | Implemented | Title, price, images, category and variant checks; blocked products never queued |
| Price rules | Implemented | Per-store markup and rounding for simple and variation prices |
| Category mapping | Implemented | Exact source category per store + ranked suggestions |
| Sync | Implemented | Changed-only updates; per-store price/stock/description/image toggles |
| Review queue | Implemented | Products missing title/price/images or below quality threshold |
| Price history | Implemented | Snapshot on create and on price/stock change, shown on product detail |
| Adapter health | Implemented | Success/failure per connector and host with last error code |

## 6. Data movement

| Feature | Status | Notes |
|---|---|---|
| CSV import | Implemented | Header mapping, image pipes, per-row errors, 10k row cap |
| JSON import | Implemented | Array or `{products:[…]}` |
| Import queue | Implemented | Background processing, progress, partial/failed status, notification |
| CSV/JSON export | Implemented | Filter-aware, 7-day expiry, authenticated download, delete |
| Export queue | Implemented | Background build with row count and size |
| Scheduled sync | Implemented | Setting-driven daily re-sync of stale products via the normal batch queue |

## 7. Billing & SaaS operations

| Feature | Status | Notes |
|---|---|---|
| Plans | Implemented | Free, Pro, Business, Enterprise (seeded) |
| Monthly/yearly prices | Implemented | Separate price columns; yearly activation |
| Entitlements | Implemented | Products, jobs, sources, seats, credits, concurrency, API rate, storage, features |
| Trials | Implemented | 14-day Pro trial, expiry downgrade to Free |
| Grace period | Implemented | 7 days after unpaid renewal, then Free |
| Usage metering | Implemented | Transactional counters + events; monthly period |
| Scraping credits | Implemented | Atomic ledger + balance; consumed by ingest and batch jobs |
| Invoices | Implemented | Numbered, line items, periods, status, paid timestamp |
| Payments | Implemented | Manual, Midtrans, Xendit, HMAC bridge; unique provider refs |
| Webhook verification | Implemented | Midtrans SHA-512 signature, Xendit callback token, HMAC timestamped signature; replay protection |
| "Paid" integrity | Implemented | Only signed webhooks or audited admin verification can mark an invoice paid |
| Upgrade/downgrade | Implemented | Upgrades after payment; downgrades scheduled at period end |
| Proration | Not implemented | Upgrades invoice a full period |
| Invoice PDF | Implemented | Generated server-side and downloadable from the invoice detail |
| Platform analytics | Implemented | MRR/ARR, plan mix, revenue series, usage, queue health |
| Payment gateway adapters | Implemented | Real request + signature implementations; disabled without credentials |

## 8. Chrome extension

| Feature | Status | Notes |
|---|---|---|
| Manifest V3 | Implemented | Service worker (ESM), content script, popup, options |
| Page detection | Implemented | Product/listing/search/store/category, pagination, infinite scroll, lazy images |
| Single extraction | Implemented | Editable preview, quality score, warnings |
| Listing extraction | Implemented | Card collection, select all, basic-data submit or backend URL queue |
| Auto-scroll | Implemented | Bounded scroll-and-wait loop |
| Progress & controls | Implemented | Counters, progress bar, pause/resume/cancel, badge |
| Dedupe | Implemented | Canonical URL hash + 24 h window + server URL merge + idempotency key |
| Persistence/recovery | Implemented | Queue state in `chrome.storage.local`; stale `sending` retried |
| Retry with backoff | Implemented | 429/5xx/network retries, non-retryable validation fails fast |
| Auth | Implemented | Email/password → revocable scoped extension token |
| History | Implemented | Local last 50 submissions |
| Tests | Implemented | 29 Vitest tests (extractor, API, queue) |
| Published store listing | Not implemented | Load unpacked / package ZIP; store assets and review submission are operational work |

## 9. Dashboard

25 routes are implemented and browser-verified against real seeded API data:

overview, products, product detail, sources, connectors, extraction jobs, history, stores, orders, purchases, sales, inventory, imports, exports, analytics, profit & loss, integrations, API keys, subscription/billing, users, settings/audit, Chrome extension, onboarding, platform console, login, register, invite acceptance, 404.

| Feature | Status |
|---|---|
| Enterprise layout, responsive navigation, topbar, notifications | Implemented |
| Tillora-derived shell: topbar, mega menu, mobile drawer, 360 px layout | Implemented, browser-verified |
| Public landing page at `/`: hero, pipeline, features, security, pricing, FAQ | Implemented, browser-verified |
| Installable PWA: manifest, service worker, offline page, icons | Implemented, manifest + SW verified |
| Download extension button (authenticated, single ZIP) | Implemented |
| Real tables with search/filter/sort/pagination | Implemented |
| Bulk product actions | Implemented |
| SVG charts from live aggregates | Implemented (no chart library, no synthetic series) |
| Modals, toasts, skeletons, empty/error states | Implemented |
| Billing checkout + invoice detail | Implemented |
| Platform console actions | Implemented |
| Visual regression suite | Not implemented (headless route/console check and screenshots exist) |

## 10. Explicitly absent

- Email/SMS outside SMTP (invitations, password reset and verification are emailed; SMS is not).
- SSO/SAML/SCIM (TOTP 2FA is implemented).
- Automatic recurring card charges, dunning emails and self-service refunds (invoices, verified webhooks and manual verification are implemented).
- Outbound customer webhooks.
- Marketplace order/stock pull sync; POS provider-specific sync adapters.
- Legal compliance certification or PSrE/e-signature integration.
