package woocommerce

import (
	"context"
	"database/sql"
	"fmt"

	"universalscraper/internal/apperr"
)

// acquirePublishLock serializes publish/unpublish for one product/store pair
// across every API and worker process that shares the database. MySQL advisory
// locks are connection-scoped, so the connection is pinned until release.
func (s *Service) acquirePublishLock(ctx context.Context, storeID, productID string) (func(), error) {
	name := fmt.Sprintf("woo:%s:%s", storeID, productID)
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, 0)`, name).Scan(&got); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if !got.Valid || got.Int64 != 1 {
		_ = conn.Close()
		return nil, apperr.New(409, "publish_locked", "This product is already being published to this store")
	}
	release := func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT RELEASE_LOCK(?)`, name)
		_ = conn.Close()
	}
	return release, nil
}
