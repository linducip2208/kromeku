// Package billing implements plans, entitlements, subscriptions, invoices,
// verified payments, usage metering and credit accounting.
package billing

import (
	"context"
	"database/sql"
	"log/slog"
	"sync"
	"time"

	"universalscraper/internal/config"
	"universalscraper/internal/mail"
	"universalscraper/internal/payments"
)

type Service struct {
	db        *sql.DB
	log       *slog.Logger
	cfg       *config.Config
	providers map[string]payments.Provider
	mailer    mail.Sender
	cache     sync.Map // tenantID -> cacheEntry
	now       func() time.Time
}

// SetMailer enables transactional billing email. A nil sender disables it,
// which is the default when SMTP is not configured.
func (s *Service) SetMailer(m mail.Sender) { s.mailer = m }

type cacheEntry struct {
	e  *Entitlements
	at time.Time
}

func NewService(db *sql.DB, log *slog.Logger, cfg *config.Config) *Service {
	return &Service{
		db:        db,
		log:       log,
		cfg:       cfg,
		providers: payments.BuildProviders(cfg.PaymentProviders),
		now:       time.Now,
	}
}

func (s *Service) providersList() []payments.Provider {
	out := make([]payments.Provider, 0, len(s.providers))
	for _, p := range s.providers {
		out = append(out, p)
	}
	return out
}

func (s *Service) Provider(name string) (payments.Provider, bool) {
	p, ok := s.providers[name]
	return p, ok
}

// Invalidate drops the cached entitlements for a tenant after any plan change.
func (s *Service) Invalidate(tenantID string) { s.cache.Delete(tenantID) }

func (s *Service) clock() time.Time { return s.now().UTC() }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// CreditEntry is one line of the credit ledger.
type CreditEntry struct {
	ID           string    `json:"id"`
	Delta        int64     `json:"delta"`
	BalanceAfter int64     `json:"balance_after"`
	Reason       string    `json:"reason"`
	Reference    string    `json:"reference,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

func (s *Service) CreditHistory(ctx context.Context, tenantID string, limit int) ([]CreditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, delta, balance_after, reason, COALESCE(reference,''), created_at
		FROM credit_ledger WHERE tenant_id=? ORDER BY created_at DESC, id DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CreditEntry{}
	for rows.Next() {
		var e CreditEntry
		if err := rows.Scan(&e.ID, &e.Delta, &e.BalanceAfter, &e.Reason, &e.Reference, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
