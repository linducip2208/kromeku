# Architecture

## 1. System shape

```
┌──────────────────────────┐        ┌──────────────────────────────┐
│  Chrome Extension (MV3)  │        │  Dashboard (React + Vite)    │
│  popup / options         │        │  23 routes, same-origin API  │
│  content scripts         │        └──────────────┬───────────────┘
│  service-worker queue    │                       │ HTTPS / JSON
└────────────┬─────────────┘                       │
             │ Bearer usext_… (scoped, revocable)  │ Bearer JWT
             ▼                                     ▼
        ┌─────────────────────────────────────────────────┐
        │                 Go REST API (:8080)              │
        │  middleware: request-id, logging, CORS, limits,  │
        │  auth, tenant access, plan rate limit, scopes,   │
        │  idempotency                                     │
        │                                                  │
        │  modules: auth · users · api keys · extension ·  │
        │  sources · connectors · extraction · jobs ·      │
        │  products · taxonomy · stores · commerce ·       │
        │  imports/exports · analytics · settings ·        │
        │  notifications · audit · billing · platform      │
        └───────┬───────────────────────┬─────────────────┘
                │ SQL (pooled)          │ SSRF-hardened HTTP
                ▼                       ▼
        ┌──────────────┐        ┌──────────────────┐
        │   MySQL 8    │        │ public websites  │
        │  + job queue │        └──────────────────┘
        └──────┬───────┘
               │ claim / complete / retry
               ▼
        ┌─────────────────────────────────────────────────┐
        │ Worker process (or in-API worker in development)│
        │ extraction · imports · exports · image mirror · │
        │ billing lifecycle · maintenance · scheduler     │
        └─────────────────────────────────────────────────┘
```

The API and worker are the same binary concern but run as separate processes in production. `RUN_WORKER_IN_API=false` on API nodes, and `cmd/worker` on worker nodes.

## 2. Repository layout

```
backend/
  cmd/api        HTTP server + optional in-process worker
  cmd/worker     dedicated worker process
  cmd/migrate    apply migrations and exit
  internal/
    app          dependency wiring, router, static dashboard host
    config       environment parsing and production guard rails
    database     pool, embedded migrations, checksum runner
    httpx        envelopes, pagination, strict JSON decoding
    httpapi      middleware (auth, CORS, scopes, rate limit, idempotency)
    identity     request principal + tenant context
    security     JWT, opaque credentials, bcrypt, AES-GCM, SSRF fetcher
    ids          ULID + random secrets
    observability structured slog logger
    audit        immutable audit writer/reader
    queue        MySQL-backed job engine
    worker       job handlers, scheduler, graceful shutdown
    domain       universal product DTO
    catalog      URL/price canonicalization, quality score
    extract      HTML primitives (JSON-LD, OG, microdata, DOM, embedded)
    connectors   registry + 7 adapters
    products     persistence, normalization integration, dedupe, history
    extraction   sync/preview/batch orchestration, sessions
    sources      source CRUD + connector test
    taxonomy     categories / brands / sellers
    stores       multi-store CRUD
    commerce     orders, purchases, sales, inventory, expenses, POS config, P&L
    transfer     CSV/JSON imports and exports
    storage      tenant-scoped files with traversal protection
    images       image mirroring + storage quota
    billing      plans, entitlements, usage, credits, invoices, payments, lifecycle
    payments     manual / Midtrans / Xendit / HMAC providers
    platform     super-admin console
    analytics    real SQL aggregations
    settings     tenant JSON settings
    notifications in-app inbox
    extension    extension session/context endpoints
    apikeys      scoped machine credentials
web/            React + TypeScript + Vite dashboard
extension/      Manifest V3 + TypeScript extension
docs/           audits, guides, API/database/security references
scripts/        PowerShell API smoke test
```

## 3. Request lifecycle

1. `RequestID` assigns/propagates `X-Request-ID`, binds a slog logger.
2. `Logger` records method, path, status, duration, IP, tenant and user (never bodies or tokens).
3. `Recoverer` converts panics into a 500 envelope without leaking stack traces.
4. `SecurityHeaders`, `CORS`, and a 10 MB default body limit run.
5. IP token-bucket limiter (in-process).
6. `Auth` resolves a bearer token:
   - `usk_…` → API key (hash compared, scopes loaded),
   - `usext_…` → extension token,
   - otherwise JWT (HS256, issuer, expiry, signature).
   A DB read of the user guarantees disabled users and role changes take effect immediately.
7. `AccessChecker` rejects suspended tenants; expired subscriptions become read-only outside billing/auth paths.
8. Plan-aware tenant rate limiting.
9. `Idempotent` replays successful mutating responses for the same `Idempotency-Key` and tenant (24 h), rejecting key reuse with a different body.
10. Scope middleware (read vs write method) and user/role middleware.
11. Handler decodes strict JSON, validates, calls a service, writes a consistent envelope, writes audit entries.

## 4. Multi-tenancy

- Every tenant-owned table carries `tenant_id` with an FK to `tenants` and tenant-first indexes.
- The tenant is taken from the authenticated principal, never from the request body.
- Repositories always filter by `tenant_id`; cross-tenant IDs produce `404` (not `403`) to avoid resource enumeration.
- Platform admins may impersonate a tenant only through the explicit `X-Tenant-ID` header on the user's own platform session; it is never accepted for tenant users or machine credentials.
- Integration tests assert cross-tenant reads and writes return `404`.

## 5. Credentials and RBAC

| Credential | Lifetime | Storage | Scope source |
|---|---|---|---|
| Access JWT | 20 min default | stateless | role-derived scopes |
| Refresh token | 30 days, rotated | SHA-256 digest | user |
| API key | optional, ≤730 days | SHA-256 digest, prefix lookup | explicit allow-listed scopes |
| Extension token | 90 days default | SHA-256 digest | **derived from user role**, capped to extension scopes |

Roles: owner, admin, manager, analyst, viewer, platform_admin.

- Owner/admin: `*`.
- Manager: catalog/extraction/sources/commerce/import/export.
- Analyst: catalog read, extraction run, commerce read, export.
- Viewer: read-only.
- Machine credentials can never exceed their explicit scopes; extension tokens can never exceed the role of the user who created them.

## 6. Extraction pipeline

```
URL / submitted HTML
   │  (sync request, batch job, or extension)
   ▼
connector choice: explicit source → URL match → content detection → generic
   ▼
extract.Page parse (charset aware)
   ▼
merge priority: custom selectors → JSON-LD → microdata → embedded JSON → Open Graph → DOM
   ▼
domain.Product
   ▼
catalog.Normalize: canonical URL + hash, cleaned fields, currency/price rounding,
                   image dedupe, quality score, missing fields
   ▼
products.UpsertTx: tenant-scoped brand/category/seller resolution, URL merge,
                   external-id merge, SKU duplicate signal, children replacement,
                   diff → product_history
   ▼
optional image mirror jobs (setting controlled)
```

Backend fetches are SSRF-hardened. Extension submissions are normalized by the same pipeline but never fetched again.

## 7. Queue design

- One `jobs` table, typed payload, statuses `queued|running|succeeded|failed|dead|canceled`.
- `Claim` uses `SELECT … FOR UPDATE SKIP LOCKED` plus a per-tenant running-job subquery.
- Failures use exponential backoff with jitter and a max-attempt cap; exhausted jobs become dead letters.
- `Release` returns a job without consuming an attempt (concurrency/paused session deferral).
- Stale locks are recovered by `RecoverStale`.
- Scheduled jobs are idempotent per day/hour (`billing.lifecycle`, `maintenance.purge`).
- Job types: `extraction.url`, `import.products`, `export.products`, `image.mirror`, `billing.lifecycle`, `maintenance.purge`.

## 8. Billing and entitlement enforcement

- `plans` is the single source of truth; `Entitlements` are computed per tenant (trial, active, past_due/grace, canceled, expired) and cached 15 s.
- Quotas are checked server-side on write:
  - products counted directly from the DB (`EnsureProductCapacity`),
  - jobs through transactional usage counters,
  - sources/seats by live counts,
  - storage through a metered counter,
  - credits through atomic balance updates,
  - concurrency through worker claims and tenant caps.
- Credits and job usage commit in the same transaction as the work record they pay for.
- Invoices are marked paid only by a signature-verified gateway webhook or by an audited platform-admin verification of a manual transfer.
- Trials downgrade to Free automatically; unpaid renewals enter a 7-day grace period then become expired (read-only until renewal or Free selection).

## 9. Frontend

- React 18 + TypeScript strict + React Router.
- Same-origin `/api/v1`, Vite proxy in development.
- Token storage in `localStorage`; refresh rotation handled by a single-flight client.
- No chart library: small accessible SVG components instead.
- Pages call real endpoints; loading skeletons, error states and empty states are part of the shared UI kit.
- CSP is applied when Go serves the built dashboard.

## 10. Extension

- Manifest V3 service worker owns credentials and the submission queue.
- Content script owns DOM parsing (service workers have no DOM).
- Pure extractor functions are unit-tested in jsdom.
- Queue state, pending items, submission hashes and history live in `chrome.storage.local`.
- Retries are persisted; interrupted `sending` items are retried after a worker restart.

## 11. Key trade-offs

| Decision | Reason | Cost |
|---|---|---|
| MySQL job table instead of Redis | one operational dependency, transactional metering | lower throughput ceiling; `SKIP LOCKED` keeps it safe |
| In-process rate limiter | no extra service in single-node deployments | must use a shared limiter when scaling horizontally |
| JWT + DB user read | immediate revocation/role changes | one indexed query per request |
| Full-period invoices, no proration | auditable and simple | upgrades bill a complete period |
| Extension-first marketplace extraction | respects client rendering and bot protections | backend cannot extract every marketplace URL |
| No external chart/font CDN | offline/self-hosted and CSP-friendly | uses system font stack |
