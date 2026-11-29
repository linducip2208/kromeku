package products

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/domain"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(svc *Service, db *sql.DB) *Handler { return &Handler{svc: svc, db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/products", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.ingest)
		r.Get("/stats", h.stats)
		r.Get("/review-queue", h.reviewQueue)
		r.Post("/bulk", h.bulk)
		r.Get("/{id}", h.get)
		r.Patch("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Get("/{id}/history", h.history)
		r.Get("/{id}/price-history", h.priceHistory)
		r.Get("/{id}/duplicates", h.duplicates)
		r.Post("/{id}/merge", h.merge)
	})
}

type ingestBody struct {
	domain.Product
	SourceID string `json:"source_id,omitempty"`
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	var body ingestBody
	if err := httpx.DecodeJSON(w, r, &body, 2<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	var sourceID *string
	if strings.TrimSpace(body.SourceID) != "" {
		sid := strings.TrimSpace(body.SourceID)
		var exists int
		if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM sources WHERE tenant_id=? AND id=?`, p.TenantID, sid).Scan(&exists); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if exists == 0 {
			httpx.Fail(w, r, validationErr("source_id", "source not found"))
			return
		}
		sourceID = &sid
	}
	res, normalized, err := h.svc.Ingest(r.Context(), p.TenantID, sourceID, Actor{UserID: p.UserID, Type: p.ActorType}, &body.Product, true)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "product.ingest", "product", res.Product.ID, map[string]any{
		"created": res.Created, "quality_score": normalized.QualityScore, "connector": body.Connector,
	})
	payload := map[string]any{
		"product":        res.Product,
		"created":        res.Created,
		"updated_fields": res.UpdatedFields,
		"quality_score":  normalized.QualityScore,
		"missing_fields": normalized.MissingFields,
		"duplicate_of":   res.DuplicateOfID,
	}
	if res.Created {
		httpx.Created(w, r, payload)
		return
	}
	httpx.OK(w, r, payload, nil)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	q := r.URL.Query()
	page, perPage, _ := httpx.ParsePagination(q)
	f := ListFilter{
		Query:          strings.TrimSpace(q.Get("q")),
		SourceID:       q.Get("source_id"),
		CategoryID:     q.Get("category_id"),
		BrandID:        q.Get("brand_id"),
		SellerID:       q.Get("seller_id"),
		Status:         q.Get("status"),
		StockStatus:    q.Get("stock_status"),
		Connector:      q.Get("connector"),
		MinPrice:       httpx.QueryFloat(q, "min_price"),
		MaxPrice:       httpx.QueryFloat(q, "max_price"),
		Sort:           q.Get("sort"),
		Order:          q.Get("order"),
		Page:           page,
		PerPage:        perPage,
		IncludeDeleted: q.Get("include_deleted") == "true",
	}
	if v := q.Get("min_quality"); v != "" {
		if n := httpx.QueryInt(q, "min_quality", -1); n >= 0 {
			f.MinQuality = &n
		}
	}
	list, total, err := h.svc.List(r.Context(), p.TenantID, f)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	prod, err := h.svc.Get(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, prod, nil)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var in UpdateInput
	if err := httpx.DecodeJSON(w, r, &in, 1<<20); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	prod, err := h.svc.Update(r.Context(), p.TenantID, chi.URLParam(r, "id"), in, Actor{UserID: p.UserID, Type: p.ActorType})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "product.update", "product", prod.ID, nil)
	httpx.OK(w, r, prod, nil)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), p.TenantID, id, Actor{UserID: p.UserID, Type: p.ActorType}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "product.delete", "product", id, nil)
	httpx.NoContent(w)
}

func (h *Handler) bulk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 256<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	n, err := h.svc.Bulk(r.Context(), p.TenantID, in.IDs, in.Action, Actor{UserID: p.UserID, Type: p.ActorType})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "product.bulk_"+in.Action, "product", "", map[string]any{"count": n})
	httpx.OK(w, r, map[string]any{"affected": n}, nil)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	entries, err := h.svc.History(r.Context(), p.TenantID, chi.URLParam(r, "id"), page, perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, entries, nil)
}

func (h *Handler) priceHistory(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	limit := httpx.QueryInt(r.URL.Query(), "limit", 90)
	points, err := h.svc.PriceHistory(r.Context(), p.TenantID, chi.URLParam(r, "id"), limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, points, nil)
}

func (h *Handler) reviewQueue(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	limit := httpx.QueryInt(r.URL.Query(), "limit", 100)
	items, total, err := h.svc.ReviewQueue(r.Context(), p.TenantID, limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, map[string]any{"items": items, "total": total}, nil)
}

func (h *Handler) duplicates(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.svc.Duplicates(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) merge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TargetID string `json:"target_id"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.TargetID == "" {
		httpx.Fail(w, r, validationErr("target_id", "target_id is required"))
		return
	}
	p := identity.Must(r.Context())
	if err := h.svc.Merge(r.Context(), p.TenantID, chi.URLParam(r, "id"), in.TargetID, Actor{UserID: p.UserID, Type: p.ActorType}); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "product.merge", "product", in.TargetID, map[string]any{"source_id": chi.URLParam(r, "id")})
	httpx.NoContent(w)
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	s, err := h.svc.Stats(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, s, nil)
}

func validationErr(field, msg string) error { return apperr.InvalidField(field, msg) }
