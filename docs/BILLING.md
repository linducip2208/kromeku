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

## Plan changes and proration

`GET /billing/change-preview?plan_id=&interval=` explains a change before it is
committed: unused value of the current period, money credit on the account,
credit actually applied, tax and total.

- **Upgrade** — immediate. The unused value of the current period and any money
  credit reduce the new invoice; tax is calculated on the net amount. The unused
  value is written to `billing_credits` as `proration_grant`, then the applied
  amount as `proration_applied`, so the ledger explains every rupiah.
- **Downgrade / lateral** — scheduled at period end. No proration is granted
  because the current period is consumed in full.
- **Renewal** — any remaining money credit is applied automatically.

Money credit is deliberately separate from scraping credits: `billing_credits`
holds currency, `credit_ledger` holds extraction credits. An invoice stores the
applied amount in `credit_applied`.

## Credit notes and top-ups

- Platform admins issue credit notes from the console
  (`POST /platform/credit-notes`). The amount is granted to `billing_credits` and
  consumed by the next renewal, or returned with the invoice it references.
- Credit top-ups are one-time packs from the `addons` catalogue. A purchase
  creates a normal invoice with no plan; when a verified payment marks it paid,
  the credits are granted inside the same transaction (`addon_purchases` moves
  `pending → applied`). A refund marks the purchase refunded.
- Purchases are visible in the billing screen; no credits are granted before a
  payment is verified.

## Permissions

Billing actions require `billing:manage`; member and role management require
`users:manage`; store credentials require `stores:manage`. Owners always pass.
See `docs/API_REFERENCE.md` §4 for the permission matrix endpoint.

## Known gaps

- Live Midtrans/Xendit merchant verification is external and still required.
- No coupons, referral credits or dunning retry sequence yet.
- No add-on packs for seats or storage yet (credit packs only).
- Refunds can be recorded from a gateway webhook, but there is no admin-initiated
  gateway refund; credit notes cover manual compensation.
- Multi-currency pricing is not implemented; plans are IDR.
