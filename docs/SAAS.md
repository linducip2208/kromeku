# SaaS model

## Tenancy

- `tenants` own users, products, sources, stores, jobs, invoices and credentials.
- Every authenticated request resolves a `Principal` with tenant, user, role and scopes.
- Repository queries always include `tenant_id`; foreign IDs return 404, not another tenant's row.
- Platform admins are a separate role and use `/platform/*` routes.

## Roles

| Role | Typical access |
|---|---|
| owner | Everything, including billing and destructive store actions |
| admin | Catalog, sources, extension tokens, WooCommerce stores/publish |
| manager | Catalog and extraction |
| analyst | Read-only catalog/analytics |
| viewer | Read-only workspace |

API keys and extension tokens carry scopes; they never outrank the user who created them.

## Onboarding

`/onboarding` tracks real steps: create source, install extension, ingest products, connect WooCommerce, review, publish, choose plan. The checklist is computed from live API data, not local state.

## Plans and entitlements

Plans live in MySQL (`plans`) and are the single source of truth. Entitlements are resolved per tenant with trial, grace, cancellation and expiry handling, cached for 15 seconds. See `docs/BILLING.md`.

## Quotas

Server-side, checked before writes:

- products, jobs/month, sources, seats, credits, storage, concurrent jobs, API rate
- WooCommerce stores per plan (`max_woocommerce_stores`)

Quota failures return HTTP 402 with the metric, used and limit.

## Isolation tests

Integration tests create two tenants and assert that a foreign product/store/job is not readable or publishable.

## Known gaps

- No SCIM/SSO or enterprise directory sync.
- No per-tenant custom domains.
- No self-service data export beyond catalog exports.
