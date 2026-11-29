// Package ratelimit provides a MySQL-backed fixed-window limiter. The
// in-process limiter remains the first line of defence, but this one is shared
// across API instances so rotating between replicas does not multiply the
// allowed login attempts.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"time"
)

type Decision struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

type Limiter struct {
	db     *sql.DB
	prefix string
	limit  int
	window time.Duration
	now    func() time.Time
}

func New(db *sql.DB, prefix string, limit int, window time.Duration) *Limiter {
	if window <= 0 {
		window = time.Minute
	}
	if limit <= 0 {
		limit = 1
	}
	return &Limiter{db: db, prefix: prefix, limit: limit, window: window, now: time.Now}
}

func (l *Limiter) bucket(key string, start time.Time) string {
	sum := sha256.Sum256([]byte(l.prefix + "|" + key + "|" + start.UTC().Format(time.RFC3339Nano)))
	return hex.EncodeToString(sum[:])
}

// Allow increments the counter and reports whether the caller is still within
// the limit. The increment and read happen on one connection so LAST_INSERT_ID
// reflects this bucket even under concurrency.
func (l *Limiter) Allow(ctx context.Context, key string) (Decision, error) {
	now := l.now().UTC()
	start := now.Truncate(l.window)
	expires := start.Add(2 * l.window)
	bucket := l.bucket(key, start)

	conn, err := l.db.Conn(ctx)
	if err != nil {
		return Decision{}, err
	}
	defer conn.Close()

	res, err := conn.ExecContext(ctx, `INSERT INTO rate_limit_counters
		(bucket_key, hits, window_start, expires_at) VALUES (?, 1, ?, ?) AS new
		ON DUPLICATE KEY UPDATE hits = LAST_INSERT_ID(rate_limit_counters.hits + 1), expires_at = new.expires_at`,
		bucket, start, expires)
	if err != nil {
		return Decision{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Decision{}, err
	}

	hits := int64(1)
	if affected != 1 {
		if err := conn.QueryRowContext(ctx, `SELECT LAST_INSERT_ID()`).Scan(&hits); err != nil {
			return Decision{}, err
		}
	}
	decision := Decision{
		Allowed:    hits <= int64(l.limit),
		Remaining:  l.limit - int(hits),
		RetryAfter: time.Until(start.Add(l.window)),
	}
	if decision.Remaining < 0 {
		decision.Remaining = 0
	}
	return decision, nil
}

// Prune removes expired buckets. Safe to run from every worker instance.
func (l *Limiter) Prune(ctx context.Context) (int64, error) {
	res, err := l.db.ExecContext(ctx, `DELETE FROM rate_limit_counters WHERE expires_at < UTC_TIMESTAMP(3)`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
