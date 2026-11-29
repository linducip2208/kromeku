// Package stores manages tenant stores (marketplace, web and offline channels).
package stores

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/apperr"
	"universalscraper/internal/audit"
	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
	"universalscraper/internal/ids"
)

type Store struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Platform  string    `json:"platform"`
	URL       string    `json:"url,omitempty"`
	Currency  string    `json:"currency"`
	Timezone  string    `json:"timezone"`
	Status    string    `json:"status"`
	SourceID  *string   `json:"source_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Input struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	URL      string `json:"url,omitempty"`
	Currency string `json:"currency,omitempty"`
	Timezone string `json:"timezone,omitempty"`
	Status   string `json:"status,omitempty"`
	SourceID string `json:"source_id,omitempty"`
}

var platforms = map[string]bool{
	"shopee": true, "tokopedia": true, "shopify": true, "woocommerce": true, "wordpress": true,
	"custom": true, "offline": true, "pos": true, "tiktok": true, "lazada": true,
}

type Service struct{ db *sql.DB }

func NewService(db *sql.DB) *Service { return &Service{db: db} }

func (s *Service) List(ctx context.Context, tenantID string) ([]Store, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, platform, COALESCE(url,''), currency, timezone, status, source_id, created_at, updated_at
		FROM stores WHERE tenant_id=? ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Store{}
	for rows.Next() {
		var st Store
		var sourceID sql.NullString
		if err := rows.Scan(&st.ID, &st.Name, &st.Platform, &st.URL, &st.Currency, &st.Timezone, &st.Status, &sourceID, &st.CreatedAt, &st.UpdatedAt); err != nil {
			return nil, err
		}
		if sourceID.Valid {
			st.SourceID = &sourceID.String
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Service) Get(ctx context.Context, tenantID, id string) (*Store, error) {
	var st Store
	var sourceID sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, name, platform, COALESCE(url,''), currency, timezone, status, source_id, created_at, updated_at
		FROM stores WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&st.ID, &st.Name, &st.Platform, &st.URL, &st.Currency, &st.Timezone, &st.Status, &sourceID, &st.CreatedAt, &st.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("store")
	}
	if sourceID.Valid {
		st.SourceID = &sourceID.String
	}
	return &st, err
}

func (s *Service) normalize(ctx context.Context, tenantID string, in *Input) error {
	fields := map[string]string{}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 160 {
		fields["name"] = "must be between 2 and 160 characters"
	}
	in.Platform = strings.ToLower(strings.TrimSpace(in.Platform))
	if !platforms[in.Platform] {
		fields["platform"] = "unsupported platform"
	}
	if in.URL != "" {
		u, err := url.Parse(in.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			fields["url"] = "must be a valid http(s) URL"
		}
	}
	if in.Currency == "" {
		in.Currency = "IDR"
	}
	in.Currency = strings.ToUpper(in.Currency)
	if len(in.Currency) != 3 {
		fields["currency"] = "must be a 3-letter ISO code"
	}
	if in.Timezone == "" {
		in.Timezone = "Asia/Jakarta"
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.Status != "active" && in.Status != "paused" && in.Status != "closed" {
		fields["status"] = "must be active, paused or closed"
	}
	if in.SourceID != "" {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sources WHERE tenant_id=? AND id=?`, tenantID, in.SourceID).Scan(&n); err != nil || n == 0 {
			fields["source_id"] = "source not found"
		}
	}
	if len(fields) > 0 {
		return apperr.Validation(fields)
	}
	return nil
}

func (s *Service) Create(ctx context.Context, tenantID string, in Input) (*Store, error) {
	if err := s.normalize(ctx, tenantID, &in); err != nil {
		return nil, err
	}
	id := ids.New()
	var src any
	if in.SourceID != "" {
		src = in.SourceID
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO stores (id, tenant_id, name, platform, url, currency, timezone, status, source_id, created_at, updated_at)
		VALUES (?,?,?,?,NULLIF(?,''),?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
		id, tenantID, in.Name, in.Platform, in.URL, in.Currency, in.Timezone, in.Status, src)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, tenantID, id)
}

func (s *Service) Update(ctx context.Context, tenantID, id string, in Input) (*Store, error) {
	cur, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if in.Platform == "" {
		in.Platform = cur.Platform
	}
	if in.URL == "" {
		in.URL = cur.URL
	}
	if in.Currency == "" {
		in.Currency = cur.Currency
	}
	if in.Timezone == "" {
		in.Timezone = cur.Timezone
	}
	if in.Status == "" {
		in.Status = cur.Status
	}
	if in.SourceID == "" && cur.SourceID != nil {
		in.SourceID = *cur.SourceID
	}
	if err := s.normalize(ctx, tenantID, &in); err != nil {
		return nil, err
	}
	var src any
	if in.SourceID != "" {
		src = in.SourceID
	}
	_, err = s.db.ExecContext(ctx, `UPDATE stores SET name=?, platform=?, url=NULLIF(?,''), currency=?, timezone=?,
		status=?, source_id=?, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`,
		in.Name, in.Platform, in.URL, in.Currency, in.Timezone, in.Status, src, tenantID, id)
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, tenantID, id)
}

func (s *Service) Delete(ctx context.Context, tenantID, id string) error {
	var orders int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id=? AND store_id=?`, tenantID, id).Scan(&orders)
	if orders > 0 {
		return apperr.New(http.StatusConflict, "store_in_use", "This store has orders. Close it instead of deleting.")
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM stores WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("store")
	}
	return nil
}

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(db *sql.DB) *Handler { return &Handler{svc: NewService(db), db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Route("/stores", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/{id}", h.get)
		r.Patch("/{id}", h.update)
		r.Delete("/{id}", h.delete)
	})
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
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	st, err := h.svc.Create(r.Context(), p.TenantID, in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "store.create", "store", st.ID, map[string]any{"platform": st.Platform})
	httpx.Created(w, r, st)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	st, err := h.svc.Get(r.Context(), p.TenantID, chi.URLParam(r, "id"))
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	httpx.OK(w, r, st, nil)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	p := identity.Must(r.Context())
	st, err := h.svc.Update(r.Context(), p.TenantID, chi.URLParam(r, "id"), in)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "store.update", "store", st.ID, nil)
	httpx.OK(w, r, st, nil)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	id := chi.URLParam(r, "id")
	if err := h.svc.Delete(r.Context(), p.TenantID, id); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	audit.Write(r.Context(), h.db, r, "store.delete", "store", id, nil)
	httpx.NoContent(w)
}
