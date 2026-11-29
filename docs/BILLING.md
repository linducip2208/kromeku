# Billing

## Plans

`plans` stores price, interval, quota columns (products, jobs, sources, seats,
credits, concurrency, API rate, storage, WooCommerce stores) and a `features`
JSON array. Seeds: Free, Pro, Business, Enterprise. Free is usable (100
products, 1 source, 1 WooCommerce store, 500 credits/month).

- `GET /plans` lists public plans for checkout.
- `GET /platform/plans` and `PATCH /platform/plans/{id}` let a platform admin
  edit prices, limits, features and visibility. Every edit flushes the
  entitlement cache (`InvalidateAll`).
- Plan features are enforced, not decorative: `api_access` blocks new API keys,
  `auto_sync` blocks the WooCommerce auto-sync toggle and enqueue,
  `image_mirroring` blocks the mirror job. Missing features return HTTP 402
  `plan_feature_required`.
- The catalogue only advertises shipped capabilities. SSO was removed in
  `0017_plan_feature_truth.sql` because it is not implemented.

## Subscription lifecycle

States: trialing → active → past_due/grace → canceled/expired. A daily
`billing.lifecycle` job:

- expires trials,
- moves unpaid renewals into a 7-day grace period,
- downgrades expired tenants to Free unless they renew,
- keeps data; suspension is read-only, not deletion.

Plan changes are recorded on `subscriptions`; the tenant's `plan` column is only
a cache.

## Invoices and payments

- Invoices and line items are generated per billing period; PDF export is
  available and prints subtotal, tax and tenant tax id when present.
- Manual bank transfer is always available and verified by a platform admin.
- Provider adapters (Midtrans/Xendit) verify webhook signatures with
  constant-time comparison and process events idempotently
  (`webhook_events` unique provider/event).
- An invoice is never marked paid from an unverified callback.
- `TAX_RATE_PERCENT` (default `0`) adds tax on top of the plan price at checkout
  and on renewals. Example with `11`: Rp 799,000 subtotal, Rp 87,890 tax,
  Rp 886,890 total. The gateway is charged the total, and webhook amount/currency
  must match.

## Email

When SMTP is configured (`SMTP_HOST`, `SMTP_FROM`), billing emails go to active
owners and admins:

- invoice created (with amount, tax and due date),
- payment received,
- payment failed,
- payment refunded,
- workspace downgraded to Free.

Without SMTP the app still works; emails are skipped and in-app notifications
remain. Billing email never blocks or rolls back a payment.

## Credits and usage

Credits are transactional (`credit_accounts`, usage ledger). Extraction/import
consume credits through the normal queue path; insufficient credits return HTTP
402. Usage counters are per period and exposed at `/usage`.

## Quotas

`billing.Ensure*` helpers count live rows, not client counters.
`EnsureWooStoreCapacity` enforces the per-plan store limit; seat capacity counts
active users plus outstanding invitations.

## Known gaps

- Live Midtrans/Xendit merchant verification is external and still required.
- No proration or credit balance for mid-period upgrades; an upgrade starts a
  fresh period at the full price.
- No add-ons, top-ups, coupons or referral credits yet.
- Refunds can be recorded from a gateway webhook, but there is no admin-initiated
  refund/credit-note flow.
- Multi-currency pricing is not implemented; plans are IDR.
