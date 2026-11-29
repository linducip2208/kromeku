package commerce

import (
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(svc *Service, db *sql.DB) *Handler { return &Handler{svc: svc, db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/orders", func(r chi.Router) {
		r.Get("/", h.listOrders)
		r.Post("/", h.createOrder)
		r.Get("/{id}", h.getOrder)
		r.Patch("/{id}/status", h.orderStatus)
		r.Patch("/{id}/shipping", h.orderShipping)
	})
	r.Route("/purchases", func(r chi.Router) {
		r.Get("/", h.listPurchases)
		r.Post("/", h.createPurchase)
		r.Get("/{id}", h.getPurchase)
		r.Post("/{id}/receive", h.receivePurchase)
		r.Post("/{id}/cancel", h.cancelPurchase)
	})
	r.Route("/sales", func(r chi.Router) {
		r.Get("/", h.listSales)
		r.Post("/", h.createSale)
		r.Get("/{id}", h.getSale)
	})
	r.Route("/inventory", func(r chi.Router) {
		r.Get("/", h.listInventory)
		r.Post("/", h.createInventory)
		r.Get("/low-stock", h.lowStock)
		r.Get("/movements", h.movements)
		r.Post("/{id}/adjust", h.adjustInventory)
	})
	r.Route("/expenses", func(r chi.Router) {
		r.Get("/", h.listExpenses)
		r.Post("/", h.createExpense)
		r.Delete("/{id}", h.deleteExpense)
	})
	r.Route("/pos-integrations", func(r chi.Router) {
		r.Get("/", h.listPOS)
		r.Post("/", h.createPOS)
		r.Patch("/{id}", h.updatePOS)
		r.Delete("/{id}", h.deletePOS)
	})
	r.Get("/finance/pnl", h.pnl)
}

func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	from, to := parseRange(r)
	list, total, err := h.svc.ListOrders(r.Context(), p.TenantID, r.URL.Query().Get("store_id"),
		r.URL.Query().Get("status"), strings.TrimSpace(r.URL.Query().Get("q")), from, to, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var in OrderInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	o, err := h.svc.CreateOrder(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "order.create", "order", o.ID, map[string]any{"total": o.Total, "status": o.Status})
	httpx.Created(w, r, o)
}

func (h *Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	o, err := h.svc.GetOrder(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, o, nil)
}

func (h *Handler) orderStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	o, err := h.svc.UpdateOrderStatus(r.Context(), p.TenantID, chi.URLParam(r, "id"), in.Status)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "order.status", "order", o.ID, map[string]any{"status": in.Status})
	httpx.OK(w, r, o, nil)
}

func (h *Handler) orderShipping(w http.ResponseWriter, r *http.Request) {
	var in ShippingInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	o, err := h.svc.UpdateShipping(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "order.shipping", "order", o.ID, map[string]any{
		"carrier": in.Carrier, "tracking_number": in.TrackingNumber, "status": in.Status,
	})
	httpx.OK(w, r, o, nil)
}

func (h *Handler) listPurchases(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListPurchases(r.Context(), p.TenantID, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) createPurchase(w http.ResponseWriter, r *http.Request) {
	var in PurchaseInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	pur, err := h.svc.CreatePurchase(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "purchase.create", "purchase", pur.ID, map[string]any{"total": pur.Total})
	httpx.Created(w, r, pur)
}

func (h *Handler) getPurchase(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	pur, err := h.svc.GetPurchase(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, pur, nil)
}

func (h *Handler) receivePurchase(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	pur, err := h.svc.ReceivePurchase(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "purchase.receive", "purchase", pur.ID, nil)
	httpx.OK(w, r, pur, nil)
}

func (h *Handler) cancelPurchase(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	pur, err := h.svc.CancelPurchase(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "purchase.cancel", "purchase", pur.ID, nil)
	httpx.OK(w, r, pur, nil)
}

func (h *Handler) listSales(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	from, to := parseRange(r)
	list, total, err := h.svc.ListSales(r.Context(), p.TenantID, from, to, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) createSale(w http.ResponseWriter, r *http.Request) {
	var in SaleInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	sale, err := h.svc.CreateSale(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "sale.create", "sale", sale.ID, map[string]any{"net": sale.Net, "channel": sale.Channel})
	httpx.Created(w, r, sale)
}

func (h *Handler) getSale(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	sale, err := h.svc.GetSale(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, sale, nil)
}

func (h *Handler) listInventory(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListInventory(r.Context(), p.TenantID, r.URL.Query().Get("store_id"),
		strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("low_stock") == "true", perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) lowStock(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListInventory(r.Context(), p.TenantID, r.URL.Query().Get("store_id"), "", true, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) createInventory(w http.ResponseWriter, r *http.Request) {
	var in InventoryInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	it, err := h.svc.CreateInventoryItem(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "inventory.create", "inventory_item", it.ID, map[string]any{"sku": it.SKU})
	httpx.Created(w, r, it)
}

func (h *Handler) adjustInventory(w http.ResponseWriter, r *http.Request) {
	var in AdjustInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	it, err := h.svc.AdjustInventory(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "inventory.adjust", "inventory_item", it.ID, map[string]any{"type": in.Type, "qty": in.Qty})
	httpx.OK(w, r, it, nil)
}

func (h *Handler) movements(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.Movements(r.Context(), p.TenantID, r.URL.Query().Get("item_id"), perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) listExpenses(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	from, to := parseRange(r)
	list, total, err := h.svc.ListExpenses(r.Context(), p.TenantID, from, to, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) createExpense(w http.ResponseWriter, r *http.Request) {
	var in ExpenseInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	e, err := h.svc.CreateExpense(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "expense.create", "expense", e.ID, map[string]any{"amount": e.Amount, "category": e.Category})
	httpx.Created(w, r, e)
}

func (h *Handler) deleteExpense(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.DeleteExpense(r.Context(), p.TenantID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "expense.delete", "expense", chi.URLParam(r, "id"), nil)
	httpx.NoContent(w)
}

func (h *Handler) listPOS(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.svc.ListPOS(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) createPOS(w http.ResponseWriter, r *http.Request) {
	var in POSInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	pos, err := h.svc.CreatePOS(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "pos.create", "pos_integration", pos.ID, map[string]any{"provider": pos.Provider})
	httpx.Created(w, r, pos)
}

func (h *Handler) updatePOS(w http.ResponseWriter, r *http.Request) {
	var in POSInput
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	pos, err := h.svc.UpdatePOS(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "pos.update", "pos_integration", pos.ID, nil)
	httpx.OK(w, r, pos, nil)
}

func (h *Handler) deletePOS(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.DeletePOS(r.Context(), p.TenantID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "pos.delete", "pos_integration", chi.URLParam(r, "id"), nil)
	httpx.NoContent(w)
}

func (h *Handler) pnl(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	from, to := parseRange(r)
	out, err := h.svc.ProfitAndLoss(r.Context(), p.TenantID, from, to)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, out, nil)
}

func parseRange(r *http.Request) (time.Time, time.Time) {
	q := r.URL.Query()
	var from, to time.Time
	if v := q.Get("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			from = t
		}
	}
	if v := q.Get("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err == nil {
			to = t
		}
	}
	return from, to
}

var _ = apperr.ErrNotFound
