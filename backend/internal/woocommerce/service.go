package woocommerce

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/billing"
	"universalscraper/internal/ids"
	"universalscraper/internal/queue"
	"universalscraper/internal/security"
)

type Store struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	BaseURL         string     `json:"base_url"`
	Status          string     `json:"status"`
	VerifySSL       bool       `json:"verify_ssl"`
	APIVersion      string     `json:"api_version"`
	SyncPrice       bool       `json:"sync_price"`
	SyncStock       bool       `json:"sync_stock"`
	SyncDescription bool       `json:"sync_description"`
	SyncImages      bool       `json:"sync_images"`
	DefaultStatus   string     `json:"default_status"`
	PriceMarkupPct  float64    `json:"price_markup_pct"`
	PriceRounding   int        `json:"price_rounding"`
	AutoSync        bool       `json:"auto_sync"`
	CredentialsSet  bool       `json:"credentials_set"`
	LastCheckedAt   *time.Time `json:"last_checked_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type StoreInput struct {
	Name            string   `json:"name"`
	BaseURL         string   `json:"base_url"`
	ConsumerKey     string   `json:"consumer_key"`
	ConsumerSecret  string   `json:"consumer_secret"`
	Status          string   `json:"status,omitempty"`
	VerifySSL       *bool    `json:"verify_ssl,omitempty"`
	APIVersion      string   `json:"api_version,omitempty"`
	SyncPrice       *bool    `json:"sync_price,omitempty"`
	SyncStock       *bool    `json:"sync_stock,omitempty"`
	SyncDescription *bool    `json:"sync_description,omitempty"`
	SyncImages      *bool    `json:"sync_images,omitempty"`
	DefaultStatus   string   `json:"default_status,omitempty"`
	PriceMarkupPct  *float64 `json:"price_markup_pct,omitempty"`
	PriceRounding   *int     `json:"price_rounding,omitempty"`
	AutoSync        *bool    `json:"auto_sync,omitempty"`
}

type ProductMap struct {
	ID           string     `json:"id"`
	StoreID      string     `json:"store_id"`
	StoreName    string     `json:"store_name,omitempty"`
	ProductID    string     `json:"product_id"`
	ProductTitle string     `json:"product_title,omitempty"`
	RemoteID     *int64     `json:"remote_id,omitempty"`
	RemoteSKU    string     `json:"remote_sku,omitempty"`
	RemoteURL    string     `json:"remote_url,omitempty"`
	Status       string     `json:"status"`
	LastSyncedAt *time.Time `json:"last_synced_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type CategoryMap struct {
	ID                 string    `json:"id"`
	StoreID            string    `json:"store_id"`
	SourceCategory     string    `json:"source_category"`
	RemoteCategoryID   int64     `json:"remote_category_id"`
	RemoteCategoryName string    `json:"remote_category_name"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type PublishResult struct {
	StoreID        string `json:"store_id"`
	ProductID      string `json:"product_id"`
	RemoteID       int64  `json:"remote_id"`
	RemoteURL      string `json:"remote_url,omitempty"`
	Status         string `json:"status"`
	CategoryMapped bool   `json:"category_mapped"`
	Updated        bool   `json:"updated"`
	Variable       bool   `json:"variable"`
	VariantCount   int    `json:"variant_count"`
}

type Stats struct {
	Stores    int            `json:"stores"`
	Published int            `json:"published"`
	Failed    int            `json:"failed"`
	Pending   int            `json:"pending"`
	ByStatus  map[string]int `json:"by_status"`
}

type Service struct {
	db      *sql.DB
	cipher  *security.Cipher
	billing *billing.Service
	queue   *queue.Queue
}

func NewService(db *sql.DB, cipher *security.Cipher, billingSvc *billing.Service, q *queue.Queue) *Service {
	return &Service{db: db, cipher: cipher, billing: billingSvc, queue: q}
}

const storeCols = `id, name, base_url, status, verify_ssl, api_version, sync_price, sync_stock,
	sync_description, sync_images, default_status, price_markup_pct, price_rounding, auto_sync,
	last_checked_at, COALESCE(last_error,''), created_at, updated_at`

func scanStore(row interface{ Scan(...any) error }) (*Store, error) {
	var s Store
	var checked sql.NullTime
	if err := row.Scan(&s.ID, &s.Name, &s.BaseURL, &s.Status, &s.VerifySSL, &s.APIVersion,
		&s.SyncPrice, &s.SyncStock, &s.SyncDescription, &s.SyncImages, &s.DefaultStatus,
		&s.PriceMarkupPct, &s.PriceRounding, &s.AutoSync,
		&checked, &s.LastError, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	if checked.Valid {
		t := checked.Time
		s.LastCheckedAt = &t
	}
	s.CredentialsSet = true
	return &s, nil
}

func (s *Service) ListStores(ctx context.Context, tenantID string) ([]Store, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+storeCols+` FROM woocommerce_stores WHERE tenant_id=? ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Store{}
	for rows.Next() {
		st, err := scanStore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *st)
	}
	return out, rows.Err()
}

func (s *Service) GetStore(ctx context.Context, tenantID, id string) (*Store, error) {
	st, err := scanStore(s.db.QueryRowContext(ctx, `SELECT `+storeCols+` FROM woocommerce_stores WHERE tenant_id=? AND id=?`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("woocommerce store")
	}
	return st, err
}

func (s *Service) CreateStore(ctx context.Context, tenantID string, in StoreInput) (*Store, error) {
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) < 2 || len([]rune(in.Name)) > 160 {
		return nil, apperr.InvalidField("name", "must be between 2 and 160 characters")
	}
	if err := validateStoreURL(in.BaseURL); err != nil {
		return nil, apperr.InvalidField("base_url", err.Error())
	}
	if strings.TrimSpace(in.ConsumerKey) == "" || strings.TrimSpace(in.ConsumerSecret) == "" {
		return nil, apperr.InvalidField("consumer_key", "consumer key and secret are required")
	}
	if s.billing != nil {
		if err := s.billing.EnsureWooStoreCapacity(ctx, tenantID); err != nil {
			return nil, err
		}
	}
	key, err := s.cipher.EncryptString(strings.TrimSpace(in.ConsumerKey))
	if err != nil {
		return nil, err
	}
	secret, err := s.cipher.EncryptString(strings.TrimSpace(in.ConsumerSecret))
	if err != nil {
		return nil, err
	}
	id := ids.New()
	now := time.Now().UTC()
	verify := true
	if in.VerifySSL != nil {
		verify = *in.VerifySSL
	}
	status := in.Status
	if status != "paused" {
		status = "active"
	}
	defaultStatus := in.DefaultStatus
	if defaultStatus != "publish" && defaultStatus != "pending" {
		defaultStatus = "draft"
	}
	markup, rounding, err := priceRule(in.PriceMarkupPct, in.PriceRounding)
	if err != nil {
		return nil, err
	}
	if s.billing != nil && boolOr(in.AutoSync, false) {
		ok, err := s.billing.HasFeature(ctx, tenantID, "auto_sync")
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, apperr.New(402, "plan_feature_required", "Auto-sync is included in the Pro plan and above. Upgrade to enable it.")
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO woocommerce_stores
		(id, tenant_id, name, base_url, consumer_key, consumer_secret, status, verify_ssl, api_version,
		 sync_price, sync_stock, sync_description, sync_images, default_status, price_markup_pct, price_rounding,
		 auto_sync, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, tenantID, in.Name, strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"), key, secret,
		status, verify, apiVersion(in.APIVersion), boolOr(in.SyncPrice, true), boolOr(in.SyncStock, true),
		boolOr(in.SyncDescription, false), boolOr(in.SyncImages, false), defaultStatus, markup, rounding,
		boolOr(in.AutoSync, false), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, apperr.New(409, "store_name_taken", "A WooCommerce store with this name already exists")
		}
		return nil, err
	}
	return s.GetStore(ctx, tenantID, id)
}

func (s *Service) UpdateStore(ctx context.Context, tenantID, id string, in StoreInput) (*Store, error) {
	if _, err := s.GetStore(ctx, tenantID, id); err != nil {
		return nil, err
	}
	sets := []string{}
	args := []any{}
	if in.Name != "" {
		name := strings.TrimSpace(in.Name)
		if len([]rune(name)) < 2 || len([]rune(name)) > 160 {
			return nil, apperr.InvalidField("name", "must be between 2 and 160 characters")
		}
		sets = append(sets, "name=?")
		args = append(args, name)
	}
	if in.BaseURL != "" {
		if err := validateStoreURL(in.BaseURL); err != nil {
			return nil, apperr.InvalidField("base_url", err.Error())
		}
		sets = append(sets, "base_url=?")
		args = append(args, strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"))
	}
	if in.ConsumerKey != "" {
		key, err := s.cipher.EncryptString(strings.TrimSpace(in.ConsumerKey))
		if err != nil {
			return nil, err
		}
		sets = append(sets, "consumer_key=?")
		args = append(args, key)
	}
	if in.ConsumerSecret != "" {
		secret, err := s.cipher.EncryptString(strings.TrimSpace(in.ConsumerSecret))
		if err != nil {
			return nil, err
		}
		sets = append(sets, "consumer_secret=?")
		args = append(args, secret)
	}
	if in.Status == "active" || in.Status == "paused" {
		sets = append(sets, "status=?")
		args = append(args, in.Status)
	}
	if in.VerifySSL != nil {
		sets = append(sets, "verify_ssl=?")
		args = append(args, *in.VerifySSL)
	}
	if in.APIVersion != "" {
		sets = append(sets, "api_version=?")
		args = append(args, apiVersion(in.APIVersion))
	}
	if in.SyncPrice != nil {
		sets = append(sets, "sync_price=?")
		args = append(args, *in.SyncPrice)
	}
	if in.SyncStock != nil {
		sets = append(sets, "sync_stock=?")
		args = append(args, *in.SyncStock)
	}
	if in.SyncDescription != nil {
		sets = append(sets, "sync_description=?")
		args = append(args, *in.SyncDescription)
	}
	if in.SyncImages != nil {
		sets = append(sets, "sync_images=?")
		args = append(args, *in.SyncImages)
	}
	if in.DefaultStatus != "" {
		st := in.DefaultStatus
		if st != "publish" && st != "pending" {
			st = "draft"
		}
		sets = append(sets, "default_status=?")
		args = append(args, st)
	}
	if in.PriceMarkupPct != nil {
		if err := validateMarkup(*in.PriceMarkupPct); err != nil {
			return nil, err
		}
		sets = append(sets, "price_markup_pct=?")
		args = append(args, *in.PriceMarkupPct)
	}
	if in.PriceRounding != nil {
		if err := validateRounding(*in.PriceRounding); err != nil {
			return nil, err
		}
		sets = append(sets, "price_rounding=?")
		args = append(args, *in.PriceRounding)
	}
	if in.AutoSync != nil {
		if *in.AutoSync && s.billing != nil {
			ok, err := s.billing.HasFeature(ctx, tenantID, "auto_sync")
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, apperr.New(402, "plan_feature_required", "Auto-sync is included in the Pro plan and above. Upgrade to enable it.")
			}
		}
		sets = append(sets, "auto_sync=?")
		args = append(args, *in.AutoSync)
	}
	if len(sets) == 0 {
		return s.GetStore(ctx, tenantID, id)
	}
	sets = append(sets, "updated_at=UTC_TIMESTAMP(3)")
	args = append(args, tenantID, id)
	res, err := s.db.ExecContext(ctx, `UPDATE woocommerce_stores SET `+strings.Join(sets, ", ")+` WHERE tenant_id=? AND id=?`, args...) // #nosec G202 -- sets are fixed column fragments
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, apperr.NotFound("woocommerce store")
	}
	return s.GetStore(ctx, tenantID, id)
}

func (s *Service) DeleteStore(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM woocommerce_stores WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("woocommerce store")
	}
	return nil
}

func (s *Service) clientFor(ctx context.Context, tenantID, storeID string) (*Client, *Store, error) {
	st, err := s.GetStore(ctx, tenantID, storeID)
	if err != nil {
		return nil, nil, err
	}
	if st.Status != "active" {
		return nil, nil, apperr.New(409, "store_paused", "This WooCommerce store is paused")
	}
	var key, secret string
	if err := s.db.QueryRowContext(ctx, `SELECT consumer_key, consumer_secret FROM woocommerce_stores WHERE tenant_id=? AND id=?`, tenantID, storeID).Scan(&key, &secret); err != nil {
		return nil, nil, err
	}
	decKey, err := s.cipher.DecryptString(key)
	if err != nil {
		return nil, st, fmt.Errorf("decrypt consumer key: %w", err)
	}
	decSecret, err := s.cipher.DecryptString(secret)
	if err != nil {
		return nil, st, fmt.Errorf("decrypt consumer secret: %w", err)
	}
	client, err := NewClient(st.BaseURL, st.APIVersion, decKey, decSecret, st.VerifySSL)
	if err != nil {
		return nil, st, err
	}
	return client, st, nil
}

func (s *Service) TestConnection(ctx context.Context, tenantID, storeID string) (time.Duration, error) {
	client, _, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	err = client.Ping(ctx)
	latency := time.Since(start)
	if err != nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE woocommerce_stores SET last_checked_at=UTC_TIMESTAMP(3), last_error=?, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`,
			truncate(err.Error(), 500), tenantID, storeID)
		return latency, err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE woocommerce_stores SET last_checked_at=UTC_TIMESTAMP(3), last_error=NULL, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`, tenantID, storeID)
	return latency, nil
}

func (s *Service) Categories(ctx context.Context, tenantID, storeID string) ([]Category, error) {
	client, _, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	return client.Categories(ctx)
}

func (s *Service) ListCategoryMaps(ctx context.Context, tenantID, storeID string) ([]CategoryMap, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, store_id, source_category, remote_category_id, remote_category_name, created_at, updated_at
		FROM woocommerce_category_map WHERE tenant_id=? AND store_id=? ORDER BY source_category`, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CategoryMap{}
	for rows.Next() {
		var m CategoryMap
		if err := rows.Scan(&m.ID, &m.StoreID, &m.SourceCategory, &m.RemoteCategoryID, &m.RemoteCategoryName, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Service) MapCategory(ctx context.Context, tenantID, storeID, source string, remoteID int64, remoteName string) (*CategoryMap, error) {
	source = strings.TrimSpace(source)
	if source == "" || remoteID <= 0 {
		return nil, apperr.InvalidField("category", "source category and remote category id are required")
	}
	if _, err := s.GetStore(ctx, tenantID, storeID); err != nil {
		return nil, err
	}
	id := ids.New()
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `INSERT INTO woocommerce_category_map
		(id, tenant_id, store_id, source_category, remote_category_id, remote_category_name, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE remote_category_id=VALUES(remote_category_id), remote_category_name=VALUES(remote_category_name), updated_at=VALUES(updated_at)`,
		id, tenantID, storeID, source, remoteID, strings.TrimSpace(remoteName), now, now)
	if err != nil {
		return nil, err
	}
	var m CategoryMap
	err = s.db.QueryRowContext(ctx, `SELECT id, store_id, source_category, remote_category_id, remote_category_name, created_at, updated_at
		FROM woocommerce_category_map WHERE store_id=? AND source_category=?`, storeID, source).
		Scan(&m.ID, &m.StoreID, &m.SourceCategory, &m.RemoteCategoryID, &m.RemoteCategoryName, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *Service) DeleteCategoryMap(ctx context.Context, tenantID, storeID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM woocommerce_category_map WHERE tenant_id=? AND store_id=? AND id=?`, tenantID, storeID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("category mapping")
	}
	return nil
}

type productRow struct {
	ID          string
	Title       string
	Description string
	SKU         string
	Price       sql.NullFloat64
	Original    sql.NullFloat64
	Stock       sql.NullInt64
	StockStatus string
	Currency    string
	SourceURL   string
	Category    string
}

func (s *Service) loadProduct(ctx context.Context, tenantID, productID string) (*productRow, error) {
	var p productRow
	err := s.db.QueryRowContext(ctx, `SELECT p.id, p.title, COALESCE(p.description,''), COALESCE(p.sku,''),
		p.price, p.original_price, p.stock, COALESCE(p.stock_status,''), p.currency, p.source_url, COALESCE(c.name,'')
		FROM products p LEFT JOIN categories c ON c.id = p.category_id AND c.tenant_id = p.tenant_id
		WHERE p.tenant_id=? AND p.id=? AND p.deleted_at IS NULL`, tenantID, productID).
		Scan(&p.ID, &p.Title, &p.Description, &p.SKU, &p.Price, &p.Original, &p.Stock, &p.StockStatus, &p.Currency, &p.SourceURL, &p.Category)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("product")
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) productImages(ctx context.Context, tenantID, productID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT url FROM product_images WHERE tenant_id=? AND product_id=? ORDER BY position, id`, tenantID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err == nil && strings.HasPrefix(u, "http") {
			out = append(out, u)
		}
	}
	return out, rows.Err()
}

func (s *Service) categoryRemoteID(ctx context.Context, tenantID, storeID, source string) (int64, bool, error) {
	if strings.TrimSpace(source) == "" {
		return 0, false, nil
	}
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT remote_category_id FROM woocommerce_category_map
		WHERE tenant_id=? AND store_id=? AND source_category=?`, tenantID, storeID, source).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

func buildPayload(p *productRow, images []string, remoteCategory int64, hasCategory bool, status string, sync *Store, update bool, variants []variantRow) map[string]any {
	variable := variableReady(variants)
	payload := map[string]any{
		"name":              p.Title,
		"type":              "simple",
		"description":       p.Description,
		"short_description": truncate(p.Description, 320),
	}
	if variable {
		payload["type"] = "variable"
		payload["attributes"] = parentAttributes(variants)
	}
	if status != "" {
		payload["status"] = status
	}
	if p.SKU != "" && !variable {
		payload["sku"] = p.SKU
	}
	if !variable {
		if p.Price.Valid {
			var original *float64
			if p.Original.Valid && p.Original.Float64 > p.Price.Float64 {
				original = &p.Original.Float64
			}
			regular, sale := storePrices(p.Price.Float64, original, sync)
			if regular > 0 {
				payload["regular_price"] = money(regular)
			}
			if sale != nil && *sale > 0 && *sale < regular {
				payload["sale_price"] = money(*sale)
			}
		}
		if p.Stock.Valid {
			payload["manage_stock"] = true
			payload["stock_quantity"] = p.Stock.Int64
			if p.Stock.Int64 <= 0 {
				payload["stock_status"] = "outofstock"
			}
		} else if p.StockStatus != "" {
			switch strings.ToLower(p.StockStatus) {
			case "out_of_stock", "outofstock", "habis":
				payload["stock_status"] = "outofstock"
			default:
				payload["stock_status"] = "instock"
			}
		}
	}
	if hasCategory {
		payload["categories"] = []map[string]any{{"id": remoteCategory}}
	}
	if len(images) > 0 {
		imgPayload := make([]map[string]any, 0, len(images))
		for _, u := range images {
			imgPayload = append(imgPayload, map[string]any{"src": u})
		}
		payload["images"] = imgPayload
	}
	if update && sync != nil {
		if !sync.SyncPrice {
			delete(payload, "regular_price")
			delete(payload, "sale_price")
		}
		if !sync.SyncStock {
			delete(payload, "manage_stock")
			delete(payload, "stock_quantity")
			delete(payload, "stock_status")
		}
		if !sync.SyncDescription {
			delete(payload, "description")
			delete(payload, "short_description")
		}
		if !sync.SyncImages {
			delete(payload, "images")
		}
	}
	return payload
}

func isAPIStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

func (s *Service) Publish(ctx context.Context, tenantID, storeID, productID, status string) (*PublishResult, error) {
	client, store, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	release, err := s.acquirePublishLock(ctx, storeID, productID)
	if err != nil {
		return nil, err
	}
	defer release()
	pre, err := s.validateProduct(ctx, tenantID, storeID, productID)
	if err != nil {
		return nil, err
	}
	if !pre.Ready {
		message := "Product is not ready to publish: " + strings.Join(pre.Errors, "; ")
		return nil, apperr.WithDetails(apperr.New(422, "publish_preflight", message), pre)
	}
	product, err := s.loadProduct(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	images, err := s.productImages(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	variants, err := s.loadVariants(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	remoteCategory, hasCategory, err := s.categoryRemoteID(ctx, tenantID, storeID, product.Category)
	if err != nil {
		return nil, err
	}
	requested := status
	if requested != "publish" && requested != "draft" && requested != "pending" {
		status = store.DefaultStatus
	}

	var remoteID int64
	var rawVariationMap []byte
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(remote_id,0),
		COALESCE(remote_variation_map, CAST('{}' AS JSON))
		FROM woocommerce_product_map WHERE tenant_id=? AND store_id=? AND product_id=?`,
		tenantID, storeID, productID).Scan(&remoteID, &rawVariationMap)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	update := remoteID > 0
	if update && requested != "publish" && requested != "draft" && requested != "pending" {
		// A sync must not change the remote status; omit it from the payload.
		status = ""
	}
	payload := buildPayload(product, images, remoteCategory, hasCategory, status, store, update, variants)

	var response *ProductResponse
	if update {
		response, err = client.UpdateProduct(ctx, remoteID, payload)
		if isAPIStatus(err, 404) {
			// The remote product was removed outside Kromeku; recreate it instead
			// of retrying a dead mapping forever.
			update = false
			rawVariationMap = nil
			response, err = client.CreateProduct(ctx, payload)
		}
	} else {
		response, err = client.CreateProduct(ctx, payload)
	}
	if err != nil {
		_ = s.recordFailure(ctx, tenantID, storeID, productID, err)
		return nil, err
	}
	if response.ID == 0 {
		err := errors.New("woocommerce did not confirm a product id")
		_ = s.recordFailure(ctx, tenantID, storeID, productID, err)
		return nil, err
	}
	mapStatus := "published"
	if update {
		mapStatus = "updated"
	}
	variable := variableReady(variants)

	existingVariations := parseVariationMap(rawVariationMap)
	// Persist the parent mapping before touching variations so a failure never
	// creates a duplicate parent product on retry. Keep the previous variation
	// map until the new one is complete.
	if err := s.saveMapping(ctx, tenantID, storeID, productID, response, "pending", encodeVariationMap(existingVariations)); err != nil {
		return nil, err
	}
	var variationMap map[string]int64
	if variable {
		variationMap, err = s.syncVariations(ctx, client, response.ID, variants, product, store, existingVariations, update)
		if err != nil {
			_ = s.recordFailure(ctx, tenantID, storeID, productID, err)
			return nil, err
		}
	} else if update && len(existingVariations) > 0 {
		// The catalog no longer has valid variant options; remove stale remote
		// variations before the parent switches back to a simple product.
		for _, variationID := range existingVariations {
			if err := client.DeleteVariation(ctx, response.ID, variationID); err != nil {
				_ = s.recordFailure(ctx, tenantID, storeID, productID, err)
				return nil, err
			}
		}
	}
	if err := s.saveMapping(ctx, tenantID, storeID, productID, response, mapStatus, encodeVariationMap(variationMap)); err != nil {
		return nil, err
	}
	return &PublishResult{
		StoreID: storeID, ProductID: productID, RemoteID: response.ID, RemoteURL: response.Permalink,
		Status: mapStatus, CategoryMapped: hasCategory, Updated: update,
		Variable: variable, VariantCount: len(variants),
	}, nil
}

func (s *Service) saveMapping(ctx context.Context, tenantID, storeID, productID string, response *ProductResponse, status string, variationMap any) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO woocommerce_product_map
		(id, tenant_id, store_id, product_id, remote_id, remote_sku, remote_url, remote_variation_map, status, last_synced_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE remote_id=VALUES(remote_id), remote_sku=VALUES(remote_sku), remote_url=VALUES(remote_url),
		remote_variation_map=VALUES(remote_variation_map),
		status=VALUES(status), last_synced_at=UTC_TIMESTAMP(3), last_error=NULL, updated_at=UTC_TIMESTAMP(3)`,
		ids.New(), tenantID, storeID, productID, response.ID, response.SKU, response.Permalink, variationMap, status)
	return err
}

// Unpublish moves a mapped remote product back to draft without deleting it.
func (s *Service) Unpublish(ctx context.Context, tenantID, storeID, productID string) (*PublishResult, error) {
	client, _, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	release, err := s.acquirePublishLock(ctx, storeID, productID)
	if err != nil {
		return nil, err
	}
	defer release()
	var remoteID int64
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(remote_id,0) FROM woocommerce_product_map
		WHERE tenant_id=? AND store_id=? AND product_id=?`, tenantID, storeID, productID).Scan(&remoteID)
	if err == sql.ErrNoRows || remoteID == 0 {
		return nil, apperr.New(409, "not_published", "This product is not published to the selected store")
	}
	if err != nil {
		return nil, err
	}
	response, err := client.UpdateProduct(ctx, remoteID, map[string]any{"status": "draft"})
	if err != nil {
		_ = s.recordFailure(ctx, tenantID, storeID, productID, err)
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE woocommerce_product_map
		SET status='unpublished', last_synced_at=UTC_TIMESTAMP(3), last_error=NULL, updated_at=UTC_TIMESTAMP(3)
		WHERE tenant_id=? AND store_id=? AND product_id=?`, tenantID, storeID, productID)
	if err != nil {
		return nil, err
	}
	return &PublishResult{
		StoreID: storeID, ProductID: productID, RemoteID: response.ID,
		RemoteURL: response.Permalink, Status: "unpublished", Updated: true,
	}, nil
}

func (s *Service) recordFailure(ctx context.Context, tenantID, storeID, productID string, cause error) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO woocommerce_product_map
		(id, tenant_id, store_id, product_id, status, last_error, created_at, updated_at)
		VALUES (?,?,?,?,'failed',?,UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))
		ON DUPLICATE KEY UPDATE status='failed', last_error=VALUES(last_error), updated_at=UTC_TIMESTAMP(3)`,
		ids.New(), tenantID, storeID, productID, truncate(cause.Error(), 500))
	return err
}

// EnqueuePublish validates ownership and product readiness, then queues one job
// per valid product/store pair. Invalid products are returned as skipped.
func (s *Service) EnqueuePublish(ctx context.Context, tenantID string, storeIDs, productIDs []string, status string) (int, []PreflightResult, error) {
	queued := 0
	skipped := []PreflightResult{}
	for _, storeID := range storeIDs {
		if _, err := s.GetStore(ctx, tenantID, storeID); err != nil {
			return queued, skipped, err
		}
		for _, productID := range productIDs {
			pre, err := s.validateProduct(ctx, tenantID, storeID, productID)
			if err != nil {
				return queued, skipped, err
			}
			if !pre.Ready {
				skipped = append(skipped, *pre)
				continue
			}
			key := fmt.Sprintf("woo.publish:%s:%s:%d", storeID, productID, time.Now().Unix()/60)
			_, _, err = s.queue.Enqueue(ctx, queue.EnqueueInput{
				TenantID: tenantID, Queue: "publishing", Type: "woo.publish", MaxAttempts: 3,
				Payload:        map[string]any{"store_id": storeID, "product_id": productID, "status": status},
				IdempotencyKey: key,
			})
			if err != nil {
				return queued, skipped, err
			}
			queued++
		}
	}
	return queued, skipped, nil
}

// EnqueueAutoSync queues an update for every auto-sync store where this product
// is already mapped. New products are not auto-published.
func (s *Service) EnqueueAutoSync(ctx context.Context, tenantID, productID string) (int, error) {
	if s.billing != nil {
		ok, err := s.billing.HasFeature(ctx, tenantID, "auto_sync")
		if err != nil {
			return 0, err
		}
		if !ok {
			return 0, nil
		}
	}
	rows, err := s.db.QueryContext(ctx, `SELECT m.store_id FROM woocommerce_product_map m
		JOIN woocommerce_stores st ON st.id = m.store_id AND st.tenant_id = m.tenant_id
		WHERE m.tenant_id=? AND m.product_id=? AND m.remote_id IS NOT NULL
		AND m.status IN ('published','updated') AND st.auto_sync=1 AND st.status='active'`,
		tenantID, productID)
	if err != nil {
		return 0, err
	}
	stores := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			stores = append(stores, id)
		}
	}
	_ = rows.Close()
	queued := 0
	for _, storeID := range stores {
		key := fmt.Sprintf("woo.autosync:%s:%s:%d", storeID, productID, time.Now().Unix()/60)
		if _, _, err := s.queue.Enqueue(ctx, queue.EnqueueInput{
			TenantID: tenantID, Queue: "publishing", Type: "woo.sync", MaxAttempts: 3,
			Payload:        map[string]any{"store_id": storeID, "product_id": productID},
			IdempotencyKey: key,
		}); err != nil {
			return queued, err
		}
		queued++
	}
	return queued, nil
}

// EnqueueSync queues updates only for products already mapped to the store, so
// a sync never creates new remote products.
func (s *Service) EnqueueSync(ctx context.Context, tenantID string, storeIDs []string) (int, error) {
	queued := 0
	for _, storeID := range storeIDs {
		if _, err := s.GetStore(ctx, tenantID, storeID); err != nil {
			return queued, err
		}
		rows, err := s.db.QueryContext(ctx, `SELECT m.product_id FROM woocommerce_product_map m
			JOIN products p ON p.id = m.product_id AND p.tenant_id = m.tenant_id
			WHERE m.tenant_id=? AND m.store_id=? AND m.remote_id IS NOT NULL
			AND (m.last_synced_at IS NULL OR p.updated_at > m.last_synced_at)
			ORDER BY m.updated_at ASC LIMIT 500`,
			tenantID, storeID)
		if err != nil {
			return queued, err
		}
		var productIDs []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err == nil {
				productIDs = append(productIDs, id)
			}
		}
		_ = rows.Close()
		for _, productID := range productIDs {
			pre, err := s.validateProduct(ctx, tenantID, storeID, productID)
			if err != nil || !pre.Ready {
				continue
			}
			key := fmt.Sprintf("woo.sync:%s:%s:%d", storeID, productID, time.Now().Unix()/300)
			if _, _, err := s.queue.Enqueue(ctx, queue.EnqueueInput{
				TenantID: tenantID, Queue: "publishing", Type: "woo.sync", MaxAttempts: 3,
				Payload:        map[string]any{"store_id": storeID, "product_id": productID},
				IdempotencyKey: key,
			}); err != nil {
				return queued, err
			}
			queued++
		}
	}
	return queued, nil
}

func (s *Service) ListProductMaps(ctx context.Context, tenantID, storeID, status string, limit, offset int) ([]ProductMap, int, error) {
	where := []string{"m.tenant_id=?"}
	args := []any{tenantID}
	if storeID != "" {
		where = append(where, "m.store_id=?")
		args = append(args, storeID)
	}
	if status != "" {
		where = append(where, "m.status=?")
		args = append(args, status)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM woocommerce_product_map m WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	// #nosec G202 -- cond is built only from fixed fragments with placeholders.
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.store_id, COALESCE(st.name,''), m.product_id, COALESCE(p.title,''),
		m.remote_id, COALESCE(m.remote_sku,''), COALESCE(m.remote_url,''), m.status, m.last_synced_at,
		COALESCE(m.last_error,''), m.created_at, m.updated_at
		FROM woocommerce_product_map m
		LEFT JOIN woocommerce_stores st ON st.id=m.store_id
		LEFT JOIN products p ON p.id=m.product_id
		WHERE `+cond+` ORDER BY m.updated_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []ProductMap{}
	for rows.Next() {
		var m ProductMap
		var remote sql.NullInt64
		var synced sql.NullTime
		if err := rows.Scan(&m.ID, &m.StoreID, &m.StoreName, &m.ProductID, &m.ProductTitle, &remote,
			&m.RemoteSKU, &m.RemoteURL, &m.Status, &synced, &m.LastError, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, 0, err
		}
		if remote.Valid {
			m.RemoteID = &remote.Int64
		}
		if synced.Valid {
			t := synced.Time
			m.LastSyncedAt = &t
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

func (s *Service) Stats(ctx context.Context, tenantID string) (*Stats, error) {
	out := &Stats{ByStatus: map[string]int{}}
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM woocommerce_stores WHERE tenant_id=?`, tenantID).Scan(&out.Stores); err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM woocommerce_product_map WHERE tenant_id=? GROUP BY status`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		out.ByStatus[status] = count
	}
	out.Published = out.ByStatus["published"] + out.ByStatus["updated"]
	out.Failed = out.ByStatus["failed"]
	out.Pending = out.ByStatus["pending"]
	return out, rows.Err()
}

func validateStoreURL(raw string) error {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("must be a valid http(s) URL")
	}
	if u.User != nil {
		return errors.New("must not contain credentials")
	}
	if u.Scheme == "http" && !(allowPrivateHosts() && isLoopback(u.Hostname())) {
		return errors.New("WooCommerce stores must use HTTPS")
	}
	return nil
}

func apiVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "wc/v3"
	}
	if !strings.HasPrefix(v, "wc/") {
		return "wc/v3"
	}
	return v
}

func boolOr(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func money(v float64) string {
	return strconv.FormatFloat(v, 'f', 2, 64)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
