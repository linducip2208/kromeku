# Security Audit

**Scope:** Go API, MySQL schema, billing and credential flows, SSRF-facing fetch paths, Chrome extension, dashboard hosting, dependency surface.  
**Method:** manual code review, targeted exploit attempts through the integration suite, `govulncheck`, `npm audit --omit=dev`, header/CORS inspection, and scope/RBAC tests.

## 1. Result summary

| Severity | Open | Resolved during this work |
|---|---|---|
| Critical | 0 | 0 |
| High | 0 | 2 |
| Medium | 4 (documented) | 3 |
| Low | 3 (documented) | 2 |

`govulncheck` final run: **0 vulnerabilities affecting called code**. Production npm dependency audits for `web/` and `extension/` report **0 vulnerabilities**. Development-only tooling still reports advisories (see §8).

## 2. Findings

### Resolved

| ID | Severity | Finding | Fix |
|---|---|---|---|
| H-1 | High | API keys and extension tokens were authenticated but route handlers did not enforce their scopes. A read-only key could call write endpoints. | Method-aware `RequireScopeForMethod` middleware applied to every module group; `UserActorOnly` blocks machine credentials from account/billing endpoints; integration test asserts 403s |
| H-2 | High | Extension tokens were issued with a fixed write scope regardless of the user's role; a viewer could mint a write-capable token. | Extension scopes are derived from the user's role and capped to the extension surface; caller-supplied scopes are ignored |
| M-1 | Medium | `github.com/go-chi/chi` v5.2.1 had an open-redirect advisory affecting used code. | Upgraded to v5.5.0 |
| M-2 | Medium | `golang.org/x/net` v0.55.0 had multiple advisories in HTML/HTTP2 code paths used by extraction. | Upgraded to v0.62.0 |
| M-3 | Medium | Go 1.26.2 standard library advisories (HTTP, TLS, net/url, ASN.1, mail). | `toolchain go1.26.11` pinned in `go.mod`; builds automatically use the patched toolchain |
| L-1 | Low | Invoice payment could theoretically be triggered by any provider callback. | Only signature-verified webhooks (`midtrans`, `xendit`, `hmac`) or an audited platform-admin verification can mark an invoice paid; amount and currency are compared to the invoice |
| L-2 | Low | `X-Tenant-ID` impersonation risk. | Honoured only for `platform_admin` principals; never for API keys or extension tokens; tenant users cannot set it |

### Open (accepted / operational)

| ID | Severity | Finding | Mitigation / recommendation |
|---|---|---|---|
| M-4 | Medium | Rate limiting is in-process per API instance. Horizontal scaling multiplies effective limits. | Put a shared limiter (gateway/Redis) in front, or run a single API node. Documented in deployment guide |
| M-5 | Medium | Extension requests broad host permissions (`http/https`) because extraction is intentionally universal. | Chrome shows the warning; distribute privately or justify in store review. Narrow `host_permissions` if only known marketplaces are needed |
| M-6 | Medium | Access and refresh tokens are kept in `localStorage` for the dashboard. | CSP restricts scripts to same-origin; React escapes rendered data; httpOnly cookies would require CSRF infrastructure. Consider cookie sessions for higher-assurance deployments |
| M-7 | Medium | No SSO or device approval. | TOTP 2FA is implemented; SSO remains a roadmap item |
| L-6 | Low | Development credential helper endpoint. | Disabled in production, 404 otherwise; only reads the configured bootstrap admin |
| L-3 | Low | Invitations are returned as one-time links because SMTP is not implemented. | Share over a secure channel; links expire in 7 days and are single use |
| L-4 | Low | Audit logs are append-only by convention, not by DB grants. | Restrict DB user permissions in production (no UPDATE/DELETE on `audit_logs`) |
| L-5 | Low | No outbound webhook signing for customer callbacks (feature absent). | Implement HMAC signing before adding outbound webhooks |

## 3. Authentication controls

- bcrypt cost 12; constant-time verification.
- Password policy: 10–128 chars, upper + lower + digit.
- TOTP 2FA (RFC 6238, SHA-1, 6 digits, 30 s, ±1 window), secret encrypted with AES-256-GCM; eight single-use recovery codes stored as SHA-256 digests.
- Login requires the second factor when enabled; recovery codes are consumed atomically.
- JWT: HS256 only, explicit `alg` check, HMAC compared with `subtle.ConstantTimeCompare`, issuer check, expiry check, issued-in-future rejection.
- Refresh tokens: 32 bytes of entropy, SHA-256 at rest, rotation on every use, revocable, revoked on password change and user disable.
- API keys: `usk_<lookup>_<secret>`, SHA-256 at rest, optional expiry, revocable, `last_used_at`.
- Extension tokens: `usext_…`, SHA-256 at rest, per-device, 90-day default, revocable individually or all.
- Login throttling: fixed window per IP+email in-process, plus a MySQL-backed shared counter (10/min login, 5/min reset) so replicas cannot be rotated to multiply attempts.
- The scheduler enqueues periodic jobs with unique `(tenant_id, type, idempotency_key)` keys, so running several worker instances does not duplicate lifecycle, purge or sync jobs.
- User enumeration: generic invalid-credentials response; bcrypt work performed even for unknown emails.
- Password reset: 256-bit random token, SHA-256 at rest, 30-minute single use, uniform response for unknown addresses, 5 requests/minute per IP, all refresh and extension tokens revoked on use.
- Email verification: 256-bit random token, SHA-256 at rest, 48-hour single use, resent only to the authenticated account owner.
- Recovery and verification links never appear in logs; outside production the API returns the link to the operator because no external mail account is assumed.
- Suspended tenant: blocked after authentication with `tenant_suspended`.
- Disabled user: rejected on every request because the user row is re-read.

## 4. Authorization and tenancy

- Role → scope map:
  - owner/admin `*`, manager catalog/commerce/import/export, analyst read+extraction, viewer read-only.
- Scope middleware distinguishes safe vs mutating methods.
- Tenant ID is always read from the principal. Repositories filter by tenant. Cross-tenant IDs return 404.
- Platform admin support access requires the explicit header and cannot be used by machine credentials.
- Sensitive endpoints (users, organization, billing, API keys, settings, audit) require an interactive user; audit requires admin.
- Quotas and entitlements are enforced on the server before writes.
- DB foreign keys cascade on tenant deletion; no cross-tenant foreign keys.

## 5. SSRF and outbound fetch hardening

`internal/security/fetcher.go`:

- Schemes restricted to `http`/`https`; embedded credentials rejected.
- Ports restricted to 80/443 by default.
- Hostnames resolved once; **all** returned IPs must be public, and the connection is pinned to the validated IP (DNS-rebinding resistant).
- Blocked ranges: loopback, RFC1918, link-local (incl. `169.254.169.254`), CGNAT `100.64/10`, documentation, benchmarking, multicast, `0.0.0.0/8`, IPv6 loopback/ULA/link-local, NAT64.
- Metadata hostnames (`metadata.google.internal`, `*.internal`, `*.local`, `localhost`) rejected.
- Every redirect revalidates scheme/host/port; redirect count capped.
- Proxy environment variables ignored (`Proxy: nil`), preventing proxy-to-internal attacks.
- Request/response timeouts, max redirects, max body size, content-type checks.
- Authorization/Cookie headers are never forwarded from callers; redirects to another origin drop credentials.

Tests cover blocked literals, private ranges, metadata endpoints, schemes, ports, redirect loops, oversized bodies and header stripping.

## 6. Injection, XSS, CSRF, uploads

- All SQL uses placeholders; sort columns come from a whitelist; table names are code constants.
- JSON decoding uses `DisallowUnknownFields`, a size limit and single-object enforcement.
- React escapes all values; no `dangerouslySetInnerHTML`.
- Dashboard CSP when served by Go: `default-src 'self'; script-src 'self'; object-src` denied; frame ancestors denied.
- API is bearer-token based, so CSRF does not apply. CORS is an explicit origin allow-list with credentials.
- Uploads are JSON payloads capped at 10 MB (import) or 12 MB (images); filenames are sanitized and storage resolves paths under the root with traversal checks.
- Exports are generated server-side and served with `Content-Disposition: attachment` and `nosniff`.

## 7. Billing integrity

- Invoice paid transitions require either:
  - a verified webhook signature AND matching amount/currency, or
  - platform-admin verification with mandatory evidence and audit entry.
- Webhook events are stored with a unique `(provider, event_id)` constraint; replays return `already_processed`.
- Provider references are unique.
- Credits are deducted atomically with `UPDATE … WHERE balance >= n`; ledger entries store the resulting balance.
- Job quota and credit consumption share the transaction that inserts the jobs.
- Usage counters reject over-limit writes; limits come from entitlements, never from request data.
- Plan overrides are admin-only, require an audit reason, and are recorded.

## 8. Dependency audit

| Ecosystem | Command | Result |
|---|---|---|
| Go | `govulncheck ./...` (toolchain 1.26.11) | 0 affecting called code |
| Dashboard prod deps | `npm audit --omit=dev` | 0 |
| Extension prod deps | `npm audit --omit=dev` | 0 |
| Extension dev deps | `npm audit` | 6 advisories in test/build tooling (vitest/jsdom/vite chain). Not shipped in `dist`; update when upgrading the toolchain |

Chart/font/CDN dependencies are deliberately absent; the dashboard uses system fonts and local SVG.

## 9. Attack attempts performed
| Attempt | Result |
|---|---|
| `GET` another tenant's product | 404 |
| `PATCH` another tenant's product | 404 |
| Read-only API key `POST /products` | 403 `insufficient_scope` |
| Read-only API key `GET /subscriptions` / `/users` | 403 `user_session_required` |
| Viewer role write product/source/invite | 403 |
| Extension token access billing/users | 403 |
| Suspended tenant write | 403 `tenant_suspended` |
| `alg: none` JWT | rejected |
| Tampered JWT signature | rejected |
| Expired refresh token | rejected |
| Webhook with bad signature | 401 |
| Webhook with amount mismatch | 422, invoice stays open |
| Webhook replay | `already_processed`, no double credit |
| 2FA bypass with password only | 401 `totp_required` |
| Password reset for unknown address | 200 uniform message, no link returned |
| Reset token reuse | 400 `invalid_reset_token` |
| Reset token stored plaintext | Not present; only SHA-256 digest in `password_reset_tokens` |
| Invalid TOTP / reused recovery code | 401 |
| Dev credentials endpoint in production | 404 (forced) |
| `/metrics` without token in production | 404 |
| Batch containing `169.254.169.254` | 422 `blocked_target` |
| `file://`, `gopher://`, `localhost`, `10/8`, `[::1]`, metadata host | rejected |
| Oversized import/body | 413 |
| Path traversal in storage download | rejected by resolver |
| Cross-tenant export download | 404 |

## 10. Residual risk statement

The application has no open critical or high finding from this internal review or from `gosec` (58 findings triaged to 0 open). The remaining medium items are operational: a shared rate limiter for multi-instance deployments, broad extension host permissions required by arbitrary stores, and the localStorage token model in the dashboard. An independent penetration test and a review of marketplace terms before enabling each connector are still recommended before public launch.

Scanner results and the fix list: [`docs/SECURITY_SCANS.md`](SECURITY_SCANS.md).
