# Backup and Restore Runbook

**Last drill:** 29 November 2026, MySQL 8.4.3 on Windows, application database `universal_scraper`, 49 tenants / 79 products / 313 audit rows, 12 migrations.

## 1. What must be backed up

| Asset | Why | Method |
|---|---|---|
| MySQL database | tenants, users, catalog, orders, invoices, audit trail, migrations | `mysqldump --single-transaction` |
| Storage directory (`STORAGE_DIR`) | imported files, exported reports, mirrored product images | filesystem archive |
| Secrets | `JWT_SECRET`, `ENCRYPTION_KEY`, SMTP/payment credentials | secret manager, **separately** from the database backup |
| Configuration | env files, Nginx/systemd units | configuration repository |

`ENCRYPTION_KEY` is not in the database. Without it, encrypted TOTP secrets and POS credentials in a restored database cannot be decrypted. Store it in a password manager or KMS, never in the same bucket as the dump.

## 2. Backup

### Automated (systemd timer)

`deploy/backup/` contains a production backup script and timer:

| File | Purpose |
|---|---|
| `universal-scraper-backup.sh` | dump MySQL, archive storage, optional `age` encryption, checksums, retention, `flock` guard |
| `universal-scraper-backup.service` / `.timer` | nightly run at 02:30 UTC with a 15-minute randomized delay, `Persistent=true` |
| `backup.env.example` | configuration template |
| `mysql-backup.cnf` example (see below) | least-privilege MySQL credentials, `0600` |

Install:

```bash
install -m 0755 deploy/backup/universal-scraper-backup.sh /usr/local/bin/
install -m 0644 deploy/backup/universal-scraper-backup.service /etc/systemd/system/
install -m 0644 deploy/backup/universal-scraper-backup.timer /etc/systemd/system/
install -m 0600 deploy/backup/backup.env.example /etc/universal-scraper/backup.env
systemctl daemon-reload
systemctl enable --now universal-scraper-backup.timer
systemctl start universal-scraper-backup.service   # first run, check the output
```

`/etc/universal-scraper/mysql-backup.cnf`:

```ini
[client]
user=backup_user
password=CHANGE_ME
host=127.0.0.1
```

```sql
CREATE USER 'backup_user'@'127.0.0.1' IDENTIFIED BY 'CHANGE_ME';
GRANT SELECT, SHOW VIEW, TRIGGER, LOCK TABLES, RELOAD, PROCESS ON universal_scraper.* TO 'backup_user'@'127.0.0.1';
```

The script was syntax-checked (`bash -n`) but **not executed on this Windows host**; the PowerShell drill below is what was executed end to end.

### Manual

```bash
STAMP=$(date +%Y%m%d-%H%M%S)

# Database (consistent snapshot, no table locks for InnoDB)
mysqldump -h 127.0.0.1 -u backup_user -p \
  --single-transaction --routines --triggers --skip-comments \
  universal_scraper | gzip > /backup/db-$STAMP.sql.gz

# Storage
tar -C /var/lib/universal-scraper -czf /backup/storage-$STAMP.tar.gz storage

# Encrypt before leaving the host (example with age)
age -r "$BACKUP_PUBLIC_KEY" /backup/db-$STAMP.sql.gz > /backup/db-$STAMP.sql.gz.age
```

Rules:

- Use a dedicated MySQL user with `SELECT`, `SHOW VIEW`, `TRIGGER`, `LOCK TABLES` (or `RELOAD`) only.
- Keep **7 daily, 4 weekly, 6 monthly** copies; adjust to the retention policy you publish.
- Copy off-site (object storage in a different region) and verify the upload.
- Alert if the newest backup is older than 26 hours.
- Test-restore monthly; quarterly is the absolute minimum.

## 3. Restore procedure

**Never restore directly over the live database.** Restore into a scratch schema first and compare.

```bash
# 1. Decrypt
age -d -i key.txt db-20261129-093531.sql.gz.age | gunzip > restore.sql

# 2. Scratch schema
mysql -u root -e "DROP DATABASE IF EXISTS universal_scraper_restore_drill;
                  CREATE DATABASE universal_scraper_restore_drill CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"

# 3. Load
mysql -u root universal_scraper_restore_drill < restore.sql

# 4. Compare row counts and migration checksums (see script below)
# 5. Only after verification, point the application at the restored schema or swap databases.
```

After a real restore:

1. Confirm `schema_migrations` matches the application binary version.
2. Restore the storage archive to the configured `STORAGE_DIR` and fix ownership.
3. Provide the **same** `ENCRYPTION_KEY`; otherwise TOTP and POS credentials are unreadable.
4. Start the API, check `/healthz`, sign in, open a product, an invoice and the audit log.
5. Rotate `JWT_SECRET` if the restore was caused by a suspected compromise (this signs everyone out).

## 4. Automated drill (executed)

`scripts/backup-restore-drill.ps1` dumps the database, restores it into `<database>_restore_drill`, compares eleven table counts plus migration checksums, then drops the scratch schema. It refuses unsafe names and never writes to the source schema.

```powershell
./scripts/backup-restore-drill.ps1 -Database universal_scraper
```

Result on 29 November 2026:

```text
1/5 dump universal_scraper -> ...\usc-backup-drill-20261129-100500.sql
    dump size: 445,520 bytes
2/5 recreate scratch schema universal_scraper_restore_drill
3/5 restore into universal_scraper_restore_drill
4/5 compare
    tenants              49
    users                48
    products             79
    product_images       78
    orders               19
    order_items          19
    invoices             9
    payments             9
    jobs                 42
    audit_logs           313
    schema_migrations    12
    migration checksums identical: 12  25069180747  24910152161
5/5 clean up
RESTORE DRILL PASSED
```

## 5. Not verified

- Off-site/object-storage transfer and encryption were **not** executed (no bucket or key was available).
- Storage archive restore was **not** drilled; only MySQL was.
- Restore on the production VPS was **not** performed. Production readiness for restore is therefore "procedure verified on a copy", not "production drill completed".
