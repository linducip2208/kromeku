package billing

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
)

// ChangePreview explains what a plan change costs before the customer commits.
// Credits are the sum of unused time on the current period and any billing
// credit already on the account.
type ChangePreview struct {
	CurrentPlanID    string  `json:"current_plan_id"`
	CurrentPlanName  string  `json:"current_plan_name"`
	TargetPlanID     string  `json:"target_plan_id"`
	TargetPlanName   string  `json:"target_plan_name"`
	Interval         string  `json:"interval"`
	Direction        string  `json:"direction"`
	Immediate        bool    `json:"immediate"`
	EffectiveAt      string  `json:"effective_at"`
	CurrentPeriodEnd string  `json:"current_period_end,omitempty"`
	DaysRemaining    int     `json:"days_remaining"`
	Subtotal         float64 `json:"subtotal"`
	UnusedAmount     float64 `json:"unused_amount"`
	AvailableCredit  float64 `json:"available_credit"`
	CreditApplied    float64 `json:"credit_applied"`
	Tax              float64 `json:"tax"`
	Total            float64 `json:"total"`
	Currency         string  `json:"currency"`
	Message          string  `json:"message"`
}

// BillingCreditEntry is one line of the money-credit ledger.
type BillingCreditEntry struct {
	ID           string    `json:"id"`
	Delta        float64   `json:"delta"`
	BalanceAfter float64   `json:"balance_after"`
	Currency     string    `json:"currency"`
	Reason       string    `json:"reason"`
	Reference    string    `json:"reference,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type CreditNote struct {
	ID               string     `json:"id"`
	TenantID         string     `json:"tenant_id"`
	Number           string     `json:"number"`
	InvoiceID        string     `json:"invoice_id,omitempty"`
	Amount           float64    `json:"amount"`
	Currency         string     `json:"currency"`
	Reason           string     `json:"reason"`
	Status           string     `json:"status"`
	AppliedInvoiceID string     `json:"applied_invoice_id,omitempty"`
	AppliedAt        *time.Time `json:"applied_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
}

// BillingCreditBalance returns the money credit available to the tenant.
func (s *Service) BillingCreditBalance(ctx context.Context, tenantID string) (float64, error) {
	var balance float64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(delta),0) FROM billing_credits WHERE tenant_id=?`, tenantID).Scan(&balance)
	return roundMoney(balance), err
}

func (s *Service) billingCreditBalanceTx(ctx context.Context, tx *sql.Tx, tenantID string) (float64, error) {
	var balance float64
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(delta),0) FROM billing_credits WHERE tenant_id=?`, tenantID).Scan(&balance)
	return roundMoney(balance), err
}

func (s *Service) addBillingCreditTx(ctx context.Context, tx *sql.Tx, tenantID string, delta float64, currency, reason, ref, actorID string) (float64, error) {
	if delta == 0 {
		return s.billingCreditBalanceTx(ctx, tx, tenantID)
	}
	balance, err := s.billingCreditBalanceTx(ctx, tx, tenantID)
	if err != nil {
		return 0, err
	}
	balance = roundMoney(balance + delta)
	if balance < -0.001 {
		return 0, apperr.New(http.StatusConflict, "insufficient_billing_credit", "Billing credit balance cannot go negative")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_credits
		(id, tenant_id, delta, balance_after, currency, reason, reference, actor_id, created_at)
		VALUES (?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, roundMoney(delta), balance, currency, reason, ref, actorID)
	if err != nil {
		return 0, err
	}
	return balance, nil
}

// BillingCreditHistory lists money-credit movement.
func (s *Service) BillingCreditHistory(ctx context.Context, tenantID string, limit int) ([]BillingCreditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, delta, balance_after, currency, reason, COALESCE(reference,''), created_at
		FROM billing_credits WHERE tenant_id=? ORDER BY created_at DESC, id DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BillingCreditEntry{}
	for rows.Next() {
		var e BillingCreditEntry
		if err := rows.Scan(&e.ID, &e.Delta, &e.BalanceAfter, &e.Currency, &e.Reason, &e.Reference, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Service) CreditNotes(ctx context.Context, tenantID string, limit int) ([]CreditNote, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, tenant_id, number, COALESCE(invoice_id,''), amount, currency, reason,
		status, COALESCE(applied_invoice_id,''), applied_at, created_at
		FROM credit_notes WHERE tenant_id=? ORDER BY created_at DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CreditNote{}
	for rows.Next() {
		var n CreditNote
		var applied sql.NullTime
		if err := rows.Scan(&n.ID, &n.TenantID, &n.Number, &n.InvoiceID, &n.Amount, &n.Currency, &n.Reason,
			&n.Status, &n.AppliedInvoiceID, &applied, &n.CreatedAt); err != nil {
			return nil, err
		}
		if applied.Valid {
			t := applied.Time
			n.AppliedAt = &t
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// previewFor computes the proration for a target plan without writing anything.
// currentPaid mirrors the checkout rule: free plans and trials have no unused
// paid value.
func (s *Service) previewFor(ctx context.Context, tenantID string, cur *SubscriptionView, curPlan, target *Plan, interval string) (*ChangePreview, error) {
	now := s.clock()
	p := &ChangePreview{
		TargetPlanID: target.ID, TargetPlanName: target.Name, Interval: interval,
		Currency: target.Currency, Immediate: true,
		EffectiveAt: now.Format(time.RFC3339),
	}
	if cur != nil {
		p.CurrentPlanID = cur.PlanID
		p.CurrentPlanName = cur.PlanName
		p.CurrentPeriodEnd = cur.CurrentPeriodEnd
	}
	targetAmount := target.PriceMonthly
	if interval == "yearly" {
		targetAmount = target.PriceYearly
	}
	p.Subtotal = roundMoney(targetAmount)

	currentPaid := false
	if cur != nil && curPlan != nil && curPlan.PriceMonthly > 0 {
		if periodEnds, ok := parseDate(cur.CurrentPeriodEnd); ok {
			currentPaid = (cur.Status == "active" || cur.Status == "past_due" ||
				(cur.Status == "canceled" && periodEnds.After(now))) && !now.After(periodEnds)
		}
	}

	upgrade := !currentPaid
	if currentPaid && curPlan != nil {
		upgrade = target.PriceMonthly > curPlan.PriceMonthly || cur.PlanID == "free"
	}
	if targetAmount <= 0 {
		upgrade = true
	}

	switch {
	case !currentPaid || upgrade:
		p.Direction = "upgrade"
	default:
		p.Direction = "downgrade"
	}

	if currentPaid && curPlan != nil {
		paidAmount := curPlan.PriceMonthly
		if cur.BillingInterval == "yearly" {
			paidAmount = curPlan.PriceYearly
		}
		unused, days := unusedValue(cur.CurrentPeriodStart, cur.CurrentPeriodEnd, now, paidAmount)
		p.UnusedAmount = unused
		p.DaysRemaining = days
	}
	stored, err := s.BillingCreditBalance(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	p.AvailableCredit = stored

	if !upgrade && targetAmount > 0 {
		// Downgrades keep the remaining time and take effect at period end.
		p.Immediate = false
		if cur != nil {
			if end, ok := parseDate(cur.CurrentPeriodEnd); ok {
				p.EffectiveAt = end.AddDate(0, 0, 1).Format(time.RFC3339)
				p.DaysRemaining = int(math.Ceil(end.Sub(now).Hours() / 24))
			}
		}
		p.CreditApplied = 0
		tax, total := s.taxLines(p.Subtotal)
		p.Tax, p.Total = tax, total
		p.Message = fmt.Sprintf("%s starts at the end of the current period at the full price.", target.Name)
		return p, nil
	}

	p.CreditApplied = roundMoney(math.Min(p.Subtotal, p.UnusedAmount+stored))
	if p.CreditApplied < 0 {
		p.CreditApplied = 0
	}
	net := roundMoney(p.Subtotal - p.CreditApplied)
	if net < 0 {
		net = 0
	}
	tax, total := s.taxLines(net)
	p.Tax, p.Total = tax, total
	if p.CreditApplied > 0 {
		p.Message = fmt.Sprintf("%s starts now. %s%.2f is applied from unused time and account credit.",
			target.Name, p.Currency, p.CreditApplied)
	} else {
		p.Message = fmt.Sprintf("%s starts now at the full price.", target.Name)
	}
	return p, nil
}

// unusedValue returns the value of the remaining part of a billing period.
func unusedValue(startStr, endStr string, now time.Time, paid float64) (float64, int) {
	start, ok1 := parseDate(startStr)
	end, ok2 := parseDate(endStr)
	if !ok1 || !ok2 || !end.After(start) || paid <= 0 {
		return 0, 0
	}
	totalDays := end.Sub(start).Hours() / 24
	remaining := end.Sub(now).Hours() / 24
	if remaining <= 0 {
		return 0, 0
	}
	if remaining > totalDays {
		remaining = totalDays
	}
	return roundMoney(paid * remaining / totalDays), int(math.Ceil(remaining))
}

// ChangePreview is the read-only endpoint used by the dashboard before a
// checkout. It never mutates the subscription.
func (s *Service) ChangePreview(ctx context.Context, tenantID, planID, interval string) (*ChangePreview, error) {
	interval = normalizeInterval(interval)
	plan, err := s.Plan(ctx, planID)
	if err != nil {
		return nil, err
	}
	if !plan.IsPublic {
		return nil, apperr.InvalidField("plan_id", "plan is not available")
	}
	cur, err := s.Subscription(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	var curPlan *Plan
	if cur != nil && cur.PlanID != "" {
		curPlan, _ = s.Plan(ctx, cur.PlanID)
	}
	return s.previewFor(ctx, tenantID, cur, curPlan, plan, interval)
}

func normalizeInterval(interval string) string {
	if strings.ToLower(strings.TrimSpace(interval)) == "yearly" {
		return "yearly"
	}
	return "monthly"
}

// parseDate accepts the two shapes MySQL returns for DATE columns: a plain
// "2006-01-02" string or a time.Time rendered as RFC3339 when parseTime is on.
func parseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func roundMoney(v float64) float64 { return math.Round(v*100) / 100 }

// IssueCreditNote records an admin credit note and grants the amount as billing
// credit. The next renewal invoice consumes it automatically.
func (s *Service) IssueCreditNote(ctx context.Context, tenantID string, amount float64, currency, reason, invoiceID, actorID string) (*CreditNote, error) {
	amount = roundMoney(amount)
	if amount <= 0 {
		return nil, apperr.InvalidField("amount", "amount must be greater than zero")
	}
	if len(strings.TrimSpace(reason)) < 3 {
		return nil, apperr.InvalidField("reason", "explain why the credit is issued")
	}
	if currency == "" {
		currency = "IDR"
	}
	if !s.tenantExists(ctx, tenantID) {
		return nil, apperr.NotFound("tenant")
	}
	noteID := ids.New()
	var number string
	err := s.tx(ctx, func(tx *sql.Tx) error {
		n, err := nextCreditNoteNumber(ctx, tx, s.clock())
		if err != nil {
			return err
		}
		number = n
		if _, err := tx.ExecContext(ctx, `INSERT INTO credit_notes
			(id, tenant_id, number, invoice_id, amount, currency, reason, status, created_by, created_at)
			VALUES (?,?,?,NULLIF(?,''),?,?,?,'open',NULLIF(?,''),UTC_TIMESTAMP(3))`,
			noteID, tenantID, number, invoiceID, amount, currency, truncate(reason, 255), actorID); err != nil {
			return err
		}
		if _, err := s.addBillingCreditTx(ctx, tx, tenantID, amount, currency, "credit_note", number, actorID); err != nil {
			return err
		}
		return notifyTx(ctx, tx, tenantID, "billing", "Credit note issued",
			fmt.Sprintf("Credit note %s for %s%.2f was added to your account.", number, currency, amount), "info")
	})
	if err != nil {
		return nil, err
	}
	note := &CreditNote{ID: noteID, TenantID: tenantID, Number: number, InvoiceID: invoiceID,
		Amount: amount, Currency: currency, Reason: reason, Status: "open", CreatedAt: s.clock()}
	return note, nil
}

func nextCreditNoteNumber(ctx context.Context, tx *sql.Tx, now time.Time) (string, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO platform_counters (name, value) VALUES ('credit_note', 0)
		ON DUPLICATE KEY UPDATE value=value`); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE platform_counters SET value=value+1 WHERE name='credit_note'`); err != nil {
		return "", err
	}
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT value FROM platform_counters WHERE name='credit_note'`).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("CN-%d-%06d", now.Year(), n), nil
}
