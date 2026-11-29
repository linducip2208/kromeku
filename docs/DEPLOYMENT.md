# Deployment

Target: one API process, one worker process, MySQL and (optionally) Nginx in front. The dashboard is a static build served by Go or Nginx.

## 1. Build

On the server (Linux):

```bash
cd backend
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/api ./cmd/api
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/worker ./cmd/worker
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/migrate ./cmd/migrate

cd ../web && npm ci && npm run build
cd ../extension && npm ci && npm run build   # distribute the ZIP / unpacked folder
```

Cross-compile from Windows:

```powershell
$env:GOOS="linux"; $env:GOARCH="amd64"
go build -o bin/api-linux ./cmd/api
go build -o bin/worker-linux ./cmd/worker
```

Use Go 1.26.11+ (pinned via `toolchain` in `go.mod`) to include the latest standard-library security fixes.

## 2. Server layout

```
/opt/universal-scraper/
  api
  worker
  migrate
  web/                 # optional static dashboard
  storage/             # imports, exports, mirrored images
  .env                 # 0600, secrets
```

Permissions: the service user needs read/execute on binaries and read/write on `storage/`.

Deployable copies of these files live in the repository:

| Path | Purpose |
|---|---|
| `Dockerfile`, `docker-compose.yml`, `.dockerignore`, `.env.docker.example` | container build and stack |
| `deploy/systemd/universal-scraper-api.service` | API unit with sandboxing |
| `deploy/systemd/universal-scraper-worker.service` | worker unit |
| `deploy/systemd/api.env.example`, `worker.env.example` | environment templates |
| `deploy/nginx/universal-scraper.conf` | TLS termination, proxy headers, `/metrics` restriction |

Copy them to the server and replace the placeholders; they are not installed automatically.

`PUBLIC_URL` must be the externally reachable HTTPS origin. Password reset, email verification and invitation links are built from it.

## 3. Environment file

`/etc/universal-scraper/api.env`:

```ini
APP_ENV=production
HTTP_ADDR=127.0.0.1:8080
PUBLIC_URL=https://scraper.example.com
DATABASE_DSN=usc_app:STRONG_PASSWORD@tcp(127.0.0.1:3306)/universal_scraper?parseTime=true&loc=UTC&charset=utf8mb4
JWT_SECRET=REPLACE_WITH_64_RANDOM_HEX_CHARS
ENCRYPTION_KEY=REPLACE_WITH_A_SEPARATE_32_BYTE_SECRET
CORS_ORIGINS=https://scraper.example.com
STORAGE_DIR=/opt/universal-scraper/storage
SERVE_WEB=true
WEB_DIR=/opt/universal-scraper/web/dist
RUN_WORKER_IN_API=false
AUTO_MIGRATE=false
WORKER_COUNT=4
TENANT_CONCURRENCY=4
LOG_LEVEL=info
LEGAL_ENTITY_NAME=PT Example Commerce
LEGAL_ENTITY_ADDRESS=Jl. Example 1, Jakarta
LEGAL_CONTACT_EMAIL=legal@example.com
LEGAL_JURISDICTION=Indonesia
LEGAL_RETENTION_DAYS=30

# Extension download page (/install)
EXTENSION_ZIP_PATH=/opt/universal-scraper/universal-scraper-1.0.0.zip
CHROME_STORE_URL=
PLATFORM_ADMIN_EMAIL=admin@example.com
PLATFORM_ADMIN_PASSWORD=REPLACE_WITH_STRONG_PASSWORD
MIDTRANS_SERVER_KEY=
MIDTRANS_CLIENT_KEY=
MIDTRANS_IS_PRODUCTION=true
XENDIT_API_KEY=
XENDIT_CALLBACK_TOKEN=
PAYMENT_WEBHOOK_SECRET=
```

`chmod 600` the file. Do not commit it.

Generate secrets:

```bash
openssl rand -hex 32   # JWT_SECRET
openssl rand -hex 32   # ENCRYPTION_KEY
```

## 4. systemd units

`/etc/systemd/system/universal-scraper-api.service`:

```ini
[Unit]
Description=Universal Scraper API
After=network.target mysql.service
Wants=mysql.service

[Service]
Type=simple
User=usc
Group=usc
WorkingDirectory=/opt/universal-scraper
EnvironmentFile=/etc/universal-scraper/api.env
ExecStart=/opt/universal-scraper/api
Restart=on-failure
RestartSec=3
LimitNOFILE=65535
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=/opt/universal-scraper/storage

[Install]
WantedBy=multi-user.target
```

`/etc/systemd/system/universal-scraper-worker.service`:

```ini
[Unit]
Description=Universal Scraper Worker
After=network.target mysql.service

[Service]
Type=simple
User=usc
Group=usc
WorkingDirectory=/opt/universal-scraper
EnvironmentFile=/etc/universal-scraper/api.env
Environment=RUN_WORKER_IN_API=false
ExecStart=/opt/universal-scraper/worker
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=/opt/universal-scraper/storage

[Install]
WantedBy=multi-user.target
```

Deploy:

```bash
sudo -u usc /opt/universal-scraper/migrate
sudo systemctl daemon-reload
sudo systemctl enable --now universal-scraper-api universal-scraper-worker
```

Run migrations **before** starting the new binary. The worker also applies migrations at boot if `AUTO_MIGRATE=true`; in production keep it `false` and run `migrate` explicitly.

## 5. Nginx

Terminate TLS at Nginx and proxy to `127.0.0.1:8080`. Include:

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 120s;
    client_max_body_size 15m;
}
```

If Nginx serves the dashboard instead of Go, set `SERVE_WEB=false`, copy `web/dist` to `/var/www/universal-scraper`, and add SPA fallback:

```nginx
location / {
    root /var/www/universal-scraper;
    try_files $uri /index.html;
}
location /api/ { proxy_pass http://127.0.0.1:8080; ... }
```

Webhook URLs to register with providers:

- `https://scraper.example.com/api/v1/webhooks/payments/midtrans`
- `https://scraper.example.com/api/v1/webhooks/payments/xendit`
- `https://scraper.example.com/api/v1/webhooks/payments/hmac`

## 6. Health checks and monitoring

| Endpoint | Purpose |
|---|---|
| `GET /healthz` | Process alive |
| `GET /readyz` | DB reachable |
| `GET /api/v1/platform/system` | Super admin: DB, queue, failed jobs, webhook errors |

Logs are JSON on stdout; ship them with journald/Fluent Bit/CloudWatch. Alert on:

- `status>=500` spikes,
- dead-letter growth,
- webhook errors,
- `oldest_queued_seconds` growth,
- database connection errors,
- storage quota saturation.

## 7. Scaling

- API nodes are stateless except the in-process rate limiter. Use a shared limiter at the gateway when running more than one.
- Worker nodes scale horizontally; claims are safe via `SKIP LOCKED`.
- Per-tenant concurrency is enforced by the queue query and entitlements.
- MySQL is the bottleneck for very large ingestion; add read replicas only after moving list queries, or partition jobs/history by month.
- Storage is local disk; for multiple hosts use a shared volume or object storage adapter (not included).

## 8. Backups

Nightly:

```bash
mysqldump --single-transaction universal_scraper | gzip > /backup/usc-$(date +%F).sql.gz
tar czf /backup/usc-storage-$(date +%F).tgz /opt/universal-scraper/storage
```

Production-ready automation is in `deploy/backup/`: a script with `flock`, retention, optional `age` encryption, checksums, plus a systemd service/timer. Install it instead of hand-written cron where possible.

Retain according to policy and test restoration quarterly. Losing storage files does not break products (remote image URLs remain), but exports/imports become unavailable.

Full runbook, encryption guidance and the executed drill: [`docs/BACKUP_RESTORE.md`](BACKUP_RESTORE.md). Re-run the drill with:

```powershell
./scripts/backup-restore-drill.ps1 -Database universal_scraper
```

## 9. Upgrades and rollback

1. Snapshot the DB.
2. Deploy binaries + dashboard build.
3. Run `migrate` (additive migrations only).
4. Restart worker, then API.
5. Verify `/readyz`, login, a product read, and a job run.
6. Roll back binaries if needed; migrations are forward-only, so avoid destructive changes.

## 10. Go-live checklist

- [ ] HTTPS and HSTS
- [ ] Production secrets and least-privilege DB user
- [ ] Platform admin bootstrapped and password stored safely
- [ ] Payment provider configured and webhook tested with a signed sandbox event
- [ ] Backups scheduled and restore tested
- [ ] Log shipping + alerting
- [ ] `govulncheck ./...` clean
- [ ] `npm audit --omit=dev` clean for web/extension
- [ ] Extension built and distributed privately or published
- [ ] Marketplace terms reviewed for each enabled connector
- [ ] Storage and job retention policies agreed
