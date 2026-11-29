# Claims audit — what is actually shipped

Date: 2026-11-29
Scope: every capability advertised on the public landing page, the pricing
table, the in-app dashboard, and the `/plans` API.

Legend:

- **Real** — implemented and covered by automated tests.
- **Real, unverified externally** — implemented and tested against fixtures or a
  mock server, but never against the live third party (Shopee, a real
  WooCommerce store).
- **Partial** — exists with a narrower scope than the wording suggests; copy was
  corrected.
- **Removed** — was advertised or listed but does not exist; removed from copy
  or the plan catalogue.

## Landing page and pricing

| Claim | Status | Evidence |
|---|---|---|
| Scrape Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic pages, custom selectors | Real, unverified externally | `backend/internal/connectors/{marketplaces,shopify,woocommerce,wordpress,generic}.go`; embedded-state Shopee parser in `extension/src/extractor/shopee.ts`; adapter tests. No live Shopee run. |
| Chrome extension captures products from the browser | Real | MV3 extension, 29 tests, packaged `extension/universal-scraper-1.0.0.zip` served by `/api/v1/extension/download`. |
| Product catalog with normalization and dedupe | Real | `backend/internal/products/service.go`, unique constraints in `0004_products.sql`, quality score in normalization. |
| Manage thousands of products | Real | Plan limits and pagination; no 100k/1M benchmark yet. |
| WooCommerce publishing (simple and variable) | Real, unverified externally | `backend/internal/woocommerce/service.go`, `variants.go`; integration tests against an httptest WooCommerce server. No live store. |
| Category mapping and suggestions | Real | `preflight.go`, `woocommerce/service.go`, store category endpoints. |
| Preflight before publish | Real | `backend/internal/woocommerce/preflight.go` + tests. |
| Update-in-place, no duplicate creation | Real | Mapping ledger + remote ID update path; integration tests. |
| Unpublish to draft | Real | `0015_unpublish.sql`, advisory lock tests. |
| Auto-sync price and stock to mapped products | Real | `woocommerce_stores.auto_sync`, change hook in `products/service.go`, `integration/watchlist_autosync_test.go`. New products are never auto-published (copy now states this). |
| Remote price/stock diff before update | Real | `backend/internal/woocommerce/diff.go` + tests. |
| Price and stock history | Real | `price_history` snapshots on create, extraction change and manual edits. |
| Watchlist monitoring and alerts | Real | `backend/internal/watchlist`, hourly `watch.refresh` in `worker/scheduler.go`. |
| Image mirroring (Business) | Real, gated | `backend/internal/images/images.go`, `image.mirror` queue job, tenant storage quota. Requires the `image_mirroring` plan feature; local storage only, no S3 driver. |
| Multi-store publishing | Real | Store quota enforced by `billing.EnsureWooStoreCapacity`; per-store preflight. |
| Multi-tenant isolation | Real | Tenant-scoped queries across handlers; isolation tests. |
| Roles and audit trail | Real | `RequireRole`, `/api/v1/audit-logs`, settings page. |
| API access (Pro+) | Real, gated | API keys + bearer auth. New keys require the `api_access` feature; existing keys keep working after a downgrade. |
| Plan limits: products, credits, sources, stores, seats, storage | Real | `0007_seed_plans.sql`, `billing/quota.go`. Store quota: 1/3/10/100 matches the pricing table. |
| 14-day trial on Pro, then Free | Real | `billing/service.go` (`trialDays = 14`), `billing/lifecycle.go` downgrade. |
| Credits metered per extraction and ingest | Real | `extraction/service.go`, `products/service.go`, `billing/quota.go`. |
| Self-host with Go + MySQL | Partial → corrected | Dockerfile and Compose exist; the API serves the built dashboard from `WEB_DIR`, it is not embedded in a single binary. Compose has not been executed on a clean machine. Copy now says so. |
| Scheduled scraping / "Jadwalkan scraping" | Removed | There is no per-source cron. The only scheduler is the hourly watchlist refresh plus event-driven auto-sync. Copy now says "Auto Sync & Monitoring". |
| "Secara Otomatis" in the headline | Partial → corrected | First publish is user-triggered; only price/stock sync is automatic. Headline now says "Tanpa Copy-Paste" and the FAQ explains the boundary. |
| "Kelola beberapa brand atau klien" in one account | Partial → corrected | One login belongs to one tenant. The SaaS isolates many tenants, but there is no workspace switcher. Copy now describes isolation only. |
| Dedicated support (Enterprise) | Service commitment | Not software. Nothing in the repo can prove staffing or SLA. |

## Dashboard

| Claim | Status | Evidence |
|---|---|---|
| KPI cards, 30-day chart, scraping progress, store list, activity, job queue | Real | All values come from `/analytics/overview`, `/woocommerce/stats`, `/woocommerce/stores`, `/notifications`, `/extraction-jobs`. |
| "Priority queue" (upgrade card) | Removed | Jobs have a priority column, but no plan grants a higher priority. Bullet replaced with auto-sync. |
| "Data Anda dienkripsi" | Partial → corrected | Store credentials are encrypted with AES-256-GCM; the rest of the database is not application-encrypted. Copy now names the credential encryption. |
| "Keamanan Data Terjamin" | Real, scoped | Tenant isolation, hashed passwords, encrypted credentials, role checks; no third-party security certification. |

## Plan catalogue (`/plans`)

| Feature key | Status |
|---|---|
| `chrome_extension`, `generic_connectors`, `all_connectors`, `csv_export`, `json_export`, `api_access`, `image_mirroring`, `pos_integration`, `custom_connectors` | Exist in code. |
| `auto_sync` | Exists; replaced the vague `scheduled_sync` label. |
| `priority_support`, `dedicated_support` | Service commitments. |
| `sso` | **Removed** in `0017_plan_feature_truth.sql`; SSO/SAML is not implemented. |

## Billing and access changes (2026-11-29)

| Capability | Status | Evidence |
|---|---|---|
| Plan catalogue editing from the platform console | Real | `GET/PATCH /platform/plans`, `billing.UpdatePlan`, Plans tab in `/platform`; entitlement cache flushed on save. |
| Plan feature enforcement | Real | `billing.HasFeature` gates API keys (402), WooCommerce auto-sync (402) and image mirroring (job skipped). |
| Tax on invoices | Real | `TAX_RATE_PERCENT`; checkout and renewals compute subtotal/tax/total. Live check: Rp 799,000 + Rp 87,890 = Rp 886,890. |
| Billing email | Real when SMTP is configured | Invoice created, paid, failed, refunded and downgraded emails to owners/admins; no-op without SMTP. |
| Owner transfer | Real | `POST /users/{id}/transfer-owner` (owner only), transactional demotion, refresh tokens revoked, stored role re-checked so a stale JWT cannot transfer. |
| Modal overlays | Fixed | `.modal-backdrop` z-index raised above the sticky topbar; headers were previously covered. |

## Gaps that remain

1. No live WooCommerce store or live Shopee page has been exercised.
2. No proration, add-ons/top-ups, coupons or admin-initiated refund/credit-note flow.
3. Docker Compose has not been run on a clean host.
4. Load benchmarks stop at test-scale data, not 100k/1M products.
5. Custom roles, workspace switching, SSO and enforced 2FA policy are not built.
