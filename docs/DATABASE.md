# Database

MySQL 8.0+ (verified 8.4.9), InnoDB, `utf8mb4_0900_ai_ci`. All timestamps are UTC `DATETIME(3)`; dates use `DATE`.

Schema is created by embedded migrations in `backend/internal/database/migrations` and applied by `cmd/migrate` or at API boot (`AUTO_MIGRATE=true`). The runner refuses to proceed if an applied migration file's SHA-256 changed.

## 1. Migrations

| File | Contents |
|---|---|
| `0001_identity.sql` | tenants, users, refresh_tokens, plans, subscriptions |
| `0002_credentials_sources.sql` | api_keys, extension_tokens, sources |
| `0003_jobs_extractions.sql` | extraction_sessions, jobs, idempotency_keys |
| `0004_products.sql` | categories, brands, sellers, products, images, variants, attributes, history |
| `0005_commerce.sql` | stores, orders/items, purchases/items, sales, inventory/items/movements, expenses, pos_integrations |
| `0006_ops.sql` | imports, exports, settings, notifications, audit_logs |
| `0007_seed_plans.sql` | plan columns + Free/Pro/Business/Enterprise seeds |
| `0008_saas_billing.sql` | tenant/user/subscription columns, invitations, invoices/items, payments, usage, credits, webhooks, counters |
| `0009_sale_items.sql` | sale line items |
| `0010_security_shipping.sql` | users.totp_secret/totp_enabled, user_recovery_codes, order carrier/tracking/shipped/delivered |
| `0011_auth_recovery.sql` | users.email_verified_at (existing rows grandfathered), password_reset_tokens, email_verification_tokens |
| `0012_rate_limits.sql` | rate_limit_counters for shared login/reset brute-force limits |
| `0013_woocommerce.sql` | woocommerce_stores, woocommerce_product_map, woocommerce_category_map, plans.max_woocommerce_stores |
| `0014_pricing_variants.sql` | store price markup/rounding, remote_variation_map, product_price_history, adapter_health |
| `0015_unpublish.sql` | `unpublished` status for WooCommerce product mappings |
| `0016_watchlist_autosync.sql` | woocommerce_stores.auto_sync, product_watches |
| `0017_plan_feature_truth.sql` | plan features: replace unimplemented `sso`/`scheduled_sync` with real `auto_sync` |
| `0018_rbac.sql` | tenant_roles (per-tenant permission overrides), store_access |
| `0019_billing_credits.sql` | billing_credits, credit_notes, invoices.credit_applied |
| `0020_planning.sql` | campaigns, campaign_products, publish_schedules, tasks; adds `publish_scheduling` to paid plans |
| `0021_addons.sql` | addons catalogue, addon_purchases |

## 2. Entity groups

### Identity
- `tenants` — org profile, slug, plan cache, status, suspension.
- `users` — global unique email, bcrypt hash, role, platform admin flag, status, email verification timestamp, encrypted TOTP secret + enabled flag.
- `refresh_tokens` — SHA-256 digest, expiry, revocation, rotation lineage.
- `user_recovery_codes` — SHA-256 digests, single-use `used_at`.
- `password_reset_tokens` / `email_verification_tokens` — SHA-256 digests, expiry, single-use `used_at`; plaintext tokens never stored.
- `rate_limit_counters` — sha256 bucket key, hit count, window and expiry; short-lived rows purged by maintenance.
- `plans` — prices, quotas, credits, concurrency, rate, storage, features JSON.
- `subscriptions` — one per tenant; status, interval, period, grace, scheduled plan, provider.
- `tenant_invitations` — hashed token, role, expiry, acceptance.

### Credentials
- `api_keys` — prefix + SHA-256, scopes JSON, expiry/revocation, last used.
- `extension_tokens` — SHA-256, device, scopes, expiry, last seen.

### Catalog
- `sources`, `products`, `product_images`, `product_variants`, `product_attributes`, `product_history`.
- Unique `(tenant_id, url_hash)` and `(tenant_id, source_id, external_product_id)`.
- SKU is indexed per tenant; duplicates are flagged via `duplicate_of_id`, never merged silently.
- `products.attributes` JSON mirrors `product_attributes` rows for fast detail reads.
- FULLTEXT `(title, description)` exists; search endpoints use `LIKE` for short-token correctness.

### WooCommerce publishing
- `woocommerce_stores` — tenant store, base URL, AES-GCM encrypted consumer key/secret, sync toggles, default status, markup/rounding, `auto_sync`, last check/error.
- `woocommerce_product_map` — unique `(store_id, product_id)`, remote product ID/URL/SKU, remote variation map JSON, status (`pending|published|updated|failed|unpublished`), last sync, last error.
- `woocommerce_category_map` — unique `(store_id, source_category)` → remote category ID/name.
- `product_price_history` — price/original/stock snapshot on create or change, with reason and timestamp.
- `adapter_health` — unique `(tenant_id, connector, host)`, success/failure counts, last success/failure, last error code/message.
- `product_watches` — unique `(tenant_id, product_id)`, interval hours, enabled, last checked/notified, last price/stock snapshot.

### Work
- `extraction_sessions` — batch/single progress.
- `jobs` — status, payload/result JSON, attempts/max, run_at, deadline, lock owner, idempotency, error, session.
- `idempotency_keys` — response replay, 24 h expiry.
- `webhook_events` — provider/event id unique, payload, processing error.

### Commerce
- `stores` → orders/items, purchases/items, sales/sale_items, inventory_items/movements, expenses, pos_integrations.
- Orders store carrier, tracking number/URL, `shipped_at` and `delivered_at`.
- Inventory is unique per `(tenant_id, store_id, sku)`.
- Movements are append-only records of stock changes.
- Order numbers unique per `(tenant_id, store_id, order_no)`; purchase numbers per tenant.

### Operations
- `imports` / `exports` — status, counters, errors JSON, file path/size/expiry.
- `settings` — tenant key/value JSON.
- `notifications` — read state, optional target user.
- `audit_logs` — actor, action, entity, IP/UA, meta.
- `usage_counters` — monthly metric usage + limit snapshot.
- `usage_events` — append-only event log.
- `credit_accounts` / `credit_ledger` — balance + immutable entries with resulting balance.
- `invoices` / `invoice_items` / `payments` — billing records.
- `platform_counters` — atomic invoice numbering.

## 3. Relationships (simplified)

```
tenants 1─* users
tenants 1─1 subscriptions *─1 plans
tenants 1─* api_keys / extension_tokens / tenant_invitations
tenants 1─* sources 1─* products
products 1─* product_images / variants / attributes / history
tenants 1─* stores 1─* orders 1─* order_items
stores 1─* inventory_items 1─* inventory_movements
tenants 1─* purchases 1─* purchase_items
tenants 1─* sales 1─* sale_items
tenants 1─* invoices 1─* payments
tenants 1─* jobs / extraction_sessions / usage_counters
tenants 1─* notifications / audit_logs / settings
```

All tenant-owned foreign keys cascade on tenant deletion. Product `source_id` is `ON DELETE SET NULL` so catalog rows survive source removal.

## 4. Indexing strategy

- Tenant-first composite indexes on all list paths (`tenant_id, created_at`, `tenant_id, status`, etc.).
- Queue claim index: `(queue, status, run_at)`.
- Job idempotency unique `(tenant_id, type, idempotency_key)`.
- Product identity uniques described above; SKU and taxonomy indexes per tenant.
- `product_history (product_id, created_at)` and `(tenant_id, created_at)`.
- Usage unique `(tenant_id, metric, period_start)`.
- Invoices unique number; payments unique `(provider, provider_ref)`.

## 5. Data lifecycle

| Data | Retention / behavior |
|---|---|
| Jobs succeeded/canceled | Purged after 30 days by `maintenance.purge` |
| Dead jobs | Kept until manually retried or purged operationally |
| Idempotency keys | 24 hours |
| Exports | Marked `expired` after 7 days; file removal is manual/operational |
| Imports | Stored files remain until removed operationally |
| Products deleted | Soft delete (`deleted_at`), restorable via bulk `restore` |
| Audit logs | Intended append-only; no automatic purge |
| Credit ledger / invoices / payments | Never purged |
| Sessions/refresh tokens | Expired rows remain; operationally purgeable |

## 6. Backup and restore

```bash
mysqldump --single-transaction --routines --triggers universal_scraper > backup.sql
mysql universal_scraper < backup.sql
```

Also back up `STORAGE_DIR` (imports, exports, mirrored images) consistently with the database. Losing mirrored images does not break products — remote URLs remain in `product_images.url`; only `local_path` becomes stale.

## 7. Development database

```powershell
mysql -u root -e "CREATE DATABASE universal_scraper CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
cd backend
go run ./cmd/migrate
```

Integration tests create/drop `universal_scraper_test` automatically; never point them at production.

## 8. Inspecting the schema

```sql
SHOW TABLES;
SELECT version, applied_at FROM schema_migrations ORDER BY version;
SELECT metric, used, limit_value FROM usage_counters WHERE tenant_id = ?;
SELECT status, COUNT(*) FROM jobs GROUP BY status;
```

## 9. Known schema trade-offs

- Tenant `plan` is a denormalized cache; `subscriptions.plan_id` is authoritative.
- `products.attributes` duplicates rows for read performance.
- Usage limits are snapshotted per period; a mid-period plan change applies to future counters through the entitlement lookup.
- `product_price_history` and `adapter_health` grow with activity; maintenance purges price history older than 730 days and adapter health older than 180 days. Add partitioning before very high volume.
- No partitioning yet. For very large job/product tables, partition by month or archive finished jobs.
