// Package watchlist tracks catalog products for scheduled re-scraping and
// notifies the tenant when price or stock changes.
package watchlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
	"universalscraper/internal/products"
)

type Watch struct {
	ProductID      string     `json:"product_id"`
	ProductTitle   string     `json:"product_title,omitempty"`
	ProductURL     string     `json:"product_url,omitempty"`
	IntervalHours  int        `json:"interval_hours"`
	Enabled        bool       `json:"enabled"`
	LastCheckedAt  *time.Time `json:"last_checked_at,omitempty"`
	LastPrice      *float64   `json:"last_price,omitempty"`
	LastStock      *int       `json:"last_stock,omitempty"`
	LastNotifiedAt *time.Time `json:"last_notified_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

type DueWatch struct {
	TenantID  string
	ProductID string
	URL       string
	SourceID  string
}

type Service struct{ db *sql.DB }

func NewService(db *sql.DB) *Service { return &Service{db: db} }

func scanWatch(row interface{ Scan(...any) error }) (*Watch, error) {
	var w Watch
	var checked, notified sql.NullTime
	var price sql.NullFloat64
	var stock sql.NullInt64
	if err := row.Scan(&w.ProductID, &w.ProductTitle, &w.ProductURL, &w.IntervalHours, &w.Enabled,
		&checked, &price, &stock, &notified, &w.CreatedAt); err != nil {
		return nil, err
	}
	if checked.Valid {
		t := checked.Time
		w.LastCheckedAt = &t
	}
	if notified.Valid {
		t := notified.Time
		w.LastNotifiedAt = &t
	}
	if price.Valid {
		w.LastPrice = &price.Float64
	}
	if stock.Valid {
		v := int(stock.Int64)
		w.LastStock = &v
	}
	return &w, nil
}

const watchSelect = `SELECT w.product_id, COALESCE(p.title,''), COALESCE(p.source_url,''), w.interval_hours, w.enabled,
	w.last_checked_at, w.last_price, w.last_stock, w.last_notified_at, w.created_at
	FROM product_watches w JOIN products p ON p.id = w.product_id AND p.tenant_id = w.tenant_id`

func (s *Service) Get(ctx context.Context, tenantID, productID string) (*Watch, error) {
	w, err := scanWatch(s.db.QueryRowContext(ctx, watchSelect+` WHERE w.tenant_id=? AND w.product_id=?`, tenantID, productID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return w, err
}

func (s *Service) List(ctx context.Context, tenantID string) ([]Watch, error) {
	rows, err := s.db.QueryContext(ctx, watchSelect+` WHERE w.tenant_id=? AND p.deleted_at IS NULL
		ORDER BY w.updated_at DESC LIMIT 500`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Watch{}
	for rows.Next() {
		w, err := scanWatch(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

func (s *Service) Set(ctx context.Context, tenantID, productID string, intervalHours int, enabled bool) (*Watch, error) {
	if intervalHours < 1 || intervalHours > 720 {
		return nil, apperr.InvalidField("interval_hours", "must be between 1 and 720")
	}
	var price sql.NullFloat64
	var stock sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT price, stock FROM products WHERE tenant_id=? AND id=? AND deleted_at IS NULL`,
		tenantID, productID).Scan(&price, &stock)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("product")
	}
	if err != nil {
		return nil, err
	}
	var priceArg, stockArg any
	if price.Valid {
		priceArg = price.Float64
	}
	if stock.Valid {
		stockArg = stock.Int64
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO product_watches
		(id, tenant_id, product_id, interval_hours, enabled, last_price, last_stock, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE interval_hours=VALUES(interval_hours), enabled=VALUES(enabled),
		last_price=VALUES(last_price), last_stock=VALUES(last_stock),
		updated_at=UTC_TIMESTAMP(3)`,
		ids.New(), tenantID, productID, intervalHours, enabled, priceArg, stockArg)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, tenantID, productID)
}

func (s *Service) Delete(ctx context.Context, tenantID, productID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM product_watches WHERE tenant_id=? AND product_id=?`, tenantID, productID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("watch")
	}
	return nil
}

// Due returns enabled watches whose interval has elapsed across all tenants.
func (s *Service) Due(ctx context.Context, limit int) ([]DueWatch, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.QueryContext(ctx, `SELECT w.tenant_id, w.product_id, p.source_url, COALESCE(p.source_id,'')
		FROM product_watches w JOIN products p ON p.id = w.product_id AND p.tenant_id = w.tenant_id
		WHERE w.enabled=1 AND p.deleted_at IS NULL
		AND (w.last_checked_at IS NULL OR TIMESTAMPDIFF(HOUR, w.last_checked_at, UTC_TIMESTAMP(3)) >= w.interval_hours)
		ORDER BY COALESCE(w.last_checked_at, w.created_at) ASC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DueWatch{}
	for rows.Next() {
		var d DueWatch
		if err := rows.Scan(&d.TenantID, &d.ProductID, &d.URL, &d.SourceID); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Service) MarkQueued(ctx context.Context, tenantID, productID string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE product_watches SET last_checked_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3)
		WHERE tenant_id=? AND product_id=?`, tenantID, productID)
}

// NotifyChange records a notification and refreshes the watch snapshot when a
// watched product changes price or stock.
func (s *Service) NotifyChange(ctx context.Context, tenantID, productID string, change *products.UpsertResult) {
	if change == nil || (!change.PriceChanged && !change.StockChanged) {
		return
	}
	var enabled bool
	var title string
	err := s.db.QueryRowContext(ctx, `SELECT w.enabled, COALESCE(p.title,'')
		FROM product_watches w JOIN products p ON p.id=w.product_id AND p.tenant_id=w.tenant_id
		WHERE w.tenant_id=? AND w.product_id=?`, tenantID, productID).Scan(&enabled, &title)
	if err != nil || !enabled {
		return
	}
	parts := []string{}
	if change.PriceChanged {
		parts = append(parts, fmt.Sprintf("price %s -> %s", moneyPtr(change.OldPrice), moneyPtr(change.NewPrice)))
	}
	if change.StockChanged {
		parts = append(parts, fmt.Sprintf("stock %s -> %s", intPtr(change.OldStock), intPtr(change.NewStock)))
	}
	body := fmt.Sprintf("%s: %s", title, join(parts, ", "))
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'watch','Watched product changed',?,'warning',UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, body)
	var newPrice any
	if change.NewPrice != nil {
		newPrice = *change.NewPrice
	}
	var newStock any
	if change.NewStock != nil {
		newStock = *change.NewStock
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE product_watches SET last_price=?, last_stock=?,
		last_notified_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND product_id=?`,
		newPrice, newStock, tenantID, productID)
}

func moneyPtr(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.2f", *v)
}

func intPtr(v *int) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d", *v)
}

func join(parts []string, sep string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += sep
		}
		out += p
	}
	return out
}
