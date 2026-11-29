package products

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/catalog"
	"universalscraper/internal/domain"
	"universalscraper/internal/ids"
)

type Actor struct {
	UserID string
	Type   string
}

// ImageHook is invoked after a product is persisted so the application can
// enqueue image mirroring jobs without coupling products to the queue.
type ImageHook func(ctx context.Context, tenantID, productID string, urls []string)

// ChangeHook is invoked after a product changes price or stock so the
// application can notify watchers and auto-sync WooCommerce mappings.
type ChangeHook func(ctx context.Context, tenantID, productID string, change *UpsertResult)

type Service struct {
	db         *sql.DB
	repo       *Repo
	billing    *billing.Service
	log        *slog.Logger
	imageHook  ImageHook
	changeHook ChangeHook
}

func NewService(db *sql.DB, billingSvc *billing.Service, log *slog.Logger) *Service {
	return &Service{db: db, repo: NewRepo(db), billing: billingSvc, log: log}
}

// SetImageHook installs the post-ingest image mirroring callback.
func (s *Service) SetImageHook(hook ImageHook) { s.imageHook = hook }

// SetChangeHook installs the post-ingest price/stock callback.
func (s *Service) SetChangeHook(hook ChangeHook) { s.changeHook = hook }

func (s *Service) Repo() *Repo { return s.repo }

// Ingest normalizes and persists a product. Credit consumption and the write
// share one transaction when consumeCredit is set (extension/direct ingestion).
func (s *Service) Ingest(ctx context.Context, tenantID string, sourceID *string, actor Actor, p *domain.Product, consumeCredit bool) (*UpsertResult, *domain.Normalized, error) {
	if p == nil {
		return nil, nil, apperr.InvalidField("product", "product payload is required")
	}
	if u, err := url.Parse(strings.TrimSpace(p.URL)); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, nil, apperr.InvalidField("url", "a valid http(s) product URL is required")
	}
	n, err := catalog.Normalize(p)
	if err != nil {
		if strings.Contains(err.Error(), "title") {
			return nil, nil, apperr.InvalidField("title", "product title is required")
		}
		return nil, nil, apperr.InvalidField("url", err.Error())
	}
	if len(n.Product.Images) == 0 && n.Product.Price == nil {
		return nil, nil, apperr.Validation(map[string]string{"product": "product must include at least a price or an image"})
	}
	exists, err := s.repo.ExistsByURL(ctx, tenantID, n.URLHash)
	if err != nil {
		return nil, nil, err
	}
	if !exists {
		if err := s.billing.EnsureProductCapacity(ctx, tenantID, 1); err != nil {
			return nil, nil, err
		}
	}
	actorType := actor.Type
	if actorType == "" {
		actorType = "user"
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	if consumeCredit {
		meter, merr := s.billing.MeterTx(ctx, tx, tenantID)
		if merr != nil {
			_ = tx.Rollback()
			return nil, nil, merr
		}
		if _, cerr := meter.ConsumeCredit(1, "product_ingest", n.CanonicalURL, actor.UserID); cerr != nil {
			_ = tx.Rollback()
			return nil, nil, cerr
		}
	}
	res, err := s.repo.UpsertTx(ctx, tx, tenantID, n, sourceID, actor.UserID, actorType)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	full, err := s.repo.Get(ctx, tenantID, res.Product.ID)
	if err != nil {
		return nil, nil, err
	}
	res.Product = full
	if s.imageHook != nil && len(n.Product.Images) > 0 {
		urls := make([]string, 0, len(n.Product.Images))
		for _, img := range n.Product.Images {
			urls = append(urls, img.URL)
		}
		go func(tenant, productID string, imgURLs []string) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			s.imageHook(ctx, tenant, productID, imgURLs)
		}(tenantID, full.ID, urls)
	}
	if s.changeHook != nil && (res.Created || res.PriceChanged || res.StockChanged) {
		go func(tenant, productID string, change UpsertResult) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			s.changeHook(ctx, tenant, productID, &change)
		}(tenantID, full.ID, *res)
	}
	return res, n, nil
}

// Preview normalizes a product without persisting it or consuming credits.
func (s *Service) Preview(p *domain.Product) (*domain.Normalized, error) {
	if p == nil {
		return nil, apperr.InvalidField("product", "product payload is required")
	}
	n, err := catalog.Normalize(p)
	if err != nil {
		return nil, apperr.InvalidField("product", err.Error())
	}
	return n, nil
}

func (s *Service) Get(ctx context.Context, tenantID, id string) (*Product, error) {
	return s.repo.Get(ctx, tenantID, id)
}

func (s *Service) List(ctx context.Context, tenantID string, f ListFilter) ([]Product, int, error) {
	if f.Query != "" && len(f.Query) > 200 {
		return nil, 0, apperr.InvalidField("q", "search query is too long")
	}
	return s.repo.List(ctx, tenantID, f)
}

func (s *Service) Update(ctx context.Context, tenantID, id string, in UpdateInput, actor Actor) (*Product, error) {
	before, err := s.repo.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	after, err := s.repo.Update(ctx, tenantID, id, in, actor.UserID, actor.Type)
	if err != nil {
		return nil, err
	}
	if s.changeHook != nil && (!sameFloat(before.Price, after.Price) || !sameInt(before.Stock, after.Stock)) {
		change := UpsertResult{Product: after, PriceChanged: !sameFloat(before.Price, after.Price),
			StockChanged: !sameInt(before.Stock, after.Stock), OldPrice: before.Price, NewPrice: after.Price,
			OldStock: before.Stock, NewStock: after.Stock}
		go func(tenant, productID string, c UpsertResult) {
			hctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			s.changeHook(hctx, tenant, productID, &c)
		}(tenantID, id, change)
	}
	return after, nil
}

func sameFloat(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameInt(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Service) Delete(ctx context.Context, tenantID, id string, actor Actor) error {
	return s.repo.Delete(ctx, tenantID, id, actor.UserID, actor.Type)
}

func (s *Service) Bulk(ctx context.Context, tenantID string, idsList []string, action string, actor Actor) (int, error) {
	return s.repo.BulkStatus(ctx, tenantID, idsList, action, actor.UserID, actor.Type)
}

func (s *Service) History(ctx context.Context, tenantID, productID string, page, perPage int) ([]HistoryEntry, error) {
	return s.repo.History(ctx, tenantID, productID, perPage, (page-1)*perPage)
}

func (s *Service) PriceHistory(ctx context.Context, tenantID, productID string, limit int) ([]PricePoint, error) {
	return s.repo.PriceHistory(ctx, tenantID, productID, limit)
}

func (s *Service) ReviewQueue(ctx context.Context, tenantID string, limit int) ([]ReviewItem, int, error) {
	return s.repo.ReviewQueue(ctx, tenantID, limit)
}

func (s *Service) Stats(ctx context.Context, tenantID string) (*Stats, error) {
	return s.repo.Stats(ctx, tenantID)
}

func (s *Service) Duplicates(ctx context.Context, tenantID, id string) ([]Product, error) {
	return s.repo.Duplicates(ctx, tenantID, id)
}

func (s *Service) Merge(ctx context.Context, tenantID, sourceID, targetID string, actor Actor) error {
	return s.repo.MergeDuplicate(ctx, tenantID, sourceID, targetID, actor.UserID, actor.Type)
}

// SyncLink records that a product was re-synchronized without changing data.
func (s *Service) SyncLink(ctx context.Context, tenantID string, productID string) {
	_, _ = s.db.ExecContext(ctx, `UPDATE products SET last_synced_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`, tenantID, productID)
}

// EnsureProductCapacity exposes the billing guard for importers.
func (s *Service) EnsureProductCapacity(ctx context.Context, tenantID string, add int) error {
	return s.billing.EnsureProductCapacity(ctx, tenantID, add)
}

// NewCategory creates a category for manual assignment.
func (s *Service) NewCategory(ctx context.Context, tenantID, name, parentID string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) < 2 || len(name) > 190 {
		return "", apperr.InvalidField("name", "must be between 2 and 190 characters")
	}
	id := ids.New()
	slug := slugFor(name)
	for i := 0; i < 3; i++ {
		_, err := s.db.ExecContext(ctx, `INSERT INTO categories (id, tenant_id, parent_id, name, slug, created_at)
			VALUES (?,?,?,?,?,UTC_TIMESTAMP(3))`, id, tenantID, nullable(parentID), name, slug)
		if err == nil {
			return id, nil
		}
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			slug = slugFor(name + "-" + ids.Secret(3))
			continue
		}
		return "", err
	}
	return "", errors.New("could not allocate a unique category slug")
}

func nullable(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

var _ = billing.MetricProducts
var _ = fmt.Sprintf
