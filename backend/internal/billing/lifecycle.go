package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"universalscraper/internal/ids"
)

// LifecycleResult summarises a lifecycle run.
type LifecycleResult struct {
	Evaluated        int `json:"evaluated"`
	Downgraded       int `json:"downgraded_to_free"`
	Invoices         int `json:"invoices_created"`
	PastDue          int `json:"marked_past_due"`
	Scheduled        int `json:"scheduled_changes_applied"`
	RenewalReminders int `json:"renewal_reminders"`
}

// RunLifecycle enforces trials, grace periods, cancellation and renewals. It is
// idempotent and safe to run repeatedly (guards on status and invoice periods).
func (s *Service) RunLifecycle(ctx context.Context) (*LifecycleResult, error) {
	type row struct {
		TenantID      string
		PlanID        string
		Status        string
		Interval      string
		PeriodEnd     sql.NullString
		TrialEnds     sql.NullTime
		GraceEnds     sql.NullTime
		CancelAtEnd   bool
		ScheduledPlan sql.NullString
	}
	rows, err := s.db.QueryContext(ctx, `SELECT tenant_id, plan_id, status, billing_interval, CAST(current_period_end AS CHAR),
		trial_ends_at, grace_ends_at, cancel_at_period_end, scheduled_plan_id
		FROM subscriptions WHERE status IN ('trialing','active','past_due','canceled')`)
	if err != nil {
		return nil, err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.TenantID, &r.PlanID, &r.Status, &r.Interval, &r.PeriodEnd, &r.TrialEnds, &r.GraceEnds, &r.CancelAtEnd, &r.ScheduledPlan); err != nil {
			_ = rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	_ = rows.Close()

	now := s.clock()
	res := &LifecycleResult{}
	for _, r := range all {
		res.Evaluated++
		periodEnd, _ := time.Parse("2006-01-02", r.PeriodEnd.String)
		switch r.Status {
		case "trialing":
			if r.TrialEnds.Valid && !now.Before(r.TrialEnds.Time) {
				if err := s.downgradeToFree(ctx, r.TenantID, "trial_expired"); err != nil {
					s.log.Warn("trial downgrade failed", "tenant", r.TenantID, "error", err)
					continue
				}
				res.Downgraded++
			}
		case "past_due":
			if r.GraceEnds.Valid && !now.Before(r.GraceEnds.Time) {
				if err := s.downgradeToFree(ctx, r.TenantID, "grace_expired"); err != nil {
					s.log.Warn("grace downgrade failed", "tenant", r.TenantID, "error", err)
					continue
				}
				res.Downgraded++
			}
		case "canceled":
			if !periodEnd.IsZero() && !now.Before(periodEnd.AddDate(0, 0, 1)) {
				if err := s.downgradeToFree(ctx, r.TenantID, "canceled"); err != nil {
					continue
				}
				res.Downgraded++
			}
		case "active":
			if !periodEnd.IsZero() && !now.Before(periodEnd.AddDate(0, 0, 1)) {
				if err := s.endOfPeriod(ctx, r.TenantID, r.PlanID, r.Interval, periodEnd.AddDate(0, 0, 1), r.CancelAtEnd, r.ScheduledPlan.String); err != nil {
					s.log.Warn("period end processing failed", "tenant", r.TenantID, "error", err)
					continue
				}
				res.Invoices++
				continue
			}
			// Renewal reminder / early invoice three days before period end.
			if !periodEnd.IsZero() && !now.Before(periodEnd.AddDate(0, 0, -3)) && !r.CancelAtEnd && r.ScheduledPlan.String == "" {
				created, err := s.createRenewalInvoice(ctx, r.TenantID, r.PlanID, r.Interval, periodEnd.AddDate(0, 0, 1), "renewal")
				if err != nil {
					s.log.Warn("renewal invoice failed", "tenant", r.TenantID, "error", err)
					continue
				}
				if created {
					res.RenewalReminders++
				}
			}
		}
	}
	return res, nil
}

func (s *Service) endOfPeriod(ctx context.Context, tenantID, planID, interval string, nextStart time.Time, cancel bool, scheduled string) error {
	if cancel {
		return s.downgradeToFree(ctx, tenantID, "canceled_at_period_end")
	}
	if scheduled != "" {
		if p, err := s.Plan(ctx, scheduled); err == nil && p.PriceMonthly <= 0 {
			return s.activatePlan(ctx, tenantID, scheduled, interval, "manual", "")
		}
		if _, err := s.createRenewalInvoice(ctx, tenantID, scheduled, interval, nextStart, "scheduled_change"); err != nil {
			return err
		}
		return s.markPastDue(ctx, tenantID)
	}
	if _, err := s.createRenewalInvoice(ctx, tenantID, planID, interval, nextStart, "renewal"); err != nil {
		return err
	}
	return s.markPastDue(ctx, tenantID)
}

func (s *Service) markPastDue(ctx context.Context, tenantID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET status='past_due',
		grace_ends_at=DATE_ADD(UTC_TIMESTAMP(3), INTERVAL 7 DAY), updated_at=UTC_TIMESTAMP(3)
		WHERE tenant_id=? AND status IN ('active','past_due')`, tenantID)
	if err != nil {
		return err
	}
	s.Invalidate(tenantID)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'billing','Invoice due','Your renewal invoice is open. A 7-day grace period applies.','warning',UTC_TIMESTAMP(3))`,
		ids.New(), tenantID)
	return nil
}

// createRenewalInvoice creates an open invoice for a billing period exactly once.
func (s *Service) createRenewalInvoice(ctx context.Context, tenantID, planID, interval string, periodStart time.Time, kind string) (bool, error) {
	plan, err := s.Plan(ctx, planID)
	if err != nil {
		return false, err
	}
	amount := plan.PriceMonthly
	if interval == "yearly" {
		amount = plan.PriceYearly
	}
	if amount <= 0 {
		return false, nil
	}
	// Existing account credit (credit notes, leftover proration) reduces the
	// amount due on every renewal invoice.
	available, err := s.BillingCreditBalance(ctx, tenantID)
	if err != nil {
		return false, err
	}
	credit := roundMoney(math.Min(available, amount))
	net := roundMoney(amount - credit)
	tax, total := s.taxLines(net)
	startStr := periodStart.Format("2006-01-02")
	var existing int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invoices
		WHERE tenant_id=? AND plan_id=? AND period_start=? AND status IN ('open','paid')`,
		tenantID, planID, startStr).Scan(&existing); err != nil {
		return false, err
	}
	if existing > 0 {
		return false, nil
	}
	end := periodStart.AddDate(0, 1, 0)
	if interval == "yearly" {
		end = periodStart.AddDate(1, 0, 0)
	}
	desc := fmt.Sprintf("%s plan — %s", plan.Name, kind)
	err = s.tx(ctx, func(tx *sql.Tx) error {
		number, err := nextInvoiceNumber(ctx, tx, s.clock())
		if err != nil {
			return err
		}
		invoiceID := ids.New()
		now := s.clock()
		due := now.AddDate(0, 0, 7)
		if _, err := tx.ExecContext(ctx, `INSERT INTO invoices
			(id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total, description, plan_id, billing_interval,
			 period_start, period_end, due_at, issued_at, created_at, updated_at)
			VALUES (?,?,?,'open',?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			invoiceID, tenantID, number, plan.Currency, amount, tax, credit, total, desc, plan.ID, interval,
			startStr, end.Format("2006-01-02"), due, now, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit_price, amount)
			VALUES (?,?,?,?,1,?,?)`, ids.New(), tenantID, invoiceID, desc, amount, amount); err != nil {
			return err
		}
		if credit > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit_price, amount)
				VALUES (?,?,?,?,1,?,?)`, ids.New(), tenantID, invoiceID, "Account credit applied", -credit, -credit); err != nil {
				return err
			}
			if _, err := s.addBillingCreditTx(ctx, tx, tenantID, -credit, plan.Currency, "credit_applied", number, ""); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO payments
			(id, tenant_id, invoice_id, provider, provider_ref, method, amount, currency, status, created_at, updated_at)
			VALUES (?,?,?,'manual',?,'bank_transfer',?,?,'pending',?,?)`,
			ids.New(), tenantID, invoiceID, number, total, plan.Currency, now, now); err != nil {
			return err
		}
		return notifyTx(ctx, tx, tenantID, "billing", "Renewal invoice created",
			fmt.Sprintf("%s is due for renewal. Invoice %s has been issued.", plan.Name, number), "info")
	})
	return err == nil, err
}

func (s *Service) downgradeToFree(ctx context.Context, tenantID, reason string) error {
	if err := s.activatePlan(ctx, tenantID, "free", "monthly", "manual", ""); err != nil {
		return err
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'billing','Subscription ended','Your workspace has been moved to the Free plan. Upgrade anytime to restore paid limits.','warning',UTC_TIMESTAMP(3))`,
		ids.New(), tenantID)
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_logs (id, tenant_id, actor_type, action, entity_type, entity_id, meta, created_at)
		VALUES (?,?,'system','billing.downgrade','subscription',?,?,UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, tenantID, fmt.Sprintf(`{"reason":%q}`, reason))
	s.sendBillingEmail(ctx, tenantID, "Your workspace moved to the Free plan", fmt.Sprintf(`Hello,

Your paid subscription ended (%s), so the workspace is now on the Free plan.

Paid limits are paused: product, source, seat and storage limits now follow the Free plan. Your data is kept and you can upgrade again at any time from %s
`, reason, s.billingLink()))
	return nil
}

func (s *Service) tenantExists(ctx context.Context, tenantID string) bool {
	var n int
	return s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tenants WHERE id=?`, tenantID).Scan(&n) == nil && n > 0
}

var _ = errors.Is
