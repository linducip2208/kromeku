package billing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
	"universalscraper/internal/payments"
)

type Addon struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Credits     int     `json:"credits"`
	Price       float64 `json:"price"`
	Currency    string  `json:"currency"`
}

type AddonCheckoutInput struct {
	AddonID  string `json:"addon_id"`
	Quantity int    `json:"quantity"`
	Provider string `json:"provider"`
}

func (s *Service) Addons(ctx context.Context) ([]Addon, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, description, credits, price, currency
		FROM addons WHERE active=1 ORDER BY sort_order ASC, price ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Addon{}
	for rows.Next() {
		var a Addon
		if err := rows.Scan(&a.ID, &a.Name, &a.Description, &a.Credits, &a.Price, &a.Currency); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Service) addonByID(ctx context.Context, id string) (*Addon, error) {
	var a Addon
	err := s.db.QueryRowContext(ctx, `SELECT id, name, description, credits, price, currency FROM addons WHERE id=? AND active=1`, id).
		Scan(&a.ID, &a.Name, &a.Description, &a.Credits, &a.Price, &a.Currency)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("addon")
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// CheckoutAddon creates a one-time invoice for extra credits. The credits are
// only granted after a verified payment, in the same transaction as markPaid.
func (s *Service) CheckoutAddon(ctx context.Context, tenantID, userID, email, name string, in AddonCheckoutInput) (*CheckoutResult, error) {
	addon, err := s.addonByID(ctx, strings.TrimSpace(in.AddonID))
	if err != nil {
		return nil, err
	}
	if in.Quantity <= 0 {
		in.Quantity = 1
	}
	if in.Quantity > 50 {
		return nil, apperr.InvalidField("quantity", "maximum 50 packs per purchase")
	}
	if in.Provider == "" {
		in.Provider = "manual"
	}
	provider, ok := s.Provider(strings.ToLower(in.Provider))
	if !ok || !provider.Enabled() {
		return nil, apperr.InvalidField("provider", "payment provider is not configured")
	}
	amount := roundMoney(addon.Price * float64(in.Quantity))
	tax, total := s.taxLines(amount)
	now := s.clock()
	desc := fmt.Sprintf("%s — %s credits × %d", addon.Name, fmtInt(addon.Credits), in.Quantity)
	var inv *Invoice
	var pay *Payment
	err = s.tx(ctx, func(tx *sql.Tx) error {
		number, err := nextInvoiceNumber(ctx, tx, now)
		if err != nil {
			return err
		}
		invoiceID := ids.New()
		due := now.Add(72 * time.Hour)
		if _, err := tx.ExecContext(ctx, `INSERT INTO invoices
			(id, tenant_id, number, status, currency, subtotal, tax, credit_applied, total, description, plan_id, billing_interval,
			 period_start, period_end, due_at, issued_at, created_at, updated_at)
			VALUES (?,?,?,'open',?,?,?,0,?,?,NULL,'monthly',NULL,NULL,?,?,?,?)`,
			invoiceID, tenantID, number, addon.Currency, amount, tax, total, desc, due, now, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO invoice_items (id, tenant_id, invoice_id, description, quantity, unit_price, amount)
			VALUES (?,?,?,?,?,?,?)`, ids.New(), tenantID, invoiceID, addon.Name+" credit pack",
			in.Quantity, addon.Price, amount); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO addon_purchases
			(id, tenant_id, invoice_id, addon_id, quantity, credits, unit_price, amount, status, created_at)
			VALUES (?,?,?,?,?,?,?,?,'pending',?)`,
			ids.New(), tenantID, invoiceID, addon.ID, in.Quantity, addon.Credits, addon.Price, amount, now); err != nil {
			return err
		}
		paymentID := ids.New()
		if _, err := tx.ExecContext(ctx, `INSERT INTO payments
			(id, tenant_id, invoice_id, provider, provider_ref, method, amount, currency, status, created_at, updated_at)
			VALUES (?,?,?,?,?,'addon',?,?,'pending',?,?)`,
			paymentID, tenantID, invoiceID, in.Provider, number, total, addon.Currency, now, now); err != nil {
			return err
		}
		inv = &Invoice{ID: invoiceID, TenantID: tenantID, Number: number, Status: "open", Currency: addon.Currency,
			Subtotal: amount, Tax: tax, Total: total, Description: desc, BillingInterval: "monthly",
			DueAt: &due, IssuedAt: now}
		pay = &Payment{ID: paymentID, InvoiceID: invoiceID, InvoiceNumber: number, Provider: in.Provider,
			ProviderRef: number, Method: "addon", Amount: total, Currency: addon.Currency, Status: "pending", CreatedAt: now}
		return nil
	})
	if err != nil {
		return nil, err
	}

	checkout, cerr := provider.CreateCheckout(ctx, payments.CheckoutRequest{
		InvoiceID: inv.ID, InvoiceNumber: inv.Number, Amount: total, Currency: addon.Currency,
		Description: desc, CustomerName: name, CustomerEmail: email,
		ReturnURL: strings.TrimRight(s.cfg.PublicURL, "/") + "/billing?invoice=" + inv.Number,
	})
	if cerr != nil {
		s.log.Error("addon checkout provider failed", "provider", in.Provider, "error", cerr)
		_, _ = s.db.ExecContext(ctx, `UPDATE payments SET status='failed', updated_at=UTC_TIMESTAMP(3) WHERE id=?`, pay.ID)
		return nil, apperr.New(http.StatusBadGateway, "payment_provider_error", "The payment provider rejected the checkout request")
	}
	if checkout != nil && checkout.ProviderRef != "" {
		pay.ProviderRef = checkout.ProviderRef
		_, _ = s.db.ExecContext(ctx, `UPDATE payments SET provider_ref=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, pay.ProviderRef, pay.ID)
	}

	body := fmt.Sprintf(`Hello,

A credit top-up invoice has been created for your Kromeku workspace.

Invoice : %s
Pack    : %s × %d (%s credits)
Total   : %s
Due     : %s

Credits are added automatically after a verified payment. Review the invoice at %s
`, inv.Number, addon.Name, in.Quantity, fmtInt(addon.Credits*in.Quantity), moneyText(total, addon.Currency),
		inv.DueAt.Format("2 Jan 2006"), s.billingLink())
	s.sendBillingEmail(ctx, tenantID, fmt.Sprintf("Invoice %s for %s", inv.Number, addon.Name), body)
	return &CheckoutResult{Invoice: inv, Payment: pay, Checkout: checkout}, nil
}

// applyAddonsTx grants credits for every pending purchase on a paid invoice.
// It runs inside the markPaid transaction, so credits and the paid status commit
// together.
func (s *Service) applyAddonsTx(ctx context.Context, tx *sql.Tx, tenantID, invoiceID string) error {
	type purchase struct {
		ID       string
		Credits  int
		Quantity int
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, credits, quantity FROM addon_purchases
		WHERE tenant_id=? AND invoice_id=? AND status='pending' FOR UPDATE`, tenantID, invoiceID)
	if err != nil {
		return err
	}
	var items []purchase
	for rows.Next() {
		var p purchase
		if err := rows.Scan(&p.ID, &p.Credits, &p.Quantity); err == nil {
			items = append(items, p)
		}
	}
	_ = rows.Close()
	if len(items) == 0 {
		return nil
	}
	meter, err := s.MeterTx(ctx, tx, tenantID)
	if err != nil {
		return err
	}
	total := 0
	for _, p := range items {
		if _, err := meter.GrantCredits(int64(p.Credits*p.Quantity), "addon_purchase", invoiceID, ""); err != nil {
			return err
		}
		total += p.Credits * p.Quantity
		if _, err := tx.ExecContext(ctx, `UPDATE addon_purchases SET status='applied', applied_at=UTC_TIMESTAMP(3) WHERE id=?`, p.ID); err != nil {
			return err
		}
	}
	return notifyTx(ctx, tx, tenantID, "billing", "Credits topped up",
		fmt.Sprintf("%d credits were added to your workspace.", total), "success")
}

func fmtInt(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	out := ""
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			out += ","
		}
		out += string(c)
	}
	return out
}
