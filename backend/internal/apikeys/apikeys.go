// Package apikeys manages scoped tenant API credentials.
package apikeys

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/billing"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	"universalscraper/internal/security"
)

var allowedScopes = map[string]bool{
	"products:read": true, "products:write": true,
	"extractions:read": true, "extractions:write": true,
	"analytics:read": true, "sources:read": true, "sources:write": true,
	"imports:read": true, "imports:write": true, "exports:read": true, "exports:write": true,
	"commerce:read": true, "commerce:write": true,
	"planning:read": true, "planning:write": true,
}

type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	Scopes     []string   `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RevokedAt  *time.Time `json:"revoked_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type Handler struct {
	db      *sql.DB
	billing *billing.Service
}

func NewHandler(db *sql.DB, billingSvc *billing.Service) *Handler {
	return &Handler{db: db, billing: billingSvc}
}

func (h *Handler) Routes(r chi.Router) {
	r.Route("/api-keys", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Delete("/{id}", h.revoke)
	})
}

func (h *Handler) guard(w http.ResponseWriter, r *http.Request) bool {
	p := identity.Must(r.Context())
	if p.ActorType != "user" || !identity.HasScope(r.Context(), "api_keys:manage") {
		httpx.Fail(w, r, apperr.New(http.StatusForbidden, "forbidden", "Only members with api_keys:manage can manage API keys"))
		return false
	}
	return true
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	p := identity.Must(r.Context())
	rows, err := h.db.QueryContext(r.Context(), `SELECT id, name, prefix, scopes, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys WHERE tenant_id=? ORDER BY created_at DESC`, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []APIKey{}
	for rows.Next() {
		var k APIKey
		var scopes []byte
		var lastUsed, expires, revoked sql.NullTime
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &scopes, &lastUsed, &expires, &revoked, &k.CreatedAt); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		_ = json.Unmarshal(scopes, &k.Scopes)
		if lastUsed.Valid {
			t := lastUsed.Time
			k.LastUsedAt = &t
		}
		if expires.Valid {
			t := expires.Time
			k.ExpiresAt = &t
		}
		if revoked.Valid {
			t := revoked.Time
			k.RevokedAt = &t
		}
		out = append(out, k)
	}
	httpx.OK(w, r, out, nil)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	var in struct {
		Name          string   `json:"name"`
		Scopes        []string `json:"scopes"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 2 || len(in.Name) > 120 {
		httpx.Fail(w, r, apperr.InvalidField("name", "must be between 2 and 120 characters"))
		return
	}
	if len(in.Scopes) == 0 {
		httpx.Fail(w, r, apperr.InvalidField("scopes", "at least one scope is required"))
		return
	}
	for _, s := range in.Scopes {
		if !allowedScopes[s] {
			httpx.Fail(w, r, apperr.InvalidField("scopes", "unknown scope: "+s))
			return
		}
	}
	if in.ExpiresInDays < 0 || in.ExpiresInDays > 730 {
		httpx.Fail(w, r, apperr.InvalidField("expires_in_days", "must be between 0 and 730"))
		return
	}
	p := identity.Must(r.Context())
	if h.billing != nil {
		ok, err := h.billing.HasFeature(r.Context(), p.TenantID, "api_access")
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !ok {
			httpx.Fail(w, r, apperr.New(http.StatusPaymentRequired, "plan_feature_required",
				"API access is included in the Pro plan and above. Upgrade to create API keys."))
			return
		}
	}
	tok := security.NewOpaqueToken("usk")
	scopesJSON, _ := json.Marshal(in.Scopes)
	var expires any
	var expiresAt *time.Time
	if in.ExpiresInDays > 0 {
		t := time.Now().UTC().AddDate(0, 0, in.ExpiresInDays)
		expires = t
		expiresAt = &t
	}
	id := ids.New()
	_, err := h.db.ExecContext(r.Context(), `INSERT INTO api_keys
		(id, tenant_id, user_id, name, prefix, key_hash, scopes, expires_at, created_at)
		VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`,
		id, p.TenantID, p.UserID, in.Name, tok.Prefix, tok.Hash, string(scopesJSON), expires)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "api_key.create", "api_key", id, map[string]any{"name": in.Name, "scopes": in.Scopes})
	// The plaintext token is returned exactly once and never stored.
	httpx.Created(w, r, map[string]any{
		"key":     APIKey{ID: id, Name: in.Name, Prefix: tok.Prefix, Scopes: in.Scopes, ExpiresAt: expiresAt, CreatedAt: time.Now().UTC()},
		"token":   tok.Value,
		"warning": "Store this token securely. It cannot be retrieved again.",
	})
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	if !h.guard(w, r) {
		return
	}
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	res, err := h.db.ExecContext(r.Context(), `UPDATE api_keys SET revoked_at=UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=? AND revoked_at IS NULL`, id, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpx.Fail(w, r, apperr.NotFound("api key"))
		return
	}
	audit.Write(r.Context(), h.db, r, "api_key.revoke", "api_key", id, nil)
	httpx.NoContent(w)
}
