# Implementation Progress

Last updated: 29 November 2026.

This file is the honest status board. A checked item has code **and** evidence. Unchecked items are not claimed.

## Verification commands

| Check | Command | Result |
|---|---|---|
| Go build | `cd backend && go build ./...` | pass |
| Go vet | `cd backend && go vet ./...` | pass |
| Go tests | `cd backend && go test ./...` | pass (unit + DB integration) |
| gofmt | `gofmt -l .` | clean |
| Dashboard typecheck | `cd web && npx tsc --noEmit` | pass |
| Dashboard lint | `cd web && npm run lint` | pass (2 fast-refresh warnings, 0 errors) |
| Dashboard build | `cd web && npm run build` | pass |
| Extension typecheck | `cd extension && npx tsc --noEmit` | pass |
| Extension tests | `cd extension && npx vitest run` | 23 pass |
| Extension build | `cd extension && npm run build` | pass |
| API smoke | `./scripts/smoke.ps1` | 0 failures (33 steps) |
| Browser route check | `cd web && node scripts/ui-check.mjs` | 23 routes, no app console errors |

Re-run the final verification block in `docs/TESTING.md` to reproduce.

## Acceptance criteria

| Criterion | Status | Evidence |
|---|---|---|
| Backend builds successfully | ✅ | `go build ./...` |
| Database migrations work | ✅ | 9 migrations applied to MySQL 8.4; checksum guard |
| Authentication works | ✅ | register/login/refresh/logout integration + smoke |
| Tenant isolation works | ✅ | `TestAuthTenantIsolation`, `TestScopedCredentialsAndRBAC` |
| Chrome Extension builds | ✅ | esbuild output `extension/dist` |
| Extension can authenticate | ✅ | `TestScopedCredentialsAndRBAC` + extension API tests |
| Extension detects supported pages | ✅ | 11 extractor/detector Vitest tests |
| Extraction works on permitted fixtures | ✅ | JSON-LD, microdata, OG, DOM, embedded fixtures; backend connector tests |
| Product preview works | ✅ | `/extractions/preview` smoke step; popup preview editor |
| Product submission works | ✅ | extension + session submission tests |
| Go API receives products | ✅ | ingest integration tests |
| Product normalization works | ✅ | catalog unit tests + ingestion assertions |
| Duplicate detection works | ✅ | URL merge + SKU duplicate flag tests |
| Database persistence works | ✅ | integration tests against MySQL |
| Extraction history works | ✅ | sessions list/detail + smoke |
| Job status works | ✅ | queue claim/fail/retry/cancel test + dashboard |
| Retry mechanism works | ✅ | backoff test (queued, future run_at) |
| Dashboard displays real data | ✅ | headless Chrome check asserted seeded products/orders |
| Connector architecture extensible | ✅ | registry + custom connector test + guide |
| Security tests pass | ✅ | scope, RBAC, SSRF, signature, tenant tests |
| Integration tests pass | ✅ | `go test ./internal/integration` |
| Documentation complete | ✅ | 20 documents (see docs index) |

## Build log summary

- Go module: `universalscraper`, Go 1.26 language level, `toolchain go1.26.11` (patched stdlib).
- Dependencies: chi, MySQL driver, x/crypto, x/net, cascadia. No ORM, no Laravel, no Rust.
- Dashboard bundle: 368 kB JS (104 kB gzip), 25.5 kB CSS (5.9 kB gzip).
- Extension bundle: background 23.3 kB, content 54.6 kB, popup 22.4 kB, options 11.9 kB.

## Completed work by area

### Backend (Go)
- [x] Config with production guards, structured logs, request IDs
- [x] MySQL pool, embedded versioned migrations, checksum protection
- [x] Auth: register, login, refresh rotation, logout, password change, invitations
- [x] JWT + API keys + extension tokens, revocable, scoped
- [x] Method-aware scope enforcement and role middleware
- [x] Tenant lifecycle access checks (suspended/expired)
- [x] Sources, connector registry, connection test
- [x] Extraction primitives + 7 connectors + custom selector rules
- [x] Synchronous, preview, batch extraction and sessions
- [x] Durable queue: claim, backoff, dead letters, cancel, retry, stale recovery, scheduler
- [x] Products: normalization, merge, dedupe, history, images, variants, attributes
- [x] Quotas: products, jobs, credits, sources, seats, storage, concurrency
- [x] Billing: plans, entitlements, trials, grace, invoices, payments, verified webhooks
- [x] Lifecycle job: trial expiration, renewal invoices, past-due, downgrade to Free
- [x] Commerce: stores, orders, purchases, sales, inventory, expenses, P&L, POS config
- [x] Imports/exports with background processing and download
- [x] Image mirroring queue with content validation and storage metering
- [x] Analytics, settings, notifications, audit
- [x] Platform console: stats, tenants, suspend/reactivate, plan override, payment verification, system health
- [x] SSRF-hardened fetcher: DNS pinning, private ranges, redirect revalidation, size/time limits
- [x] Audit trail on sensitive operations
- [x] Tests: unit + DB integration + browser-level check

### Chrome extension
- [x] MV3 manifest, CSP, service worker, content script, popup, options
- [x] DOM/JSON-LD/OG/microdata/embedded extraction
- [x] Site adapters: Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic, custom rules
- [x] Page detection incl. pagination/infinite scroll/lazy images
- [x] Listing collection, auto-scroll, multi-select, basic submit or URL queue
- [x] Persistent queue with retry/backoff, pause/resume/cancel, duplicate window, history
- [x] Auth, token revocation UI, connection/plan/credits display
- [x] Typecheck, 29 tests, production build

### Dashboard
- [x] Auth (login/register/invite), refresh, route guard
- [x] Self-service forgot/reset password, email verification banner and legal pages
- [x] 23 routes with real API data, plus a 22-route empty-workspace check
- [x] Shared UI kit: tables, modals, tabs, badges, skeletons, empty/error states
- [x] SVG area/bar/donut charts
- [x] Responsive dark-sidebar enterprise layout
- [x] Browser verification with seeded tenant data

### Commercial
- [x] Proprietary LICENSE and Terms/Privacy drafts
- [x] Extension icons and favicon
- [x] Docker, Compose, systemd and Nginx artifacts in `deploy/`
- [x] Sales readiness assessment and go-live checklist

### Documentation
- [x] Master audit, architecture, features, progress, security audit
- [x] Installation, development, extension, connector guide
- [x] API reference, database, security, deployment, troubleshooting, testing
- [x] Feature scorecard, sales readiness, final report

## Known gaps (not blockers for the implemented scope)

| Gap | Impact | Reason / next action |
|---|---|---|
| No marketplace order sync | Orders are manual/API recorded | Requires per-marketplace private APIs and merchant authorization |
| POS integration is config-only | No stock/order pull | Provider-specific credentials and adapters needed |
| Shipping labels/rates | Carrier/tracking data is stored; no label purchase | Carrier API integrations out of scope |
| SSO/SAML/SCIM | TOTP 2FA is implemented; enterprise SSO is not | Identity-provider work |
| In-memory rate limiter | General API throttling is per process | Auth brute-force limits are shared via MySQL (0012); use a gateway limiter for per-request quotas when scaling |
| No OpenAPI JSON | Markdown API reference only | Could generate from route metadata |
| Race detector / gosec | Both run locally | Race: 0 data races. gosec: 0 open issues. See `docs/SECURITY_SCANS.md` |
| Trial grant (2,000) differs from Pro monthly credits (10,000) | UI now reports used/balance rather than a percentage of plan grant | Intentional anti-abuse cap |

## Production blockers before public launch

1. Set production secrets (`JWT_SECRET`, `ENCRYPTION_KEY`, platform admin password) and HTTPS `PUBLIC_URL`.
2. Configure a real payment provider or operational manual-transfer process.
3. Configure SMTP if invitations must be emailed (currently returned as a link).
4. Decide on a shared rate limiter when running more than one API instance.
5. Complete marketplace-specific legal review for the connectors you enable.
6. Back up MySQL and the storage directory; test restore.

No critical security finding remains open from the internal audit. External penetration testing is still recommended.
