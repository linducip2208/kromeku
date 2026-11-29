package billing

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpapi"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(svc *Service, db *sql.DB) *Handler { return &Handler{svc: svc, db: db} }

func (h *Handler) PublicRoutes(r chi.Router) {
	r.Post("/webhooks/payments/{provider}", h.webhook)
}

func (h *Handler) Routes(r chi.Router) {
	r.Get("/plans", h.plans)
	r.Get("/billing/config", h.config)
	r.Get("/billing/change-preview", h.changePreview)
	r.Get("/billing/credits", h.billingCredits)
	r.Get("/billing/addons", h.addons)
	r.With(httpapi.RequirePermission("billing:manage")).Post("/billing/addons/checkout", h.checkoutAddon)
	r.Get("/subscriptions", h.subscription)
	r.With(httpapi.RequirePermission("billing:manage")).Post("/subscriptions/checkout", h.checkout)
	r.With(httpapi.RequirePermission("billing:manage")).Post("/subscriptions/cancel", h.cancel)
	r.Get("/invoices", h.invoices)
	r.Get("/invoices/{id}", h.invoice)
	r.Get("/invoices/{id}/pdf", h.invoicePDF)
	r.Get("/payments", h.payments)
	r.Get("/usage", h.usage)
	r.Get("/usage/credits", h.credits)
}

func (h *Handler) config(w http.ResponseWriter, r *http.Request) {
	rate := 0.0
	if h.svc.cfg != nil {
		rate = h.svc.cfg.TaxRatePercent
	}
	httpx.OK(w, r, map[string]any{"tax_rate_percent": rate}, nil)
}

func (h *Handler) plans(w http.ResponseWriter, r *http.Request) {
	plans, err := h.svc.Plans(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, plans, nil)
}

func (h *Handler) subscription(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	sub, err := h.svc.Subscription(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ent, err := h.svc.ForTenant(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	balance, _ := h.svc.CreditBalance(r.Context(), p.TenantID)
	moneyCredit, _ := h.svc.BillingCreditBalance(r.Context(), p.TenantID)
	httpx.OK(w, r, map[string]any{"subscription": sub, "entitlements": ent,
		"credits_balance": balance, "billing_credit_balance": moneyCredit}, nil)
}

func (h *Handler) changePreview(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	planID := strings.TrimSpace(r.URL.Query().Get("plan_id"))
	if planID == "" {
		httpx.Fail(w, r, apperr.InvalidField("plan_id", "plan_id is required"))
		return
	}
	preview, err := h.svc.ChangePreview(r.Context(), p.TenantID, planID, r.URL.Query().Get("interval"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, preview, nil)
}

func (h *Handler) billingCredits(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	balance, err := h.svc.BillingCreditBalance(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	history, err := h.svc.BillingCreditHistory(r.Context(), p.TenantID, httpx.QueryInt(r.URL.Query(), "limit", 50))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	notes, err := h.svc.CreditNotes(r.Context(), p.TenantID, 50)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"balance": balance, "entries": history, "credit_notes": notes}, nil)
}

func (h *Handler) checkout(w http.ResponseWriter, r *http.Request) {
	var in CheckoutInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	res, err := h.svc.Checkout(r.Context(), p.TenantID, p.UserID, p.Email, p.Name, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "billing.checkout", "invoice", invoiceID(res.Invoice), map[string]any{
		"plan_id": in.PlanID, "interval": in.Interval, "scheduled": res.Scheduled,
	})
	httpx.Created(w, r, res)
}

func invoiceID(inv *Invoice) string {
	if inv == nil {
		return ""
	}
	return inv.ID
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.CancelSubscription(r.Context(), p.TenantID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "billing.cancel", "subscription", p.TenantID, nil)
	sub, _ := h.svc.Subscription(r.Context(), p.TenantID)
	httpx.OK(w, r, sub, nil)
}

func (h *Handler) invoices(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.Invoices(r.Context(), p.TenantID, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) invoice(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	inv, err := h.svc.Invoice(r.Context(), p.TenantID, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, inv, nil)
}

func (h *Handler) invoicePDF(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	inv, err := h.svc.Invoice(r.Context(), p.TenantID, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	pdf, err := h.svc.InvoicePDF(r.Context(), p.TenantID, id)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="`+inv.Number+`.pdf"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf) // #nosec G705 -- PDF bytes served with application/pdf and nosniff
}

func (h *Handler) payments(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.Payments(r.Context(), p.TenantID, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) usage(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	summary, err := h.svc.UsageSummary(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ledger, _ := h.svc.CreditHistory(r.Context(), p.TenantID, 20)
	httpx.OK(w, r, map[string]any{"usage": summary, "credit_history": ledger}, nil)
}

func (h *Handler) credits(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	balance, err := h.svc.CreditBalance(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	history, err := h.svc.CreditHistory(r.Context(), p.TenantID, httpx.QueryInt(r.URL.Query(), "limit", 50))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"balance": balance, "entries": history}, nil)
}

func (h *Handler) addons(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.Addons(r.Context())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) checkoutAddon(w http.ResponseWriter, r *http.Request) {
	var in AddonCheckoutInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	res, err := h.svc.CheckoutAddon(r.Context(), p.TenantID, p.UserID, p.Email, p.Name, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "billing.addon_checkout", "invoice", invoiceID(res.Invoice), map[string]any{
		"addon_id": in.AddonID, "quantity": in.Quantity,
	})
	httpx.Created(w, r, res)
}

func (h *Handler) webhook(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(chi.URLParam(r, "provider"))
	body, err := readLimited(r, 1<<20)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	res, err := h.svc.HandleWebhook(r.Context(), provider, r.Header, body)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, res, nil)
}
