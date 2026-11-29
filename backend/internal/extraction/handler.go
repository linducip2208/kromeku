package extraction

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"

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
	r.Post("/extractions", h.extract)
	r.Post("/extractions/preview", h.preview)
	r.Post("/extractions/batch", h.batch)
	r.Get("/extractions/sessions", h.sessions)
	r.Get("/extractions/sessions/{id}", h.session)
	r.Post("/extractions/sessions/{id}/pause", h.sessionAction("pause"))
	r.Post("/extractions/sessions/{id}/resume", h.sessionAction("resume"))
	r.Post("/extractions/sessions/{id}/cancel", h.sessionAction("cancel"))
	r.Get("/extractions/history", h.history)
	r.Get("/connectors/health", h.adapterHealth)
}

func (h *Handler) adapterHealth(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.svc.AdapterHealth(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) extract(w http.ResponseWriter, r *http.Request) {
	var in ExtractInput
	if err := httpx.DecodeJSON(w, r, &in, 10<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	res, sess, err := h.svc.ExtractOne(r.Context(), p.TenantID, p.UserID, in.SourceID, in.Connector, in.URL, in.HTML)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "extraction.single", "product", res.Product.ID, map[string]any{
		"url": in.URL, "created": res.Created, "connector": in.Connector,
	})
	httpx.OK(w, r, map[string]any{"product": res.Product, "session": sess, "created": res.Created}, nil)
}

func (h *Handler) preview(w http.ResponseWriter, r *http.Request) {
	var in ExtractInput
	if err := httpx.DecodeJSON(w, r, &in, 10<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	build, norm, err := h.svc.ExtractPage(r.Context(), p.TenantID, in.SourceID, in.Connector, in.URL, []byte(in.HTML), "text/html")
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, PreviewResult{
		Product: build.Product, CanonicalURL: norm.CanonicalURL, URLHash: norm.URLHash, Slug: norm.Slug,
		QualityScore: norm.QualityScore, MissingFields: norm.MissingFields, DiscountPct: norm.DiscountPct,
		Connector: build.Connector, ConnectorVersion: build.Version, Warnings: build.Product.Warnings,
	}, nil)
}

func (h *Handler) batch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URLs      []string `json:"urls"`
		SourceID  string   `json:"source_id,omitempty"`
		Connector string   `json:"connector,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	qs, err := h.svc.EnqueueBatch(r.Context(), p.TenantID, p.UserID, in.SourceID, in.Connector, in.URLs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.Created(w, r, qs)
}

func (h *Handler) sessions(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListSessions(r.Context(), p.TenantID, r.URL.Query().Get("status"), r.URL.Query().Get("mode"), perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListSessions(r.Context(), p.TenantID, "", "", perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	sess, err := h.svc.GetSession(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	jobs, err := h.svc.SessionJobs(r.Context(), p.TenantID, sess.ID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"session": sess, "jobs": jobs}, nil)
}

func (h *Handler) sessionAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := identity.Must(r.Context())
		id := chi.URLParam(r, "id")
		if err := h.svc.SetSessionStatus(r.Context(), p.TenantID, id, action); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		audit.Write(r.Context(), h.db, r, "extraction.session_"+action, "extraction_session", id, nil)
		sess, _ := h.svc.GetSession(r.Context(), p.TenantID, id)
		httpx.OK(w, r, sess, nil)
	}
}
