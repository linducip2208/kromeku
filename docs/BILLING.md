# Billing

## Plans

`plans` stores price, interval, quota columns (products, jobs, sources, seats, credits, concurrency, API rate, storage, WooCommerce stores) and a `features` JSON array. Seeds: Free, Pro, Business, Enterprise. Free is usable (100 products, 1 source, 1 WooCommerce store, 500 credits/month).

## Subscription lifecycle

States: trialing → active → past_due/grace → canceled/expired. A daily `billing.lifecycle` job:

- expires trials,
- moves unpaid renewals into a 7-day grace period,
- downgrades expired tenants to Free unless they renew,
- keeps data; suspension is read-only, not deletion.

Plan changes are recorded on `subscriptions`; the tenant's `plan` column is only a cache.

## Invoices and payments

- Invoices and line items are generated per billing period; PDF export is available.
- Manual bank transfer is always available and verified by a platform admin.
- Provider adapters (Midtrans/Xendit) verify webhook signatures with constant-time comparison and process events idempotently (`webhook_events` unique provider/event).
- An invoice is never marked paid from an unverified callback.

## Credits and usage

Credits are transactional (`credit_accounts`, usage ledger). Extraction/import consume credits through the normal queue path; insufficient credits return HTTP 402. Usage counters are per period and exposed at `/usage`.

## Quotas

`billing.Ensure*` helpers count live rows, not client counters. `EnsureWooStoreCapacity` enforces the per-plan store limit.

## Known gaps

- Live Midtrans/Xendit merchant verification is external and still required.
- No automated dunning emails or refunds.
- Tax/VAT handling is manual.
- No proration on mid-period downgrade.
