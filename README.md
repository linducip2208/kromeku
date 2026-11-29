# Kromeku

**Marketplace scraper to WooCommerce SaaS** — a Go API, a Manifest V3 Chrome extension and a React dashboard that extract public product data from marketplaces and product pages, normalize a catalog, and publish it to one or many WooCommerce stores through the official REST API.

This repository started empty (see `docs/KROMEKU_MASTER_AUDIT.md`). Everything below is implemented in this codebase, not inherited.

## Stack

| Layer | Technology |
|---|---|
| API + worker | Go 1.26.11, chi, MySQL driver, no ORM |
| Database | MySQL 8 (16 versioned migrations, checksum-guarded) |
| Extension | Manifest V3, TypeScript, esbuild, Vitest |
| Dashboard | React 18, TypeScript strict, Vite, hand-built SVG charts |
| Auth | JWT access + rotating refresh, scoped API keys, scoped extension tokens |

## Quick start

```powershell
# 1. Database
mysql -u root -e "CREATE DATABASE IF NOT EXISTS universal_scraper CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"

# 2. API (applies migrations, starts worker in development)
cd backend
$env:JWT_SECRET="dev-secret-please-change-32-bytes-minimum"
$env:PLATFORM_ADMIN_EMAIL="admin@platform.local"
$env:PLATFORM_ADMIN_PASSWORD="PlatformAdmin123!"
go run ./cmd/api                 # http://localhost:8080

# 3. Dashboard (dev server; production build is served by Go)
cd ../web
npm ci
npm run dev                      # http://localhost:5173

# 4. Extension
cd ../extension
npm ci
npm run build                    # chrome://extensions -> Load unpacked -> extension/dist
```

Full instructions: [`docs/INSTALLATION.md`](docs/INSTALLATION.md).

### Docker

```powershell
Copy-Item .env.docker.example .env.docker   # fill secrets and PUBLIC_URL
docker compose --env-file .env.docker up -d --build
```

Compose runs MySQL 8.4, the API and a worker. The Docker path is provided as a deploy artifact and is **not verified on this Windows host** (no Docker installed).

## What is included

- **Extraction**: Chrome extension (DOM, JSON-LD, Open Graph, microdata, embedded state) plus backend connectors for Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic sites and tenant-defined custom selectors.
- **Catalog**: universal product schema, URL canonicalization, price normalization, quality score, duplicate detection (URL, source external ID, SKU), change history, images, variants, attributes.
- **SaaS**: tenants, users with a per-tenant permission matrix, invitations, per-store access, plans, entitlements, 14-day trial, grace period, credits, transactional usage metering, invoices, proration on upgrades, money-credit ledger, credit notes, credit top-ups, PDF export, payments, signature-verified webhooks, platform super-admin console, self-service password reset and email verification.
- **Commerce removed from scope**: orders, purchases, sales, inventory, expenses and profit & loss remain in the codebase and database for backward compatibility but are no longer reachable from navigation. The product is marketplace → WooCommerce.
- **WooCommerce**: encrypted per-tenant stores, connection verification, category mapping with suggestions, product publishing (simple and variable products, draft/pending/publish), multi-store selection, price markup and rounding, preflight validation, update-in-place, changed-only sync, auto-sync, remote diff, unpublish-to-draft, per-product/store publish locks, per-store sync field toggles, failed-publish retry and a product/store mapping ledger.
- **Watchlist**: scheduled product checks with price/stock notifications and optional auto-sync to WooCommerce.
- **Planning**: campaigns that group products, a publish calendar that dispatches scheduled products through the normal WooCommerce publisher, and team tasks with assignees and due dates.
- **Shopee**: extension reader for the public embedded product state (item/shop IDs, variants, seller, rating, sold count), `-i.` URL detection, listing links, micro-unit price confirmation, explicit challenge/error codes, and per-host pacing for backend fetches.
- **Catalog quality**: review queue for missing title/price/images or low quality, price/stock history snapshots, and adapter health (success rate, last error code per connector and host).
- **Operations**: durable MySQL job queue with exponential backoff, dead letters, tenant concurrency, scheduler, image mirroring, import/export pipelines, notifications, audit logs, analytics.
- **Dashboard**: React SPA with a Tillora-derived shell (topbar, mega menu, mobile drawer), real API data, responsive down to 360 px, installable PWA (manifest, service worker, offline page).
- **Public landing page**: hero, pipeline, features, security, pricing, FAQ and CTA at `/`, with real plan tiers and Wan-generated key visuals.
- **Security**: tenant isolation, method-aware scopes, SSRF-hardened fetcher (DNS pinning, private ranges, redirect validation), AES-GCM credential encryption at rest, webhook signature verification, TOTP 2FA, hashed single-use recovery tokens.

Honest feature matrix and gaps: [`docs/KROMEKU_FEATURE_MATRIX.md`](docs/KROMEKU_FEATURE_MATRIX.md).

## Verification

```powershell
cd backend
gofmt -l . && go vet ./... && go test ./... -count=1
go run golang.org/x/vuln/cmd/govulncheck@latest ./...
go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...
$env:CGO_ENABLED=1; go test -race ./internal/... -count=1   # or ./scripts/race.ps1 (see docs/TESTING.md)

cd ../web && npm run lint && npx tsc --noEmit && npm run build
cd ../extension && npx tsc --noEmit && npm test && npm run build

# with the API running:
./scripts/smoke.ps1 -BaseUrl http://localhost:8080
cd web && node scripts/ui-check.mjs http://localhost:8080
node scripts/empty-account-check.mjs http://localhost:8080
node scripts/shell-check.mjs
node scripts/recovery-check.mjs
cd .. && ./scripts/backup-restore-drill.ps1 -Database universal_scraper
```

Latest results: Go tests pass (**96 top-level tests / 10 test packages**), **gosec 0 open issues**, extension **29 tests** pass, dashboard **26 seeded + 24 empty-workspace routes** pass in headless Chrome, mega-menu shell and PWA manifest/service worker verified, WooCommerce publishing verified against a mock REST API, backup/restore drill passes, `govulncheck` 0 affecting called code, production npm audits clean. The race detector now passes locally with **0 data races** using GCC 16.2 from w64devkit.

Details and CI recipe: [`docs/TESTING.md`](docs/TESTING.md).

## Kromeku documentation

- [Master audit](docs/KROMEKU_MASTER_AUDIT.md)
- [Feature matrix](docs/KROMEKU_FEATURE_MATRIX.md)
- [Architecture](docs/KROMEKU_ARCHITECTURE.md)
- [Implementation plan](docs/KROMEKU_IMPLEMENTATION_PLAN.md)
- [Security audit](docs/KROMEKU_SECURITY_AUDIT.md)
- [WooCommerce guide](docs/WOOCOMMERCE.md)
- [Final report](docs/KROMEKU_FINAL_REPORT.md)

## Selling this

Commercial readiness is tracked separately from engineering completeness in [`docs/SALES_READINESS.md`](docs/SALES_READINESS.md). Short version:

- **Ready now:** paid pilot with a signed contract, or selling the source code with handover.
- **Not ready yet:** frictionless public self-serve checkout. Blockers are external: payment sandbox proof, lawyer sign-off on the Terms/Privacy drafts, Chrome Web Store review and a production restore drill.
- Commercial readiness score: **75/100** (25 points are external validation, not missing code). Store listing drafts and screenshots live in `deploy/chrome-store/`.
- `LICENSE` is proprietary. Redistribution or resale requires a written agreement.

## Repository layout

```
backend/     Go API, worker, migrations, tests
web/         React + TypeScript dashboard
extension/   Manifest V3 Chrome extension
scripts/     API smoke test
docs/        audit, architecture, guides, references
```

## Documentation

| Document | Contents |
|---|---|
| [MASTER_AUDIT](docs/MASTER_AUDIT.md) | Historical initial build audit (pre-WooCommerce) |
| [ARCHITECTURE](docs/ARCHITECTURE.md) | System design and data flow |
| [FEATURES](docs/FEATURES.md) | Implemented / partial / absent (current WooCommerce focus) |
| [IMPLEMENTATION_PROGRESS](docs/IMPLEMENTATION_PROGRESS.md) | Acceptance checklist and evidence |
| [SECURITY_AUDIT](docs/SECURITY_AUDIT.md) | Findings and attack attempts |
| [INSTALLATION](docs/INSTALLATION.md) | Setup on Windows/Linux |
| [DEVELOPMENT](docs/DEVELOPMENT.md) | Conventions and workflow |
| [CHROME_EXTENSION](docs/CHROME_EXTENSION.md) | Extension architecture and Shopee extraction |
| [SCRAPER_ADAPTERS](docs/SCRAPER_ADAPTERS.md) | Adapter contract, coverage, failure codes |
| [CONNECTOR_DEVELOPMENT](docs/CONNECTOR_DEVELOPMENT.md) | Adding adapters and selector rules |
| [API_REFERENCE](docs/API_REFERENCE.md) | Endpoints, scopes, errors, examples |
| [DATABASE](docs/DATABASE.md) | Schema, indexes, retention, backup |
| [SAAS](docs/SAAS.md) | Tenancy, roles, onboarding, quotas |
| [BILLING](docs/BILLING.md) | Plans, lifecycle, invoices, payments |
| [BENCHMARKS](docs/BENCHMARKS.md) | Measured evidence, target datasets, bottlenecks |
| [SECURITY](docs/SECURITY.md) | Operational security |
| [DEPLOYMENT](docs/DEPLOYMENT.md) | systemd, Nginx, scaling |
| [TROUBLESHOOTING](docs/TROUBLESHOOTING.md) | Common failures |
| [TESTING](docs/TESTING.md) | Test suites and CI |
| [SECURITY_SCANS](docs/SECURITY_SCANS.md) | gosec, govulncheck, race detector results |
| [BACKUP_RESTORE](docs/BACKUP_RESTORE.md) | Backup runbook and executed restore drill |
| [FEATURE_SCORECARD](docs/FEATURE_SCORECARD.md) | Historical score (pre-WooCommerce) |
| [SALES_READINESS](docs/SALES_READINESS.md) | Commercial readiness, blockers, go-live checklist |
| [FINAL_REPORT](docs/FINAL_REPORT.md) | Historical delivery report (pre-WooCommerce) |

## Scope and compliance

The system reads **public** product information only. It does not bypass CAPTCHAs, authentication, paywalls or anti-bot systems, and it does not access private account data. Marketplaces that require a browser are extracted with the extension while the user browses normally. Review each marketplace's terms before enabling a connector in production.

## Known limitations

- No marketplace order sync or provider-specific POS sync (merchant API credentials required).
- Shipping stores carrier/tracking/timestamps; no label purchase or live rates.
- No automatic recurring card charges, dunning or self-service refunds; invoices and verified webhooks are implemented.
- No SSO/SAML/SCIM. TOTP 2FA, password reset and email verification are implemented.
- Rate limiting: general API quotas are in-process; login and password-reset brute-force counters are shared through MySQL. Use a gateway limiter when scaling horizontally.
- Direct backend extraction cannot handle client-only rendered marketplaces; the extension is the primary interface there.
- Legal pages and `LICENSE` are operational drafts that still need a lawyer's review and the real entity details.
- The race detector runs with GCC 16.2 from `D:\tools\w64devkit\bin` (added to the user PATH); `docs/TESTING.md` documents the command.
