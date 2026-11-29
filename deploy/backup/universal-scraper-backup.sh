#!/usr/bin/env bash
# Universal Scraper nightly backup: MySQL + storage, optional age encryption,
# checksums and retention. Run from systemd (see the .service/.timer) or cron.
#
# Required environment (use /etc/universal-scraper/backup.env):
#   MYSQL_DEFAULTS   path to a 0600 option file with [client] user/password
#   DB_NAME          database name (default universal_scraper)
#   STORAGE_DIR      storage directory (default /var/lib/universal-scraper/storage)
#   BACKUP_DIR       destination (default /var/backups/universal-scraper)
# Optional:
#   BACKUP_RECIPIENT age public key; when set, archives are encrypted and the
#                    plaintext files are removed
#   RETENTION_DAYS   default 30
set -euo pipefail

DB_NAME="${DB_NAME:-universal_scraper}"
STORAGE_DIR="${STORAGE_DIR:-/var/lib/universal-scraper/storage}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/universal-scraper}"
RETENTION_DAYS="${RETENTION_DAYS:-30}"
MYSQL_DEFAULTS="${MYSQL_DEFAULTS:-/etc/universal-scraper/mysql-backup.cnf}"
BACKUP_RECIPIENT="${BACKUP_RECIPIENT:-}"

if [[ ! -r "$MYSQL_DEFAULTS" ]]; then
  echo "missing MySQL option file: $MYSQL_DEFAULTS" >&2
  exit 1
fi
if [[ ! -d "$STORAGE_DIR" ]]; then
  echo "missing storage directory: $STORAGE_DIR" >&2
  exit 1
fi

umask 077
mkdir -p "$BACKUP_DIR"

# Never run two backups at once.
exec 9>"$BACKUP_DIR/.backup.lock"
if ! flock -n 9; then
  echo "another backup is already running" >&2
  exit 0
fi

STAMP="$(date -u +%Y%m%d-%H%M%S)"
DB_FILE="$BACKUP_DIR/db-$STAMP.sql.gz"
STORAGE_FILE="$BACKUP_DIR/storage-$STAMP.tar.gz"

echo "[$(date -u +%FT%TZ)] dumping $DB_NAME"
mysqldump --defaults-extra-file="$MYSQL_DEFAULTS" \
  --single-transaction --routines --triggers --skip-comments \
  "$DB_NAME" | gzip -9 > "$DB_FILE"

echo "[$(date -u +%FT%TZ)] archiving $STORAGE_DIR"
tar -C "$(dirname "$STORAGE_DIR")" -czf "$STORAGE_FILE" "$(basename "$STORAGE_DIR")"

if [[ -n "$BACKUP_RECIPIENT" ]]; then
  if ! command -v age >/dev/null 2>&1; then
    echo "BACKUP_RECIPIENT is set but age is not installed" >&2
    exit 1
  fi
  echo "[$(date -u +%FT%TZ)] encrypting archives"
  age -r "$BACKUP_RECIPIENT" -o "$DB_FILE.age" "$DB_FILE"
  age -r "$BACKUP_RECIPIENT" -o "$STORAGE_FILE.age" "$STORAGE_FILE"
  rm -f "$DB_FILE" "$STORAGE_FILE"
  DB_FILE="$DB_FILE.age"
  STORAGE_FILE="$STORAGE_FILE.age"
fi

sha256sum "$DB_FILE" "$STORAGE_FILE" > "$BACKUP_DIR/checksums-$STAMP.txt"
echo "[$(date -u +%FT%TZ)] wrote $(basename "$DB_FILE") and $(basename "$STORAGE_FILE")"

find "$BACKUP_DIR" -maxdepth 1 -type f \
  \( -name 'db-*.gz' -o -name 'db-*.gz.age' -o -name 'storage-*.tar.gz' -o -name 'storage-*.tar.gz.age' -o -name 'checksums-*.txt' \) \
  -mtime "+$RETENTION_DAYS" -delete

echo "[$(date -u +%FT%TZ)] done"
