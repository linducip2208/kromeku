package woocommerce

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"time"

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

func (h *Handler) Routes(r chi.Router) {
	r.Get("/woocommerce/stores", h.listStores)
	r.Get("/woocommerce/stores/{id}", h.getStore)
	r.Get("/woocommerce/stores/{id}/categories", h.categories)
	r.Get("/woocommerce/stores/{id}/category-suggestions", h.categorySuggestions)
	r.Get("/woocommerce/stores/{id}/mappings", h.listMappings)
	r.Get("/woocommerce/products", h.listProductMaps)
	r.Get("/woocommerce/stats", h.stats)

	r.With(httpapi.RequirePermission("stores:manage")).Get("/woocommerce/stores/{id}/access", h.listAccess)
	r.With(httpapi.RequirePermission("stores:manage")).Put("/woocommerce/stores/{id}/access", h.setAccess)
	r.With(httpapi.RequirePermission("stores:manage")).Delete("/woocommerce/stores/{id}/access/{userID}", h.removeAccess)

	r.With(httpapi.RequirePermission("publish:execute")).Post("/woocommerce/preflight", h.preflight)
	r.With(httpapi.RequirePermission("publish:execute")).Post("/woocommerce/diff", h.diff)

	r.With(httpapi.RequirePermission("stores:manage")).Post("/woocommerce/stores", h.createStore)
	r.With(httpapi.RequirePermission("stores:manage")).Patch("/woocommerce/stores/{id}", h.updateStore)
	r.With(httpapi.RequirePermission("stores:manage")).Delete("/woocommerce/stores/{id}", h.deleteStore)
	r.With(httpapi.RequirePermission("stores:manage")).Post("/woocommerce/stores/{id}/test", h.testStore)
	r.With(httpapi.RequirePermission("stores:manage")).Post("/woocommerce/stores/{id}/mappings", h.mapCategory)
	r.With(httpapi.RequirePermission("stores:manage")).Delete("/woocommerce/stores/{id}/mappings/{mappingID}", h.deleteMapping)
	r.With(httpapi.RequirePermission("publish:execute")).Post("/woocommerce/publish", h.publish)
	r.With(httpapi.RequirePermission("publish:execute")).Post("/woocommerce/sync", h.sync)
	r.With(httpapi.RequirePermission("publish:execute")).Post("/woocommerce/stores/{id}/products/{productID}/unpublish", h.unpublish)
}

func (h *Handler) listStores(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.svc.ListStores(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	list, err = h.filterStores(r.Context(), p, list)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) getStore(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, chi.URLParam(r, "id"), "view") {
		return
	}
	st, err := h.svc.GetStore(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, st, nil)
}

func (h *Handler) createStore(w http.ResponseWriter, r *http.Request) {
	var in StoreInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	st, err := h.svc.CreateStore(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_create", "woocommerce_store", st.ID, map[string]any{"name": st.Name})
	httpx.Created(w, r, st)
}

func (h *Handler) updateStore(w http.ResponseWriter, r *http.Request) {
	var in StoreInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	st, err := h.svc.UpdateStore(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_update", "woocommerce_store", st.ID, nil)
	httpx.OK(w, r, st, nil)
}

func (h *Handler) deleteStore(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteStore(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_delete", "woocommerce_store", id, nil)
	httpx.NoContent(w)
}

func (h *Handler) testStore(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	start := time.Now()
	latency, err := h.svc.TestConnection(r.Context(), p.TenantID, id)
	if err != nil {
		audit.Write(r.Context(), h.db, r, "woocommerce.store_test_failed", "woocommerce_store", id, map[string]any{"error": truncate(err.Error(), 300)})
		httpx.Fail(w, r, apperr.New(502, "woocommerce_unreachable", "WooCommerce rejected the connection: "+err.Error()))
		return
	}
	if latency == 0 {
		latency = time.Since(start)
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_test", "woocommerce_store", id, nil)
	httpx.OK(w, r, map[string]any{"ok": true, "latency_ms": latency.Milliseconds()}, nil)
}

func (h *Handler) categories(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, chi.URLParam(r, "id"), "view") {
		return
	}
	categories, err := h.svc.Categories(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, categories, nil)
}

func (h *Handler) categorySuggestions(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, chi.URLParam(r, "id"), "view") {
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := h.svc.SuggestCategories(r.Context(), p.TenantID, chi.URLParam(r, "id"),
		q.Get("source_category"), q.Get("title"), limit)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) preflight(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StoreID    string   `json:"store_id"`
		ProductIDs []string `json:"product_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.StoreID == "" || len(in.ProductIDs) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "select a store and at least one product"))
		return
	}
	if len(in.ProductIDs) > 500 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "maximum 500 products per request"))
		return
	}
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, in.StoreID, "publish") {
		return
	}
	results, err := h.svc.Preflight(r.Context(), p.TenantID, in.StoreID, in.ProductIDs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, results, nil)
}

func (h *Handler) diff(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StoreID    string   `json:"store_id"`
		ProductIDs []string `json:"product_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if in.StoreID == "" || len(in.ProductIDs) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "select a store and at least one product"))
		return
	}
	if len(in.ProductIDs) > 100 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "maximum 100 products per diff"))
		return
	}
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, in.StoreID, "view") {
		return
	}
	results, err := h.svc.Diff(r.Context(), p.TenantID, in.StoreID, in.ProductIDs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, results, nil)
}

func (h *Handler) listMappings(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if !h.requireStoreAccess(w, r, chi.URLParam(r, "id"), "view") {
		return
	}
	maps, err := h.svc.ListCategoryMaps(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, maps, nil)
}

func (h *Handler) mapCategory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SourceCategory     string `json:"source_category"`
		RemoteCategoryID   int64  `json:"remote_category_id"`
		RemoteCategoryName string `json:"remote_category_name"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	m, err := h.svc.MapCategory(r.Context(), p.TenantID, chi.URLParam(r, "id"), in.SourceCategory, in.RemoteCategoryID, in.RemoteCategoryName)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.category_map", "woocommerce_category", m.ID, nil)
	httpx.Created(w, r, m)
}

func (h *Handler) deleteMapping(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.svc.DeleteCategoryMap(r.Context(), p.TenantID, chi.URLParam(r, "id"), chi.URLParam(r, "mappingID")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) listProductMaps(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, _ := httpx.ParsePagination(r.URL.Query())
	storeID := strings.TrimSpace(r.URL.Query().Get("store_id"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if storeID != "" && !h.requireStoreAccess(w, r, storeID, "view") {
		return
	}
	list, total, err := h.svc.ListProductMaps(r.Context(), p.TenantID, storeID, status, perPage, (page-1)*perPage)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if storeID == "" {
		levels, restricted, lerr := h.memberStoreLevels(r.Context(), p)
		if lerr != nil {
			httpx.Fail(w, r, lerr)
			return
		}
		if restricted {
			filtered := list[:0]
			for _, m := range list {
				if storeLevelRank[levels[m.StoreID]] > 0 {
					filtered = append(filtered, m)
				}
			}
			list = filtered
			total = len(list)
		}
	}
	httpx.OK(w, r, list, &httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	stats, err := h.svc.Stats(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, stats, nil)
}

func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	h.enqueue(w, r, "woocommerce.publish")
}

func (h *Handler) unpublish(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	storeID := chi.URLParam(r, "id")
	productID := chi.URLParam(r, "productID")
	if !h.requireStoreAccess(w, r, storeID, "publish") {
		return
	}
	res, err := h.svc.Unpublish(r.Context(), p.TenantID, storeID, productID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.unpublish", "woocommerce_product", productID,
		map[string]any{"store_id": storeID, "remote_id": res.RemoteID})
	httpx.OK(w, r, res, nil)
}

func (h *Handler) sync(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StoreIDs []string `json:"store_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(in.StoreIDs) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("store_ids", "select at least one store"))
		return
	}
	if len(in.StoreIDs) > 20 {
		httpx.Fail(w, r, apperr.InvalidField("store_ids", "maximum 20 stores per request"))
		return
	}
	p := identity.Must(r.Context())
	for _, storeID := range in.StoreIDs {
		if !h.requireStoreAccess(w, r, storeID, "publish") {
			return
		}
	}
	queued, err := h.svc.EnqueueSync(r.Context(), p.TenantID, in.StoreIDs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.sync", "woocommerce_publish", "", map[string]any{
		"stores": len(in.StoreIDs), "queued": queued,
	})
	httpx.Created(w, r, map[string]any{"queued": queued})
}

func (h *Handler) enqueue(w http.ResponseWriter, r *http.Request, action string) {
	var in struct {
		StoreIDs   []string `json:"store_ids"`
		ProductIDs []string `json:"product_ids"`
		Status     string   `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(in.StoreIDs) == 0 || len(in.ProductIDs) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "select at least one store and one product"))
		return
	}
	if len(in.StoreIDs) > 20 || len(in.ProductIDs) > 500 {
		httpx.Fail(w, r, apperr.InvalidField("product_ids", "maximum 20 stores and 500 products per request"))
		return
	}
	p := identity.Must(r.Context())
	for _, storeID := range in.StoreIDs {
		if !h.requireStoreAccess(w, r, storeID, "publish") {
			return
		}
	}
	queued, skipped, err := h.svc.EnqueuePublish(r.Context(), p.TenantID, in.StoreIDs, in.ProductIDs, in.Status)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, action, "woocommerce_publish", "", map[string]any{
		"stores": len(in.StoreIDs), "products": len(in.ProductIDs), "queued": queued, "skipped": len(skipped),
	})
	httpx.Created(w, r, map[string]any{"queued": queued, "skipped": skipped})
}
