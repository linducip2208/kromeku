# Kromeku — Master Audit

Date: 2026-11-29
Scope: existing repository at `D:\project laravel\shopeescraper`
Method: source inspection, schema review, route inventory, execution-path tracing, test runs. Nothing in this document is inferred from a menu entry or a table name alone.

## 1. Product identity after this pass

Kromeku is a **marketplace scraper to WooCommerce SaaS**:

```
Marketplace / public product page
  -> Chrome MV3 extension or backend connector
  -> Kromeku catalog (normalize, dedupe, manage)
  -> WooCommerce publisher (official REST API)
  -> One or many WooCommerce stores per tenant
```

Out of scope and no longer presented in navigation: orders, purchases, sales, inventory movements, expenses, P&L, POS, generic CRM/ERP, shipping management.

## 2. Original repository condition

The repository was not empty when this audit began: it already contained a working Go API, MySQL migrations, a React dashboard, a Chrome MV3 extension, a durable job queue, billing, tenant isolation and tests. Two structural gaps mattered:

1. **No WooCommerce publishing existed.** The only WooCommerce code was a read-only connector (`internal/connectors/woocommerce.go`) used to extract products *from* a WooCommerce storefront. There was no store credential model, no REST client, no publish queue, no product/store mapping, no category mapping and no publishing UI.
2. **The product identity had drifted into generic commerce.** Navigation exposed Orders, Sales, Purchases, Inventory, POS Integrations and Profit & Loss. These are ERP/POS concerns and contradicted the marketplace → WooCommerce scope.

## 3. Codebase inventory

| Area | Location | State |
|---|---|---|
| HTTP API | `backend/internal/httpapi`, `backend/internal/app` | Working, chi router, versioned `/api/v1` |
| Auth | `backend/internal/auth` | JWT access + rotating refresh, TOTP, recovery, email verification |
| Tenancy/RBAC | `backend/internal/identity`, `backend/internal/platform` | Enforced in middleware and queries |
| Catalog | `backend/internal/products` | CRUD, normalization, dedupe, history, images, variants |
| Extraction | `backend/internal/extraction`, `backend/internal/connectors` | DOM/JSON-LD/OG/microdata + 7 connector keys |
| Sources | `backend/internal/sources` | Marketplace sources and selectors |
| Queue/worker | `backend/internal/queue`, `backend/internal/worker` | Durable MySQL queue, bounded pools, backoff, dead letters |
| Images | `backend/internal/images`, `backend/internal/storage` | SSRF-guarded mirroring, bounded concurrency |
| Billing | `backend/internal/billing`, `backend/internal/payments` | Plans, entitlements, quotas, invoices, signed webhooks |
| **WooCommerce** | `backend/internal/woocommerce` (new) | Stores, encrypted credentials, publish/sync, mappings, queue jobs |
| Dashboard | `web/src` | React 18 + Vite, Tillora-derived shell |
| Extension | `extension/src` | MV3 popup, content script, service worker, options, adapters |
| Migrations | `backend/internal/database/migrations` | 13 files, checksum-guarded |
| Docs | `docs/` | Extended in this pass with the KROMEKU set |

## 4. Execution paths verified

- **Auth**: register → tenant + owner + trial subscription → JWT pair; refresh rotates tokens; login rate-limited; platform admin seed.
- **Extraction**: URL → queue `extraction.url` → fetcher (SSRF guarded) → connector registry → normalization → dedupe → product row/credits.
- **Import/export**: CSV/JSON file → bounded parser → product upsert with tenant scope.
- **Images**: product hook → `image.mirror` job → guarded download → storage → product_images.
- **Billing**: lifecycle job → trial/grace/suspension; quota helpers query live counts and cache entitlements for 15 s.
- **WooCommerce publish**: API → `woocommerce.Service.EnqueuePublish` (validates tenant ownership of every store and product) → `woo.publish` queue job → worker → REST `POST /wp-json/wc/v3/products` → mapping row written only after a confirmed remote ID.
- **WooCommerce update**: second publish/sync finds `remote_id` → `PUT /wp-json/wc/v3/products/{id}` → mapping status `updated`.
- **WooCommerce sync**: `POST /api/v1/woocommerce/sync` selects only already-mapped products → `woo.sync` jobs → update, never create.

## 5. Findings fixed in this pass

| # | Finding | Severity | Resolution |
|---|---|---|---|
| 1 | No WooCommerce publishing module | Critical (product) | Added `internal/woocommerce` (client, service, handler), migration `0013_woocommerce.sql`, worker jobs, dashboard page |
| 2 | Consumer keys/secrets would have no storage model | High | AES-GCM encrypted columns; secrets never returned by the API |
| 3 | No per-plan WooCommerce store limit | Medium | `plans.max_woocommerce_stores` + `EnsureWooStoreCapacity` |
| 4 | Publishing could duplicate remote products on retry | High | `woocommerce_product_map` unique key `(store_id, product_id)`; publish updates when a remote ID exists |
| 5 | Store URL could be pointed at internal services (SSRF) | High | HTTPS-only outside local opt-in; `guardAddress` rejects loopback/private/link-local/metadata on every dial |
| 6 | Success could be reported without proof | High | Mapping is written only after WooCommerce returns a non-zero product ID; failures are recorded as `failed` with the API message |
| 7 | Out-of-scope modules dominated navigation | Medium (positioning) | Commerce menu replaced with WooCommerce; P&L and POS removed from navigation; routes retained for compatibility |
| 8 | Landing page had no product-specific artwork | Low | Three Wan 2.1 T2V key visuals generated locally and wired into hero/security/CTA with gradient fallback |

## 6. Intentionally retained but hidden

Removed from navigation, kept for data compatibility and direct URLs: `/orders`, `/sales`, `/purchases`, `/inventory`, `/pnl`, `/integrations`, `/stores` (legacy sales-channel stores). They are documented as out of scope and should be migrated out before a public release if the operator wants a strict sidebar.

## 7. Evidence

- `go build ./...` — pass
- `go vet ./...` — pass
- `go test ./... -count=1` - 68 top-level tests across 9 packages, pass
- `gosec ./...` — 0 issues (89 files, 22 123 lines)
- `govulncheck ./...` — 0 vulnerabilities affecting called code
- `npm run build` (web) — pass; `tsc --noEmit` — pass; lint 0 errors (2 fast-refresh warnings)
- extension: `tsc --noEmit` pass, 23 Vitest tests pass, build pass
- WooCommerce integration test against a mock REST server — pass (create, update, category map, sync, quota, tenant isolation)
- Race detector — not executable on this host (no `gcc`); see `docs/KROMEKU_FINAL_REPORT.md` limitations.
