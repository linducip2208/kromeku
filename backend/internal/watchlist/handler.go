package watchlist

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) Routes(r chi.Router) {
	r.Get("/watchlist", h.list)
	r.Get("/products/{id}/watch", h.get)
	r.Put("/products/{id}/watch", h.set)
	r.Delete("/products/{id}/watch", h.remove)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	items, err := h.svc.List(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, items, nil)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	watch, err := h.svc.Get(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, watch, nil)
}

func (h *Handler) set(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IntervalHours int   `json:"interval_hours"`
		Enabled       *bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.IntervalHours == 0 {
		in.IntervalHours = 24
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	p := identity.Must(r.Context())
	watch, err := h.svc.Set(r.Context(), p.TenantID, chi.URLParam(r, "id"), in.IntervalHours, enabled)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, watch, nil)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.Delete(r.Context(), p.TenantID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
