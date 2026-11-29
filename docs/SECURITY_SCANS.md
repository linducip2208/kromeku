# Security Scans

**Date:** 29 November 2026  
**Scope:** `backend/` Go module, built binaries, dependency graph, dashboard and extension bundles.

## 1. Summary

| Scan | Command | Result |
|---|---|---|
| Static analysis (gosec) | `go run github.com/securego/gosec/v2/cmd/gosec@latest ./...` | **0 open issues** after triage; 22 justified `#nosec` annotations |
| Vulnerability scan | `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` | 0 vulnerabilities affecting called code |
| Race detector | `go test -race ./internal/... -count=1` | **pass**, 0 data races (LLVM-MinGW clang 23.1.6) |
| Go vet | `go vet ./...` | clean |
| gofmt | `gofmt -l .` | clean |
| npm audit (production deps) | `npm audit --omit=dev` | 0 (web, extension) |
| Secret scanning | repository search for keys/tokens | no committed secrets; `.env` files ignored |
| SMTP end-to-end | `go test ./internal/mail` | fake SMTP server accepts the message; headers/body correct; CRLF injection rejected |
| Legal config | `web/scripts/legal-config-check.mjs` | entity, contact and retention from env render on `/terms` and `/privacy` |
| PWA manifest MIME | `GET /manifest.webmanifest` | **fixed**: served as `text/plain`; now `application/manifest+json` |
| Download endpoint auth | manual matrix | no session 401, dashboard user 200, API key 403, extension token 403 |
| Shared rate limiter | `go test ./internal/integration -run TestSharedRateLimiter` | two limiter instances share the counter; 12 concurrent calls allow exactly the limit |
| Backup/restore drill | `scripts/backup-restore-drill.ps1` | pass (see `docs/BACKUP_RESTORE.md`) |

## 2. gosec triage

Initial run: **58 issues** (8 HIGH, 19 MEDIUM, 31 LOW). Every finding was reviewed; nothing was suppressed without a reason.

| Rule | Count | Decision |
|---|---:|---|
| G104 unhandled errors | 31 | Fixed where meaningful (`rows.Close()` → `_ = rows.Close()`, file close). Remaining closes on read-only rows are explicitly ignored. |
| G202 SQL string concatenation | 15 | **False positive pattern**: every case builds `?,?,?` placeholders, `col = ?` assignments, or a whitelisted `ORDER BY`. All values are bound parameters. Annotated with the invariant. |
| G701 SQL injection (taint) | 2 | Same placeholder construction; annotated. |
| G115 integer overflow | 2 | **Real**: TOTP counter could wrap for pre-1970 timestamps; fetcher port was cast to `uint16` without bounds. Both now validate before conversion. |
| G404 weak RNG | 2 | **Not security-relevant**: retry/poll jitter only. Annotated. |
| G703 path traversal | 1 | **Hardened**: static file handler now cleans the path and checks containment under `WEB_DIR`; previously it only rejected `..`. |
| G705 XSS | 2 | **False positive**: idempotency replay writes stored JSON with `application/json`; invoice writes a PDF with `application/pdf` + `nosniff`. Annotated. |
| G304 file inclusion | 2 | Storage paths are built from sanitized tenant/kind/name under `STORAGE_DIR` and validated by `resolve()`. Annotated. |
| G302 file permissions | 1 | Storage files changed from `0640` to `0600`; directories remain `0750`. |
| G505 weak crypto | 1 | SHA-1 is required by RFC 6238 TOTP (authenticator interoperability). Annotated with the RFC reference. |
| G118 goroutine context | 1 | **Fixed**: background image mirroring now derives a detached, time-bounded context from the request instead of `context.Background()`. |

### Regression caught by the fixes

Adding a negative-timestamp guard made `VerifyTOTP` abort the whole window check when the *previous* window fell before 1970. The test `TestTOTPRFC6238Vector` failed; `VerifyTOTP` now skips an invalid candidate window instead of returning false. This is why the suite is run after each hardening change.

## 3. Race detector

Previously blocked on Windows (no C compiler). LLVM-MinGW (clang 23.1.6) was installed and the detector now runs locally:

```text
ok  universalscraper/internal/catalog      1.818s
ok  universalscraper/internal/connectors   2.040s
ok  universalscraper/internal/extract      1.992s
ok  universalscraper/internal/integration  222.041s
ok  universalscraper/internal/mail         1.742s
ok  universalscraper/internal/payments     1.907s
ok  universalscraper/internal/security     21.263s
```

Coverage includes concurrent queue claims, session refresh/revocation, rate limiter access, worker loops and TOTP verification. CI runs the same command on Linux.

## 4. Residual risks not covered by scanners

- Business-logic authorization still needs the automated cross-tenant tests (present) and human review for new endpoints.
- No independent penetration test.
- The extension requests broad host permissions; Chrome Web Store review is the external control.
- Dependency scans only cover known CVEs; zero-days are out of scope.
