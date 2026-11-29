package woocommerce

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

// Store access levels are ordered: view < publish < manage.
var storeLevelRank = map[string]int{"view": 1, "publish": 2, "manage": 3}

// memberStoreLevels returns the explicit store grants for a member. The second
// return value reports whether the member is restricted at all: no rows means
// workspace-wide access (the historical behaviour).
func (h *Handler) memberStoreLevels(ctx context.Context, p *identity.Principal) (map[string]string, bool, error) {
	if identity.HasScope(ctx, "stores:manage") {
		return nil, false, nil
	}
	rows, err := h.db.QueryContext(ctx, `SELECT store_id, level FROM store_access WHERE tenant_id=? AND user_id=?`, p.TenantID, p.UserID)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	levels := map[string]string{}
	for rows.Next() {
		var storeID, level string
		if err := rows.Scan(&storeID, &level); err != nil {
			return nil, false, err
		}
		levels[storeID] = level
	}
	return levels, len(levels) > 0, rows.Err()
}

func (h *Handler) requireStoreAccess(w http.ResponseWriter, r *http.Request, storeID, min string) bool {
	p := identity.Must(r.Context())
	levels, restricted, err := h.memberStoreLevels(r.Context(), p)
	if err != nil {
		httpx.Fail(w, r, err)
		return false
	}
	if !restricted {
		return true
	}
	if storeLevelRank[levels[storeID]] < storeLevelRank[min] {
		httpx.Fail(w, r, apperr.New(http.StatusForbidden, "store_access_denied",
			"Your account does not have "+min+" access to this store"))
		return false
	}
	return true
}

// filterStores removes stores the member may not see.
func (h *Handler) filterStores(ctx context.Context, p *identity.Principal, stores []Store) ([]Store, error) {
	levels, restricted, err := h.memberStoreLevels(ctx, p)
	if err != nil {
		return nil, err
	}
	if !restricted {
		return stores, nil
	}
	out := make([]Store, 0, len(stores))
	for _, st := range stores {
		if storeLevelRank[levels[st.ID]] > 0 {
			out = append(out, st)
		}
	}
	return out, nil
}

type storeMember struct {
	UserID string `json:"user_id"`
	Name   string `json:"name"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Level  string `json:"level"`
}

// listAccess returns every active member with their level for this store.
// Members without a row have workspace-wide access and are reported as
// "workspace" so the UI can distinguish them from explicit grants.
func (h *Handler) listAccess(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	storeID := chi.URLParam(r, "id")
	if _, err := h.svc.GetStore(r.Context(), p.TenantID, storeID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	rows, err := h.db.QueryContext(r.Context(), `SELECT u.id, u.name, u.email, u.role, COALESCE(sa.level,'workspace')
		FROM users u
		LEFT JOIN store_access sa ON sa.user_id=u.id AND sa.store_id=? AND sa.tenant_id=u.tenant_id
		WHERE u.tenant_id=? AND u.status='active' ORDER BY u.created_at ASC`, storeID, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []storeMember{}
	for rows.Next() {
		var m storeMember
		if err := rows.Scan(&m.UserID, &m.Name, &m.Email, &m.Role, &m.Level); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	httpx.OK(w, r, out, nil)
}

// setAccess grants or updates one member's level on this store.
func (h *Handler) setAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		Level  string `json:"level"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 8<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if _, ok := storeLevelRank[in.Level]; !ok {
		httpx.Fail(w, r, apperr.InvalidField("level", "level must be view, publish or manage"))
		return
	}
	p := identity.Must(r.Context())
	storeID := chi.URLParam(r, "id")
	if _, err := h.svc.GetStore(r.Context(), p.TenantID, storeID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var exists int
	if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM users WHERE id=? AND tenant_id=?`, in.UserID, p.TenantID).Scan(&exists); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if exists == 0 {
		httpx.Fail(w, r, apperr.NotFound("member"))
		return
	}
	_, err := h.db.ExecContext(r.Context(), `INSERT INTO store_access (tenant_id, store_id, user_id, level, created_at, updated_at)
		VALUES (?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE level=VALUES(level), updated_at=UTC_TIMESTAMP(3)`,
		p.TenantID, storeID, in.UserID, in.Level)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_access", "woocommerce_store", storeID,
		map[string]any{"user_id": in.UserID, "level": in.Level})
	httpx.OK(w, r, map[string]any{"user_id": in.UserID, "level": in.Level}, nil)
}

// removeAccess deletes an explicit grant. The member returns to workspace-wide
// access only when no other grants remain.
func (h *Handler) removeAccess(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	storeID := chi.URLParam(r, "id")
	userID := chi.URLParam(r, "userID")
	if _, err := h.db.ExecContext(r.Context(), `DELETE FROM store_access WHERE tenant_id=? AND store_id=? AND user_id=?`,
		p.TenantID, storeID, userID); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "woocommerce.store_access_remove", "woocommerce_store", storeID,
		map[string]any{"user_id": userID})
	httpx.NoContent(w)
}
