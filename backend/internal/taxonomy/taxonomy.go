// Package taxonomy manages categories, brands and sellers per tenant.
package taxonomy

import (
	"context"
	"database/sql"
	"errors"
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

type Node struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	ParentID     *string   `json:"parent_id,omitempty"`
	ExternalID   string    `json:"external_id,omitempty"`
	URL          string    `json:"url,omitempty"`
	ProductCount int       `json:"product_count"`
	CreatedAt    time.Time `json:"created_at"`
}

type Service struct{ db *sql.DB }

func NewService(db *sql.DB) *Service { return &Service{db: db} }

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prev := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prev = false
		case r == ' ' || r == '-' || r == '_' || r == '/':
			if !prev && b.Len() > 0 {
				b.WriteByte('-')
				prev = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 150 {
		out = strings.Trim(out[:150], "-")
	}
	if out == "" {
		out = "item"
	}
	return out
}

func (s *Service) uniqueSlug(ctx context.Context, table, tenantID, base string) (string, error) {
	slug := slugify(base)
	for i := 0; i < 5; i++ {
		candidate := slug
		if i > 0 {
			candidate = slug + "-" + strings.ToLower(ids.Secret(3))
		}
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE tenant_id=? AND slug=?`, tenantID, candidate).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			return candidate, nil
		}
	}
	return "", errors.New("could not allocate a unique slug")
}

// ------------------------------------------------------------------ lists ---

func (s *Service) Categories(ctx context.Context, tenantID string) ([]Node, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.id, c.name, c.slug, c.parent_id, COALESCE(c.external_id,''), c.created_at,
		(SELECT COUNT(*) FROM products p WHERE p.category_id=c.id AND p.deleted_at IS NULL)
		FROM categories c WHERE c.tenant_id=? ORDER BY c.name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Node{}
	for rows.Next() {
		var n Node
		var parent sql.NullString
		if err := rows.Scan(&n.ID, &n.Name, &n.Slug, &parent, &n.ExternalID, &n.CreatedAt, &n.ProductCount); err != nil {
			return nil, err
		}
		if parent.Valid {
			n.ParentID = &parent.String
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Service) Brands(ctx context.Context, tenantID string) ([]Node, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.id, b.name, b.slug, b.created_at,
		(SELECT COUNT(*) FROM products p WHERE p.brand_id=b.id AND p.deleted_at IS NULL)
		FROM brands b WHERE b.tenant_id=? ORDER BY b.name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Node{}
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.Slug, &n.CreatedAt, &n.ProductCount); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Service) Sellers(ctx context.Context, tenantID string) ([]Node, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.name, COALESCE(s.url,''), COALESCE(s.external_id,''), s.created_at,
		(SELECT COUNT(*) FROM products p WHERE p.seller_id=s.id AND p.deleted_at IS NULL)
		FROM sellers s WHERE s.tenant_id=? ORDER BY s.name`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Node{}
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Name, &n.URL, &n.ExternalID, &n.CreatedAt, &n.ProductCount); err != nil {
			return nil, err
		}
		n.Slug = slugify(n.Name)
		out = append(out, n)
	}
	return out, rows.Err()
}

// ------------------------------------------------------------------ create ---

type Input struct {
	Name       string `json:"name"`
	ParentID   string `json:"parent_id,omitempty"`
	ExternalID string `json:"external_id,omitempty"`
	URL        string `json:"url,omitempty"`
}

func (s *Service) Create(ctx context.Context, tenantID, kind string, in Input) (*Node, error) {
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 190 {
		return nil, apperr.InvalidField("name", "must be between 2 and 190 characters")
	}
	id := ids.New()
	var slug string
	var err error
	switch kind {
	case "category":
		var parent any
		if in.ParentID != "" {
			var n int
			if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM categories WHERE tenant_id=? AND id=?`, tenantID, in.ParentID).Scan(&n); err != nil || n == 0 {
				return nil, apperr.InvalidField("parent_id", "parent category not found")
			}
			parent = in.ParentID
		}
		slug, err = s.uniqueSlug(ctx, "categories", tenantID, name)
		if err != nil {
			return nil, err
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO categories (id, tenant_id, parent_id, name, slug, external_id, created_at)
			VALUES (?,?,?,?,?,NULLIF(?,''),UTC_TIMESTAMP(3))`, id, tenantID, parent, name, slug, in.ExternalID)
	case "brand":
		slug, err = s.uniqueSlug(ctx, "brands", tenantID, name)
		if err != nil {
			return nil, err
		}
		_, err = s.db.ExecContext(ctx, `INSERT INTO brands (id, tenant_id, name, slug, created_at)
			VALUES (?,?,?,?,UTC_TIMESTAMP(3))`, id, tenantID, name, slug)
	case "seller":
		slug = slugify(name)
		_, err = s.db.ExecContext(ctx, `INSERT INTO sellers (id, tenant_id, name, url, external_id, created_at)
			VALUES (?,?,?,NULLIF(?,''),NULLIF(?,''),UTC_TIMESTAMP(3))`, id, tenantID, name, in.URL, in.ExternalID)
	default:
		return nil, apperr.InvalidField("kind", "unsupported taxonomy kind")
	}
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, apperr.New(http.StatusConflict, "duplicate", "An item with this name already exists")
		}
		return nil, err
	}
	return &Node{ID: id, Name: name, Slug: slug, ExternalID: in.ExternalID, URL: in.URL}, nil
}

func (s *Service) Update(ctx context.Context, tenantID, kind, id string, in Input) error {
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) < 2 || len([]rune(name)) > 190 {
		return apperr.InvalidField("name", "must be between 2 and 190 characters")
	}
	var res sql.Result
	var err error
	switch kind {
	case "category":
		res, err = s.db.ExecContext(ctx, `UPDATE categories SET name=? WHERE tenant_id=? AND id=?`, name, tenantID, id)
	case "brand":
		res, err = s.db.ExecContext(ctx, `UPDATE brands SET name=? WHERE tenant_id=? AND id=?`, name, tenantID, id)
	case "seller":
		res, err = s.db.ExecContext(ctx, `UPDATE sellers SET name=?, url=NULLIF(?,'') WHERE tenant_id=? AND id=?`, name, in.URL, tenantID, id)
	default:
		return apperr.InvalidField("kind", "unsupported taxonomy kind")
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, tenantID, kind, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	switch kind {
	case "category":
		if _, err := tx.ExecContext(ctx, `UPDATE products SET category_id=NULL WHERE tenant_id=? AND category_id=?`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE categories SET parent_id=NULL WHERE tenant_id=? AND parent_id=?`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM categories WHERE tenant_id=? AND id=?`, tenantID, id); err != nil {
			return err
		}
	case "brand":
		if _, err := tx.ExecContext(ctx, `UPDATE products SET brand_id=NULL WHERE tenant_id=? AND brand_id=?`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM brands WHERE tenant_id=? AND id=?`, tenantID, id); err != nil {
			return err
		}
	case "seller":
		if _, err := tx.ExecContext(ctx, `UPDATE products SET seller_id=NULL WHERE tenant_id=? AND seller_id=?`, tenantID, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sellers WHERE tenant_id=? AND id=?`, tenantID, id); err != nil {
			return err
		}
	default:
		return apperr.InvalidField("kind", "unsupported taxonomy kind")
	}
	return tx.Commit()
}

// ------------------------------------------------------------------ handler --

type Handler struct {
	svc *Service
	db  *sql.DB
}

func NewHandler(db *sql.DB) *Handler { return &Handler{svc: NewService(db), db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Get("/categories", h.list("category"))
	r.Post("/categories", h.create("category"))
	r.Patch("/categories/{id}", h.update("category"))
	r.Delete("/categories/{id}", h.delete("category"))
	r.Get("/brands", h.list("brand"))
	r.Post("/brands", h.create("brand"))
	r.Patch("/brands/{id}", h.update("brand"))
	r.Delete("/brands/{id}", h.delete("brand"))
	r.Get("/sellers", h.list("seller"))
	r.Post("/sellers", h.create("seller"))
	r.Patch("/sellers/{id}", h.update("seller"))
	r.Delete("/sellers/{id}", h.delete("seller"))
}

func (h *Handler) list(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := identity.Must(r.Context())
		var (
			out []Node
			err error
		)
		switch kind {
		case "category":
			out, err = h.svc.Categories(r.Context(), p.TenantID)
		case "brand":
			out, err = h.svc.Brands(r.Context(), p.TenantID)
		default:
			out, err = h.svc.Sellers(r.Context(), p.TenantID)
		}
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		httpx.OK(w, r, out, nil)
	}
}

func (h *Handler) create(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in Input
		if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		p := identity.Must(r.Context())
		node, err := h.svc.Create(r.Context(), p.TenantID, kind, in)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		audit.Write(r.Context(), h.db, r, kind+".create", kind, node.ID, map[string]any{"name": node.Name})
		httpx.Created(w, r, node)
	}
}

func (h *Handler) update(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in Input
		if err := httpx.DecodeJSON(w, r, &in, 32<<10); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		p := identity.Must(r.Context())
		if err := h.svc.Update(r.Context(), p.TenantID, kind, chi.URLParam(r, "id"), in); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		audit.Write(r.Context(), h.db, r, kind+".update", kind, chi.URLParam(r, "id"), nil)
		httpx.OK(w, r, map[string]any{"id": chi.URLParam(r, "id"), "name": in.Name}, nil)
	}
}

func (h *Handler) delete(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := identity.Must(r.Context())
		id := chi.URLParam(r, "id")
		if err := h.svc.Delete(r.Context(), p.TenantID, kind, id); err != nil {
			httpx.Fail(w, r, err)
			return
		}
		audit.Write(r.Context(), h.db, r, kind+".delete", kind, id, nil)
		httpx.NoContent(w)
	}
}
