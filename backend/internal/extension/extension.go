// Package extension implements the browser-extension API surface: device
// sessions with revocable scoped tokens and connection context.
package extension

import (
	"database/sql"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/auth"
	"universalscraper/internal/billing"
	"universalscraper/internal/config"
	"universalscraper/internal/connectors"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/observability"
)

type Handler struct {
	auth     *auth.Service
	billing  *billing.Service
	db       *sql.DB
	registry *connectors.Registry
	cfg      *config.Config

	mu       sync.Mutex
	attempts map[string]int
}

func NewHandler(a *auth.Service, b *billing.Service, db *sql.DB, reg *connectors.Registry, cfg *config.Config) *Handler {
	return &Handler{auth: a, billing: b, db: db, registry: reg, cfg: cfg, attempts: map[string]int{}}
}

func (h *Handler) PublicRoutes(r chi.Router) {
	r.Post("/extension/sessions", h.login)
}

func (h *Handler) Routes(r chi.Router) {
	r.Get("/extension/me", h.me)
	r.Post("/extension/heartbeat", h.heartbeat)
	r.Get("/extension/tokens", h.tokens)
	r.Delete("/extension/tokens/{id}", h.revokeToken)
	r.Post("/extension/logout", h.logout)
	r.Get("/extension/history", h.history)
}

type loginInput struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DeviceLabel string `json:"device_label"`
	Browser     string `json:"browser"`
}

type SourceLite struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connector string `json:"connector"`
	BaseURL   string `json:"base_url"`
	Status    string `json:"status"`
}

type ConnectResponse struct {
	Token        string                `json:"token"`
	TokenType    string                `json:"token_type"`
	ExpiresAt    time.Time             `json:"expires_at"`
	Scopes       []string              `json:"scopes"`
	User         auth.PublicUser       `json:"user"`
	Tenant       auth.Tenant           `json:"tenant"`
	Entitlements *billing.Entitlements `json:"entitlements"`
	Credits      int64                 `json:"credits_balance"`
	Sources      []SourceLite          `json:"sources"`
	Connectors   []connectors.Info     `json:"connectors"`
	ServerTime   time.Time             `json:"server_time"`
	APIVersion   string                `json:"api_version"`
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var in loginInput
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	key := clientIP(r)
	if !h.allow(key) {
		httpx.Fail(w, r, apperr.ErrRateLimited)
		return
	}
	u, tenant, err := h.auth.VerifyCredentials(r.Context(), in.Email, in.Password)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if tenant.Status != "active" {
		httpx.Fail(w, r, apperr.New(http.StatusForbidden, "tenant_suspended", "This workspace is not active"))
		return
	}
	label := strings.TrimSpace(in.DeviceLabel)
	if label == "" {
		label = "Chrome extension"
	}
	token, expires, err := h.auth.IssueExtensionToken(r.Context(), u, label, in.Browser, nil)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	resp, err := h.contextFor(r, u, tenant)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	resp.Token = token
	resp.ExpiresAt = expires
	audit.WriteAs(r.Context(), h.db, u.TenantID, u.ID, "extension", "extension.login", "extension_token", "", map[string]any{"device": label}, r)
	httpx.Created(w, r, resp)
}

func (h *Handler) allow(ip string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.attempts) > 5000 {
		h.attempts = map[string]int{}
	}
	h.attempts[ip]++
	if h.attempts[ip] > 20 {
		return false
	}
	go func(k string) {
		time.Sleep(time.Minute)
		h.mu.Lock()
		delete(h.attempts, k)
		h.mu.Unlock()
	}(ip)
	return true
}

func (h *Handler) contextFor(r *http.Request, u *auth.User, tenant *auth.Tenant) (*ConnectResponse, error) {
	ent, err := h.billing.ForTenant(r.Context(), u.TenantID)
	if err != nil {
		return nil, err
	}
	credits, _ := h.billing.CreditBalance(r.Context(), u.TenantID)
	rows, err := h.db.QueryContext(r.Context(), `SELECT id, name, connector, base_url, status FROM sources
		WHERE tenant_id=? AND status='active' ORDER BY created_at LIMIT 200`, u.TenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []SourceLite{}
	for rows.Next() {
		var s SourceLite
		if err := rows.Scan(&s.ID, &s.Name, &s.Connector, &s.BaseURL, &s.Status); err != nil {
			return nil, err
		}
		sources = append(sources, s)
	}
	return &ConnectResponse{
		TokenType: "Bearer", Scopes: auth.ExtensionScopesForRole(u.Role), User: u.Public(), Tenant: *tenant,
		Entitlements: ent, Credits: credits, Sources: sources,
		Connectors: h.registry.All(), ServerTime: time.Now().UTC(), APIVersion: "v1",
	}, rows.Err()
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	u, err := h.authMe(r, p)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	tenant, err := h.auth.Tenant(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	resp, err := h.contextFor(r, u, tenant)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, resp, nil)
}

func (h *Handler) authMe(r *http.Request, p *identity.Principal) (*auth.User, error) {
	return &auth.User{ID: p.UserID, TenantID: p.TenantID, Email: p.Email, Name: p.Name, Role: p.Role, Status: "active"}, nil
}

func (h *Handler) heartbeat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PageURL string `json:"page_url"`
		State   string `json:"state"`
	}
	_ = httpx.DecodeJSON(w, r, &in, 16<<10)
	observability.Logger(r.Context()).Debug("extension heartbeat", "page_url", in.PageURL, "state", in.State)
	httpx.NoContent(w)
}

func (h *Handler) tokens(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.auth.ListExtensionTokens(r.Context(), p.TenantID, p.UserID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) revokeToken(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if err := h.auth.RevokeExtensionToken(r.Context(), p.TenantID, p.UserID, chi.URLParam(r, "id")); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "extension.token_revoke", "extension_token", chi.URLParam(r, "id"), nil)
	httpx.NoContent(w)
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	if p.TokenID != "" && p.ActorType == "extension" {
		if err := h.auth.RevokeExtensionToken(r.Context(), p.TenantID, p.UserID, p.TokenID); err != nil {
			httpx.Fail(w, r, err)
			return
		}
	}
	httpx.NoContent(w)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	rows, err := h.db.QueryContext(r.Context(), `SELECT id, mode, status, COALESCE(page_url,''), total, succeeded, failed,
		COALESCE(CAST(started_at AS CHAR),''), COALESCE(CAST(finished_at AS CHAR),''), created_at
		FROM extraction_sessions WHERE tenant_id=? ORDER BY created_at DESC LIMIT 20`, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, mode, status, pageURL, started, finished string
		var total, ok, failed int
		var created time.Time
		if err := rows.Scan(&id, &mode, &status, &pageURL, &total, &ok, &failed, &started, &finished, &created); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		out = append(out, map[string]any{"id": id, "mode": mode, "status": status, "page_url": pageURL,
			"total": total, "succeeded": ok, "failed": failed, "created_at": created})
	}
	stats, _ := h.billing.UsageSummary(r.Context(), p.TenantID)
	httpx.OK(w, r, map[string]any{"sessions": out, "usage": stats}, nil)
}

func clientIP(r *http.Request) string {
	host := r.RemoteAddr
	for i := len(host) - 1; i >= 0; i-- {
		if host[i] == ':' {
			return host[:i]
		}
	}
	return host
}
