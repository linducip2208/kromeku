# Kromeku — Architecture

## 1. System context

```
┌────────────────────┐      ┌─────────────────────────────┐
│ Chrome MV3         │      │ Marketplace / product pages │
│ extension          │─────▶│ (Shopee, Tokopedia, Shopify,│
│ popup/content/sw   │ read │  WooCommerce, WordPress,    │
└─────────┬──────────┘      │  generic)                   │
          │ HTTPS + device  └─────────────────────────────┘
          │ token                     ▲
          ▼                           │ HTTP(S), SSRF-guarded
┌──────────────────────────────────────┴────────┐
│ Go API (chi) + worker pool + scheduler        │
│  auth · tenants · products · extraction       │
│  sources · taxonomy · transfer · images       │
│  billing · payments · platform · audit        │
│  woocommerce (REST client + publisher)        │
└──────────┬───────────────────────────┬────────┘
           │ SQL                       │ wc/v3 REST
           ▼                           ▼
      ┌─────────┐              ┌──────────────────┐
      │ MySQL 8 │              │ WooCommerce store│
      └─────────┘              │ (1..n per tenant)│
                               └──────────────────┘
           ▲
           │ static SPA
      ┌────┴───────────────┐
      │ React dashboard    │
      │ + public landing   │
      └────────────────────┘
```

## 2. Backend layout

`backend/cmd/api` boots `internal/app.New`:

1. Load env config (`internal/config`).
2. Connect MySQL, run checksum-guarded migrations when enabled.
3. Build services: auth, billing, products, sources, extraction, transfer, images, **woocommerce**, commerce (retained).
4. Build queue + worker (`internal/worker`) with bounded concurrency and graceful shutdown.
5. Register handlers under `/api/v1`; auth middleware resolves tenant/user/role/scope into `identity.Principal`.
6. Serve the built React SPA and PWA assets with correct MIME types.

Handlers never trust client tenant IDs: the tenant comes from the authenticated principal and every query includes `tenant_id`.

### Job types

| Type | Queue | Purpose |
|---|---|---|
| `extraction.url` | extraction | Fetch + extract a product URL |
| `import.products` | imports | CSV/JSON import |
| `export.products` | exports | CSV/JSON export |
| `image.mirror` | images | Guarded image download |
| `billing.lifecycle` | billing | Daily trial/grace/suspension transitions |
| `maintenance.purge` | maintenance | Retention/purge |
| `sync.products` | sync | Scheduled re-extraction of catalog URLs |
| `watch.refresh` | sync | Hourly re-extraction of due watchlist products |
| `woo.publish` | publishing | Create or update a product on one store |
| `woo.sync` | publishing | Update already-mapped products only |

Jobs are durable rows with `run_at`, `attempts`, `max_attempts`, idempotency keys, locking and dead-letter state. Retries use exponential backoff. No unbounded goroutines: the worker starts `WORKER_COUNT` consumers.

## 3. Data model (WooCommerce additions, migrations 0013–0016)

```
woocommerce_stores
  id, tenant_id, name, base_url,
  consumer_key*, consumer_secret*   ← AES-GCM ciphertext
  status, verify_ssl, api_version,
  sync_price, sync_stock, sync_description, sync_images,
  default_status, last_checked_at, last_error
  UNIQUE (tenant_id, name)

woocommerce_product_map
  id, tenant_id, store_id, product_id,
  remote_id, remote_sku, remote_url,
  status(pending|published|updated|failed),
  last_synced_at, last_error
  UNIQUE (store_id, product_id)

woocommerce_category_map
  id, tenant_id, store_id,
  source_category, remote_category_id, remote_category_name
  UNIQUE (store_id, source_category)
```

`plans.max_woocommerce_stores` was added and seeded (free 1, pro 3, business 10, enterprise 100).

Migration 0014 adds per-store price markup/rounding, `remote_variation_map`, `product_price_history` and tenant-scoped `adapter_health`.

## 4. Publish flow

```
POST /api/v1/woocommerce/publish
  { store_ids: [...], product_ids: [...], status: "draft" }
        │
        ▼
EnqueuePublish
  - GetStore(tenant, store)         → 404 on foreign store
  - loadProduct(tenant, product)    → 404 on foreign product
  - enqueue woo.publish per pair    (idempotency key per store/product/minute)
        │
        ▼
worker.handleWooPublish
        │
        ▼
Service.Publish
  - decrypt credentials, build guarded HTTP client
  - load product + gallery + category map
  - existing remote_id?  ── no ──▶ POST /wp-json/wc/v3/products
                         └─ yes ─▶ PUT  /wp-json/wc/v3/products/{id}
  - require non-zero remote ID
  - upsert woocommerce_product_map(status published|updated)
  - on error: map row status=failed + truncated API message
```

Sync uses the same worker path, but `EnqueueSync` selects only rows with a remote ID, so it cannot create products.

## 5. Security boundaries

- **Tenant isolation**: middleware principal + `tenant_id` predicate on every store/product/job query; new integration test asserts 404/empty for a second tenant.
- **Credentials**: encrypted with the existing AES-GCM cipher (`internal/security`); never returned; only decrypted in `clientFor` immediately before a request.
- **SSRF**: store URLs require HTTPS; loopback/private only when `WOOCOMMERCE_ALLOW_PRIVATE_HOSTS=true`; a dialer `Control` rejects loopback/private/link-local/metadata after DNS resolution.
- **Verified publishing**: no success without a remote product ID; API errors are persisted per mapping.
- **Rate limits**: login, API and tenant quotas enforced server-side (`billing`, `ratelimit`).
- **Audit**: store create/update/delete/test, category mapping, publish and sync are written to `audit_logs`.

## 6. Frontend

- `web/src/pages/WooCommerce.tsx`: four tabs — stores, publish, category mapping, sync activity. Store secrets are write-only fields; the UI never receives them.
- Shell: Tillora-derived topbar + mega menu (`components/Layout.tsx`). Commerce group replaced by WooCommerce; out-of-scope routes remain direct-URL only.
- Data layer: `lib/api.ts` with access-token refresh; `useQuery` for GETs; no hardcoded demo metrics.
- PWA: manifest, service worker, offline fallback, install prompt; `.webmanifest` MIME registered in Go.

## 7. Extension

- `content.ts` detects product/listing pages and runs site adapters (`src/extractor/adapters.ts`: Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic, custom rules).
- `background.ts` owns API calls, retry/backoff and a persistent `chrome.storage.local` queue with idempotency keys, pause/cancel and stale-`sending` recovery.
- `popup` shows page detection, selection count, progress and errors; `options` stores backend URL/token and extraction preferences.
- Manifest V3, service worker module; host permissions are broad because arbitrary public product pages are in scope (documented limitation).

## 8. Deployment

- Single Go binary serves API + SPA; MySQL 8 required.
- Dockerfile + compose (API, worker, MySQL) exist; compose was not executed on this Windows host.
- Env variables documented in `docs/DEPLOYMENT.md`; new: `WOOCOMMERCE_ALLOW_PRIVATE_HOSTS` (test/local only).
