# Troubleshooting

## Startup

### `bind: Only one usage of each socket address`
Another process uses the port. Find it:

```powershell
Get-NetTCPConnection -LocalPort 8080 -State Listen | Select-Object OwningProcess
Get-Process -Id <pid>
```

Choose another port (`HTTP_ADDR=:8090`) and use that base URL in the dashboard/extension.

### `JWT_SECRET must be set to at least 32 bytes in production`
Set a real secret or run with `APP_ENV=development`.

### `PUBLIC_URL must use https in production`
Use the public HTTPS URL; it is embedded in invites and payment return links.

### `migration ... was modified after being applied (checksum mismatch)`
An already-applied migration file was edited. Revert it and add a new numbered migration.

### `migration ... failed: ...`
Read the statement in the error. Common causes: MySQL version older than 8.0, insufficient grants, or a column already added manually. Fix the schema, then re-run; applied files are skipped.

### `open .26.11: The system cannot find the file specified`
PowerShell parsed `-toolchain=go1.26.11` oddly. Use quotes: `go mod edit "-toolchain=go1.26.11"`. The go command downloads the pinned toolchain automatically.

## Database

### `Error 1045: Access denied`
Wrong DSN credentials or host. The default dev DSN is `root@tcp(127.0.0.1:3306)/universal_scraper?...`.

### `Error 1049: Unknown database`
Create it:

```sql
CREATE DATABASE universal_scraper CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;
```

### Integration tests skip with "integration database unavailable"
They need MySQL. Set `TEST_MYSQL_DSN` (root DSN) and run again:

```powershell
$env:TEST_MYSQL_DSN="root@tcp(127.0.0.1:3306)/"
go test ./internal/integration -v
```

The suite drops/recreates `universal_scraper_test`; never point it at production.

## Auth and access

### 401 on every request
- Token expired: the dashboard should auto-refresh; check `/api/v1/auth/refresh` in the network tab.
- `JWT_SECRET` changed: all tokens are invalid; sign in again.
- Using an API/extension token where a user session is required (billing/users/settings return `user_session_required`).

### 403 `insufficient_scope`
The role or API key lacks the required scope. Check the scope table in `API_REFERENCE.md`; owners/admins have `*`.

### 403 `tenant_suspended`
A platform admin suspended the workspace. Reactivate it in the platform console.

### 402 `subscription_inactive` / `quota_exceeded` / `insufficient_credits`
Open **Billing**: renew, switch to Free, upgrade, or top up credits. The UI banner explains grace/expiry state.

### Login always says invalid credentials
Users are global by email. Confirm the account exists, is active, and the password meets policy when created. Check for accidental whitespace.

## Extraction

### `requires_browser` or `no_product_data`
The page is client-rendered or has no product schema. Use the Chrome extension (browser DOM) instead of backend URL extraction.

### API returns `blocked_target`
The URL resolves to a private/loopback/link-local address or a disallowed port. This is intentional SSRF protection. Use a public HTTPS URL.

### Shopee/Tokopedia extraction fails
They often require a browser session and may present bot challenges. The platform does not bypass them; use the extension while browsing normally.

### Prices look 100000× too large
Some marketplaces expose micro-unit prices. The Shopee adapter corrects them only when a visible formatted price confirms it. Otherwise edit the preview before submitting or fix the selector/adapter.

### Images missing
Images must be absolute http(s) URLs, at least 80px (DOM filter) and not icons/logos/sprites. Some sites lazy-load via JavaScript; the extension reads `data-src`/`srcset`.

## Queue and workers

### Jobs stay `queued`
No worker is running. In development `RUN_WORKER_IN_API=true` (default). In production start `cmd/worker` or set the variable.

### Jobs stay `running` after a crash
The worker recovers locks older than 10 minutes (`RecoverStale`) and the scheduler runs it periodically. Trigger by restarting the worker.

### Dead-letter jobs
Open **Extraction jobs**, inspect the error, fix the cause, press **Retry**. Permanent errors (unsupported page, SSRF, quota) are not retried automatically.

### `job deadline exceeded`
Fetching took longer than the job deadline. Increase `FETCH_TIMEOUT`/deadline or use the extension for slow pages.

## Billing

### Checkout says provider not configured
Only `manual` is always enabled. Configure `MIDTRANS_SERVER_KEY`, `XENDIT_CALLBACK_TOKEN` + `XENDIT_API_KEY`, or `PAYMENT_WEBHOOK_SECRET` and restart.

### Webhook returns 401
Signature verification failed: wrong secret/key, stale timestamp (>5 minutes for HMAC), or the provider signed a different payload. Check the provider's dashboard.

### Webhook returns 422 due to amount mismatch
The invoice total and callback amount/currency differ. Do not force it; verify the invoice and provider transaction.

### Invoice stays open after bank transfer
Manual transfers require a platform admin to verify the payment with evidence under **Platform console → Billing → Pending payments**.

### Plan changed but limits did not
Entitlements are cached for 15 seconds. Wait, or restart; the UI refetches `/subscriptions`.

## Dashboard

### Blank page after deploying
Build `web/dist` and ensure `SERVE_WEB=true`/`WEB_DIR` points to it, or configure Nginx SPA fallback.

### CORS errors in development
Add the Vite origin (`http://localhost:5173`) to `CORS_ORIGINS`. The Vite proxy avoids CORS when used.

### 404 on refresh of a deep route
The static host needs SPA fallback to `index.html` (Go does this automatically).

### Charts empty
The API returned no rows for the period. Add data or check the filter; charts are not seeded with fake values.

## Chrome extension

### "Could not reach the Universal Scraper API"
Check the API base URL in Options (no `/api/v1` suffix), the server is running, and HTTPS certificates are valid. `http://localhost` works for local development.

### "Receiving end does not exist"
Reload the page after installing/reloading the extension. The popup attempts to inject `content.js` once; restricted pages (chrome://, Web Store) cannot be read.

### "Not signed in" after restart
The token expired or was revoked. Sign in again in Options.

### Submissions stuck or skipped
Skipped means the same canonical URL was submitted within 24 hours. Pending items persist across restarts; press Resume. On 401, sign in again.

### Extraction returns wrong fields
Add custom selector rules in Options for that host, or extend the adapter. Test with the popup preview before submitting.

## Performance

### Slow product lists
Add filters/indexes as data grows; the API paginates at 100. Very large catalogs should use exports.

### High CPU in extraction
HTML parsing is CPU-bound. Increase workers horizontally; avoid oversized pages (the fetcher caps bodies).

### MySQL growing quickly
Purge finished jobs, prune `idempotency_keys`, archive old `product_history`, and expire exports. See `DATABASE.md` retention.

## Logs and diagnostics

```powershell
# API request logs include request_id, tenant_id, user_id, status, duration.
$env:LOG_LEVEL="debug"

# Recent failures
mysql -u root universal_scraper -e "SELECT id,type,status,attempts,last_error FROM jobs WHERE status IN ('failed','dead') ORDER BY updated_at DESC LIMIT 20;"
```

Include the `request_id` from the error envelope when reporting an issue.
