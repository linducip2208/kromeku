// Package platform implements the super-admin console: tenant lifecycle,
// platform analytics, invoice oversight and verified payment recovery.
package platform

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/billing"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/queue"
)

type Handler struct {
	db      *sql.DB
	billing *billing.Service
	queue   *queue.Queue
}

func NewHandler(db *sql.DB, billingSvc *billing.Service, q *queue.Queue) *Handler {
	return &Handler{db: db, billing: billingSvc, queue: q}
}

func (h *Handler) Routes(r chi.Router) {
	r.Route("/platform", func(r chi.Router) {
		r.Get("/stats", h.stats)
		r.Get("/tenants", h.tenants)
		r.Get("/tenants/{id}", h.tenantDetail)
		r.Post("/tenants/{id}/suspend", h.suspend)
		r.Post("/tenants/{id}/reactivate", h.reactivate)
		r.Post("/tenants/{id}/plan", h.setPlan)
		r.Get("/invoices", h.invoices)
		r.Get("/payments", h.payments)
		r.Post("/payments/{id}/verify", h.verifyPayment)
		r.Post("/credit-notes", h.issueCreditNote)
		r.Get("/credit-notes", h.creditNotes)
		r.Get("/plans", h.plans)
		r.Patch("/plans/{id}", h.updatePlan)
		r.Get("/system", h.system)
	})
}

type Stats struct {
	Tenants        int              `json:"tenants"`
	ActiveTenants  int              `json:"active_tenants"`
	Suspended      int              `json:"suspended_tenants"`
	NewLast30d     int              `json:"new_tenants_30d"`
	MRR            float64          `json:"mrr"`
	ARR            float64          `json:"arr"`
	PaidInvoices   int              `json:"paid_invoices"`
	OpenInvoices   int              `json:"open_invoices"`
	Outstanding    float64          `json:"outstanding_amount"`
	RevenueByMonth []RevenuePoint   `json:"revenue_by_month"`
	PlanMix        []PlanCount      `json:"plan_mix"`
	Usage          map[string]int64 `json:"usage_this_month"`
	Jobs           *queue.Stats     `json:"jobs"`
	Products       int              `json:"products"`
	Users          int              `json:"users"`
}

type RevenuePoint struct {
	Month   string  `json:"month"`
	Revenue float64 `json:"revenue"`
}

type PlanCount struct {
	PlanID string  `json:"plan_id"`
	Plan   string  `json:"plan"`
	Count  int     `json:"count"`
	MRR    float64 `json:"mrr"`
}

func (h *Handler) plans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.billing.AllPlans(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, plans, nil)
}

func (h *Handler) updatePlan(w http.ResponseWriter, r *http.Request) {
	var in billing.PlanUpdate
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id := chi.URLParam(r, "id")
	plan, err := h.billing.UpdatePlan(r.Context(), id, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "platform.plan_update", "plan", id, nil)
	httpx.OK(w, r, plan, nil)
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s := Stats{Usage: map[string]int64{}}
	err := h.db.QueryRowContext(ctx, `SELECT COUNT(*), SUM(status='active'), SUM(status='suspended'),
		SUM(created_at >= DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)) FROM tenants WHERE slug <> 'system'`).
		Scan(&s.Tenants, &s.ActiveTenants, &s.Suspended, &s.NewLast30d)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	_ = h.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(CASE WHEN s.billing_interval='yearly' THEN p.price_yearly/12 ELSE p.price_monthly END),0)
		FROM subscriptions s JOIN plans p ON p.id=s.plan_id
		JOIN tenants t ON t.id=s.tenant_id AND t.slug NOT IN ('system','platform')
		WHERE s.status IN ('active','past_due')`).Scan(&s.MRR)
	s.ARR = s.MRR * 12
	_ = h.db.QueryRowContext(ctx, `SELECT SUM(status='paid'), SUM(status='open'), COALESCE(SUM(CASE WHEN status='open' THEN total ELSE 0 END),0) FROM invoices`).
		Scan(&s.PaidInvoices, &s.OpenInvoices, &s.Outstanding)
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products WHERE deleted_at IS NULL`).Scan(&s.Products)
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE status='active' AND platform_admin=0`).Scan(&s.Users)
	var extractions, creditsUsed int64
	_ = h.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(used),0) FROM usage_counters WHERE metric='extractions'
		AND period_start=DATE_FORMAT(UTC_TIMESTAMP(3),'%Y-%m-01')`).Scan(&extractions)
	_ = h.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(-delta),0) FROM credit_ledger WHERE delta<0
		AND created_at >= DATE_FORMAT(UTC_TIMESTAMP(3),'%Y-%m-01')`).Scan(&creditsUsed)
	s.Usage["extractions"] = extractions
	s.Usage["credits_consumed"] = creditsUsed
	rows, err := h.db.QueryContext(ctx, `SELECT DATE_FORMAT(paid_at,'%Y-%m'), SUM(total) FROM invoices
		WHERE status='paid' AND paid_at >= DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 12 MONTH)
		GROUP BY DATE_FORMAT(paid_at,'%Y-%m') ORDER BY 1`)
	if err == nil {
		for rows.Next() {
			var p RevenuePoint
			if rows.Scan(&p.Month, &p.Revenue) == nil {
				s.RevenueByMonth = append(s.RevenueByMonth, p)
			}
		}
		_ = rows.Close()
	}
	prows, err := h.db.QueryContext(ctx, `SELECT p.id, p.name, COUNT(s.id),
		COALESCE(SUM(CASE WHEN s.billing_interval='yearly' THEN p.price_yearly/12 ELSE p.price_monthly END),0)
		FROM plans p LEFT JOIN subscriptions s ON s.plan_id=p.id AND s.status IN ('active','past_due')
		AND s.tenant_id NOT IN (SELECT id FROM tenants WHERE slug IN ('system','platform'))
		GROUP BY p.id, p.name ORDER BY p.sort_order`)
	if err == nil {
		for prows.Next() {
			var pc PlanCount
			if prows.Scan(&pc.PlanID, &pc.Plan, &pc.Count, &pc.MRR) == nil {
				s.PlanMix = append(s.PlanMix, pc)
			}
		}
		_ = prows.Close()
	}
	stats, _ := h.queue.Stats(ctx, "")
	s.Jobs = stats
	httpx.OK(w, r, s, nil)
}

type TenantRow struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	Slug          string     `json:"slug"`
	Plan          string     `json:"plan"`
	PlanName      string     `json:"plan_name"`
	Status        string     `json:"status"`
	SubStatus     string     `json:"subscription_status"`
	Interval      string     `json:"billing_interval"`
	PeriodEnd     string     `json:"current_period_end,omitempty"`
	MRR           float64    `json:"mrr"`
	Products      int        `json:"products"`
	Users         int        `json:"users"`
	Credits       int64      `json:"credits"`
	CreatedAt     time.Time  `json:"created_at"`
	SuspendedAt   *time.Time `json:"suspended_at,omitempty"`
	SuspendReason string     `json:"suspension_reason,omitempty"`
}

func (h *Handler) tenants(w http.ResponseWriter, r *http.Request) {
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	plan := strings.TrimSpace(r.URL.Query().Get("plan"))
	where := []string{"t.slug <> 'system'"}
	args := []any{}
	if q != "" {
		where = append(where, "(t.name LIKE ? OR t.slug LIKE ?)")
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	if status != "" {
		where = append(where, "t.status=?")
		args = append(args, status)
	}
	if plan != "" {
		where = append(where, "t.plan=?")
		args = append(args, plan)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM tenants t WHERE `+cond, args...).Scan(&total); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	args = append(args, perPage, (page-1)*perPage)
	rows, err := h.db.QueryContext(r.Context(), `SELECT t.id, t.name, t.slug, t.plan, COALESCE(p.name,'Free'),
		t.status, COALESCE(s.status,'none'), COALESCE(s.billing_interval,'monthly'), COALESCE(CAST(s.current_period_end AS CHAR),''),
		COALESCE(CASE WHEN s.billing_interval='yearly' THEN p.price_yearly/12 ELSE p.price_monthly END,0),
		(SELECT COUNT(*) FROM products pr WHERE pr.tenant_id=t.id AND pr.deleted_at IS NULL),
		(SELECT COUNT(*) FROM users u WHERE u.tenant_id=t.id AND u.status='active'),
		COALESCE((SELECT balance FROM credit_accounts c WHERE c.tenant_id=t.id),0),
		t.created_at, t.suspended_at, COALESCE(t.suspension_reason,'')
		FROM tenants t
		LEFT JOIN subscriptions s ON s.tenant_id=t.id
		LEFT JOIN plans p ON p.id=t.plan
		WHERE `+cond+` ORDER BY t.created_at DESC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []TenantRow{}
	for rows.Next() {
		var x TenantRow
		var suspended sql.NullTime
		if err := rows.Scan(&x.ID, &x.Name, &x.Slug, &x.Plan, &x.PlanName, &x.Status, &x.SubStatus, &x.Interval,
			&x.PeriodEnd, &x.MRR, &x.Products, &x.Users, &x.Credits, &x.CreatedAt, &suspended, &x.SuspendReason); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if suspended.Valid {
			t := suspended.Time
			x.SuspendedAt = &t
		}
		out = append(out, x)
	}
	httpx.OK(w, r, out, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) tenantDetail(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var x TenantRow
	var suspended sql.NullTime
	err := h.db.QueryRowContext(r.Context(), `SELECT t.id, t.name, t.slug, t.plan, COALESCE(p.name,'Free'), t.status,
		COALESCE(s.status,'none'), COALESCE(s.billing_interval,'monthly'), COALESCE(CAST(s.current_period_end AS CHAR),''),
		COALESCE(CASE WHEN s.billing_interval='yearly' THEN p.price_yearly/12 ELSE p.price_monthly END,0),
		(SELECT COUNT(*) FROM products pr WHERE pr.tenant_id=t.id AND pr.deleted_at IS NULL),
		(SELECT COUNT(*) FROM users u WHERE u.tenant_id=t.id AND u.status='active'),
		COALESCE((SELECT balance FROM credit_accounts c WHERE c.tenant_id=t.id),0),
		t.created_at, t.suspended_at, COALESCE(t.suspension_reason,'')
		FROM tenants t LEFT JOIN subscriptions s ON s.tenant_id=t.id LEFT JOIN plans p ON p.id=t.plan
		WHERE t.id=?`, id).
		Scan(&x.ID, &x.Name, &x.Slug, &x.Plan, &x.PlanName, &x.Status, &x.SubStatus, &x.Interval, &x.PeriodEnd,
			&x.MRR, &x.Products, &x.Users, &x.Credits, &x.CreatedAt, &suspended, &x.SuspendReason)
	if errors.Is(err, sql.ErrNoRows) {
		httpx.Fail(w, r, apperr.NotFound("tenant"))
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if suspended.Valid {
		t := suspended.Time
		x.SuspendedAt = &t
	}
	ent, _ := h.billing.ForTenant(r.Context(), id)
	sub, _ := h.billing.Subscription(r.Context(), id)
	httpx.OK(w, r, map[string]any{"tenant": x, "entitlements": ent, "subscription": sub}, nil)
}

func (h *Handler) suspend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) < 3 {
		httpx.Fail(w, r, apperr.InvalidField("reason", "a suspension reason is required"))
		return
	}
	id := chi.URLParam(r, "id")
	res, err := h.db.ExecContext(r.Context(), `UPDATE tenants SET status='suspended', suspended_at=UTC_TIMESTAMP(3),
		suspension_reason=?, updated_at=UTC_TIMESTAMP(3) WHERE id=? AND status<>'closed'`, reason, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, r, apperr.NotFound("tenant"))
		return
	}
	h.billing.Invalidate(id)
	audit.WriteAs(r.Context(), h.db, id, "", "platform", "tenant.suspend", "tenant", id, map[string]any{"reason": reason}, r)
	httpx.OK(w, r, map[string]any{"status": "suspended"}, nil)
}

func (h *Handler) reactivate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	res, err := h.db.ExecContext(r.Context(), `UPDATE tenants SET status='active', suspended_at=NULL,
		suspension_reason=NULL, updated_at=UTC_TIMESTAMP(3) WHERE id=? AND status='suspended'`, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, r, apperr.NotFound("tenant"))
		return
	}
	h.billing.Invalidate(id)
	audit.WriteAs(r.Context(), h.db, id, "", "platform", "tenant.reactivate", "tenant", id, nil, r)
	httpx.OK(w, r, map[string]any{"status": "active"}, nil)
}

func (h *Handler) setPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PlanID   string `json:"plan_id"`
		Interval string `json:"interval"`
		Reason   string `json:"reason"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.Reason) == "" {
		httpx.Fail(w, r, apperr.InvalidField("reason", "an audit reason is required for plan overrides"))
		return
	}
	id := chi.URLParam(r, "id")
	if _, err := h.billing.Plan(r.Context(), in.PlanID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.Interval != "yearly" {
		in.Interval = "monthly"
	}
	if err := h.billing.AdminSetPlan(r.Context(), id, in.PlanID, in.Interval); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, id, "", "platform", "tenant.plan_override", "tenant", id,
		map[string]any{"plan_id": in.PlanID, "interval": in.Interval, "reason": in.Reason}, r)
	sub, _ := h.billing.Subscription(r.Context(), id)
	httpx.OK(w, r, sub, nil)
}

func (h *Handler) invoices(w http.ResponseWriter, r *http.Request) {
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	var total int
	if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM invoices`).Scan(&total); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := h.db.QueryContext(r.Context(), `SELECT i.id, i.tenant_id, t.name, i.number, i.status, i.currency, i.total,
		i.description, i.billing_interval, i.issued_at, i.paid_at
		FROM invoices i JOIN tenants t ON t.id=i.tenant_id ORDER BY i.issued_at DESC LIMIT ? OFFSET ?`,
		perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, tenantID, tenantName, number, status, currency, desc, interval string
		var totalAmt float64
		var issued time.Time
		var paid sql.NullTime
		if err := rows.Scan(&id, &tenantID, &tenantName, &number, &status, &currency, &totalAmt, &desc, &interval, &issued, &paid); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		m := map[string]any{"id": id, "tenant_id": tenantID, "tenant_name": tenantName, "number": number,
			"status": status, "currency": currency, "total": totalAmt, "description": desc,
			"billing_interval": interval, "issued_at": issued}
		if paid.Valid {
			m["paid_at"] = paid.Time
		}
		out = append(out, m)
	}
	httpx.OK(w, r, out, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) payments(w http.ResponseWriter, r *http.Request) {
	var pending bool
	if r.URL.Query().Get("status") == "pending" {
		pending = true
	}
	query := `SELECT p.id, p.tenant_id, t.name, p.invoice_id, i.number, p.provider, COALESCE(p.provider_ref,''),
		p.method, p.amount, p.currency, p.status, p.verified_at, p.created_at
		FROM payments p JOIN invoices i ON i.id=p.invoice_id JOIN tenants t ON t.id=p.tenant_id`
	if pending {
		query += ` WHERE p.status='pending'`
	}
	query += ` ORDER BY p.created_at DESC LIMIT 200`
	rows, err := h.db.QueryContext(r.Context(), query)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, tenantID, tenantName, invoiceID, number, provider, ref, method, currency, status string
		var amount float64
		var verified sql.NullTime
		var created time.Time
		if err := rows.Scan(&id, &tenantID, &tenantName, &invoiceID, &number, &provider, &ref, &method,
			&amount, &currency, &status, &verified, &created); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		m := map[string]any{"id": id, "tenant_id": tenantID, "tenant_name": tenantName, "invoice_id": invoiceID,
			"invoice_number": number, "provider": provider, "provider_ref": ref, "method": method,
			"amount": amount, "currency": currency, "status": status, "created_at": created}
		if verified.Valid {
			m["verified_at"] = verified.Time
		}
		out = append(out, m)
	}
	httpx.OK(w, r, out, nil)
}

func (h *Handler) verifyPayment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TenantID string `json:"tenant_id"`
		Evidence string `json:"evidence"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.TenantID) == "" {
		httpx.Fail(w, r, apperr.InvalidField("tenant_id", "tenant_id is required"))
		return
	}
	p, ok := identity.From(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.ErrUnauthorized)
		return
	}
	pay, err := h.billing.VerifyManualPayment(r.Context(), in.TenantID, chi.URLParam(r, "id"), in.Evidence, p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, in.TenantID, p.UserID, "platform", "payment.verify_manual", "payment", pay.ID,
		map[string]any{"evidence": in.Evidence, "amount": pay.Amount}, r)
	httpx.OK(w, r, pay, nil)
}

func (h *Handler) issueCreditNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TenantID  string  `json:"tenant_id"`
		Amount    float64 `json:"amount"`
		Currency  string  `json:"currency"`
		Reason    string  `json:"reason"`
		InvoiceID string  `json:"invoice_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if strings.TrimSpace(in.TenantID) == "" {
		httpx.Fail(w, r, apperr.InvalidField("tenant_id", "tenant_id is required"))
		return
	}
	p, ok := identity.From(r.Context())
	if !ok {
		httpx.Fail(w, r, apperr.ErrUnauthorized)
		return
	}
	note, err := h.billing.IssueCreditNote(r.Context(), in.TenantID, in.Amount, in.Currency, in.Reason, in.InvoiceID, p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.WriteAs(r.Context(), h.db, in.TenantID, p.UserID, "platform", "billing.credit_note", "credit_note", note.ID,
		map[string]any{"amount": note.Amount, "reason": note.Reason}, r)
	httpx.Created(w, r, note)
}

func (h *Handler) creditNotes(w http.ResponseWriter, r *http.Request) {
	tenantID := strings.TrimSpace(r.URL.Query().Get("tenant_id"))
	if tenantID == "" {
		httpx.Fail(w, r, apperr.InvalidField("tenant_id", "tenant_id is required"))
		return
	}
	notes, err := h.billing.CreditNotes(r.Context(), tenantID, httpx.QueryInt(r.URL.Query(), "limit", 50))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	balance, _ := h.billing.BillingCreditBalance(r.Context(), tenantID)
	httpx.OK(w, r, map[string]any{"balance": balance, "credit_notes": notes}, nil)
}

func (h *Handler) system(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	stats, err := h.queue.Stats(ctx, "")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var dbOK int
	dberr := h.db.QueryRowContext(ctx, `SELECT 1`).Scan(&dbOK)
	var failed24h int
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status IN ('failed','dead')
		AND updated_at >= DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 24 HOUR)`).Scan(&failed24h)
	var webhookErrors int
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM webhook_events WHERE error IS NOT NULL
		AND received_at >= DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 24 HOUR)`).Scan(&webhookErrors)
	httpx.OK(w, r, map[string]any{
		"database_ok": dberr == nil, "queue": stats, "failed_jobs_24h": failed24h,
		"webhook_errors_24h": webhookErrors, "server_time": time.Now().UTC(),
		"version": "1.0.0", "environment": "runtime",
	}, nil)
}
