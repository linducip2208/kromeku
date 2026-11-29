# Testing

The project is tested at four levels: Go unit tests, DB-backed Go integration tests, extension unit tests, and a headless-browser dashboard check. Marketplace access is never required.

## 1. Go tests

```powershell
cd backend
go test ./... -count=1
```

- Unit tests: `catalog`, `security`, `extract`, `connectors`, `payments`.
- Integration tests: `internal/integration` (needs MySQL; skipped if unavailable).
- 57 test functions total.

Integration harness:

- `TEST_MYSQL_DSN` default `root@tcp(127.0.0.1:3306)/`.
- TestMain drops and recreates `universal_scraper_test`, then runs all migrations.
- A real `httptest.Server` wraps `app.Handler()`, so middleware, auth and routing are exercised.
- The worker is not auto-started; queue behavior is tested directly.

```powershell
$env:TEST_MYSQL_DSN="root@tcp(127.0.0.1:3306)/"
go test ./internal/integration -v
```

Covered:

| Test | What it proves |
|---|---|
| `TestAuthTenantIsolation` | register, 404 on cross-tenant read/write, tenant-scoped list |
| `TestProductDedupeAndHistory` | URL dedupe, SKU duplicate flag, change history |
| `TestQuotaEnforcement` | product, credit, job, seat, source quotas all enforced with 402 |
| `TestSubscriptionCheckoutAndWebhook` | invoice creation, signature failure 401, payment activation, replay idempotency, amount mismatch 422 |
| `TestPlatformSuspensionEnforced` | suspension blocks writes; reactivation restores; tenant cannot access platform |
| `TestQueueClaimRetryCancel` | per-tenant concurrency, complete, backoff, cancel |
| `TestLifecycleTrialAndRenewal` | trial downgrade to Free, renewal invoice, no duplicate invoice |
| `TestScopedCredentialsAndRBAC` | API key scopes, user-only endpoints, extension token limits, viewer role |
| `TestTwoFactorInvoicePDFAndShipping` | TOTP setup/login/recovery/disable, invoice PDF header, shipping tracking timestamps |
| `TestPasswordResetAndEmailVerification` | uniform forgot-password response, digest-only storage, single-use reset, session revocation, email verification and reuse rejection |

## 2. Extension tests

```powershell
cd extension
npx tsc --noEmit
npx vitest run
npm run build
```

23 extension tests:

- extractor: JSON-LD, DOM heuristics, badges, Shopee micro-units, Shopify variants, detection, listing.
- API client: login, bearer/idempotency headers, retry/backoff, 401 no-retry, 422 no-retry, URL validation.
- queue: retry success, non-retryable failure, duplicate skip, pause/cancel, stale recovery.

Fixtures are synthetic HTML; `jsdom` supplies the DOM and `node:crypto` supplies SHA-256.

## 3. Dashboard

```powershell
cd web
npm run lint
npx tsc --noEmit
npm run build
```

Static checks: ESLint (0 errors, 2 fast-refresh warnings on context files), TypeScript strict, production build.

Browser check (Chrome must be installed):

```powershell
cd web
node scripts/ui-check.mjs http://localhost:8090
```

The script:

1. Registers a disposable tenant.
2. Seeds 3 products, a source, a store, inventory, an order and a sale through the real API.
3. Logs in through the real UI.
4. Visits 23 routes and fails on app error states or console errors (synthetic fixture-image DNS failures are ignored).
5. Asserts seeded data is visible on products/overview/detail.
6. Writes `ui-overview.png` and `ui-product-detail.png`.

Two additional browser scripts cover paths the seeded check cannot:

```powershell
node scripts/empty-account-check.mjs http://localhost:8090
node scripts/recovery-check.mjs http://localhost:8090
```

- `empty-account-check.mjs` registers a tenant with **no** data and visits 22 routes, failing on blank pages, app error states, HTTP 5xx or console errors. This is what caught the null `by_source` crash on the analytics overview.
- `recovery-check.mjs` walks the commercial flows in a real browser: Terms/Privacy render, forgot-password returns a development link, reset succeeds and revokes the session, login with the new password works, the unverified banner appears, resend→verify clears it.
- `legal-config-check.mjs` runs against an instance started with `LEGAL_*` env vars and asserts the configured entity, contact and retention replace the placeholders.
- `shell-check.mjs` opens the public landing page, then logs in, asserts the desktop burger is hidden, opens a mega menu, checks the PWA manifest and service worker registration, and captures desktop/mobile screenshots.
- `mega-check.mjs` hovers a mega menu, moves the pointer through the gap into the panel, scrolls with the wheel, and asserts the panel stays open until the pointer leaves.
- `download-check.mjs` clicks the dashboard **Download extension** button and verifies the browser receives the ZIP.
- `store-assets.mjs` seeds a demo workspace and captures the Chrome Web Store screenshots in `deploy/chrome-store/screenshots`.

## 4. API smoke test

With the API running and migrations applied:

```powershell
./scripts/smoke.ps1 -BaseUrl http://localhost:8090
```

33 steps cover health, registration, session, plans, sources (including invalid custom config), JSON-LD preview, ingestion, URL dedupe, list/detail/images, history, update, stats, HTML extraction, batch jobs, SSRF rejection, extension login/me/submission, billing usage and checkout, stores, inventory, order stock deduction, sale/P&L, import processing, export download, analytics, audit, platform admin and tenant isolation.

The script creates disposable tenants; it is safe to run against a development database. Do not run it against production.

## 5. Security checks

```powershell
cd backend
go run golang.org/x/vuln/cmd/govulncheck@latest ./...

cd ../web && npm audit --omit=dev
cd ../extension && npm audit --omit=dev
```

Expected: `govulncheck` reports 0 vulnerabilities affecting called code; production npm audits are clean. Development tooling may show advisories that do not affect shipped artifacts.

### Race detector

`go test -race` needs cgo and a C compiler. On this Windows host the detector runs with **w64devkit GCC 16.2** installed at `D:\tools\w64devkit\bin` and added to the user `PATH`:

```powershell
$env:Path = "D:\tools\w64devkit\bin;" + $env:Path
$env:CGO_ENABLED = "1"
cd backend
go test -race ./internal/... -count=1
```

Result (29 November 2026): all nine test packages pass, **0 data races**, including the MySQL integration suite (~282 s). `.github/workflows/ci.yml` runs the same command on Linux on every push. A local helper is available as `./scripts/race.ps1 [-Pattern ./internal/...]`.

### gosec

```powershell
cd backend
go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...
```

Initial run found 58 issues (8 HIGH); after triage and fixes the scan reports **0 open issues** with 22 documented `#nosec` annotations. Real fixes: TOTP negative-timestamp guard, port range validation before `uint16`, path containment in the static file handler, `0600` storage files, detached-but-bounded image context. Details: `docs/SECURITY_SCANS.md`.

## 6. Formatting and static analysis

```powershell
cd backend
gofmt -l .        # must print nothing
go vet ./...
```

## 7. Recommended CI pipeline

```yaml
jobs:
  backend:
    steps:
      - run: go build ./...
      - run: gofmt -l . | (! grep .)
      - run: go vet ./...
      - run: go test ./... -count=1
        env:
          TEST_MYSQL_DSN: root@tcp(127.0.0.1:3306)/
      - run: go run golang.org/x/vuln/cmd/govulncheck@latest ./...
      - run: go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...
  dashboard:
    steps:
      - run: npm ci
      - run: npm run lint
      - run: npm run build
      - run: npm audit --omit=dev
  extension:
    steps:
      - run: npm ci
      - run: npx tsc --noEmit
      - run: npm test
      - run: npm run build
      - run: npm audit --omit=dev
```

The integration job needs a MySQL 8 service (or a CI service container) and should not use a production database.

## 8. What is intentionally not tested

- Live Shopee/Tokopedia access (unstable and policy-sensitive). Adapters are tested with synthetic fixtures.
- Real payment gateway sandbox calls; signature algorithms are unit-tested.
- Email delivery (not implemented).
- Visual pixel regression (only route/error checks and screenshots).

## 9. Latest verified results

| Suite | Result |
|---|---|
| `go test ./... -count=1` | pass (57 functions) |
| `go vet ./...` | pass |
| `gofmt -l .` | clean |
| `govulncheck ./...` | 0 affecting called code |
| `gosec ./...` | 0 open issues (58 triaged) |
| `go test -race ./internal/...` | pass, 0 data races |
| `scripts/smoke.ps1` | 33/33 steps pass, 0 failures |
| `vitest run` | 23 passed |
| `tsc --noEmit` (web, extension) | pass |
| `npm run lint` (web) | pass |
| `npm run build` (web, extension) | pass |
| `node scripts/ui-check.mjs` | 23 routes pass |
| `node scripts/empty-account-check.mjs` | 22 routes pass on an empty workspace |
| `node scripts/shell-check.mjs` | desktop burger hidden, mega menu opens, manifest 200, service worker registered, mobile drawer |
| `node scripts/mega-check.mjs` | mega menu survives the hover gap and wheel scroll, closes only after leaving |
| `node scripts/download-check.mjs` | authenticated download returns `universal-scraper-1.0.0.zip` (43.7 kB) |
| `node scripts/recovery-check.mjs` | recovery, verification and legal pages pass |
