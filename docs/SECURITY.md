# Security Guide

This document is operational guidance. The audit findings are in `SECURITY_AUDIT.md`.

## 1. Production checklist

- [ ] `APP_ENV=production`
- [ ] `JWT_SECRET` ≥32 random bytes (not the development value)
- [ ] `ENCRYPTION_KEY` set independently and backed up (changing it invalidates POS credentials)
- [ ] `PUBLIC_URL` uses `https://`
- [ ] `CORS_ORIGINS` lists only real dashboard origins (no `*`)
- [ ] MySQL over TLS or a private network; a least-privilege user
- [ ] API and worker run as separate processes; worker not exposed publicly
- [ ] TLS terminated by a reverse proxy; HSTS enabled at the proxy
- [ ] `SERVE_WEB=true` only if the Go server should host the dashboard
- [ ] Payment gateway keys/webhook secrets configured; webhook URL registered with the provider
- [ ] Backups for MySQL and `STORAGE_DIR`
- [ ] Logs shipped to a central store with access control
- [ ] `govulncheck ./...` and `npm audit --omit=dev` run in CI
- [ ] Platform admin password stored in a secret manager and rotated

## 2. Secrets handling

| Secret | Storage |
|---|---|
| JWT signing key | environment only; never logged |
| Encryption key | environment only; required for POS credentials |
| Payment gateway keys | environment only; adapters disabled when absent |
| API keys / extension tokens | only SHA-256 digests in the DB; plaintext returned once |
| Passwords | bcrypt cost 12 |
| Refresh tokens | SHA-256 digest; rotated |

No secret is compiled into the Go binary, dashboard bundle, or extension package. The extension stores only its own revocable token.

## 3. Recommended MySQL grants

```sql
CREATE USER 'usc_app'@'10.%' IDENTIFIED BY '…';
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON universal_scraper.* TO 'usc_app'@'10.%';
-- Optional hardening: prevent audit tampering at the DB layer.
REVOKE UPDATE, DELETE ON universal_scraper.audit_logs FROM 'usc_app'@'10.%';
```

Ensure the app user cannot create users or grant privileges.

## 4. Reverse proxy (Nginx example)

```nginx
server {
    listen 443 ssl http2;
    server_name scraper.example.com;

    ssl_certificate     /etc/letsencrypt/live/scraper.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/scraper.example.com/privkey.pem;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;

    client_max_body_size 15m;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_read_timeout 120s;
    }
}
```

If you trust the proxy's client IP header, enable `TRUST_PROXY_HEADERS` only after verifying the proxy overwrites it. The default ignores forwarded IPs to prevent spoofing.

## 5. Rate limiting and abuse

- Per-IP token bucket and per-tenant plan rate limit are implemented in-process.
- Login has an additional fixed-window throttle per IP+email.
- Batch extraction is capped at 200 URLs per request and consumes credits atomically.
- Preview extraction is authenticated and SSRF-filtered but does not consume credits; monitor usage if preview traffic is abusive.
- **Horizontal scaling:** use a shared limiter at the gateway (Nginx `limit_req`, Cloudflare, or Redis-backed middleware). The built-in limiter is per process.

## 6. SSRF policy

Only `http`/`https`, only public IPs, only ports 80/443 by default. DNS is resolved once and the connection is pinned to the validated IP; redirects are revalidated and capped. Private, loopback, link-local, CGNAT, metadata and IPv6 special ranges are blocked. Proxies from environment variables are ignored. If you add new outbound fetches, reuse `security.Fetcher`; do not call `http.Get` with user URLs.

## 7. Tenant isolation

- Tenant comes from the auth principal only.
- Every query filters by `tenant_id`.
- Cross-tenant IDs are reported as 404.
- Platform-admin support access requires `X-Tenant-ID` and is only accepted for platform admin user sessions.
- Machine credentials can never impersonate a tenant.

When adding a table or query: include `tenant_id` in the predicate and in a composite index.

## 8. Credential lifecycle

- Access JWT: short-lived; a role change applies on the next request because the user row is re-read.
- Refresh token: rotating; reuse of an old token fails.
- API key: revoke from API Keys; takes effect immediately (digest lookup).
- Extension token: revoke per device from the dashboard or extension options.
- Password change: revokes all refresh tokens.
- User disable: revokes refresh tokens and blocks all future authentication.

## 9. Billing integrity

- Never expose an endpoint that marks an invoice paid directly.
- Manual verification is limited to platform admins, requires evidence, and writes an audit entry.
- Gateway webhooks must pass signature verification, currency match and amount match.
- Webhook events are deduplicated.
- Credits are deducted atomically and cannot go negative.
- Quotas are derived from server-side entitlements.

## 10. Logging and audit

- Never log tokens, passwords, cookies or full webhook bodies.
- Request logs contain method, path, status, duration, IP, tenant and user.
- Audit entries are written for auth events, product/source/store changes, commerce mutations, billing actions, settings and platform operations.
- Protect the audit table at the DB layer where possible; ship logs off-host.

## 11. Incident response

1. Rotate `JWT_SECRET` (invalidates all access tokens) and, if needed, `ENCRYPTION_KEY` (requires re-entering POS credentials).
2. Revoke all API keys and extension tokens for the affected tenant; force password resets.
3. Inspect `audit_logs`, `webhook_events`, `payments`, and failed-job logs.
4. Suspend the tenant from the platform console if abuse is suspected.
5. Preserve logs before cleanup; document timeline and scope.

## 12. Known limitations

- No 2FA/SSO.
- Rate limiting is per process.
- Dashboard tokens live in `localStorage` (CSP and React escaping mitigate XSS).
- Extension host permissions are broad by design.
- Email delivery is not implemented; invite links are returned once.
- Development npm tooling has advisories; production dependency audits are clean.
