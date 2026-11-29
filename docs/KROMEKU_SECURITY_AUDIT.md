# Kromeku — Security Audit

Date: 2026-11-29
Scope: Go API, worker, WooCommerce publisher, React dashboard, Chrome MV3 extension.
Method: source review, threat-focused tests, `gosec`, `govulncheck`, npm audits, migration/schema review.

## 1. Threats reviewed

| Threat | Where | Result |
|---|---|---|
| SQL injection | all repositories | Queries are parameterized; dynamic fragments are fixed column lists. `gosec` G202 reviewed and annotated where a fixed `WHERE` fragment is concatenated. |
| Broken access control / IDOR | products, stores, jobs, WooCommerce | Tenant ID from principal; foreign IDs return 404. New integration test verifies a second tenant cannot read or publish to a foreign store. |
| Tenant leakage | dashboard APIs | Every list/get query filters `tenant_id`; platform routes require `platform_admin`. |
| Credential exposure | WooCommerce consumer key/secret | AES-GCM at rest; never returned; masked fields on update; audit logs exclude secrets. |
| SSRF (store URL) | WooCommerce client | HTTPS required outside local opt-in; dialer blocks loopback/private/link-local/metadata after DNS; tests cover 169.254.169.254, 0.0.0.0, multicast, ULA, private ranges. |
| SSRF (extraction/images) | fetcher | Existing DNS pinning, private range rejection, redirect and size limits. |
| XSS | React UI | No `dangerouslySetInnerHTML` in new code; user content rendered as text. |
| CSRF | API | Bearer tokens, no cookie auth for state-changing requests; CORS allow-list. |
| Webhook forgery | payments | HMAC/signature verification + idempotent processing already implemented; tests present. |
| Publishing without proof | WooCommerce | Mapping is written only after a non-zero remote ID; failures persist the provider message. |
| Duplicate remote products | WooCommerce | Unique `(store_id, product_id)` mapping; publish updates when a remote ID exists. |
| Quota bypass | stores/plans | `EnsureWooStoreCapacity` counts rows server-side, not a client counter. |
| Path traversal | image storage | Safe filenames + storage root confinement (existing tests). |
| Secret logging | API/worker | Request logs exclude bodies/headers; WooCommerce errors truncate to 500 chars and never include credentials. |
| Extension token theft | extension | Device tokens are scoped/revocable; stored in `chrome.storage.local`; no cookie/session theft. |
| CAPTCHA/anti-bot bypass | extraction | Explicitly out of scope; no stealth/evasion code. |

## 2. Fixes applied in this pass

1. **WooCommerce SSRF guard** (`internal/woocommerce/client.go`): HTTPS-only by default, `guardAddress` rejects unspecified, multicast, link-local and (unless opted in) loopback/private targets on every dial. `WOOCOMMERCE_ALLOW_PRIVATE_HOSTS=true` exists only for local test stores.
2. **Encrypted credentials**: consumer key and secret are encrypted with the platform AES-GCM cipher before insert; update keeps existing values when fields are blank.
3. **Quota enforcement**: new `plans.max_woocommerce_stores` and `EnsureWooStoreCapacity`; integration test proves a free tenant cannot add a second store.
4. **Tenant-scoped publish/sync**: every store and product is validated against the caller's tenant before enrichment; `EnqueueSync` only touches mapped rows.
5. **Out-of-scope surface reduction**: POS/orders/P&L removed from navigation, reducing accidental exposure of unmaintained modules.

## 3. Scanner evidence

| Scan | Command | Result |
|---|---|---|
| gosec | `go run github.com/securego/gosec/v2/cmd/gosec@latest -quiet ./...` | 0 issues (89 files, 22 123 lines, 26 justified `#nosec`) |
| govulncheck | `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | 0 vulnerabilities in called code (1 in an imported package, 1 in a required module, not reachable) |
| go vet | `go vet ./...` | pass |
| web audit | `npm audit --omit=dev` | 0 production vulnerabilities (prior run; rerun `npm audit` before release) |
| extension audit | `npm audit --omit=dev` | 0 production vulnerabilities (prior run) |

## 4. Open risks / accepted limitations

| Risk | Severity | Status |
|---|---|---|
| WooCommerce `verify_ssl=false` is tenant-selectable | Medium | Allowed for self-signed stores; surfaced in UI as "Verify TLS certificate"; recommend disabling for hosted tenants |
| Extension host permissions `http(s)://*/*` | Medium | Required for arbitrary product pages; move to `optional_host_permissions` with a runtime prompt before Chrome Web Store submission |
| No per-store publishing concurrency cap | Low | Queue workers are bounded globally; a single store can receive parallel requests |
| Real WooCommerce store not tested | Medium | Mock server covers protocol; operator must run the connection test against their store |
| Race detector unavailable on this host | Low (process) | `gcc` missing; CI should run `CGO_ENABLED=1 go test -race ./internal/...` |

## 5. Secrets hygiene

- `.env*` files are ignored except `*.example`.
- Repo is currently public; selling source-code exclusivity remains blocked until it is private.
- Platform admin/dev credentials in docs are development-only and must be rotated for production.
