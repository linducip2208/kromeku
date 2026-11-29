package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
)

// Metrics tracked by the metering subsystem.
const (
	MetricExtractions = "extractions"
	MetricProducts    = "products"
	MetricStorage     = "storage_bytes"
	MetricAPICalls    = "api_calls"
)

// MonthPeriod returns the UTC calendar month containing t.
func MonthPeriod(t time.Time) (start, end time.Time) {
	y, m, _ := t.UTC().Date()
	start = time.Date(y, m, 1, 0, 0, 0, 0, time.UTC)
	end = start.AddDate(0, 1, 0)
	return
}

// Meter performs quota and credit accounting inside an existing transaction so
// that usage is committed atomically with the work it pays for.
type Meter struct {
	s        *Service
	tx       *sql.Tx
	tenantID string
	ent      *Entitlements
}

func (s *Service) MeterTx(ctx context.Context, tx *sql.Tx, tenantID string) (*Meter, error) {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return &Meter{s: s, tx: tx, tenantID: tenantID, ent: e}, nil
}

func (m *Meter) Entitlements() *Entitlements { return m.ent }

// ConsumeCredit atomically deducts credits. It refuses to go negative and
// records a ledger entry with the resulting balance.
func (m *Meter) ConsumeCredit(n int64, reason, ref, actorID string) (int64, error) {
	if n <= 0 {
		return 0, nil
	}
	res, err := m.tx.Exec(`UPDATE credit_accounts SET balance = balance - ?, lifetime_used = lifetime_used + ?, updated_at = UTC_TIMESTAMP(3)
		WHERE tenant_id = ? AND balance >= ?`, n, n, m.tenantID, n)
	if err != nil {
		return 0, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return 0, apperr.New(402, "insufficient_credits", "Not enough scraping credits. Upgrade your plan or purchase a top-up.")
	}
	var balance int64
	if err := m.tx.QueryRow(`SELECT balance FROM credit_accounts WHERE tenant_id = ?`, m.tenantID).Scan(&balance); err != nil {
		return 0, err
	}
	if err := m.logLedger(n, balance, reason, ref, actorID); err != nil {
		return 0, err
	}
	return balance, nil
}

// GrantCredits adds credits (plan renewal, trial grant or admin top-up).
func (m *Meter) GrantCredits(n int64, reason, ref, actorID string) (int64, error) {
	if n == 0 {
		return 0, nil
	}
	if _, err := m.tx.Exec(`INSERT INTO credit_accounts (tenant_id, balance, lifetime_granted, lifetime_used, updated_at)
		VALUES (?, ?, ?, 0, UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE balance = balance + VALUES(balance), lifetime_granted = lifetime_granted + VALUES(lifetime_granted), updated_at = UTC_TIMESTAMP(3)`,
		m.tenantID, n, max64(n, 0)); err != nil {
		return 0, err
	}
	var balance int64
	if err := m.tx.QueryRow(`SELECT balance FROM credit_accounts WHERE tenant_id = ?`, m.tenantID).Scan(&balance); err != nil {
		return 0, err
	}
	if err := m.logLedger(n, balance, reason, ref, actorID); err != nil {
		return 0, err
	}
	return balance, nil
}

func (m *Meter) logLedger(delta, balance int64, reason, ref, actorID string) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	_, err := m.tx.Exec(`INSERT INTO credit_ledger (id, tenant_id, delta, balance_after, reason, reference, actor_id, created_at)
		VALUES (?, ?, ?, ?, ?, NULLIF(?,''), ?, UTC_TIMESTAMP(3))`,
		ids.New(), m.tenantID, delta, balance, reason, ref, actor)
	return err
}

// ConsumeMetric increments a period counter only if the plan limit allows it.
// The limit is derived server-side from entitlements, never from the request.
func (m *Meter) ConsumeMetric(metric string, n int64) error {
	if n <= 0 {
		return nil
	}
	var limit int64
	switch metric {
	case MetricExtractions:
		limit = int64(m.ent.MaxJobsPerMonth)
	case MetricProducts:
		limit = int64(m.ent.MaxProducts)
	case MetricStorage:
		limit = int64(m.ent.StorageMB) * 1024 * 1024
	case MetricAPICalls:
		limit = int64(m.ent.APIRateLimit) * 86400
	default:
		return fmt.Errorf("unknown metric %q", metric)
	}
	start, end := MonthPeriod(m.s.clock())
	if limit <= 0 {
		limit = 1 << 40 // unlimited
	}
	_, err := m.tx.Exec(`INSERT INTO usage_counters (id, tenant_id, metric, period_start, period_end, used, limit_value, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE used = used + VALUES(used), limit_value = VALUES(limit_value), updated_at = UTC_TIMESTAMP(3)`,
		ids.New(), m.tenantID, metric, start.Format("2006-01-02"), end.Format("2006-01-02"), n, limit)
	if err != nil {
		return err
	}
	var used int64
	if err := m.tx.QueryRow(`SELECT used FROM usage_counters WHERE tenant_id=? AND metric=? AND period_start=?`,
		m.tenantID, metric, start.Format("2006-01-02")).Scan(&used); err != nil {
		return err
	}
	if used > limit {
		return quotaError(metric, used, limit)
	}
	if _, err := m.tx.Exec(`INSERT INTO usage_events (id, tenant_id, metric, quantity, reference, source, created_at)
		VALUES (?, ?, ?, ?, NULL, 'server', UTC_TIMESTAMP(3))`, ids.New(), m.tenantID, metric, n); err != nil {
		return err
	}
	return nil
}

func quotaError(metric string, used, limit int64) error {
	msg := "Plan quota exceeded for " + metric
	if metric == MetricExtractions {
		msg = "Monthly extraction quota exceeded. Upgrade your plan to continue."
	}
	if metric == MetricProducts {
		msg = "Product storage quota exceeded. Upgrade your plan or archive products."
	}
	if metric == MetricStorage {
		msg = "Storage quota exceeded. Image mirroring is paused."
	}
	return apperr.WithDetails(apperr.New(402, "quota_exceeded", msg), map[string]any{"metric": metric, "used": used, "limit": limit})
}

// EnsureProductCapacity counts live products directly (never a client counter).
func (s *Service) EnsureProductCapacity(ctx context.Context, tenantID string, add int) error {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE tenant_id=? AND deleted_at IS NULL`, tenantID).Scan(&count); err != nil {
		return err
	}
	if count+add > e.MaxProducts {
		return apperr.WithDetails(apperr.New(402, "quota_exceeded",
			fmt.Sprintf("Product limit reached (%d of %d). Upgrade your plan.", count, e.MaxProducts)),
			map[string]any{"metric": "products", "used": count, "limit": e.MaxProducts})
	}
	return nil
}

// EnsureSourceCapacity enforces the source connector limit.
func (s *Service) EnsureSourceCapacity(ctx context.Context, tenantID string) error {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources WHERE tenant_id=?`, tenantID).Scan(&count); err != nil {
		return err
	}
	if count >= e.MaxSources {
		return apperr.WithDetails(apperr.New(402, "quota_exceeded",
			fmt.Sprintf("Source limit reached (%d). Upgrade your plan.", e.MaxSources)),
			map[string]any{"metric": "sources", "used": count, "limit": e.MaxSources})
	}
	return nil
}

// EnsureWooStoreCapacity enforces the WooCommerce store limit.
func (s *Service) EnsureWooStoreCapacity(ctx context.Context, tenantID string) error {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM woocommerce_stores WHERE tenant_id=?`, tenantID).Scan(&count); err != nil {
		return err
	}
	if count >= e.MaxWooStores {
		return apperr.WithDetails(apperr.New(402, "quota_exceeded",
			fmt.Sprintf("WooCommerce store limit reached (%d). Upgrade your plan.", e.MaxWooStores)),
			map[string]any{"metric": "woocommerce_stores", "used": count, "limit": e.MaxWooStores})
	}
	return nil
}

// EnsureSeatCapacity counts active users plus outstanding invitations.
func (s *Service) EnsureSeatCapacity(ctx context.Context, tenantID string) error {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return err
	}
	var used int
	if err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM users WHERE tenant_id=? AND status='active') +
		(SELECT COUNT(*) FROM tenant_invitations WHERE tenant_id=? AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > UTC_TIMESTAMP(3))`,
		tenantID, tenantID).Scan(&used); err != nil {
		return err
	}
	if used >= e.MaxSeats {
		return apperr.WithDetails(apperr.New(402, "quota_exceeded",
			fmt.Sprintf("Seat limit reached (%d). Upgrade your plan to invite more users.", e.MaxSeats)),
			map[string]any{"metric": "seats", "used": used, "limit": e.MaxSeats})
	}
	return nil
}

// CreditBalance returns the current balance (0 when no account exists).
func (s *Service) CreditBalance(ctx context.Context, tenantID string) (int64, error) {
	var bal int64
	err := s.db.QueryRowContext(ctx, `SELECT balance FROM credit_accounts WHERE tenant_id=?`, tenantID).Scan(&bal)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return bal, err
}

// UsageSummary returns current-period counters merged with entitlements.
func (s *Service) UsageSummary(ctx context.Context, tenantID string) (map[string]any, error) {
	e, err := s.ForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	start, _ := MonthPeriod(s.clock())
	rows, err := s.db.QueryContext(ctx, `SELECT metric, used, limit_value FROM usage_counters WHERE tenant_id=? AND period_start=?`, tenantID, start.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	metrics := map[string]map[string]int64{}
	for rows.Next() {
		var m string
		var used, limit int64
		if err := rows.Scan(&m, &used, &limit); err != nil {
			return nil, err
		}
		metrics[m] = map[string]int64{"used": used, "limit": limit}
	}
	var productCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE tenant_id=? AND deleted_at IS NULL`, tenantID).Scan(&productCount); err != nil {
		return nil, err
	}
	balance, err := s.CreditBalance(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var storageBytes int64
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(used),0) FROM usage_counters WHERE tenant_id=? AND metric=? AND period_start=?`,
		tenantID, MetricStorage, start.Format("2006-01-02")).Scan(&storageBytes)
	var creditsUsed, creditsGranted int64
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN delta<0 THEN -delta ELSE 0 END),0),
		COALESCE(SUM(CASE WHEN delta>0 THEN delta ELSE 0 END),0)
		FROM credit_ledger WHERE tenant_id=? AND created_at>=?`, tenantID, start).Scan(&creditsUsed, &creditsGranted)
	return map[string]any{
		"period_start":           start.Format("2006-01-02"),
		"period_end":             start.AddDate(0, 1, 0).Format("2006-01-02"),
		"plan":                   e,
		"credits_balance":        balance,
		"credits_used_period":    creditsUsed,
		"credits_granted_period": creditsGranted,
		"products":               map[string]any{"used": productCount, "limit": e.MaxProducts},
		"metrics":                metrics,
		"storage_bytes":          storageBytes,
		"storage_limit":          int64(e.StorageMB) * 1024 * 1024,
	}, nil
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
