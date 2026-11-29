// Package sources manages tenant source websites and connector bindings.
package sources

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/billing"
	"universalscraper/internal/catalog"
	"universalscraper/internal/connectors"
	"universalscraper/internal/extract"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
	"universalscraper/internal/security"
)

type Source struct {
	ID            string          `json:"id"`
	Name          string          `json:"name"`
	Connector     string          `json:"connector"`
	BaseURL       string          `json:"base_url"`
	ExternalRef   string          `json:"external_ref,omitempty"`
	Status        string          `json:"status"`
	Config        json.RawMessage `json:"config,omitempty"`
	LastCheckedAt *time.Time      `json:"last_checked_at,omitempty"`
	LastError     string          `json:"last_error,omitempty"`
	ProductCount  int             `json:"product_count"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

type Input struct {
	Name        string          `json:"name"`
	Connector   string          `json:"connector"`
	BaseURL     string          `json:"base_url"`
	ExternalRef string          `json:"external_ref,omitempty"`
	Status      string          `json:"status,omitempty"`
	Config      json.RawMessage `json:"config,omitempty"`
}

type Service struct {
	db       *sql.DB
	billing  *billing.Service
	registry *connectors.Registry
	fetcher  *security.Fetcher
}

func NewService(db *sql.DB, billingSvc *billing.Service, reg *connectors.Registry, fetcher *security.Fetcher) *Service {
	return &Service{db: db, billing: billingSvc, registry: reg, fetcher: fetcher}
}

func (s *Service) List(ctx context.Context, tenantID string) ([]Source, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.name, s.connector, s.base_url, COALESCE(s.external_ref,''),
		s.status, s.config, s.last_checked_at, COALESCE(s.last_error,''), s.created_at, s.updated_at,
		(SELECT COUNT(*) FROM products p WHERE p.source_id=s.id AND p.deleted_at IS NULL)
		FROM sources s WHERE s.tenant_id=? ORDER BY s.created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		src, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *src)
	}
	return out, rows.Err()
}

func scan(sc interface{ Scan(...any) error }) (*Source, error) {
	var s Source
	var ref, lastErr sql.NullString
	var cfg []byte
	var checked sql.NullTime
	if err := sc.Scan(&s.ID, &s.Name, &s.Connector, &s.BaseURL, &ref, &s.Status, &cfg, &checked, &lastErr,
		&s.CreatedAt, &s.UpdatedAt, &s.ProductCount); err != nil {
		return nil, err
	}
	s.ExternalRef = ref.String
	s.LastError = lastErr.String
	if len(cfg) > 0 {
		s.Config = json.RawMessage(cfg)
	}
	if checked.Valid {
		t := checked.Time
		s.LastCheckedAt = &t
	}
	return &s, nil
}

func (s *Service) Get(ctx context.Context, tenantID, id string) (*Source, error) {
	src, err := scan(s.db.QueryRowContext(ctx, `SELECT s.id, s.name, s.connector, s.base_url, COALESCE(s.external_ref,''),
		s.status, s.config, s.last_checked_at, COALESCE(s.last_error,''), s.created_at, s.updated_at,
		(SELECT COUNT(*) FROM products p WHERE p.source_id=s.id AND p.deleted_at IS NULL)
		FROM sources s WHERE s.tenant_id=? AND s.id=?`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("source")
	}
	return src, err
}

func (s *Service) normalize(ctx context.Context, tenantID string, in *Input) error {
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 160 {
		fields["name"] = "must be between 2 and 160 characters"
	}
	in.Connector = strings.ToLower(strings.TrimSpace(in.Connector))
	if in.Connector == "" {
		in.Connector = "auto"
	}
	if in.Connector != "auto" && in.Connector != "custom" {
		if _, ok := s.registry.Get(in.Connector); !ok {
			fields["connector"] = "unknown connector"
		}
	}
	raw := strings.TrimSpace(in.BaseURL)
	if raw != "" {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			fields["base_url"] = "must be a valid http(s) URL"
		} else if canonical, _, err := catalog.CanonicalURL(raw); err == nil {
			in.BaseURL = canonical
		}
	}
	if in.Connector == "custom" {
		if len(in.Config) == 0 {
			fields["config"] = "custom connectors require selector configuration"
		} else if _, err := connectors.NewCustom("custom", in.Config); err != nil {
			fields["config"] = err.Error()
		}
	}
	in.Status = strings.ToLower(strings.TrimSpace(in.Status))
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "paused" {
		fields["status"] = "must be active or paused"
	}
	if len(fields) > 0 {
		return apperr.Validation(fields)
	}
	return nil
}

func (s *Service) Create(ctx context.Context, tenantID string, in Input) (*Source, error) {
	if err := s.normalize(ctx, tenantID, &in); err != nil {
		return nil, err
	}
	if err := s.billing.EnsureSourceCapacity(ctx, tenantID); err != nil {
		return nil, err
	}
	id := ids.New()
	var cfg any
	if len(in.Config) > 0 {
		cfg = string(in.Config)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sources (id, tenant_id, name, connector, base_url, external_ref, status, config, created_at, updated_at)
		VALUES (?,?,?,?,?,NULLIF(?,''),?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
		id, tenantID, in.Name, in.Connector, in.BaseURL, in.ExternalRef, in.Status, cfg)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, apperr.New(http.StatusConflict, "source_exists", "A source with this URL and connector already exists")
		}
		return nil, err
	}
	return s.Get(ctx, tenantID, id)
}

func (s *Service) Update(ctx context.Context, tenantID, id string, in Input) (*Source, error) {
	cur, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if in.Connector == "" {
		in.Connector = cur.Connector
	}
	if in.BaseURL == "" {
		in.BaseURL = cur.BaseURL
	}
	if in.Status == "" {
		in.Status = cur.Status
	}
	if len(in.Config) == 0 && len(cur.Config) > 0 {
		in.Config = cur.Config
	}
	if err := s.normalize(ctx, tenantID, &in); err != nil {
		return nil, err
	}
	var cfg any
	if len(in.Config) > 0 {
		cfg = string(in.Config)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE sources SET name=?, connector=?, base_url=?, external_ref=NULLIF(?,''),
		status=?, config=?, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`,
		in.Name, in.Connector, in.BaseURL, in.ExternalRef, in.Status, cfg, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, tenantID, id)
}

func (s *Service) Delete(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sources WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("source")
	}
	return nil
}

type TestResult struct {
	Reachable       bool     `json:"reachable"`
	StatusCode      int      `json:"status_code"`
	FinalURL        string   `json:"final_url"`
	PageTitle       string   `json:"page_title,omitempty"`
	Detected        string   `json:"detected_connector,omitempty"`
	DetectedName    string   `json:"detected_name,omitempty"`
	ProductDetected bool     `json:"product_detected"`
	Warnings        []string `json:"warnings,omitempty"`
}

// Test fetches the source URL and reports connector detection without saving.
func (s *Service) Test(ctx context.Context, tenantID, id string) (*TestResult, error) {
	src, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if src.BaseURL == "" {
		return nil, apperr.InvalidField("base_url", "source has no base URL to test")
	}
	res, err := s.fetcher.Fetch(ctx, src.BaseURL, nil, 0)
	if err != nil {
		return nil, apperr.New(http.StatusBadGateway, "fetch_failed", "Could not reach this source: "+err.Error())
	}
	u, _ := url.Parse(res.FinalURL)
	tr := &TestResult{Reachable: res.Status < 400, StatusCode: res.Status, FinalURL: res.FinalURL}
	if page, perr := extract.Parse(res.Body, res.ContentType, u); perr == nil {
		tr.PageTitle = page.Title()
		if c := s.registry.Select(u, page); c != nil {
			tr.Detected = c.Key()
			tr.DetectedName = c.Name()
			if p, err := c.Extract(ctx, connectors.Input{URL: u, HTML: res.Body, ContentType: res.ContentType, FetchedAt: res.FetchedAt, Config: src.Config}); err == nil && p != nil {
				tr.ProductDetected = true
				tr.Warnings = p.Warnings
			}
		}
	}
	status := "active"
	var lastErr any
	if !tr.Reachable {
		status = "error"
		lastErr = "HTTP " + http.StatusText(res.Status)
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE sources SET last_checked_at=UTC_TIMESTAMP(3), status=?, last_error=?,
		updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`, status, lastErr, tenantID, id)
	return tr, nil
}

// ------------------------------------------------------------------ handler --

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(svc *Service, db *sql.DB) *Handler { return &Handler{svc: svc, db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/sources", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/{id}", h.get)
		r.Patch("/{id}", h.update)
		r.Delete("/{id}", h.delete)
		r.Post("/{id}/test", h.test)
	})
	r.Get("/connectors", h.connectors)
	r.Get("/connectors/{key}", h.connectorDetail)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	list, err := h.svc.List(r.Context(), p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, list, nil)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.DecodeJSON(w, r, &in, 256<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	src, err := h.svc.Create(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "source.create", "source", src.ID, map[string]any{"connector": src.Connector})
	httpx.Created(w, r, src)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	src, err := h.svc.Get(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, src, nil)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.DecodeJSON(w, r, &in, 256<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	src, err := h.svc.Update(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "source.update", "source", src.ID, nil)
	httpx.OK(w, r, src, nil)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "source.delete", "source", id, nil)
	httpx.NoContent(w)
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	res, err := h.svc.Test(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, res, nil)
}

func (h *Handler) connectors(w http.ResponseWriter, r *http.Request) {
	httpx.OK(w, r, h.svc.registry.All(), nil)
}

func (h *Handler) connectorDetail(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	for _, info := range h.svc.registry.All() {
		if info.Key == key {
			httpx.OK(w, r, info, nil)
			return
		}
	}
	httpx.Fail(w, r, apperr.NotFound("connector"))
}
