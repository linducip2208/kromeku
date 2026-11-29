package extraction

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/audit"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/queue"
)

type JobsHandler struct {
	q  *queue.Queue
	db *sql.DB
}

func NewJobsHandler(q *queue.Queue, db *sql.DB) *JobsHandler { return &JobsHandler{q: q, db: db} }

func (h *JobsHandler) Routes(r chi.Router) {
	r.Route("/extraction-jobs", func(r chi.Router) {
		r.Get("/", h.list)
		r.Get("/stats", h.stats)
		r.Get("/{id}", h.get)
		r.Post("/{id}/cancel", h.cancel)
		r.Post("/{id}/retry", h.retry)
	})
}

func (h *JobsHandler) list(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	types := []string{"extraction.url"}
	if t := r.URL.Query().Get("type"); t != "" {
		types = []string{t}
	}
	jobs, total, err := h.q.List(r.Context(), p.TenantID, types, r.URL.Query().Get("status"), r.URL.Query().Get("session_id"), perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, jobs, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *JobsHandler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	job, err := h.q.Get(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, job, nil)
}

func (h *JobsHandler) cancel(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.q.Cancel(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "job.cancel", "job", id, nil)
	job, _ := h.q.Get(r.Context(), p.TenantID, id)
	httpx.OK(w, r, job, nil)
}

func (h *JobsHandler) retry(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.q.Retry(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "job.retry", "job", id, nil)
	job, _ := h.q.Get(r.Context(), p.TenantID, id)
	httpx.OK(w, r, job, nil)
}

func (h *JobsHandler) stats(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	stats, err := h.q.Stats(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, stats, nil)
}

var _ = http.StatusOK
