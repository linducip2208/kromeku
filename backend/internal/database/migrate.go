package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
)

//go:embed migrations/*.sql
var Migrations embed.FS

// Migrate applies pending embedded migrations in lexical order. Each file is
// recorded with a checksum so edited migrations are detected, not silently
// re-applied. MySQL DDL is not transactional; statements in a file are applied
// sequentially and the version is recorded only after the whole file succeeds.
func Migrate(ctx context.Context, db *sql.DB, log *slog.Logger) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version VARCHAR(160) PRIMARY KEY,
		checksum CHAR(64) NOT NULL,
		applied_at DATETIME(3) NOT NULL,
		execution_ms INT NOT NULL DEFAULT 0
	) ENGINE=InnoDB`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(Migrations, "migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	applied := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v, c string
		if err := rows.Scan(&v, &c); err != nil {
			_ = rows.Close()
			return err
		}
		applied[v] = c
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, name := range names {
		body, err := fs.ReadFile(Migrations, "migrations/"+name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		checksum := hex.EncodeToString(sum[:])
		if prev, ok := applied[name]; ok {
			if prev != checksum {
				return fmt.Errorf("migration %s was modified after being applied (checksum mismatch)", name)
			}
			continue
		}
		statements := splitStatements(string(body))
		for _, stmt := range statements {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migration %s failed: %w\nstatement: %s", name, err, truncate(stmt, 400))
			}
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO schema_migrations (version, checksum, applied_at) VALUES (?, ?, UTC_TIMESTAMP(3))`,
			name, checksum); err != nil {
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		log.Info("migration applied", "version", name, "statements", len(statements))
	}
	return nil
}

// splitStatements removes line comments and splits on semicolons that are not
// inside single/double quotes or backticks.
func splitStatements(src string) []string {
	var out []string
	var b strings.Builder
	var quote byte
	lines := strings.Split(src, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if quote == 0 && (strings.HasPrefix(trimmed, "--") || strings.HasPrefix(trimmed, "#")) {
			continue
		}
		for i := 0; i < len(line); i++ {
			ch := line[i]
			switch {
			case quote != 0:
				b.WriteByte(ch)
				if ch == quote {
					// handle escaped quote inside string literals
					if i > 0 && line[i-1] == '\\' {
						continue
					}
					quote = 0
				}
			case ch == '\'' || ch == '"' || ch == '`':
				quote = ch
				b.WriteByte(ch)
			case ch == ';':
				if s := strings.TrimSpace(b.String()); s != "" {
					out = append(out, s)
				}
				b.Reset()
			default:
				b.WriteByte(ch)
			}
		}
		b.WriteByte('\n')
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
