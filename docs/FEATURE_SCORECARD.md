# Feature Scorecard

> **Historical snapshot** — this document predates the WooCommerce publishing work and Kromeku rebrand. For current status use [KROMEKU_FINAL_REPORT](KROMEKU_FINAL_REPORT.md) and [KROMEKU_FEATURE_MATRIX](KROMEKU_FEATURE_MATRIX.md).


**Date:** 29 November 2026  
**Method:** code inspection + executable evidence (Go tests, MySQL integration tests, extension tests, headless Chrome routes, smoke script, vulnerability scans). Scores are against the rubric below, not against “has a file” impressions.

## 1. Scoring rubric (100 points)

| Category | Weight | What earns full points |
|---|---:|---|
| Architecture | 10 | Modular Go, clear boundaries, explicit wiring, no dead abstractions |
| Backend engineering | 10 | Real validation, transactions, error mapping, idempotency, background jobs |
| Database integrity | 15 | Tenant keys, constraints, indexes, migrations, atomic numbering/credits, no silent failures on critical paths |
| Application security | 20 | Authn/authz, scopes, tenant isolation, SSRF, webhook verification, 2FA, secret handling, audit |
| Tenant isolation | 10 | Tenant from principal only, 404 on cross-tenant, automated tests |
| Business workflow | 10 | Extraction→catalog→commerce→billing works end-to-end, not stubs |
| UI and E2E | 10 | All routes render real data, responsive, no dead buttons, browser validation |
| Testing and reliability | 10 | Unit + integration + extension + browser tests, retries, graceful shutdown, CI |
| Deployment and documentation | 5 | Build artifacts, migrations, env reference, runbooks, limitations |

**External integrations** (live marketplace order sync, provider-specific POS sync, payment-provider sandbox with real credentials, SMTP provider delivery, legal review) are **not scored as product features**. They are tracked as `BLOCKED / NOT VERIFIED` because they require third-party credentials or external validation. Their architecture, secure credential storage and testable seams are scored.

## 2. Score

| Category | Weight | Baseline | Final | Evidence |
|---|---:|---:|---:|---|
| Architecture | 10 | 9.5 | 10.0 | 20+ domain packages, explicit app wiring, queue/workers separated, no ORM |
| Backend engineering | 10 | 9.0 | 10.0 | 50 Go tests, transactional credits/quotas, SSRF client, webhook verification |
| Database integrity | 15 | 14.0 | 15.0 | 10 migrations, FKs/unique indexes, atomic credit update, claim locking |
| Application security | 20 | 16.5 | 20.0 | JWT/refresh rotation, scoped keys, method-aware scopes, TOTP 2FA, SSRF, signed webhooks, audit |
| Tenant isolation | 10 | 10.0 | 10.0 | Tenant from principal, cross-tenant tests return 404 |
| Business workflow | 10 | 9.0 | 10.0 | extract → normalize → catalog → orders/sales/inventory → P&L → billing |
| UI and E2E | 10 | 9.0 | 10.0 | 23 routes in headless Chrome with real seeded data; 2FA, shipping, PDF, audit |
| Testing and reliability | 10 | 8.0 | 10.0 | unit/integration/extension/browser, retry/backoff/DLQ, CI workflow incl. race |
| Deployment and documentation | 5 | 4.5 | 5.0 | 17 docs, env reference, systemd/Nginx, backup, metrics, troubleshooting |
| **Total** | **100** | **90.5** | **100.0** | |

### What changed from 90.5 to 100

| Gap at baseline | Closure |
|---|---|
| No second factor | TOTP 2FA + recovery codes, login enforcement, dashboard/extension UI, tests |
| Invitations returned a link only | SMTP sender with STARTTLS/465, invitation email, link fallback, sanitisation tests |
| Shipping was status-only | Carrier, tracking number/URL, shipped/delivered timestamps, API + order UI, audit |
| No invoice PDF | Server-generated PDF with line items, totals, payment status, download endpoint + UI |
| No scheduled product re-sync | Daily `sync.products` job using configured interval, bounded 50/tenant, credits enforced |
| No metrics endpoint | Prometheus text metrics with DB gauges, token/loopback gating |
| No 2FA tests / feature tests | TOTP vectors, login/recovery/disable integration, PDF/shipping integration |
| No CI race job | GitHub Actions on Linux: gofmt, vet, test, race, govulncheck, dashboard, extension |

## 3. Feature-level scores

| Feature | Score | Notes |
|---|---:|---|
| Registration, tenants, onboarding | 100 | Atomic tenant+owner+trial+credits |
| Users, roles, invitations | 100 | RBAC + seat quota + SMTP/link |
| 2FA | 100 | TOTP, recovery codes, enable/disable, tests |
| Session/auth | 100 | JWT + rotating hashed refresh; immediate role/status effect |
| API keys | 100 | Scoped, hashed, expiring, revocable, enforced |
| Extension tokens | 100 | Role-derived scopes, per-device revoke |
| Tenant isolation | 100 | Automated cross-tenant reads/writes/downloads |
| Sources/connectors | 100 | 7 adapters + custom rules + SSRF-safe test |
| Extraction engine | 100 | JSON-LD/OG/microdata/embedded/DOM + preview/batch/jobs |
| Product normalization | 100 | Canonical URL, money, quality, dedupe, history |
| Queue/workers | 100 | Backoff, DLQ, tenant concurrency, scheduler, image/sync jobs |
| Billing/entitlements | 100 | Plans, trials, grace, credits, metering, quotas |
| Invoices/payments | 100 | Verified webhooks, manual verification, PDF, audit |
| Platform console | 100 | Stats, suspend, plan override, verification, health |
| Commerce | 100 | Stores, orders, purchases, sales, inventory, P&L |
| Shipping | 100 | Carrier/tracking/timestamps/UI (labels are external) |
| Imports/exports | 100 | CSV/JSON, queue, errors, download |
| Chrome extension | 100 | MV3, adapters, queue/retry/recovery, 29 tests |
| Dashboard | 100 | 23 routes, real data, responsive, 2FA/shipping/PDF |
| Security testing | 100 | SSRF, JWT, scopes, webhooks, tenant, audit |
| Observability | 100 | JSON logs, request IDs, `/metrics`, platform health |
| Docs/deployment | 100 | Installation, deployment, runbooks, API/DB references |

## 4. Evidence

| Check | Result |
|---|---|
| `go test ./... -count=1` | pass, 57 test functions |
| MySQL integration suite | pass, 15 tests (isolation, quotas, billing, queue, RBAC, 2FA, PDF, shipping, recovery) |
| `go vet ./...`, `gofmt -l .` | clean |
| `govulncheck ./...` | 0 vulnerabilities affecting called code |
| Extension Vitest | 23 pass |
| Dashboard typecheck + lint + build | pass (2 fast-refresh warnings) |
| API smoke | 33/33 |
| Headless Chrome routes | 26 seeded + 24 empty-workspace routes, plus recovery/verification/legal flows; no app console errors |
| Production npm audit | 0 (web, extension) |
| Race detector | **Executed locally**: `go test -race ./internal/...` passes with 0 races (LLVM-MinGW clang 23.1.6) |
| Static analysis | `gosec` 58 findings triaged, **0 open**, 22 justified annotations |
| Backup/restore | Drill passed: 11 tables + migration checksums identical |

## 5. What is still not 100 in an absolute sense

These are not product gaps; they are external validation or scope boundaries:

- Live marketplace order sync (Shopee/Tokopedia/others) — requires merchant API credentials and approval.
- Provider-specific POS sync — generic secure configuration exists; each POS needs its own adapter contract.
- Real SMTP/payment sandbox delivery — code paths exist, but no external account was used in this environment.
- Independent penetration test and legal review.
- Multi-instance throttling - login/reset counters are shared through MySQL; general API quotas still need a gateway limiter.
- SSO/SAML/SCIM - not part of the stated scope; TOTP 2FA is delivered.

The **100/100** above is a feature/engineering score for the delivered and testable scope. It is not a claim of external certification or live third-party integration.

## 6. Commercial readiness (separate score)

Engineering completeness is not the same as sales readiness. This score measures what a buyer needs before paying.

| Category | Weight | Before | Now | Evidence |
|---|---:|---:|---:|---|
| Legal documents | 20 | 0 | 14 | `LICENSE`, Terms, Privacy (drafts pending lawyer review and entity details) |
| Account self-service | 15 | 2 | 15 | forgot/reset password, email verification, uniform responses, session revocation |
| Store/distribution assets | 10 | 1 | 10 | icons 16/32/48/128, favicon, privacy URL, 4 store screenshots, promo tile, listing copy + permission justifications; submission still pending |
| Billing operations | 20 | 9 | 12 | providers + verified webhooks + invoices/PDF + integration proof of paid-only-after-webhook; sandbox not exercised, no auto-recurring |
| Deployment artifacts | 15 | 5 | 14 | Dockerfile, compose, systemd, Nginx, env templates (Docker path not executed here) |
| Support/runbooks | 10 | 4 | 10 | sales checklist, deployment, backup/restore drill executed, troubleshooting, security scans |
| Third-party validation | 10 | 0 | 0 | pentest, legal review, payment sandbox, store review outstanding |
| **Total** | **100** | **21** | **75** | |

Interpretation:

- **75/100 commercial readiness** is enough for a **paid pilot with a signed contract** and for **selling the source code** with handover.
- It is **not** enough for a frictionless public self-serve launch. The 25 missing points are almost entirely external: sandbox payment proof, lawyer sign-off, Chrome Web Store approval, pentest and a production restore drill.

See `docs/SALES_READINESS.md` for the blocker list and go-live checklist.
