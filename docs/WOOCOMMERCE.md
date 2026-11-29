# WooCommerce integration

Kromeku publishes products to WooCommerce through the official REST API (`wc/v3`). The read-only WooCommerce *connector* (used when a WooCommerce storefront is a scraping source) is separate and unchanged.

## 1. Create API keys in WooCommerce

1. WooCommerce → Settings → Advanced → REST API → Add key.
2. Permissions: **Read/Write**.
3. Copy the consumer key and consumer secret (the secret is shown once).
4. The store must be reachable over HTTPS. Plain HTTP is accepted only for loopback test stores when `WOOCOMMERCE_ALLOW_PRIVATE_HOSTS=true`.

## 2. Connect the store in Kromeku

Dashboard → **WooCommerce** → **Stores** → **Connect store**:

| Field | Notes |
|---|---|
| Store name | unique per tenant (2–160 chars) |
| Store URL | root URL, e.g. `https://shop.example.com` (no `/wp-json`) |
| Consumer key / secret | encrypted with AES-GCM at rest; never returned by the API |
| API version | `wc/v3` (default) or `wc/v2` |
| Publish as | default status for new publishes: draft / pending / publish |
| Sync fields | price, stock, description, images |
| Markup % | applied to source price before publishing (e.g. 15 adds 15%) |
| Round price to | optional rounding step (100, 1.000, 5.000, …) |
| Auto-sync | when on, price/stock changes in the catalog queue an update for already-mapped products |
| Verify TLS | disable only for self-signed certificates |

Use **Test** to call `GET /wp-json/wc/v3/products?per_page=1`. The result and latency are recorded (`last_checked_at`, `last_error`).

## 3. Map categories

**Category mapping** tab: source category name (exactly as stored on the product) → remote WooCommerce category (loaded from the store). Mappings are per store. Unmapped categories publish without a category rather than guessing.

## 4. Publish products

**Publish** tab: select a store, search/select products, choose draft/pending/publish, then **Queue publish**.

- Up to 500 products × 20 stores per request.
- Every selection runs **preflight** first: title, price, images, category mapping and variant validity. Blocked products are not queued and the exact issues are shown.
- Simple products carry price, sale price, stock, SKU, description, category and image URLs.
- Products with two or more variants that have option attributes are published as a **variable product** with remote variations; the remote variation map is stored for later updates.
- One `woo.publish` job per product/store pair.
- The remote call is `POST /products` on first publish and `PUT /products/{id}` afterwards.
- A success row is written to `woocommerce_product_map` only after WooCommerce returns a product ID.
- Failures record the provider message and can be retried from **Sync activity**.

- **Unpublish**: **Sync activity** can move a published product back to draft without deleting it. The mapping becomes `unpublished`.
- **Concurrency**: publish/unpublish take a MySQL advisory lock per product/store. A concurrent attempt returns `409 publish_locked`; the queue retries later instead of creating duplicates.
- **Multi-store UI**: select one or more stores in the Publish tab; preflight and queue run per store.
- **Unpublish** does not remove the mapping, so a later publish updates the same remote product.

## 5a. Preflight and variants

`POST /api/v1/woocommerce/preflight` returns, per product:

- `ready`, `variable`, `variant_count`
- `errors` that block publishing: empty title, missing/zero price, variant without options or price
- `warnings` that do not block: no images, unmapped category, unknown stock, empty SKU

Variants are read from `product_variants`. If variants exist but have no option attributes, the product falls back to a simple product (with a warning) instead of producing an invalid WooCommerce variation. Removed variants are deleted from the store on the next publish.

## 5b. Category suggestions

`GET /api/v1/woocommerce/stores/{id}/category-suggestions?source_category=Kaos&title=...` ranks the store's categories by token overlap. The dashboard shows the top five; mapping is never assigned automatically.

## 5c. Auto-sync, remote diff and watchlist

- **Auto-sync**: per-store toggle. When a mapped product changes price or stock via extraction/ingestion, Kromeku queues `woo.sync` for that store. New products are never auto-published.
- **Remote diff**: `POST /api/v1/woocommerce/diff` compares local price/stock with the remote product and returns `changes` (`price`, `sale_price`, `stock`, `not_published`, `remote_missing`). Read-only; nothing is written.
- **Watchlist**: products can be watched at an interval (1–720 hours). An hourly `watch.refresh` job re-enqueues extraction; price/stock changes create a notification and feed the auto-sync hook.

## 5. Sync

**Sync activity** → **Sync mapped products** queues `woo.sync` jobs for mapped products whose catalog row changed since the last successful sync (`products.updated_at > map.last_synced_at`). Sync never creates new remote products. Only fields enabled in the store's sync toggles are sent, so a price-only sync cannot overwrite the remote description. Invalid products are skipped instead of producing dead jobs.

## 6. API

| Method | Path | Role |
|---|---|---|
| GET | `/api/v1/woocommerce/stores` | member |
| GET | `/api/v1/woocommerce/stores/{id}` | member |
| POST | `/api/v1/woocommerce/stores` | admin |
| PATCH | `/api/v1/woocommerce/stores/{id}` | admin |
| DELETE | `/api/v1/woocommerce/stores/{id}` | admin |
| POST | `/api/v1/woocommerce/stores/{id}/test` | admin |
| GET | `/api/v1/woocommerce/stores/{id}/categories` | member |
| GET | `/api/v1/woocommerce/stores/{id}/category-suggestions` | member |
| GET | `/api/v1/woocommerce/stores/{id}/mappings` | member |
| POST | `/api/v1/woocommerce/stores/{id}/mappings` | admin |
| DELETE | `/api/v1/woocommerce/stores/{id}/mappings/{mappingID}` | admin |
| POST | `/api/v1/woocommerce/preflight` | admin |
| POST | `/api/v1/woocommerce/publish` | admin |
| POST | `/api/v1/woocommerce/sync` | admin |
| GET | `/api/v1/woocommerce/products` | member |
| GET | `/api/v1/woocommerce/stats` | member |

## 7. Plan limits

`plans.max_woocommerce_stores`: free 1, pro 3, business 10, enterprise 100. The limit is enforced server-side by counting live rows.

## 8. Known limitations

- Variable products are supported when variants have option attributes and prices; otherwise the product publishes as simple with a warning.
- Brand/tag/attribute mapping is not implemented (category mapping only).
- Weight, dimensions, tags and custom attributes are not sent to WooCommerce yet.
- Catalog changes are not pushed automatically; the operator or scheduler triggers sync. No remote price/stock diff is shown before an update.
- Scheduled future publishing is not implemented; updates are manual or driven by the tenant sync setting.
- Images are sent as `images[].src` and let WooCommerce sideload them; remote media attachment IDs are not verified.
- A real WooCommerce store is required for end-to-end verification; automated tests use a mock REST server.

## 9. Troubleshooting

| Symptom | Cause |
|---|---|
| `woocommerce_unreachable` | URL wrong, store offline, TLS invalid, or blocked private host |
| 401 `woocommerce_rest_cannot_view` | key lacks Read permission or was deleted |
| 403 on create | key lacks Write permission |
| Product created without image | WooCommerce could not fetch the image URL or `sync_images` is off for updates |
| Duplicate categories | map each exact source category name to one remote category |
