// Package images mirrors remote product images into tenant storage, enforcing
// the plan's storage quota and validating content before writing.
package images

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"universalscraper/internal/billing"
	"universalscraper/internal/security"
	"universalscraper/internal/storage"
)

type Service struct {
	db      *sql.DB
	fetcher *security.Fetcher
	store   *storage.Store
	billing *billing.Service
	log     *slog.Logger
}

func NewService(db *sql.DB, fetcher *security.Fetcher, store *storage.Store, billingSvc *billing.Service, log *slog.Logger) *Service {
	return &Service{db: db, fetcher: fetcher, store: store, billing: billingSvc, log: log}
}

var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/jpg":  ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
	"image/avif": ".avif",
}

const maxImageBytes = 12 << 20

// Mirror downloads one product image and attaches the local path. When the
// storage quota is exhausted the remote URL remains valid, so the product is
// not put into a failing state.
func (s *Service) Mirror(ctx context.Context, tenantID, productID, imageURL string) error {
	var existing sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT local_path FROM product_images WHERE tenant_id=? AND product_id=? AND url=?`,
		tenantID, productID, imageURL).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if existing.Valid && existing.String != "" {
		return nil // already mirrored
	}
	res, err := s.fetcher.Fetch(ctx, imageURL, nil, maxImageBytes)
	if err != nil {
		return fmt.Errorf("download image: %w", err)
	}
	if res.Status != http.StatusOK {
		return fmt.Errorf("image returned HTTP %d", res.Status)
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(res.ContentType, ";")[0]))
	ext, ok := allowedTypes[ct]
	if !ok {
		return fmt.Errorf("unsupported image content type %q", ct)
	}
	if len(res.Body) == 0 {
		return errors.New("empty image body")
	}
	sum := sha256.Sum256(res.Body)
	hash := hex.EncodeToString(sum[:])
	rel, size, err := s.store.Save(tenantID, "images", hash+ext, bytesReader(res.Body))
	if err != nil {
		return err
	}
	committed := false
	err = func() error {
		tx, berr := s.db.BeginTx(ctx, nil)
		if berr != nil {
			return berr
		}
		defer func() { _ = tx.Rollback() }()
		meter, merr := s.billing.MeterTx(ctx, tx, tenantID)
		if merr != nil {
			return merr
		}
		if merr := meter.ConsumeMetric(billing.MetricStorage, size); merr != nil {
			return merr
		}
		if _, err := tx.ExecContext(ctx, `UPDATE product_images SET local_path=? WHERE tenant_id=? AND product_id=? AND url=?`,
			rel, tenantID, productID, imageURL); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		committed = true
		return nil
	}()
	if err != nil {
		_ = s.store.Delete(rel)
		if isQuota(err) {
			s.log.Info("image mirroring skipped: storage quota", "tenant", tenantID)
			return nil
		}
		return err
	}
	if !committed {
		_ = s.store.Delete(rel)
	}
	return nil
}

func isQuota(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "quota_exceeded") || strings.Contains(strings.ToLower(err.Error()), "quota")
}

type reader struct {
	data []byte
	pos  int
}

func (r *reader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, ioEOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

var ioEOF = errors.New("EOF")

func bytesReader(b []byte) *reader { return &reader{data: b} }
