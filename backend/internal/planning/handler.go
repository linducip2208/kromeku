package planning

import (
	"database/sql"
	"net/http"
	"strings"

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
	r.Route("/planning", func(r chi.Router) {
		r.Get("/summary", h.summary)

		r.Get("/campaigns", h.listCampaigns)
		r.Post("/campaigns", h.createCampaign)
		r.Get("/campaigns/{id}", h.getCampaign)
		r.Patch("/campaigns/{id}", h.updateCampaign)
		r.Delete("/campaigns/{id}", h.deleteCampaign)
		r.Post("/campaigns/{id}/products", h.addCampaignProducts)
		r.Delete("/campaigns/{id}/products/{productID}", h.removeCampaignProduct)

		r.Get("/schedules", h.listSchedules)
		r.Post("/schedules", h.createSchedule)
		r.Patch("/schedules/{id}", h.updateSchedule)
		r.Delete("/schedules/{id}", h.cancelSchedule)

		r.Get("/tasks", h.listTasks)
		r.Post("/tasks", h.createTask)
		r.Patch("/tasks/{id}", h.updateTask)
		r.Delete("/tasks/{id}", h.deleteTask)
	})
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	out, err := h.svc.Summary(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, out, nil)
}

// ------------------------------------------------------------ campaigns ----

func (h *Handler) listCampaigns(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	items, err := h.svc.Campaigns(r.Context(), p.TenantID, strings.TrimSpace(r.URL.Query().Get("status")))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, items, nil)
}

func (h *Handler) getCampaign(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	item, err := h.svc.Campaign(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, item, nil)
}

func (h *Handler) createCampaign(w http.ResponseWriter, r *http.Request) {
	var in CampaignInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	item, err := h.svc.CreateCampaign(r.Context(), p.TenantID, p.UserID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.campaign_create", "campaign", item.ID, map[string]any{"name": item.Name})
	httpx.Created(w, r, item)
}

func (h *Handler) updateCampaign(w http.ResponseWriter, r *http.Request) {
	var in CampaignInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	item, err := h.svc.UpdateCampaign(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.campaign_update", "campaign", item.ID, nil)
	httpx.OK(w, r, item, nil)
}

func (h *Handler) deleteCampaign(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteCampaign(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.campaign_delete", "campaign", id, nil)
	httpx.NoContent(w)
}

func (h *Handler) addCampaignProducts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ProductIDs []string `json:"product_ids"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 64<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	added, err := h.svc.AddCampaignProducts(r.Context(), p.TenantID, chi.URLParam(r, "id"), in.ProductIDs)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.campaign_products_add", "campaign", chi.URLParam(r, "id"),
		map[string]any{"added": added})
	httpx.Created(w, r, map[string]any{"added": added})
}

func (h *Handler) removeCampaignProduct(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	campaignID := chi.URLParam(r, "id")
	productID := chi.URLParam(r, "productID")
	if err := h.svc.RemoveCampaignProduct(r.Context(), p.TenantID, campaignID, productID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.campaign_products_remove", "campaign", campaignID,
		map[string]any{"product_id": productID})
	httpx.NoContent(w)
}

// ------------------------------------------------------------ schedules ----

func (h *Handler) listSchedules(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	items, err := h.svc.Schedules(r.Context(), p.TenantID, strings.TrimSpace(r.URL.Query().Get("status")),
		httpx.QueryInt(r.URL.Query(), "limit", 200))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, items, nil)
}

func (h *Handler) createSchedule(w http.ResponseWriter, r *http.Request) {
	var in ScheduleInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	item, err := h.svc.CreateSchedule(r.Context(), p.TenantID, p.UserID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.schedule_create", "publish_schedule", item.ID, map[string]any{
		"product_id": in.ProductID, "store_id": in.StoreID, "run_at": in.RunAt,
	})
	httpx.Created(w, r, item)
}

func (h *Handler) updateSchedule(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RunAt  string `json:"run_at"`
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if in.Status == "canceled" {
		if err := h.svc.CancelSchedule(r.Context(), p.TenantID, id); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		audit.Write(r.Context(), h.db, r, "planning.schedule_cancel", "publish_schedule", id, nil)
		httpx.OK(w, r, map[string]any{"status": "canceled"}, nil)
		return
	}
	if in.RunAt == "" {
		httpx.Fail(w, r, apperr.InvalidField("run_at", "run_at or status=canceled is required"))
		return
	}
	item, err := h.svc.Reschedule(r.Context(), p.TenantID, id, in.RunAt)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.schedule_update", "publish_schedule", id, map[string]any{"run_at": in.RunAt})
	httpx.OK(w, r, item, nil)
}

func (h *Handler) cancelSchedule(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.CancelSchedule(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.schedule_cancel", "publish_schedule", id, nil)
	httpx.NoContent(w)
}

// ---------------------------------------------------------------- tasks ----

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	assignee := strings.TrimSpace(r.URL.Query().Get("assignee"))
	if assignee == "me" {
		assignee = p.UserID
	}
	items, err := h.svc.Tasks(r.Context(), p.TenantID, strings.TrimSpace(r.URL.Query().Get("status")), assignee)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, items, nil)
}

func (h *Handler) createTask(w http.ResponseWriter, r *http.Request) {
	var in TaskInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	item, err := h.svc.CreateTask(r.Context(), p.TenantID, p.UserID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.task_create", "task", item.ID, map[string]any{"title": item.Title})
	httpx.Created(w, r, item)
}

func (h *Handler) updateTask(w http.ResponseWriter, r *http.Request) {
	var in TaskInput
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	item, err := h.svc.UpdateTask(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.task_update", "task", item.ID, map[string]any{"status": item.Status})
	httpx.OK(w, r, item, nil)
}

func (h *Handler) deleteTask(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.DeleteTask(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "planning.task_delete", "task", id, nil)
	httpx.NoContent(w)
}
