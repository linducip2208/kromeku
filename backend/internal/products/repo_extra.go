package products

import (
	"context"
	"database/sql"
)

// ExistsByURL reports whether the canonical URL already exists for the tenant.
func (r *Repo) ExistsByURL(ctx context.Context, tenantID, urlHash string) (bool, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE tenant_id=? AND url_hash=?`, tenantID, urlHash).Scan(&n)
	return n > 0, err
}

// CountLive returns the number of non-deleted products (used by quotas).
func (r *Repo) CountLive(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE tenant_id=? AND deleted_at IS NULL`, tenantID).Scan(&n)
	return n, err
}

var _ = sql.ErrNoRows
