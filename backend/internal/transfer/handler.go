package transfer

import (
	"database/sql"
	"net/http"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/products"
	"universalscraper/internal/queue"
)

type Handler struct {
	svc   *Service
	queue *queue.Queue
	db    *sql.DB
}

func NewHandler(svc *Service, q *queue.Queue, db *sql.DB) *Handler {
	return &Handler{svc: svc, queue: q, db: db}
}

func (h *Handler) Routes(r chi.Router) {
	h.ImportRoutes(r)
	h.ExportRoutes(r)
}

func (h *Handler) ImportRoutes(r chi.Router) {
	r.Route("/imports", func(r chi.Router) {
		r.Get("/", h.listImports)
		r.Post("/", h.createImport)
		r.Get("/{id}", h.getImport)
	})
}

func (h *Handler) ExportRoutes(r chi.Router) {
	r.Route("/exports", func(r chi.Router) {
		r.Get("/", h.listExports)
		r.Post("/", h.createExport)
		r.Get("/{id}", h.getExport)
		r.Get("/{id}/download", h.download)
		r.Delete("/{id}", h.deleteExport)
	})
}

func (h *Handler) createImport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Format   string `json:"format"`
		FileName string `json:"file_name"`
		Content  string `json:"content"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 12<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	imp, err := h.svc.CreateImport(r.Context(), p.TenantID, p.UserID, in.Format, in.FileName, []byte(in.Content))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	job, _, err := h.queue.Enqueue(r.Context(), queue.EnqueueInput{
		TenantID: p.TenantID, Queue: "imports", Type: "import.products", MaxAttempts: 2,
		Payload: map[string]any{"import_id": imp.ID, "path": h.svc.ImportPath(p.TenantID, imp.ID, imp.Format)},
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.Created(w, r, map[string]any{"import": imp, "job_id": job.ID})
}

func (h *Handler) listImports(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListImports(r.Context(), p.TenantID, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) getImport(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	imp, err := h.svc.GetImport(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, imp, nil)
}

func (h *Handler) createExport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Format  string `json:"format"`
		Filters struct {
			Query      string   `json:"q"`
			SourceID   string   `json:"source_id"`
			CategoryID string   `json:"category_id"`
			BrandID    string   `json:"brand_id"`
			Status     string   `json:"status"`
			MinPrice   *float64 `json:"min_price"`
			MaxPrice   *float64 `json:"max_price"`
			Sort       string   `json:"sort"`
			Order      string   `json:"order"`
		} `json:"filters"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	f := products.ListFilter{
		Query: in.Filters.Query, SourceID: in.Filters.SourceID, CategoryID: in.Filters.CategoryID,
		BrandID: in.Filters.BrandID, Status: in.Filters.Status, MinPrice: in.Filters.MinPrice,
		MaxPrice: in.Filters.MaxPrice, Sort: in.Filters.Sort, Order: in.Filters.Order,
	}
	exp, err := h.svc.CreateExport(r.Context(), p.TenantID, p.UserID, in.Format, f)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	job, _, err := h.queue.Enqueue(r.Context(), queue.EnqueueInput{
		TenantID: p.TenantID, Queue: "exports", Type: "export.products", MaxAttempts: 2,
		Payload: map[string]any{"export_id": exp.ID},
	})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.Created(w, r, map[string]any{"export": exp, "job_id": job.ID})
}

func (h *Handler) listExports(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	list, total, err := h.svc.ListExports(r.Context(), p.TenantID, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) getExport(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	exp, err := h.svc.GetExport(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, exp, nil)
}

func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	exp, file, err := h.svc.ExportFile(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer file.Close()
	ctype := "text/csv; charset=utf-8"
	if exp.Format == "json" {
		ctype = "application/json"
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", `attachment; filename="products-`+exp.ID+`.`+exp.Format+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	file.ServeHTTP(w, r)
}

func (h *Handler) deleteExport(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.DeleteExport(r.Context(), p.TenantID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}
