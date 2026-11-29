# API Reference (v1)

Base path: `/api/v1`  
Content type: `application/json`  
Authentication: `Authorization: Bearer <token>`  
Health: `GET /healthz`, `GET /readyz` (outside `/api/v1`)

## 1. Conventions

### Success envelope

```json
{
  "data": {},
  "meta": {
    "request_id": "3ccaf7b76f661f8290dfd186",
    "pagination": { "page": 1, "per_page": 25, "total": 42, "total_pages": 2 }
  }
}
```

### Error envelope

```json
{
  "error": {
    "code": "validation_error",
    "message": "One or more fields are invalid",
    "details": { "price": "must be zero or positive" },
    "request_id": "…"
  }
}
```

Common codes: `unauthorized`, `invalid_credentials`, `forbidden`, `insufficient_scope`,
`user_session_required`, `tenant_suspended`, `not_found`, `validation_error`,
`invalid_json`, `conflict`, `quota_exceeded`, `insufficient_credits`,
`rate_limited`, `subscription_inactive`, `payload_too_large`, `blocked_target`,
`requires_browser`, `no_product_data`, `amount_mismatch`, `invalid_signature`,
`internal_error`.

### Pagination, filtering, sorting

- `page` (1-based), `per_page` (1–100, default 25).
- Products: `q`, `source_id`, `category_id`, `brand_id`, `seller_id`, `status`,
  `stock_status`, `connector`, `min_price`, `max_price`, `min_quality`,
  `sort` (`created_at|updated_at|title|price|quality_score|last_synced_at|stock`),
  `order` (`asc|desc`), `include_deleted`.
- Every list is tenant-scoped.

### Idempotency

Send `Idempotency-Key: <unique>` on mutating requests. The first 2xx response is replayed for 24 h for the same tenant/method/path. Reusing a key with a different body returns `409 idempotency_key_reused`.

### Rate limits

Per-IP token bucket plus the plan's `api_rate_limit` per tenant (burst ≈ 3×). Exceeding returns `429` with `Retry-After`.

### Request tracing

`X-Request-ID` is echoed and included in logs and error bodies. Clients may supply their own (≤64 chars).

## 2. Authentication types

| Token | Header | Issued by | Notes |
|---|---|---|---|
| Access JWT | `Bearer eyJ…` | `/auth/login`, `/auth/register`, `/auth/refresh`, `/auth/accept-invite` | 20 min; role-derived scopes |
| API key | `Bearer usk_…` | `POST /api-keys` | explicit scopes; optional expiry |
| Extension token | `Bearer usext_…` | `POST /extension/sessions` | per-device, role-derived scopes |

Endpoint scope requirements are enforced by method: `GET` requires the `:read` scope, mutations require the `:write` scope. `*` (owner/admin) passes all. Account, billing, user, settings, API-key and audit endpoints require an interactive **user** session; machine credentials are rejected even with broad scopes.

| Scope | Grants |
|---|---|
| `products:read` / `products:write` | products, categories, brands, sellers |
| `extractions:read` / `extractions:write` | extraction, sessions, jobs |
| `sources:read` / `sources:write` | sources, connectors |
| `commerce:read` / `commerce:write` | stores, orders, purchases, sales, inventory, expenses, POS, P&L |
| `imports:read` / `imports:write` | import endpoints |
| `exports:read` / `exports:write` | export endpoints |
| `analytics:read` | analytics |
| `extension:heartbeat` | extension context/session endpoints |

## 3. Authentication

### `POST /auth/register` — public

```json
{
  "organization_name": "Acme Commerce",
  "name": "Ayu Pratama",
  "email": "ayu@acme.test",
  "password": "StrongPassword123",
  "timezone": "Asia/Jakarta"
}
```

Returns `Session` (access + refresh + user + tenant + entitlements), 201. Creates a Pro trial and 2,000 credits.

### `POST /auth/login` — public

```json
{ "email": "ayu@acme.test", "password": "StrongPassword123", "totp_code": "123456" }
```

Returns `Session`. `totp_code` is required only when the account has 2FA enabled. Errors: `401 invalid_credentials`, `401 totp_required`, `401 invalid_totp`, `403 account_disabled|tenant_suspended`.

### `GET /auth/dev-credentials` — public, development only

Returns the bootstrap platform-admin email/password **only when** `APP_ENV!=production` and `SHOW_DEV_CREDENTIALS=true`. In production it is always 404. Used by the login screen's development card.

### `GET /legal` — public
Returns the operator identity rendered on `/terms` and `/privacy`:

```json
{
  "product_name": "Universal Scraper",
  "entity_name": "PT Example Commerce",
  "address": "Jl. Example 1, Jakarta",
  "contact_email": "legal@example.com",
  "jurisdiction": "Indonesia",
  "retention_days": 30
}
```

Configured with `LEGAL_ENTITY_NAME`, `LEGAL_ENTITY_ADDRESS`, `LEGAL_CONTACT_EMAIL`, `LEGAL_JURISDICTION`, `LEGAL_RETENTION_DAYS`. Empty values render visible placeholders in the dashboard, so a missing configuration is never shown as a legal entity. The endpoint contains no tenant data.

### `POST /auth/refresh` — public

```json
{ "refresh_token": "rt_…" }
```

Rotates the refresh token and returns a new `Session`. Old tokens are revoked.

### `POST /auth/logout` — user

Body optional `{ "refresh_token": "rt_…" }`. With a valid body revokes that token; without it revokes all of the user's refresh tokens. Returns 204.

### `GET /auth/me` — user

Returns `{ session: { user, tenant, entitlements }, usage }`.

### `PATCH /auth/me` — user

`{ "name": "New Name" }` → updated public user.

### `POST /auth/password` — user

`{ "current_password": "…", "new_password": "…" }` → 204. Revokes all refresh tokens.

### Account recovery — public

| Method | Path | Body | Description |
|---|---|---|---|
| POST | `/auth/forgot-password` | `{ "email" }` | Always 200 with the same message; 5 requests/minute per IP. Outside production the response also contains `reset_url`. |
| POST | `/auth/reset-password` | `{ "token", "new_password" }` | Single-use, 30-minute token. Updates the password and revokes **all** refresh tokens and extension tokens for that user. |
| POST | `/auth/verify-email` | `{ "token" }` | Marks `email_verified_at`; single use, 48-hour token. |
| POST | `/auth/verification/resend` | — | Authenticated; returns `email_sent` and, outside production, `verify_url`. |

Reset and verification tokens are 256-bit random values; only their SHA-256 digest is stored. Responses are uniform for unknown addresses so the endpoints cannot enumerate accounts. Existing accounts were grandfathered as verified by migration `0011`; new registrations start unverified and see a dashboard banner until confirmed.

### Two-factor authentication

| Method | Path | Description |
|---|---|---|
| GET | `/auth/2fa` | `{ enabled, recovery_codes_remaining }` |
| POST | `/auth/2fa/setup` | Generates a pending TOTP secret; returns `secret`, `otpauth_url` |
| POST | `/auth/2fa/enable` | `{ code }` proves possession; returns 8 single-use `recovery_codes` once |
| POST | `/auth/2fa/disable` | `{ password, code }` (TOTP or recovery) disables and deletes codes |

The secret is encrypted with AES-256-GCM at rest. Recovery codes are stored as SHA-256 digests and consumed on use.

### `POST /auth/accept-invite` — public

`{ "token": "uinv_…", "name": "…", "password": "…" }` → `Session`, 201.

## 4. Users, invitations, organization

| Method | Path | Permission | Description |
|---|---|---|---|
| GET | `/users` | any user | `{ users, invitations }` |
| POST | `/users` | `users:manage` | Create a user with a temporary password |
| PATCH | `/users/{id}` | `users:manage` | `{ name?, role?, status? }` |
| DELETE | `/users/{id}` | `users:manage` | Disable user (revokes sessions) |
| POST | `/users/{id}/transfer-owner` | owner | Promote target to owner; caller becomes admin. Stored role is re-checked. |
| GET | `/users/invitations` | `users:manage` | Pending invitations |
| POST | `/users/invitations` | `users:manage` | `{ email, role }`; returns `accept_url` + `invite_token` once |
| DELETE | `/users/invitations/{id}` | `users:manage` | Revoke |
| GET | `/roles` | any user | Five built-in roles + effective permissions + member count |
| GET | `/permissions` | any user | Permission catalogue grouped for the matrix UI |
| PATCH | `/roles/{key}` | `users:manage` | `{ permissions: [...] }`; owner is immutable (`409 role_immutable`) |
| GET | `/organization` | any user | `{ organization, entitlements }` |
| PATCH | `/organization` | `settings:manage` | Profile/currency/timezone |
| POST | `/organization/onboarding/complete` | `settings:manage` | Marks onboarding complete |

Roles: `owner`, `admin`, `manager`, `analyst`, `viewer`. Each non-owner role can be
tuned per tenant; the owner always holds `*`. Permission changes take effect on
the next request (30 s cache) and are intersected with API-key/extension scopes,
so a demotion cannot be bypassed with an old credential. Per-store access lives
under WooCommerce (`/woocommerce/stores/{id}/access`): a member with at least one
grant only sees those stores; no grant means workspace-wide access.

## 5. Products & taxonomy

| Method | Path | Description |
|---|---|---|
| GET | `/products` | List/filter/sort |
| POST | `/products` | Ingest one product (extension/direct). Consumes 1 credit. Body: universal product + optional `source_id` |
| GET | `/products/stats` | Counts, quality, source/connector mix |
| POST | `/products/bulk` | `{ ids:[…], action: archive|activate|delete|restore }` |
| GET | `/products/{id}` | Detail incl. images, variants, attributes |
| PATCH | `/products/{id}` | Manual edits (history recorded) |
| DELETE | `/products/{id}` | Soft delete/archive |
| GET | `/products/{id}/history` | Change history |
| GET | `/products/{id}/duplicates` | Products flagged with `duplicate_of_id` |
| POST | `/products/{id}/merge` | `{ target_id }` merges `{id}` into target |
| GET/POST | `/categories` | List/create |
| PATCH/DELETE | `/categories/{id}` | Update/delete (products uncategorized) |
| GET/POST | `/brands` | List/create |
| PATCH/DELETE | `/brands/{id}` | Update/delete |
| GET/POST | `/sellers` | List/create |
| PATCH/DELETE | `/sellers/{id}` | Update/delete |

Product ingestion example:

```json
{
  "title": "Fixture Product",
  "url": "https://shop.example.com/product/1?utm_source=x",
  "description": "…",
  "sku": "FIX-1",
  "price": 149000,
  "original_price": 199000,
  "currency": "IDR",
  "stock": 12,
  "images": [{ "url": "https://shop.example.com/1.jpg", "position": 0 }],
  "variants": [{ "sku": "FIX-1-R", "price": 149000, "stock": 3 }],
  "attributes": { "Material": "Cotton" },
  "brand": "Fixture Brand",
  "category": "Home > Kitchen",
  "seller_name": "Fixture Seller",
  "rating": 4.7,
  "review_count": 128,
  "connector": "generic",
  "extraction_method": "jsonld",
  "extracted_at": "2026-11-29T00:00:00Z",
  "source_id": "01J…"
}
```

Response: `{ product, created, updated_fields, quality_score, missing_fields, duplicate_of }`. Re-submitting the same canonical URL updates in place.

## 6. Sources & connectors

| Method | Path | Description |
|---|---|---|
| GET/POST | `/sources` | List/create `{ name, connector, base_url, external_ref?, status?, config? }` |
| GET/PATCH/DELETE | `/sources/{id}` | Read/update/delete |
| POST | `/sources/{id}/test` | SSRF-safe fetch + connector detection; returns `reachable`, `status_code`, `detected`, `product_detected`, warnings |
| GET | `/connectors` | Registry info |
| GET | `/connectors/{key}` | One connector |

Source quota and custom-config validation apply.

## 7. Extraction

| Method | Path | Description |
|---|---|---|
| POST | `/extractions` | `{ url, source_id?, connector?, html? }` — synchronous extraction + persistence (1 credit) |
| POST | `/extractions/preview` | Same body; normalizes **without** persistence; returns product, quality, missing fields, warnings |
| POST | `/extractions/batch` | `{ urls:[…≤200], source_id?, connector? }` — atomically consumes credits + job quota; returns `{ session, jobs }` |
| GET | `/extractions/sessions` | List sessions (`status`, `mode`, pagination) |
| GET | `/extractions/sessions/{id}` | `{ session, jobs }` |
| POST | `/extractions/sessions/{id}/pause` | Pause queued work |
| POST | `/extractions/sessions/{id}/resume` | Resume |
| POST | `/extractions/sessions/{id}/cancel` | Cancel queued/running jobs |
| GET | `/extractions/history` | Session history |

Errors include `requires_browser` (use the extension), `blocked_target` (SSRF), `no_product_data`, `quota_exceeded`, `insufficient_credits`.

## 8. Jobs

| Method | Path | Description |
|---|---|---|
| GET | `/extraction-jobs` | List (`status`, `type`, `session_id`) |
| GET | `/extraction-jobs/stats` | Counts + oldest queued seconds |
| GET | `/extraction-jobs/{id}` | Detail incl. payload/result/error |
| POST | `/extraction-jobs/{id}/cancel` | Queued/running/failed |
| POST | `/extraction-jobs/{id}/retry` | Dead/failed/canceled |

Job types: `extraction.url`, `import.products`, `export.products`, `image.mirror`, `billing.lifecycle`, `maintenance.purge`.

## 9. Stores & commerce

| Method | Path | Description |
|---|---|---|
| GET/POST | `/stores` | List/create `{ name, platform, url?, currency?, timezone?, status? }` |
| GET/PATCH/DELETE | `/stores/{id}` | Delete refused when orders exist |
| GET/POST | `/orders` | List (`store_id`, `status`, `q`, `from`, `to`)/create |
| GET | `/orders/{id}` | Detail with items |
| PATCH | `/orders/{id}/status` | `{ status }`; stock movements on paid/processing/shipped/completed |
| PATCH | `/orders/{id}/shipping` | `{ carrier, tracking_number, tracking_url, status? }`; stamps shipped/delivered |
| GET/POST | `/purchases` | List/create |
| GET | `/purchases/{id}` | Detail |
| POST | `/purchases/{id}/receive` | Adds stock at moving-average cost |
| POST | `/purchases/{id}/cancel` | Reverses received stock |
| GET/POST | `/sales` | List (`from`, `to`)/create |
| GET | `/sales/{id}` | Detail |
| GET/POST | `/inventory` | List (`store_id`, `q`, `low_stock`)/create |
| GET | `/inventory/low-stock` | Items at/below reorder point |
| POST | `/inventory/{id}/adjust` | `{ type: in|out|adjustment|reserve|release, qty, unit_cost?, note? }` |
| GET | `/inventory/movements` | Movement log (`item_id`) |
| GET/POST | `/expenses` | List/create |
| DELETE | `/expenses/{id}` | Delete |
| GET/POST | `/pos-integrations` | List/create (credentials encrypted) |
| PATCH/DELETE | `/pos-integrations/{id}` | Update/delete |
| GET | `/finance/pnl` | `from`/`to` (YYYY-MM-DD) → revenue, COGS, gross, fees, expenses, net, margin, series |

Order status values: `pending|paid|processing|shipped|completed|canceled|refunded`.

## 10. Imports & exports

| Method | Path | Description |
|---|---|---|
| GET/POST | `/imports` | List/queue. Body `{ format: csv|json, file_name, content }` (≤10 MB, ≤10k rows) |
| GET | `/imports/{id}` | Status, counters, row errors |
| GET/POST | `/exports` | List/queue. Body `{ format, filters:{ q, source_id, status, … } }` |
| GET | `/exports/{id}` | Status |
| GET | `/exports/{id}/download` | Authenticated CSV/JSON attachment (completed only) |
| DELETE | `/exports/{id}` | Delete file and row |

## 11. Analytics & settings

| Method | Path | Description |
|---|---|---|
| GET | `/analytics/overview` | Products, quality, extraction, credits, daily additions, source/connector mix, commerce |
| GET | `/analytics/products` | Category/brand/stock/quality/price-band aggregates |
| GET | `/analytics/prices` | Recent price changes + summary |
| GET | `/audit-logs` | Admin; `entity_type`, `action`, pagination |
| GET | `/settings` | `{ settings, defaults }` |
| PUT/PATCH | `/settings` | Admin; allow-listed keys only |
| GET | `/notifications` | Inbox (`unread=true`) |
| POST | `/notifications/{id}/read` | Mark one |
| POST | `/notifications/read-all` | Mark all |

Writable settings: `default_currency`, `default_timezone`, `image_mirroring`, `auto_archive_days`, `sync_interval_hours`, `extraction_min_quality`, `low_stock_threshold`, `notify_extraction_fail`, `notify_import_complete`, `notify_low_stock`, `require_review_below`.

## 12. API keys

| Method | Path | Description |
|---|---|---|
| GET | `/api-keys` | Admin; masked list |
| POST | `/api-keys` | `{ name, scopes, expires_in_days }` → `{ key, token, warning }` (token once) |
| DELETE | `/api-keys/{id}` | Revoke |

## 13. Subscription & billing

| Method | Path | Description |
|---|---|---|
| GET | `/plans` | Public plans |
| GET | `/billing/config` | `{ tax_rate_percent }` for checkout display |
| GET | `/subscriptions` | `{ subscription, entitlements, credits_balance, billing_credit_balance }` |
| GET | `/billing/change-preview?plan_id=&interval=` | Proration preview: unused time, account credit, tax and total |
| POST | `/subscriptions/checkout` | `{ plan_id, interval: monthly|yearly, provider: manual|midtrans|xendit|hmac }` |
| POST | `/subscriptions/cancel` | Cancel at period end |
| GET | `/billing/credits` | Money-credit ledger + credit notes |
| GET | `/billing/addons` | Active credit top-up packs |
| POST | `/billing/addons/checkout` | `{ addon_id, quantity, provider }` → one-time invoice |
| GET | `/invoices` | Tenant invoices |
| GET | `/invoices/{id}` | Invoice with items/payments |
| GET | `/invoices/{id}/pdf` | Generated PDF attachment |
| GET | `/payments` | Payment attempts |
| GET | `/usage` | Usage summary + credit history |
| GET | `/usage/credits` | Balance + ledger (`limit`) |

Checkout behavior:

- Free plan → immediate switch, no invoice.
- Upgrade → invoice created, plan activates only after a verified payment. The
  unused value of the current period is applied as credit (proration), plus any
  money credit on the account; tax is calculated on the net amount.
- Downgrade/lateral → `scheduled: true`, applied at period end. No proration is
  granted because the current period is fully consumed.
- Already on the same plan/interval → `409 already_subscribed`.
- Credit top-ups → ordinary invoice with no plan. Credits are granted inside the
  same transaction that marks the invoice paid, so they cannot be granted twice.
- Money credit (`billing_credits`) is separate from scraping credits
  (`credit_ledger`) and is consumed automatically by the next renewal invoice.
- Platform admins can issue a credit note with
  `POST /platform/credit-notes { tenant_id, amount, reason, currency? }`.

### `POST /webhooks/payments/{provider}` — public, signature required

Providers: `midtrans`, `xendit`, `hmac`. Verification:

- Midtrans: `sha512(order_id + status_code + gross_amount + server_key)` compared to `signature_key`.
- Xendit: `X-Callback-Token` constant-time compare.
- HMAC: `X-Signature: t=<unix>,v1=<hex hmac_sha256(t + "." + body)>`, ±5 min window.

Events are idempotent per `(provider, event_id)`. Amount and currency must match the invoice. Invalid signatures return 401; mismatches return 422 and leave the invoice open.

## 14. Extension endpoints

| Method | Path | Auth | Description |
|---|---|---|---|
| POST | `/extension/sessions` | public | `{ email, password, device_label, browser, totp_code? }` → token, scopes, user, tenant, entitlements, credits, sources, connectors |
| GET | `/extension/download` | user | Downloads the packaged extension ZIP. Dashboard users only; 404 when no package is configured. |
| GET | `/extension/me` | user/extension | Refresh connection context |
| POST | `/extension/heartbeat` | user/extension | `{ page_url, state }` → 204 |
| GET | `/extension/tokens` | user/extension | Current user's device tokens |
| DELETE | `/extension/tokens/{id}` | user/extension | Revoke one |
| POST | `/extension/logout` | user/extension | Revoke current token |
| GET | `/extension/history` | user/extension | Last 20 sessions + usage |

## 15. Platform console (super admin)

| Method | Path | Description |
|---|---|---|
| GET | `/platform/stats` | Tenants, MRR/ARR, invoices, plan mix, usage, queue |
| GET | `/platform/tenants` | Search/filter tenants |
| GET | `/platform/tenants/{id}` | Detail + entitlements + subscription |
| POST | `/platform/tenants/{id}/suspend` | `{ reason }` (required) |
| POST | `/platform/tenants/{id}/reactivate` | Restore access |
| POST | `/platform/tenants/{id}/plan` | `{ plan_id, interval, reason }` comp/override |
| GET | `/platform/invoices` | All invoices |
| GET | `/platform/payments?status=pending` | Payment verification queue |
| POST | `/platform/payments/{id}/verify` | `{ tenant_id, evidence }` — audited |
| POST | `/platform/credit-notes` | `{ tenant_id, amount, reason, currency?, invoice_id? }` — audited |
| GET | `/platform/credit-notes?tenant_id=` | Credit notes + money-credit balance |
| GET | `/platform/plans` | Full catalogue, including hidden plans |
| PATCH | `/platform/plans/{id}` | Edit price, limits, features, visibility; flushes entitlement cache |
| GET | `/platform/system` | DB/queue/webhook health counters |

## 16. Curl examples

```bash
# Login
curl -s https://api.example.com/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"ayu@acme.test","password":"StrongPassword123"}'

# Ingest a product with an API key
curl -s https://api.example.com/api/v1/products \
  -H "Authorization: Bearer usk_xxx" \
  -H "Idempotency-Key: product-123" \
  -H 'Content-Type: application/json' \
  -d '{"title":"Tee","url":"https://shop.example.com/p/tee","price":99000,"currency":"IDR","images":[{"url":"https://shop.example.com/tee.jpg","position":0}],"connector":"generic","extraction_method":"jsonld","extracted_at":"2026-11-29T00:00:00Z"}'

# Batch extraction
curl -s https://api.example.com/api/v1/extractions/batch \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"urls":["https://shop.example.com/p/1","https://shop.example.com/p/2"]}'

# P&L
curl -s "https://api.example.com/api/v1/finance/pnl?from=2026-11-01&to=2026-11-30" \
  -H "Authorization: Bearer $TOKEN"
```

The machine-readable endpoint inventory is this document; no OpenAPI file is generated yet.

## 17. Metrics

`GET /metrics` (outside `/api/v1`) returns Prometheus text metrics: tenants, active users, live products, sources, jobs by status, oldest queued job age, request count and uptime.

- If `METRICS_TOKEN` is set, send `Authorization: Bearer <token>` (or `?token=`).
- Without a token it is available only from loopback in development and disabled in production.

## 18. Email

When `SMTP_HOST` and `SMTP_FROM` are configured, invitations are emailed (STARTTLS or implicit TLS on port 465). The API still returns the one-time `accept_url` so delivery failures never block onboarding.

## 19. WooCommerce, catalog quality and adapter health

All routes are tenant-scoped. Store mutations require the `admin` (or owner) role.

### WooCommerce

| Method | Path | Purpose |
|---|---|---|
| GET | `/woocommerce/stores` | List stores (secrets never returned) |
| POST | `/woocommerce/stores` | Create store with encrypted REST credentials |
| GET | `/woocommerce/stores/{id}` | Store detail |
| PATCH | `/woocommerce/stores/{id}` | Update URL, status, sync toggles, markup/rounding, credentials |
| DELETE | `/woocommerce/stores/{id}` | Remove store and mappings |
| POST | `/woocommerce/stores/{id}/test` | Verify REST credentials and return latency |
| GET | `/woocommerce/stores/{id}/categories` | Remote category list |
| GET | `/woocommerce/stores/{id}/category-suggestions?source_category=&title=&limit=` | Ranked category suggestions |
| GET/POST | `/woocommerce/stores/{id}/mappings` | List/create category mappings |
| DELETE | `/woocommerce/stores/{id}/mappings/{mappingID}` | Delete a mapping |
| POST | `/woocommerce/preflight` | Validate `{store_id, product_ids}` before publishing |
| POST | `/woocommerce/diff` | Compare local catalog with remote product (`{store_id, product_ids}`, read-only) |
| POST | `/woocommerce/publish` | Queue `{store_ids, product_ids, status}`; response `{queued, skipped}` |
| POST | `/woocommerce/stores/{id}/products/{productID}/unpublish` | Move a mapped remote product to draft (`status=unpublished`) |
| POST | `/woocommerce/sync` | Queue changed mapped products for `{store_ids}` |
| GET | `/woocommerce/products` | Product/store mapping ledger (`store_id`, `status`, `page`) |
| GET | `/woocommerce/stats` | Stores, published, failed, pending |

Preflight response items contain `ready`, `variable`, `variant_count`, `errors` (blocking) and `warnings` (non-blocking). Publish skips blocked products; skipped entries include the same issues. Variable products are created with parent attributes and remote variations; stale variations are deleted on update. Publish/unpublish take a MySQL advisory lock per product/store; a concurrent attempt returns HTTP 409 `publish_locked`.

### Catalog quality

| Method | Path | Purpose |
|---|---|---|
| GET | `/products/review-queue?limit=100` | Products missing title/price/images or below quality threshold |
| GET | `/products/{id}/price-history?limit=90` | Price/stock snapshots (newest first) |
| GET | `/connectors/health` | Success/failure counts per connector and host |

### Watchlist

| Method | Path | Purpose |
|---|---|---|
| GET | `/watchlist` | Enabled watches with product title/URL and last snapshot |
| GET | `/products/{id}/watch` | Current watch for a product (`null` if none) |
| PUT | `/products/{id}/watch` | Set `{interval_hours, enabled}` |
| DELETE | `/products/{id}/watch` | Remove the watch |

An hourly `watch.refresh` job enqueues re-extraction for due watches; a price/stock change creates a `watch` notification and triggers auto-sync for stores with `auto_sync=true` that already map the product.

Price snapshots are written on create, on extraction changes, and on manual price/stock edits. Maintenance purges price history older than 730 days and adapter health older than 180 days.

## 20. Planning

All planning endpoints require `planning:read` (GET) or `planning:write` (writes).
Campaigns and tasks are available on every plan; scheduled publishing requires
the `publish_scheduling` feature (Pro and above) and returns `402
plan_feature_required` otherwise.

| Method | Path | Description |
|---|---|---|
| GET | `/planning/summary` | `{ scheduled, open_tasks, overdue_tasks, active_campaigns }` |
| GET | `/planning/campaigns?status=` | Campaigns with product/published counts |
| POST | `/planning/campaigns` | `{ name, description?, status?, starts_on?, ends_on?, target_store_id?, target_margin_pct? }` |
| GET | `/planning/campaigns/{id}` | Campaign + products |
| PATCH | `/planning/campaigns/{id}` | Update fields |
| DELETE | `/planning/campaigns/{id}` | Delete campaign (membership cascades) |
| POST | `/planning/campaigns/{id}/products` | `{ product_ids: [...] }` (max 500) |
| DELETE | `/planning/campaigns/{id}/products/{productID}` | Remove one product |
| GET | `/planning/schedules?status=&limit=` | Scheduled publishes with product/store names |
| POST | `/planning/schedules` | `{ product_id, store_id, campaign_id?, run_at }` (RFC3339) |
| PATCH | `/planning/schedules/{id}` | `{ run_at }` to reschedule, or `{ status: "canceled" }` |
| DELETE | `/planning/schedules/{id}` | Cancel |
| GET | `/planning/tasks?status=&assignee=me` | Tasks with assignee names |
| POST | `/planning/tasks` | `{ title, description?, assignee_id?, due_at?, priority? }` |
| PATCH | `/planning/tasks/{id}` | Update or set `{ status: "done" }` |
| DELETE | `/planning/tasks/{id}` | Delete |

A `planning.dispatch` job runs every two minutes. It claims due schedules
(`scheduled ? queued`) with an atomic status transition, enqueues `woo.publish`
through the normal publisher, and reconciles `queued ? done/failed` using the
WooCommerce product mapping ledger. Publishing therefore keeps the same
preflight, publish lock and retry behaviour as a manual publish.
