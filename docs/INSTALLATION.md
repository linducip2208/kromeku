# Installation

## 1. Prerequisites

| Requirement | Version used |
|---|---|
| Go | 1.26.11+ (module pins `toolchain go1.26.11`) |
| MySQL | 8.0+ (verified on 8.4.9) |
| Node.js | 20+ (verified on 24.15) |
| npm | 10+ (verified on 11.13) |
| Chrome | 116+ for the extension |
| OS | Windows, Linux or macOS. Commands below show PowerShell and POSIX equivalents |

No Laravel, PHP, Rust or external queue is required.

## 2. Database

```powershell
mysql -u root -e "CREATE DATABASE IF NOT EXISTS universal_scraper CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
```

Create a dedicated MySQL user for anything beyond local development:

```sql
CREATE USER 'usc'@'localhost' IDENTIFIED BY 'change-me';
GRANT SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, REFERENCES ON universal_scraper.* TO 'usc'@'localhost';
FLUSH PRIVILEGES;
```

For production, also consider denying UPDATE/DELETE on `audit_logs` (see `SECURITY.md`).

## 3. Backend configuration

Configuration is environment-only. Copy the example and edit:

```powershell
cd backend
Copy-Item .env.example .env   # optional: the API reads real environment variables
```

PowerShell does not load `.env` automatically. Export variables for the session:

```powershell
$env:APP_ENV="development"
$env:JWT_SECRET="dev-secret-key-change-me-32-bytes-minimum"
$env:PLATFORM_ADMIN_EMAIL="admin@platform.local"
$env:PLATFORM_ADMIN_PASSWORD="PlatformAdmin123!"
$env:DATABASE_DSN="root@tcp(127.0.0.1:3306)/universal_scraper?parseTime=true&loc=UTC&charset=utf8mb4"
```

POSIX:

```bash
export APP_ENV=development
export JWT_SECRET='dev-secret-key-change-me-32-bytes-minimum'
export PLATFORM_ADMIN_EMAIL='admin@platform.local'
export PLATFORM_ADMIN_PASSWORD='PlatformAdmin123!'
export DATABASE_DSN='root@tcp(127.0.0.1:3306)/universal_scraper?parseTime=true&loc=UTC&charset=utf8mb4'
```

### Variable reference

| Variable | Default | Purpose |
|---|---|---|
| `APP_ENV` | `development` | `production` enables strict guards |
| `HTTP_ADDR` | `:8080` | Listen address |
| `PUBLIC_URL` | `http://localhost:8080` | Links (invites, payment return); must be https in production |
| `DATABASE_DSN` | root@127.0.0.1/universal_scraper | MySQL DSN (`parseTime=true` required) |
| `DB_MAX_OPEN` / `DB_MAX_IDLE` | 25 / 10 | Pool sizing |
| `JWT_SECRET` | random in dev | ≥32 bytes in production; no default in source |
| `ACCESS_TTL` | `20m` | Access token lifetime |
| `REFRESH_TTL` | `720h` | Refresh token lifetime |
| `EXTENSION_TOKEN_TTL` | `2160h` | Extension token lifetime |
| `ENCRYPTION_KEY` | derived from JWT secret | AES-256-GCM key for POS credentials |
| `CORS_ORIGINS` | localhost dev origins | Comma-separated allow-list |
| `RATE_LIMIT_RPS` / `RATE_LIMIT_BURST` | 20 / 60 | IP limiter defaults |
| `WORKER_COUNT` | 4 | Worker goroutines |
| `TENANT_CONCURRENCY` | 4 | Default worker claim cap |
| `RUN_WORKER_IN_API` | true in dev, false in prod | In-process worker |
| `AUTO_MIGRATE` | true | Apply migrations at boot |
| `STORAGE_DIR` | `./storage` | Imports/exports/images |
| `FETCH_TIMEOUT` | `20s` | Outbound fetch timeout |
| `FETCH_MAX_BYTES` | 8 MiB | Outbound body cap |
| `FETCH_MAX_REDIRECTS` | 5 | Redirect cap |
| `SERVE_WEB` | true | Serve `WEB_DIR` |
| `WEB_DIR` | `../web/dist` | Dashboard build directory |
| `MAX_UPLOAD_MB` | 10 | API body limit |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `PLATFORM_ADMIN_EMAIL` | empty | Bootstraps the super admin |
| `PLATFORM_ADMIN_PASSWORD` | empty | Required with the email; ≥12 chars |
| `SHOW_DEV_CREDENTIALS` | true outside production | Shows the bootstrap admin on the login screen; forced off in production |
| `SMTP_HOST` / `SMTP_PORT` | empty / 587 | Invitation email sender (STARTTLS, or implicit TLS on 465) |
| `SMTP_USER` / `SMTP_PASSWORD` | empty | SMTP credentials |
| `SMTP_FROM` / `SMTP_FROM_NAME` | empty / Universal Scraper | From address and display name |
| `METRICS_TOKEN` | empty | Bearer token for `/metrics`; empty = loopback only in dev, disabled in production |
| `LEGAL_ENTITY_NAME` | empty | Company name shown on `/terms` and `/privacy` |
| `LEGAL_ENTITY_ADDRESS` | empty | Registered address |
| `LEGAL_CONTACT_EMAIL` | empty | Support/privacy contact |
| `LEGAL_JURISDICTION` | Indonesia | Governing law shown in the Terms |
| `LEGAL_RETENTION_DAYS` | 30 | Retention period stated in the Privacy Policy |
| `PLATFORM_TENANT_NAME` | Universal Scraper Platform | Platform workspace name |
| `MIDTRANS_SERVER_KEY` / `MIDTRANS_CLIENT_KEY` / `MIDTRANS_IS_PRODUCTION` | empty | Enables Midtrans |
| `XENDIT_API_KEY` / `XENDIT_CALLBACK_TOKEN` | empty | Enables Xendit |
| `PAYMENT_WEBHOOK_SECRET` | empty | Enables the generic HMAC provider |

If `ENCRYPTION_KEY` is unset, a key is derived from `JWT_SECRET`. For production, set both independently and keep them stable — changing them invalidates tokens/ciphertexts.

## 4. Migrations and first boot

```powershell
cd backend
go run ./cmd/migrate        # applies embedded migrations, prints each version
go run ./cmd/api            # starts the API (and worker in development)
```

Or build binaries:

```powershell
go build -o bin/api.exe ./cmd/api
go build -o bin/worker.exe ./cmd/worker
./bin/api.exe
```

Health checks:

```powershell
Invoke-RestMethod http://localhost:8080/healthz
Invoke-RestMethod http://localhost:8080/readyz
```

The platform admin account is created idempotently on boot when `PLATFORM_ADMIN_EMAIL` and `PLATFORM_ADMIN_PASSWORD` are set. In development the login page shows these credentials in a clearly marked DEV ONLY card (served by `/api/v1/auth/dev-credentials`); production always returns 404 for that endpoint.

## 5. First workspace

Open `http://localhost:8080/` (dashboard build present) or use the API:

```powershell
$body = @{
  organization_name = "Acme Commerce"
  name = "Ayu Pratama"
  email = "ayu@acme.test"
  password = "StrongPassword123"
} | ConvertTo-Json

Invoke-RestMethod -Method Post -Uri http://localhost:8080/api/v1/auth/register `
  -ContentType "application/json" -Body $body
```

Registration creates:

- tenant + owner,
- 14-day Pro trial subscription,
- 2,000 trial credits,
- welcome notification.

## 6. Dashboard

Development (hot reload, proxied API):

```powershell
cd web
npm ci
$env:VITE_API_PROXY="http://localhost:8080"
npm run dev        # http://localhost:5173
```

Production build served by Go:

```powershell
cd web
npm ci
npm run build      # -> web/dist
```

Then restart the API with `SERVE_WEB=true` and `WEB_DIR=../web/dist` (defaults) and open `http://localhost:8080/`.

## 7. Chrome extension

```powershell
cd extension
npm ci
npm run build      # -> extension/dist
```

1. Open `chrome://extensions`.
2. Enable **Developer mode**.
3. Choose **Load unpacked** and select `extension/dist`.
4. Open the extension **Options**, enter the API base URL (e.g. `http://localhost:8080`), then sign in with the workspace account.
5. Open a supported product page and use the popup.

The API must be reachable from the browser. For production use HTTPS; the extension does not ship any credentials.

Icons live in `extension/icons` and are generated by `scripts/make-icons.ps1` (16/32/48/128 px).

## 8. Docker (alternative)

With Docker installed:

```powershell
Copy-Item .env.docker.example .env.docker
# edit .env.docker: JWT_SECRET, ENCRYPTION_KEY, MySQL passwords, PUBLIC_URL
docker compose --env-file .env.docker up -d --build
```

The stack runs MySQL 8.4, the API on `127.0.0.1:8080` and a separate worker container. The image is multi-stage, runs as a non-root user and exposes a container health check. Docker was not available on the development host, so this path is **NOT VERIFIED** here; the binary + systemd path in `docs/DEPLOYMENT.md` is what was exercised.

## 9. Verify the installation

```powershell
# API smoke (registers a disposable tenant, exercises 33 flows)
./scripts/smoke.ps1 -BaseUrl http://localhost:8080

# Go tests (unit + MySQL integration; test DB is recreated)
cd backend
$env:TEST_MYSQL_DSN="root@tcp(127.0.0.1:3306)/"
go test ./...

# Dashboard and extension
cd ../web && npm run lint && npm run build
cd ../extension && npm run typecheck && npm test && npm run build
```

## 10. Windows notes

- Use PowerShell 5.1+ or 7.
- MySQL client is usually `C:\laragon\bin\mysql\...\mysql.exe`; add it to `PATH` or call it by full path.
- The repository may sit under a path containing spaces; quote paths in shell commands.
- If port 8080 is already used, set `HTTP_ADDR=:8090` and use that base URL everywhere.
