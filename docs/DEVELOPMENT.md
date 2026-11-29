# Development Guide

## 1. Daily commands

```powershell
# Backend
cd backend
go run ./cmd/api                 # API (worker included in development)
go test ./...                    # unit + integration
gofmt -w .
go vet ./...

# Dashboard
cd web
npm run dev                      # Vite :5173, proxies /api
npm run lint
npx tsc --noEmit
npm run build

# Extension
cd extension
npm run build                    # dist/
npm test                         # vitest
npx tsc --noEmit
```

## 2. Backend structure

```
internal/<module>/
  model.go | service.go | repo.go | handler.go | routes
```

Module rules:

- **Handlers** only decode, validate at the edge, call services/repos, and write envelopes. No SQL in handlers except small read-only helpers.
- **Repositories** own SQL and always take `tenantID` as an explicit argument.
- **Services** own transactions, quotas, cross-module effects and audit calls.
- **No request body may supply a tenant ID.** It comes from `identity.Must(ctx)`.
- Errors are `*apperr.Error`; anything else becomes a 500 without leaking details.

### Request/response conventions

Success:

```json
{ "data": { }, "meta": { "request_id": "…", "pagination": { "page": 1, "per_page": 25, "total": 42, "total_pages": 2 } } }
```

Error:

```json
{ "error": { "code": "validation_error", "message": "One or more fields are invalid", "details": { "email": "must be a valid email address" }, "request_id": "…" } }
```

Handlers use `httpx.OK/Created/NoContent/Fail`. Never write a raw JSON error.

### Adding a module

1. Create `internal/<module>` with models, repository, service, handler.
2. Register migrations in `internal/database/migrations` (next numeric prefix).
3. Wire the service in `app.New`.
4. Mount routes inside the correct authorization group in `app.buildRouter`:
   - catalog → `products:*`
   - extraction/jobs → `extractions:*`
   - sources/connectors → `sources:*`
   - commerce → `commerce:*`
   - imports/exports → respective scopes
   - account/billing/settings → `UserActorOnly`
   - platform → `RequirePlatformAdmin`
5. Add an audit write for mutations.
6. Add tests (unit and, when persistence matters, integration).

### Migrations

- Files apply in lexical order and are recorded with a SHA-256 checksum.
- **Never edit an applied migration.** Add a new one; the runner will refuse a changed checksum.
- MySQL DDL is not transactional. Keep each statement idempotent where possible (`CREATE TABLE IF NOT EXISTS`, `ON DUPLICATE KEY`).
- Prefer tenant-first composite indexes; every tenant table needs a `tenant_id` FK.
- Use `DATETIME(3)` and UTC (`UTC_TIMESTAMP(3)`).

### Transactions and quotas

Compose work with `database.Tx` or a local transaction. Pattern used by ingestion:

```go
tx := db.BeginTx(...)
meter, _ := billing.MeterTx(ctx, tx, tenantID)
meter.ConsumeCredit(1, "product_ingest", url, actorID)
products.UpsertTx(ctx, tx, ...)
tx.Commit()
```

Do not consume quota outside the transaction that records the work.

### Errors and logging

- `apperr.New(status, code, message)` for expected failures.
- `apperr.Validation(map[string]string{...})` for 422s.
- Use `observability.Logger(ctx)`; request logs already include request_id/tenant/user.
- Never log tokens, passwords, webhook secrets or full payloads.

## 3. Queue development

- Enqueue with a stable `IdempotencyKey` when replay is possible.
- Jobs must be idempotent. Re-delivery happens after crashes.
- Use `queue.Release` for deferral (not `Fail`) so attempts are not consumed.
- Register the handler in `worker.process` and classify permanent errors in `isPermanent`.

## 4. Frontend

- `src/lib/api.ts` is the only network layer. It handles the envelope, refresh rotation and auth events.
- `useQuery` is a deliberately small data hook: put every filter in the path string.
- Shared UI is in `components/ui.tsx`; charts in `components/charts.tsx`.
- Pages are route-level and call real endpoints. Do not add placeholder metrics.
- Styling: single design system in `styles.css` with tokens. Avoid inline colors except charts.
- Accessibility: real buttons, labels, `aria-*` on charts and dialogs, keyboard escape for modals.
- No external font/CDN requests; CSP stays strict.

### Adding a page

1. Create `src/pages/MyPage.tsx`.
2. Add a route in `App.tsx` inside the protected layout.
3. Add a nav item + title in `components/Layout.tsx`.
4. Use `PageHeader`, `Card`, `DataTable` and `useQuery`.
5. Handle loading, empty and error states.

## 5. Extension

- Pure extraction functions live in `src/extractor/` and are DOM-only (testable in jsdom).
- The service worker must not use DOM APIs.
- New site adapter: add to `ADAPTERS` in `src/extractor/adapters.ts` with host patterns, selectors and optional detection.
- Queue changes must keep state serializable and persist after every item.
- Run `npm run verify` before committing.

## 6. Debugging

| Symptom | First check |
|---|---|
| 401 on every call | token expired and refresh failed; inspect network `/auth/refresh` |
| 403 insufficient_scope | role or API key scopes; see `auth.ScopesForTenantRole` |
| 402 quota_exceeded | plan limits/credits; check `/usage` |
| Jobs stuck queued | worker running? `RUN_WORKER_IN_API` or `cmd/worker` |
| Migration checksum error | you edited an applied file; revert and add a new migration |
| Web dashboard not served | build `web/dist`; restart API |
| Extension "Receiving end does not exist" | reload the page after installing the extension |

Use `LOG_LEVEL=debug` for scheduler and extension heartbeats.

## 7. Code quality gates

```powershell
cd backend && gofmt -l . && go vet ./... && go test ./...
cd ../web && npm run lint && npx tsc --noEmit && npm run build
cd ../extension && npx tsc --noEmit && npm test && npm run build
```

CI should also run `govulncheck ./...` and `npm audit --omit=dev`.
