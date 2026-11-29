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
| Verify TLS | disable only for self-signed certificates |

Use **Test** to call `GET /wp-json/wc/v3/products?per_page=1`. The result and latency are recorded (`last_checked_at`, `last_error`).

## 3. Map categories

**Category mapping** tab: source category name (exactly as stored on the product) → remote WooCommerce category (loaded from the store). Mappings are per store. Unmapped categories publish without a category rather than guessing.

## 4. Publish products

**Publish** tab: select a store, search/select products, choose draft/pending/publish, then **Queue publish**.

- Up to 500 products × 20 stores per request.
- One `woo.publish` job per product/store pair.
- The remote call is `POST /products` on first publish and `PUT /products/{id}` afterwards.
- A success row is written to `woocommerce_product_map` only after WooCommerce returns a product ID.
- Failures record the provider message and can be retried from **Sync activity**.

## 5. Sync

**Sync activity** → **Sync mapped products** queues `woo.sync` jobs for products that already have a remote ID. Sync never creates new remote products. Only fields enabled in the store's sync toggles are sent, so a price-only sync cannot overwrite the remote description.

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
| GET | `/api/v1/woocommerce/stores/{id}/mappings` | member |
| POST | `/api/v1/woocommerce/stores/{id}/mappings` | admin |
| DELETE | `/api/v1/woocommerce/stores/{id}/mappings/{mappingID}` | admin |
| POST | `/api/v1/woocommerce/publish` | admin |
| POST | `/api/v1/woocommerce/sync` | admin |
| GET | `/api/v1/woocommerce/products` | member |
| GET | `/api/v1/woocommerce/stats` | member |

## 7. Plan limits

`plans.max_woocommerce_stores`: free 1, pro 3, business 10, enterprise 100. The limit is enforced server-side by counting live rows.

## 8. Known limitations

- Simple products only; variable products/variations are not published.
- Brand/tag/attribute mapping is not implemented (category mapping only).
- Scheduled future publishing is not implemented.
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
