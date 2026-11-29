// Package settings stores tenant-scoped JSON settings with safe defaults.
package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
)

var defaults = map[string]any{
	"default_currency":       "IDR",
	"default_timezone":       "Asia/Jakarta",
	"image_mirroring":        false,
	"auto_archive_days":      0,
	"sync_interval_hours":    24,
	"extraction_min_quality": 0,
	"low_stock_threshold":    5,
	"notify_extraction_fail": true,
	"notify_import_complete": true,
	"notify_low_stock":       true,
	"require_review_below":   50,
}

// writable keys are the only settings accepted from clients.
var writable = map[string]bool{
	"default_currency": true, "default_timezone": true, "image_mirroring": true,
	"auto_archive_days": true, "sync_interval_hours": true, "extraction_min_quality": true,
	"low_stock_threshold": true, "notify_extraction_fail": true, "notify_import_complete": true,
	"notify_low_stock": true, "require_review_below": true,
}

type Handler struct{ db *sql.DB }

func NewHandler(db *sql.DB) *Handler { return &Handler{db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Get("/settings", h.get)
	r.Put("/settings", h.put)
	r.Patch("/settings", h.put)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	values := h.load(r.Context(), p.TenantID)
	httpx.OK(w, r, map[string]any{"settings": values, "defaults": defaults}, nil)
}

func (h *Handler) load(ctx context.Context, tenantID string) map[string]any {
	out := map[string]any{}
	for k, v := range defaults {
		out[k] = v
	}
	rows, err := h.db.QueryContext(ctx, `SELECT setting_key, setting_value FROM settings WHERE tenant_id=?`, tenantID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var raw []byte
		if err := rows.Scan(&k, &raw); err != nil {
			continue
		}
		var v any
		if json.Unmarshal(raw, &v) == nil {
			out[k] = v
		}
	}
	return out
}

func (h *Handler) put(w http.ResponseWriter, r *http.Request) {
	if !identity.HasScope(r.Context(), "settings:manage") {
		httpx.Fail(w, r, apperr.ErrForbidden)
		return
	}
	var in map[string]json.RawMessage
	if err := httpx.DecodeJSON(w, r, &in, 128<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if len(in) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("settings", "at least one setting is required"))
		return
	}
	p := identity.Must(r.Context())
	allowed := map[string]bool{}
	for k := range in {
		if !writable[k] {
			httpx.Fail(w, r, apperr.InvalidField(k, "unknown or read-only setting"))
			return
		}
		allowed[k] = true
	}
	for k, raw := range in {
		// Validate a few well-known types before persisting.
		switch k {
		case "default_currency":
			var s string
			if json.Unmarshal(raw, &s) != nil || len(strings.TrimSpace(s)) != 3 {
				httpx.Fail(w, r, apperr.InvalidField(k, "must be a 3-letter currency code"))
				return
			}
		case "default_timezone":
			var s string
			if json.Unmarshal(raw, &s) != nil {
				httpx.Fail(w, r, apperr.InvalidField(k, "must be a timezone string"))
				return
			}
			if _, err := time.LoadLocation(s); err != nil {
				httpx.Fail(w, r, apperr.InvalidField(k, "unknown timezone"))
				return
			}
		case "auto_archive_days", "sync_interval_hours", "extraction_min_quality", "low_stock_threshold", "require_review_below":
			var n int
			if json.Unmarshal(raw, &n) != nil || n < 0 {
				httpx.Fail(w, r, apperr.InvalidField(k, "must be a non-negative integer"))
				return
			}
		}
		_, err := h.db.ExecContext(r.Context(), `INSERT INTO settings (id, tenant_id, setting_key, setting_value, updated_at)
			VALUES (?,?,?,?,UTC_TIMESTAMP(3))
			ON DUPLICATE KEY UPDATE setting_value=VALUES(setting_value), updated_at=UTC_TIMESTAMP(3)`,
			ids.New(), p.TenantID, k, string(raw))
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	audit.Write(r.Context(), h.db, r, "settings.update", "settings", "", map[string]any{"keys": keys(allowed)})
	httpx.OK(w, r, map[string]any{"settings": h.load(r.Context(), p.TenantID)}, nil)
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
