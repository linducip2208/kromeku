# MySQL backup/restore drill.
#
# Dumps the application database to a temporary file, restores it into a
# throwaway schema, compares row counts and migration checksums, then removes
# the throwaway schema. It never writes to the source database.
#
#   .\scripts\backup-restore-drill.ps1 -Database universal_scraper
#
param(
    [string]$Database = "universal_scraper",
    [string]$User = "root",
    [string]$HostName = "127.0.0.1"
)

$ErrorActionPreference = "Stop"

if ($Database -notmatch '^[a-zA-Z0-9_]+$') { throw "Unsafe database name: $Database" }
$scratch = "${Database}_restore_drill"
if ($scratch -notmatch '_restore_drill$') { throw "Refusing to use a scratch database without the _restore_drill suffix" }

$mysql = (Get-Command mysql -ErrorAction SilentlyContinue).Source
$mysqldump = (Get-Command mysqldump -ErrorAction SilentlyContinue).Source
if (-not $mysql -or -not $mysqldump) { throw "mysql and mysqldump must be on PATH" }

$stamp = Get-Date -Format "yyyyMMdd-HHmmss"
$dump = Join-Path $env:TEMP "usc-backup-drill-$stamp.sql"

Write-Host "1/5 dump $Database -> $dump"
& $mysqldump -h $HostName -u $User --single-transaction --routines --triggers --skip-comments $Database |
    Set-Content -Path $dump -Encoding UTF8
if ($LASTEXITCODE -ne 0) { throw "mysqldump failed" }
$size = (Get-Item $dump).Length
Write-Host ("    dump size: {0:N0} bytes" -f $size)

Write-Host "2/5 recreate scratch schema $scratch"
& $mysql -h $HostName -u $User -e "DROP DATABASE IF EXISTS $scratch; CREATE DATABASE $scratch CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
if ($LASTEXITCODE -ne 0) { throw "could not create scratch schema" }

Write-Host "3/5 restore into $scratch"
Get-Content $dump -Raw | & $mysql -h $HostName -u $User $scratch
if ($LASTEXITCODE -ne 0) { throw "restore failed" }

Write-Host "4/5 compare"
$tables = @("tenants", "users", "products", "product_images", "orders", "order_items",
    "invoices", "payments", "jobs", "audit_logs", "schema_migrations")
$selects = ($tables | ForEach-Object { "(SELECT COUNT(*) FROM $_)" }) -join ", "
$source = (& $mysql -h $HostName -u $User -N -B -e "SELECT $selects FROM DUAL;" $Database) -join ""
$restored = (& $mysql -h $HostName -u $User -N -B -e "SELECT $selects FROM DUAL;" $scratch) -join ""
$srcChecksum = (& $mysql -h $HostName -u $User -N -B -e "SELECT COUNT(*), COALESCE(SUM(CRC32(version)),0), COALESCE(SUM(CRC32(checksum)),0) FROM schema_migrations;" $Database) -join "|"
$dstChecksum = (& $mysql -h $HostName -u $User -N -B -e "SELECT COUNT(*), COALESCE(SUM(CRC32(version)),0), COALESCE(SUM(CRC32(checksum)),0) FROM schema_migrations;" $scratch) -join "|"

$ok = $true
if ($source -ne $restored) {
    Write-Host "    MISMATCH row counts"
    Write-Host "      source:   $source"
    Write-Host "      restored: $restored"
    $ok = $false
} else {
    for ($i = 0; $i -lt $tables.Count; $i++) {
        $count = $source.Split("`t")[$i]
        Write-Host ("    {0,-20} {1}" -f $tables[$i], $count)
    }
}
if ($srcChecksum -ne $dstChecksum) {
    Write-Host "    MISMATCH migration checksums: $srcChecksum vs $dstChecksum"
    $ok = $false
} else {
    Write-Host "    migration checksums identical: $srcChecksum"
}

Write-Host "5/5 clean up"
& $mysql -h $HostName -u $User -e "DROP DATABASE IF EXISTS $scratch;"
Remove-Item $dump -Force

if (-not $ok) { throw "restore drill FAILED" }
Write-Host "RESTORE DRILL PASSED"
