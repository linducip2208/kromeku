# Kromeku — Implementation Plan

Status is updated as work lands. All phases below were executed in this session unless marked otherwise.

## Phase 0 — Audit (done)

- Read backend packages, migrations, routes, worker, extension, dashboard, docs.
- Traced extraction, import/export, image and billing paths.
- Found: no WooCommerce publisher, no scoped store model, navigation drift into ERP/POS.
- Output: `KROMEKU_MASTER_AUDIT.md`, `KROMEKU_FEATURE_MATRIX.md`.

## Phase 1 — Scope correction (done)

- Replaced the Commerce mega-menu group with a WooCommerce group (publish, activity, stores, mapping).
- Removed P&L and POS integrations from navigation.
- Kept routes/tables (no destructive deletion) and documented them as out of scope.
- Repositioned README/landing copy to marketplace → WooCommerce.

## Phase 2 — WooCommerce foundation (done)

- Migration `0013_woocommerce.sql`: stores, product map, category map, `plans.max_woocommerce_stores`.
- `internal/woocommerce/client.go`: REST client (`wc/v3`), Basic auth, HTTPS enforcement, SSRF-guarded dialer, bounded response size, typed `APIError`.
- `internal/woocommerce/service.go`: store CRUD, encrypted credentials, connection test, category mapping, publish, failure ledger, stats, queue enqueue, sync selection.
- `internal/woocommerce/handler.go`: tenant-scoped routes with admin role for mutations and audit entries.
- Billing: `EnsureWooStoreCapacity` + free-plan constant.
- App/worker wiring: `woo.publish`, `woo.sync` job handlers.

## Phase 3 — Verification (done)

- Unit tests: URL validation, Basic auth, create/update, missing ID, API errors, category pagination, payload mapping, sync-flag omission, SSRF address guard.
- Integration test (MySQL + httptest mock store): store creation, secret encryption at rest, connection test, category list/mapping, product insert, queue publish, create-then-update (exactly one POST and one PUT), mapping status, sync selection, tenant isolation, free-plan quota.
- Full suite, vet, gosec, govulncheck, frontend build, extension tests.

## Phase 4 — Dashboard (done)

- New `WooCommercePage` with stores, publish, category mapping and sync activity tabs, backed only by real API calls.
- Store secrets are write-only in the UI.
- Retry failed publishes; queue sync for mapped products.
- URL-driven tabs (`?tab=`) so menu links land on the right panel.

## Phase 5 — Landing visuals (done)

- Local ComfyUI + Wan 2.1 T2V 1.3B generated three key visuals (hero, security, CTA).
- Wired into `landing.css` with gradient fallbacks and dark readability overlays.
- Generator scripts committed at `scripts/wan_landing.py` and `scripts/wan_landing_hires.py`.

## Phase 6 — Documentation and reporting (done)

- `KROMEKU_ARCHITECTURE.md`, `KROMEKU_SECURITY_AUDIT.md`, `WOOCOMMERCE.md`, `KROMEKU_FINAL_REPORT.md`.
- README updated: identity, migration count, features, docs links.

## Remaining work (explicitly not done)

1. Verify publishing against a real WooCommerce store with operator credentials.
2. Variable products and variation publishing.
3. Tag/brand/attribute mapping and category suggestions.
4. Scheduled (future-dated) publishing and cron-driven remote sync.
5. Move extension host permissions to optional runtime grants.
6. Benchmark 100k/1M product datasets and record results.
7. ~~Run the race detector on a host with a C compiler.~~ Done: GCC 16.2 (w64devkit), 0 races.
8. Execute Docker compose and backup/restore on a clean Linux host.
