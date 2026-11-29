package billing

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
	"universalscraper/internal/payments"
)

type Plan struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Tier            string   `json:"tier"`
	PriceMonthly    float64  `json:"price_monthly"`
	PriceYearly     float64  `json:"price_yearly"`
	Currency        string   `json:"currency"`
	MaxProducts     int      `json:"max_products"`
	MaxJobsPerMonth int      `json:"max_jobs_per_month"`
	MaxSources      int      `json:"max_sources"`
	MaxWooStores    int      `json:"max_woocommerce_stores"`
	MaxSeats        int      `json:"max_seats"`
	MonthlyCredits  int      `json:"monthly_credits"`
	MaxConcurrent   int      `json:"max_concurrent_jobs"`
	APIRateLimit    int      `json:"api_rate_limit"`
	StorageMB       int      `json:"storage_mb"`
	Features        []string `json:"features"`
	IsPublic        bool     `json:"is_public"`
}

type SubscriptionView struct {
	ID                 string     `json:"id"`
	PlanID             string     `json:"plan_id"`
	PlanName           string     `json:"plan_name"`
	Status             string     `json:"status"`
	BillingInterval    string     `json:"billing_interval"`
	Seats              int        `json:"seats"`
	CurrentPeriodStart string     `json:"current_period_start"`
	CurrentPeriodEnd   string     `json:"current_period_end"`
	TrialEndsAt        *time.Time `json:"trial_ends_at,omitempty"`
	GraceEndsAt        *time.Time `json:"grace_ends_at,omitempty"`
	CancelAtPeriodEnd  bool       `json:"cancel_at_period_end"`
	ScheduledPlanID    string     `json:"scheduled_plan_id,omitempty"`
	Provider           string     `json:"provider"`
	CreatedAt          time.Time  `json:"created_at"`
}

type Invoice struct {
	ID              string        `json:"id"`
	TenantID        string        `json:"tenant_id"`
	Number          string        `json:"number"`
	Status          string        `json:"status"`
	Currency        string        `json:"currency"`
	Subtotal        float64       `json:"subtotal"`
	Tax             float64       `json:"tax"`
	CreditApplied   float64       `json:"credit_applied"`
	Total           float64       `json:"total"`
	Description     string        `json:"description"`
	PlanID          string        `json:"plan_id,omitempty"`
	BillingInterval string        `json:"billing_interval"`
	PeriodStart     string        `json:"period_start,omitempty"`
	PeriodEnd       string        `json:"period_end,omitempty"`
	DueAt           *time.Time    `json:"due_at,omitempty"`
	IssuedAt        time.Time     `json:"issued_at"`
	PaidAt          *time.Time    `json:"paid_at,omitempty"`
	Items           []InvoiceItem `json:"items,omitempty"`
	Payments        []Payment     `json:"payments,omitempty"`
}

type InvoiceItem struct {
	ID          string  `json:"id"`
	Description string  `json:"description"`
	Quantity    int     `json:"quantity"`
	UnitPrice   float64 `json:"unit_price"`
	Amount      float64 `json:"amount"`
}

type Payment struct {
	ID            string     `json:"id"`
	InvoiceID     string     `json:"invoice_id"`
	InvoiceNumber string     `json:"invoice_number,omitempty"`
	Provider      string     `json:"provider"`
	ProviderRef   string     `json:"provider_ref,omitempty"`
	Method        string     `json:"method"`
	Amount        float64    `json:"amount"`
	Currency      string     `json:"currency"`
	Status        string     `json:"status"`
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
	Evidence      string     `json:"evidence,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Plans lists the public plan catalogue.
func (s *Service) Plans(ctx context.Context) ([]Plan, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, tier, price_monthly, price_yearly, currency,
		max_products, max_jobs_per_month, max_sources, max_woocommerce_stores, max_seats, monthly_credits,
		max_concurrent_jobs, api_rate_limit, storage_mb, features, is_public
		FROM plans WHERE is_public=1 ORDER BY sort_order ASC, price_monthly ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Plan{}
	for rows.Next() {
		var p Plan
		var features []byte
		if err := rows.Scan(&p.ID, &p.Name, &p.Tier, &p.PriceMonthly, &p.PriceYearly, &p.Currency,
			&p.MaxProducts, &p.MaxJobsPerMonth, &p.MaxSources, &p.MaxWooStores, &p.MaxSeats, &p.MonthlyCredits,
			&p.MaxConcurrent, &p.APIRateLimit, &p.StorageMB, &features, &p.IsPublic); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(features, &p.Features)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Service) Plan(ctx context.Context, id string) (*Plan, error) {
	var p Plan
	var features []byte
	err := s.db.QueryRowContext(ctx, `SELECT id, name, tier, price_monthly, price_yearly, currency,
		max_products, max_jobs_per_month, max_sources, max_woocommerce_stores, max_seats, monthly_credits,
		max_concurrent_jobs, api_rate_limit, storage_mb, features, is_public
		FROM plans WHERE id=?`, id).
		Scan(&p.ID, &p.Name, &p.Tier, &p.PriceMonthly, &p.PriceYearly, &p.Currency,
			&p.MaxProducts, &p.MaxJobsPerMonth, &p.MaxSources, &p.MaxWooStores, &p.MaxSeats, &p.MonthlyCredits,
			&p.MaxConcurrent, &p.APIRateLimit, &p.StorageMB, &features, &p.IsPublic)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("plan")
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(features, &p.Features)
	return &p, nil
}

func (s *Service) Subscription(ctx context.Context, tenantID string) (*SubscriptionView, error) {
	var v SubscriptionView
	var trial, grace sql.NullTime
	var scheduled sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT s.id, s.plan_id, p.name, s.status, s.billing_interval, s.seats,
		s.current_period_start, s.current_period_end, s.trial_ends_at, s.grace_ends_at, s.cancel_at_period_end,
		s.scheduled_plan_id, s.provider, s.created_at
		FROM subscriptions s JOIN plans p ON p.id=s.plan_id WHERE s.tenant_id=?`, tenantID).
		Scan(&v.ID, &v.PlanID, &v.PlanName, &v.Status, &v.BillingInterval, &v.Seats,
			&v.CurrentPeriodStart, &v.CurrentPeriodEnd, &trial, &grace, &v.CancelAtPeriodEnd,
			&scheduled, &v.Provider, &v.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		e, _ := s.ForTenant(ctx, tenantID)
		return &SubscriptionView{PlanID: e.PlanID, PlanName: e.PlanName, Status: "free", BillingInterval: "monthly",
			CurrentPeriodStart: time.Now().UTC().Format("2006-01-02"), CurrentPeriodEnd: time.Now().UTC().AddDate(0, 1, 0).Format("2006-01-02")}, nil
	}
	if err != nil {
		return nil, err
	}
	if trial.Valid {
		t := trial.Time
		v.TrialEndsAt = &t
	}
	if grace.Valid {
		t := grace.Time
		v.GraceEndsAt = &t
	}
	if scheduled.Valid {
		v.ScheduledPlanID = scheduled.String
	}
	return &v, nil
}

// CheckoutResult is returned by a checkout request.
type CheckoutResult struct {
	Invoice   *Invoice                 `json:"invoice"`
	Payment   *Payment                 `json:"payment"`
	Checkout  *payments.CheckoutResult `json:"checkout,omitempty"`
	Scheduled bool                     `json:"scheduled"`
	Message   string                   `json:"message,omitempty"`
}

type CheckoutInput struct {
	PlanID   string `json:"plan_id"`
	Interval string `json:"interval"`
	Provider string `json:"provider"`
}

// Checkout starts a plan purchase. Upgrades are activated after a verified
// payment; downgrades are scheduled for the end of the current period.
func (s *Service) Checkout(ctx context.Context, tenantID, userID, email, name string, in CheckoutInput) (*CheckoutResult, error) {
	in.PlanID = strings.TrimSpace(in.PlanID)
	in.Interval = strings.ToLower(strings.TrimSpace(in.Interval))
	if in.Interval == "" {
		in.Interval = "monthly"
	}
	if in.Interval != "monthly" && in.Interval != "yearly" {
		return nil, apperr.InvalidField("interval", "interval must be monthly or yearly")
	}
	if in.Provider == "" {
		in.Provider = "manual"
	}
	provider, ok := s.Provider(strings.ToLower(in.Provider))
	if !ok || !provider.Enabled() {
		return nil, apperr.InvalidField("provider", "payment provider is not configured")
	}
	plan, err := s.Plan(ctx, in.PlanID)
	if err != nil {
		return nil, err
	}
	if !plan.IsPublic {
		return nil, apperr.InvalidField("plan_id", "plan is not available")
	}
	amount := plan.PriceMonthly
	if in.Interval == "yearly" {
		amount = plan.PriceYearly
	}
	cur, err := s.Subscription(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	// Switching to a free plan needs no payment.
	if amount <= 0 {
		if err := s.activatePlan(ctx, tenantID, plan.ID, in.Interval, "manual", ""); err != nil {
			return nil, err
		}
		inv, _ := s.latestInvoice(ctx, tenantID)
		return &CheckoutResult{Invoice: inv, Scheduled: false, Message: "Plan updated to " + plan.Name}, nil
	}
	curPlan, _ := s.Plan(ctx, cur.PlanID)
	periodEnds := time.Time{}
	if t, ok := parseDate(cur.CurrentPeriodEnd); ok {
		periodEnds = t
	}
	currentPaid := (cur.Status == "active" || cur.Status == "past_due" ||
		(cur.Status == "canceled" && periodEnds.After(s.clock()))) && curPlan != nil && curPlan.PriceMonthly > 0
	if currentPaid && cur.PlanID == plan.ID && cur.BillingInterval == in.Interval {
		return nil, apperr.New(http.StatusConflict, "already_subscribed", "This plan is already active for the workspace")
	}
	upgrade := !currentPaid || plan.PriceMonthly > curPlan.PriceMonthly || cur.PlanID == "free"
	if !upgrade {
		// Downgrade or lateral change: schedule at period end.
		_, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET scheduled_plan_id=?, cancel_at_period_end=0, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=?`, plan.ID, tenantID)
		if err != nil {
			return nil, err
		}
		s.Invalidate(tenantID)
		return &CheckoutResult{Scheduled: true, Message: fmt.Sprintf("%s will take effect at the end of the current billing period.", plan.Name)}, nil
	}
	now := s.clock()
	preview, err := s.previewFor(ctx, tenantID, cur, curPlan, plan, in.Interval)
	if err != nil {
		return nil, err
	}
	tax, total := preview.Tax, preview.Total
	periodEnd := now.AddDate(0, 1, 0)
	if in.Interval == "yearly" {
		periodEnd = now.AddDate(1, 0, 0)
	}
	desc := fmt.Sprintf("%s plan — %s", plan.Name, in.Interval)
	var inv *Invoice
	var pay *Payment
	err = s.tx(ctx, func(tx *sql.Tx) error {
		number, err := nextInvoiceNumber(ctx, tx, now)
		if err != nil {
			return err
		}
		invoiceID := ids.New()
		due := now.Add(72 * time.Hour)
		_, err = tx.ExecContext(ctx, `INSERT INTO invoices
			(id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total, description, plan_id, billing_interval,
			 period_start, period_end, due_at, issued_at, created_at, updated_at)
			VALUES (?,?,?,'open',?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			invoiceID, tenantID, number, plan.Currency, amount, tax, preview.CreditApplied, total, desc, plan.ID, in.Interval,
			now.Format("2006-01-02"), periodEnd.Format("2006-01-02"), due, now, now, now)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit_price, amount)
			VALUES (?,?,?,?,1,?,?)`, ids.New(), tenantID, invoiceID, desc, amount, amount); err != nil {
			return err
		}
		if preview.CreditApplied > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit_price, amount)
				VALUES (?,?,?,?,1,?,?)`, ids.New(), tenantID, invoiceID, "Proration credit (unused time and account credit)",
				-preview.CreditApplied, -preview.CreditApplied); err != nil {
				return err
			}
			// Grant the unused value first, then consume the credit that was
			// actually applied. Any remainder stays available for next time.
			if preview.UnusedAmount > 0 {
				if _, err := s.addBillingCreditTx(ctx, tx, tenantID, preview.UnusedAmount, plan.Currency, "proration_grant", number, userID); err != nil {
					return err
				}
			}
			if _, err := s.addBillingCreditTx(ctx, tx, tenantID, -preview.CreditApplied, plan.Currency, "proration_applied", number, userID); err != nil {
				return err
			}
		}
		paymentID := ids.New()
		_, err = tx.ExecContext(ctx, `INSERT INTO payments
			(id, tenant_id, invoice_id, provider, provider_ref, method, amount, currency, status, created_at, updated_at)
			VALUES (?,?,?,?,?,'checkout',?,?,'pending',?,?)`,
			paymentID, tenantID, invoiceID, in.Provider, number, total, plan.Currency, now, now)
		if err != nil {
			return err
		}
		inv = &Invoice{ID: invoiceID, TenantID: tenantID, Number: number, Status: "open", Currency: plan.Currency,
			Subtotal: amount, Tax: tax, CreditApplied: preview.CreditApplied, Total: total, Description: desc, PlanID: plan.ID, BillingInterval: in.Interval,
			PeriodStart: now.Format("2006-01-02"), PeriodEnd: periodEnd.Format("2006-01-02"), DueAt: &due, IssuedAt: now}
		pay = &Payment{ID: paymentID, InvoiceID: invoiceID, InvoiceNumber: number, Provider: in.Provider,
			ProviderRef: number, Method: "checkout", Amount: total, Currency: plan.Currency, Status: "pending", CreatedAt: now}
		return nil
	})
	if err != nil {
		return nil, err
	}
	checkout, cerr := provider.CreateCheckout(ctx, payments.CheckoutRequest{
		InvoiceID: inv.ID, InvoiceNumber: inv.Number, Amount: total, Currency: plan.Currency,
		Description: desc, CustomerName: name, CustomerEmail: email,
		ReturnURL: strings.TrimRight(s.cfg.PublicURL, "/") + "/billing?invoice=" + inv.Number,
	})
	if cerr != nil {
		s.log.Error("checkout provider failed", "provider", in.Provider, "error", cerr)
		_, _ = s.db.ExecContext(ctx, `UPDATE payments SET status='failed', updated_at=UTC_TIMESTAMP(3) WHERE id=?`, pay.ID)
		return nil, apperr.New(http.StatusBadGateway, "payment_provider_error", "The payment provider rejected the checkout request")
	}
	if checkout.ProviderRef != "" {
		pay.ProviderRef = checkout.ProviderRef
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE payments SET provider_ref=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, pay.ProviderRef, pay.ID)
	body := fmt.Sprintf(`Hello,

An invoice has been created for your Kromeku workspace.

Invoice : %s
Plan    : %s (%s)
Subtotal: %s
Credit  : %s
Tax     : %s
Total   : %s
Due     : %s

Review or pay the invoice here: %s
`, inv.Number, plan.Name, in.Interval, moneyText(amount, plan.Currency), moneyText(preview.CreditApplied, plan.Currency),
		moneyText(tax, plan.Currency), moneyText(total, plan.Currency), inv.DueAt.Format("2 Jan 2006"), s.billingLink())
	if checkout != nil && checkout.RedirectURL != "" {
		body += "\nPayment page: " + checkout.RedirectURL + "\n"
	}
	if in.Provider == "manual" {
		body += "\nA platform administrator verifies bank transfers. The plan activates automatically once the payment is verified.\n"
	}
	s.sendBillingEmail(ctx, tenantID, fmt.Sprintf("Invoice %s for %s", inv.Number, plan.Name), body)
	return &CheckoutResult{Invoice: inv, Payment: pay, Checkout: checkout}, nil
}

func nextInvoiceNumber(ctx context.Context, tx *sql.Tx, now time.Time) (string, error) {
	if _, err := tx.ExecContext(ctx, `INSERT INTO platform_counters (name, value) VALUES ('invoice', 0)
		ON DUPLICATE KEY UPDATE value=value`); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE platform_counters SET value=value+1 WHERE name='invoice'`); err != nil {
		return "", err
	}
	var n int64
	if err := tx.QueryRowContext(ctx, `SELECT value FROM platform_counters WHERE name='invoice'`).Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("INV-%d-%06d", now.Year(), n), nil
}

// activatePlan switches the tenant subscription immediately (free plan or a
// comped plan). Paid activations go through activatePlanInTx after a verified
// payment has been recorded.
func (s *Service) activatePlan(ctx context.Context, tenantID, planID, interval, provider, invoiceID string) error {
	if interval == "" {
		interval = "monthly"
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		return s.activatePlanInTx(ctx, tx, tenantID, planID, interval, provider, invoiceID)
	})
	if err != nil {
		return err
	}
	s.Invalidate(tenantID)
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Service) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func notifyTx(ctx context.Context, tx *sql.Tx, tenantID, kind, title, body, level string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,?,?,?,?,UTC_TIMESTAMP(3))`, ids.New(), tenantID, kind, title, body, level)
	return err
}

// CancelSubscription stops renewal; access continues until period end.
func (s *Service) CancelSubscription(ctx context.Context, tenantID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE subscriptions SET cancel_at_period_end=1, scheduled_plan_id=NULL,
		updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND status IN ('active','trialing','past_due')`, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.New(409, "not_cancelable", "No active subscription to cancel")
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
		VALUES (?,?,'subscription','Subscription cancellation scheduled','Access continues until the end of the current period.','warning',UTC_TIMESTAMP(3))`,
		ids.New(), tenantID)
	s.Invalidate(tenantID)
	return nil
}

// Invoices lists tenant invoices.
func (s *Service) Invoices(ctx context.Context, tenantID string, limit, offset int) ([]Invoice, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invoices WHERE tenant_id=?`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total, description,
		COALESCE(plan_id,''), billing_interval, COALESCE(period_start,''), COALESCE(period_end,''), due_at, issued_at, paid_at
		FROM invoices WHERE tenant_id=? ORDER BY issued_at DESC, id DESC LIMIT ? OFFSET ?`, tenantID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Invoice{}
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *inv)
	}
	return out, total, rows.Err()
}

func scanInvoice(sc interface{ Scan(...any) error }) (*Invoice, error) {
	var inv Invoice
	var due, paid sql.NullTime
	if err := sc.Scan(&inv.ID, &inv.TenantID, &inv.Number, &inv.Status, &inv.Currency, &inv.Subtotal, &inv.Tax,
		&inv.CreditApplied, &inv.Total, &inv.Description, &inv.PlanID, &inv.BillingInterval, &inv.PeriodStart, &inv.PeriodEnd,
		&due, &inv.IssuedAt, &paid); err != nil {
		return nil, err
	}
	if due.Valid {
		t := due.Time
		inv.DueAt = &t
	}
	if paid.Valid {
		t := paid.Time
		inv.PaidAt = &t
	}
	return &inv, nil
}

func (s *Service) Invoice(ctx context.Context, tenantID, id string) (*Invoice, error) {
	var inv *Invoice
	var err error
	if id == "" {
		inv, err = s.latestInvoice(ctx, tenantID)
	} else {
		inv, err = scanInvoice(s.db.QueryRowContext(ctx, `SELECT id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total,
			description, COALESCE(plan_id,''), billing_interval, COALESCE(period_start,''), COALESCE(period_end,''),
			due_at, issued_at, paid_at FROM invoices WHERE tenant_id=? AND id=?`, tenantID, id))
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("invoice")
	}
	if err != nil {
		return nil, err
	}
	inv, err = s.hydrateInvoice(ctx, inv)
	if err != nil {
		return nil, err
	}
	return inv, nil
}

func (s *Service) latestInvoice(ctx context.Context, tenantID string) (*Invoice, error) {
	inv, err := scanInvoice(s.db.QueryRowContext(ctx, `SELECT id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total,
		description, COALESCE(plan_id,''), billing_interval, COALESCE(period_start,''), COALESCE(period_end,''),
		due_at, issued_at, paid_at FROM invoices WHERE tenant_id=? ORDER BY issued_at DESC LIMIT 1`, tenantID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.hydrateInvoice(ctx, inv)
}

func (s *Service) hydrateInvoice(ctx context.Context, inv *Invoice) (*Invoice, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, description, quantity, unit_price, amount FROM invoice_items WHERE invoice_id=?`, inv.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var it InvoiceItem
		if err := rows.Scan(&it.ID, &it.Description, &it.Quantity, &it.UnitPrice, &it.Amount); err != nil {
			_ = rows.Close()
			return nil, err
		}
		inv.Items = append(inv.Items, it)
	}
	_ = rows.Close()
	prows, err := s.db.QueryContext(ctx, `SELECT id, invoice_id, provider, COALESCE(provider_ref,''), method, amount, currency,
		status, verified_at, COALESCE(evidence,''), created_at FROM payments WHERE invoice_id=? ORDER BY created_at`, inv.ID)
	if err != nil {
		return nil, err
	}
	defer prows.Close()
	for prows.Next() {
		var p Payment
		var verified sql.NullTime
		if err := prows.Scan(&p.ID, &p.InvoiceID, &p.Provider, &p.ProviderRef, &p.Method, &p.Amount, &p.Currency,
			&p.Status, &verified, &p.Evidence, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.InvoiceNumber = inv.Number
		if verified.Valid {
			t := verified.Time
			p.VerifiedAt = &t
		}
		inv.Payments = append(inv.Payments, p)
	}
	return inv, prows.Err()
}

// Payments lists tenant payments.
func (s *Service) Payments(ctx context.Context, tenantID string, limit, offset int) ([]Payment, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM payments WHERE tenant_id=?`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.invoice_id, p.provider, COALESCE(p.provider_ref,''), p.method,
		p.amount, p.currency, p.status, p.verified_at, COALESCE(p.evidence,''), p.created_at, i.number
		FROM payments p JOIN invoices i ON i.id=p.invoice_id WHERE p.tenant_id=?
		ORDER BY p.created_at DESC LIMIT ? OFFSET ?`, tenantID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		var p Payment
		var verified sql.NullTime
		if err := rows.Scan(&p.ID, &p.InvoiceID, &p.Provider, &p.ProviderRef, &p.Method, &p.Amount, &p.Currency,
			&p.Status, &verified, &p.Evidence, &p.CreatedAt, &p.InvoiceNumber); err != nil {
			return nil, 0, err
		}
		if verified.Valid {
			t := verified.Time
			p.VerifiedAt = &t
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// HandleWebhook verifies and applies a payment provider callback.
func (s *Service) HandleWebhook(ctx context.Context, providerName string, header http.Header, body []byte) (map[string]any, error) {
	provider, ok := s.Provider(providerName)
	if !ok || !provider.Enabled() {
		return nil, apperr.NotFound("payment provider")
	}
	ev, err := provider.VerifyWebhook(ctx, header, body)
	if err != nil {
		if errors.Is(err, payments.ErrInvalidSignature) {
			return nil, apperr.New(http.StatusUnauthorized, "invalid_signature", "Webhook signature verification failed")
		}
		return nil, apperr.New(http.StatusBadRequest, "invalid_webhook", "Webhook payload could not be processed")
	}
	if ev.EventID == "" {
		ev.EventID = fmt.Sprintf("%s:%s:%d", providerName, ev.InvoiceNumber, time.Now().UnixNano())
	}
	// Idempotency: one event id is processed exactly once.
	res, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO webhook_events (id, provider, event_id, signature_valid, payload, received_at)
		VALUES (?,?,?,1,?,UTC_TIMESTAMP(3))`, ids.New(), providerName, ev.EventID, string(body))
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return map[string]any{"status": "already_processed"}, nil
	}
	var invoiceID, tenantID, invCurrency string
	var invTotal float64
	var invStatus string
	err = s.db.QueryRowContext(ctx, `SELECT id, tenant_id, currency, total, status FROM invoices WHERE number=?`, ev.InvoiceNumber).
		Scan(&invoiceID, &tenantID, &invCurrency, &invTotal, &invStatus)
	if err != nil {
		s.markWebhookError(ctx, providerName, ev.EventID, "invoice not found")
		return nil, apperr.New(http.StatusNotFound, "invoice_not_found", "Unknown invoice reference")
	}
	if !strings.EqualFold(invCurrency, ev.Currency) {
		s.markWebhookError(ctx, providerName, ev.EventID, "currency mismatch")
		return nil, apperr.New(http.StatusUnprocessableEntity, "amount_mismatch", "Webhook currency does not match the invoice")
	}
	if diff := ev.Amount - invTotal; diff > 0.01 || diff < -0.01 {
		s.markWebhookError(ctx, providerName, ev.EventID, "amount mismatch")
		return nil, apperr.New(http.StatusUnprocessableEntity, "amount_mismatch", "Webhook amount does not match the invoice total")
	}
	var paymentID string
	err = s.db.QueryRowContext(ctx, `SELECT id FROM payments WHERE invoice_id=? AND provider=? LIMIT 1`, invoiceID, providerName).Scan(&paymentID)
	if errors.Is(err, sql.ErrNoRows) {
		paymentID = ids.New()
		_, err = s.db.ExecContext(ctx, `INSERT INTO payments (id, tenant_id, invoice_id, provider, provider_ref, method, amount, currency, status, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,'pending',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
			paymentID, tenantID, invoiceID, providerName, ev.ProviderRef, ev.Method, ev.Amount, ev.Currency)
	}
	if err != nil {
		return nil, err
	}
	switch ev.Status {
	case "succeeded":
		if err := s.markPaid(ctx, invoiceID, tenantID, paymentID, ev, providerName); err != nil {
			s.markWebhookError(ctx, providerName, ev.EventID, err.Error())
			return nil, err
		}
	case "failed":
		_, _ = s.db.ExecContext(ctx, `UPDATE payments SET status='failed', updated_at=UTC_TIMESTAMP(3) WHERE id=?`, paymentID)
		_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
			VALUES (?,?,'payment','Payment failed','A payment attempt was declined. The invoice remains open.','error',UTC_TIMESTAMP(3))`,
			ids.New(), tenantID)
		s.sendBillingEmail(ctx, tenantID, "Payment failed — "+ev.InvoiceNumber, fmt.Sprintf(`Hello,

A payment attempt for invoice %s was declined.

Amount: %s

The invoice is still open. You can retry from %s or contact support if the problem persists.
`, ev.InvoiceNumber, moneyText(ev.Amount, ev.Currency), s.billingLink()))
	case "refunded":
		_, _ = s.db.ExecContext(ctx, `UPDATE payments SET status='refunded', updated_at=UTC_TIMESTAMP(3) WHERE id=?`, paymentID)
		_, _ = s.db.ExecContext(ctx, `UPDATE invoices SET status='void', updated_at=UTC_TIMESTAMP(3) WHERE id=? AND status='paid'`, invoiceID)
		_, _ = s.db.ExecContext(ctx, `UPDATE addon_purchases SET status='refunded' WHERE invoice_id=? AND status='applied'`, invoiceID)
		_, _ = s.db.ExecContext(ctx, `INSERT INTO notifications (id, tenant_id, kind, title, body, level, created_at)
			VALUES (?,?,'payment','Payment refunded','A payment was refunded. Contact support if this is unexpected.','warning',UTC_TIMESTAMP(3))`,
			ids.New(), tenantID)
		s.sendBillingEmail(ctx, tenantID, "Payment refunded — "+ev.InvoiceNumber, fmt.Sprintf(`Hello,

A payment for invoice %s has been refunded.

Amount: %s

The related invoice was voided. Contact support if this is unexpected.
`, ev.InvoiceNumber, moneyText(ev.Amount, ev.Currency)))
	default:
		// pending: acknowledge without changing state
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE webhook_events SET processed_at=UTC_TIMESTAMP(3) WHERE provider=? AND event_id=?`, providerName, ev.EventID)
	return map[string]any{"status": ev.Status, "invoice": ev.InvoiceNumber}, nil
}

func (s *Service) markWebhookError(ctx context.Context, provider, eventID, msg string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE webhook_events SET error=?, processed_at=UTC_TIMESTAMP(3) WHERE provider=? AND event_id=?`,
		truncate(msg, 500), provider, eventID)
}

func (s *Service) markPaid(ctx context.Context, invoiceID, tenantID, paymentID string, ev *payments.Event, provider string) error {
	now := s.clock()
	var paidNumber, paidCurrency string
	var paidTotal float64
	newlyPaid := false
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var invStatus, planID, interval, number, currency string
		var total float64
		if err := tx.QueryRowContext(ctx, `SELECT status, COALESCE(plan_id,''), billing_interval, number, currency, total FROM invoices WHERE id=? FOR UPDATE`, invoiceID).
			Scan(&invStatus, &planID, &interval, &number, &currency, &total); err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `UPDATE payments SET status='succeeded', verified_at=?, evidence=?, provider_ref=?, updated_at=UTC_TIMESTAMP(3)
			WHERE id=?`, now, "gateway:"+provider, ev.ProviderRef, paymentID)
		if invStatus == "paid" {
			return nil // idempotent replay
		}
		newlyPaid = true
		paidNumber, paidCurrency, paidTotal = number, currency, total
		if _, err := tx.ExecContext(ctx, `UPDATE invoices SET status='paid', paid_at=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, now, invoiceID); err != nil {
			return err
		}
		if planID != "" {
			_ = number
			if err := s.activatePlanInTx(ctx, tx, tenantID, planID, interval, provider, invoiceID); err != nil {
				return err
			}
		}
		if err := s.applyAddonsTx(ctx, tx, tenantID, invoiceID); err != nil {
			return err
		}
		return nil
	})
	if err == nil {
		s.Invalidate(tenantID)
		if newlyPaid {
			s.sendBillingEmail(ctx, tenantID, "Payment received — "+paidNumber, fmt.Sprintf(`Hello,

We received your payment.

Invoice: %s
Amount : %s

Your plan is active. You can download the invoice from %s
`, paidNumber, moneyText(paidTotal, paidCurrency), s.billingLink()))
		}
	}
	return err
}

// activatePlanInTx performs activation using a caller transaction so the
// invoice, payment and subscription commit atomically.
func (s *Service) activatePlanInTx(ctx context.Context, tx *sql.Tx, tenantID, planID, interval, provider, invoiceID string) error {
	plan, err := s.Plan(ctx, planID)
	if err != nil {
		return err
	}
	now := s.clock()
	start := now
	var curEnd sql.NullString
	var curPlan, curStatus string
	err = tx.QueryRowContext(ctx, `SELECT plan_id, status, current_period_end FROM subscriptions WHERE tenant_id=? FOR UPDATE`, tenantID).
		Scan(&curPlan, &curStatus, &curEnd)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && curPlan == planID && curEnd.Valid {
		if t, ok := parseDate(curEnd.String); ok && t.After(now) {
			start = t
		}
	}
	end := start.AddDate(0, 1, 0)
	if interval == "yearly" {
		end = start.AddDate(1, 0, 0)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO subscriptions
		(id, tenant_id, plan_id, billing_interval, status, seats, current_period_start, current_period_end,
		 trial_ends_at, grace_ends_at, cancel_at_period_end, scheduled_plan_id, provider, provider_ref, created_at, updated_at)
		VALUES (?,?,?,?,'active',1,?,?,NULL,NULL,0,NULL,?,?,?,?)
		ON DUPLICATE KEY UPDATE plan_id=VALUES(plan_id), billing_interval=VALUES(billing_interval), status='active',
			current_period_start=VALUES(current_period_start), current_period_end=VALUES(current_period_end),
			trial_ends_at=NULL, grace_ends_at=NULL, cancel_at_period_end=0, scheduled_plan_id=NULL,
			provider=VALUES(provider), provider_ref=VALUES(provider_ref), updated_at=UTC_TIMESTAMP(3)`,
		ids.New(), tenantID, plan.ID, interval, start.Format("2006-01-02"), end.Format("2006-01-02"),
		provider, nullIfEmpty(invoiceID), now, now); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tenants SET plan=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, plan.ID, tenantID); err != nil {
		return err
	}
	meter, err := s.MeterTx(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	if _, err := meter.GrantCredits(int64(plan.MonthlyCredits), "subscription_grant", invoiceID, ""); err != nil {
		return err
	}
	body := fmt.Sprintf("Your workspace is now on the %s plan.", plan.Name)
	if invoiceID != "" {
		body = fmt.Sprintf("Payment verified. Your %s plan is active.", plan.Name)
	}
	return notifyTx(ctx, tx, tenantID, "payment", "Subscription updated", body, "success")
}

// AdminSetPlan is a comp/override path. The caller must record an audit entry
// with a reason; payments are never involved.
func (s *Service) AdminSetPlan(ctx context.Context, tenantID, planID, interval string) error {
	return s.activatePlan(ctx, tenantID, planID, interval, "manual", "")
}

// VerifyManualPayment is the platform-admin bank transfer verification path.
// An invoice is only marked paid here, never through a public endpoint.
func (s *Service) VerifyManualPayment(ctx context.Context, tenantID, paymentID, evidence, actorID string) (*Payment, error) {
	if strings.TrimSpace(evidence) == "" {
		return nil, apperr.InvalidField("evidence", "transfer reference or evidence is required")
	}
	now := s.clock()
	var invoiceID, provider, status string
	var amount float64
	err := s.db.QueryRowContext(ctx, `SELECT invoice_id, provider, status, amount FROM payments WHERE id=? AND tenant_id=?`, paymentID, tenantID).
		Scan(&invoiceID, &provider, &status, &amount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("payment")
	}
	if err != nil {
		return nil, err
	}
	_ = now
	_ = invoiceID
	_ = provider
	_ = status
	_ = amount
	if status != "pending" {
		return nil, apperr.New(409, "payment_not_pending", "Only pending payments can be verified")
	}
	if provider != "manual" {
		return nil, apperr.New(409, "wrong_provider", "Gateway payments are verified by their signed webhook")
	}
	ev := &payments.Event{Provider: "manual", Status: "succeeded", Amount: amount, ProviderRef: evidence}
	if err := s.markPaid(ctx, invoiceID, tenantID, paymentID, ev, "manual"); err != nil {
		return nil, err
	}
	var p Payment
	var verified sql.NullTime
	err = s.db.QueryRowContext(ctx, `SELECT p.id, p.invoice_id, p.provider, COALESCE(p.provider_ref,''), p.method, p.amount,
		p.currency, p.status, p.verified_at, COALESCE(p.evidence,''), p.created_at, i.number
		FROM payments p JOIN invoices i ON i.id=p.invoice_id WHERE p.id=?`, paymentID).
		Scan(&p.ID, &p.InvoiceID, &p.Provider, &p.ProviderRef, &p.Method, &p.Amount, &p.Currency, &p.Status,
			&verified, &p.Evidence, &p.CreatedAt, &p.InvoiceNumber)
	if err != nil {
		return nil, err
	}
	if verified.Valid {
		t := verified.Time
		p.VerifiedAt = &t
	}
	s.Invalidate(tenantID)
	return &p, nil
}
