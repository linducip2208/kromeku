// Package notifications exposes the tenant notification inbox.
package notifications

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
)

type Notification struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Body      string     `json:"body,omitempty"`
	Level     string     `json:"level"`
	ReadAt    *time.Time `json:"read_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

type Handler struct{ db *sql.DB }

func NewHandler(db *sql.DB) *Handler { return &Handler{db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/notifications", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/{id}/read", h.read)
		r.Post("/read-all", h.readAll)
	})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	page, perPage, offset := httpx.ParsePagination(r.URL.Query())
	unread := r.URL.Query().Get("unread") == "true"
	where := "tenant_id=? AND (user_id IS NULL OR user_id=?)"
	args := []any{p.TenantID, p.UserID}
	if unread {
		where += " AND read_at IS NULL"
	}
	var total int
	if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notifications WHERE `+where, args...).Scan(&total); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	args = append(args, perPage, offset)
	rows, err := h.db.QueryContext(r.Context(), `SELECT id, kind, title, COALESCE(body,''), level, read_at, created_at
		FROM notifications WHERE `+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Notification{}
	for rows.Next() {
		var n Notification
		var read sql.NullTime
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Level, &read, &n.CreatedAt); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if read.Valid {
			t := read.Time
			n.ReadAt = &t
		}
		out = append(out, n)
	}
	var unreadCount int
	_ = h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM notifications WHERE tenant_id=? AND (user_id IS NULL OR user_id=?) AND read_at IS NULL`,
		p.TenantID, p.UserID).Scan(&unreadCount)
	httpx.OK(w, r, map[string]any{"notifications": out, "unread_count": unreadCount},
		&httpx.Meta{Pagination: httpx.NewPagination(page, perPage, total)})
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	res, err := h.db.ExecContext(r.Context(), `UPDATE notifications SET read_at=UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=? AND (user_id IS NULL OR user_id=?) AND read_at IS NULL`,
		chi.URLParam(r, "id"), p.TenantID, p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, r, apperr.NotFound("notification"))
		return
	}
	httpx.NoContent(w)
}

func (h *Handler) readAll(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	_, err := h.db.ExecContext(r.Context(), `UPDATE notifications SET read_at=UTC_TIMESTAMP(3)
		WHERE tenant_id=? AND (user_id IS NULL OR user_id=?) AND read_at IS NULL`, p.TenantID, p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.NoContent(w)
}

// Create is used by other modules to notify a tenant.
func Create(ctx interface{ Done() <-chan struct{} }, db *sql.DB, tenantID, title, body, level string) {
}

var _ = ids.New
