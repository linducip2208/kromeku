package products

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/domain"
	"universalscraper/internal/ids"
)

type Repo struct{ db *sql.DB }

func NewRepo(db *sql.DB) *Repo { return &Repo{db: db} }

const productSelect = `SELECT p.id, p.tenant_id, p.source_id, COALESCE(src.name,''), p.connector_key,
	p.connector_version, p.external_product_id, p.title, p.slug, p.description, p.sku,
	p.brand_id, COALESCE(b.name,''), p.category_id, COALESCE(cat.name,''), p.seller_id, COALESCE(sel.name,''),
	p.price, p.original_price, p.currency, p.discount_pct, p.stock, p.stock_status, p.rating,
	p.review_count, p.sold_count, p.shipping_info, p.extraction_method, p.source_url, p.status,
	p.quality_score, p.duplicate_of_id, p.attributes, p.last_synced_at, p.created_at, p.updated_at, p.deleted_at
	FROM products p
	LEFT JOIN sources src ON src.id = p.source_id
	LEFT JOIN brands b ON b.id = p.brand_id
	LEFT JOIN categories cat ON cat.id = p.category_id
	LEFT JOIN sellers sel ON sel.id = p.seller_id`

func scanProduct(s interface{ Scan(...any) error }) (*Product, error) {
	var p Product
	var sourceID, externalID, desc, sku, brandID, brandName, categoryID, categoryName sql.NullString
	var sellerID, sellerName, stockStatus, shipping, dupOf sql.NullString
	var price, orig, discount, rating sql.NullFloat64
	var stock, reviews, sold sql.NullInt64
	var attrs []byte
	var lastSynced, deleted sql.NullTime
	err := s.Scan(&p.ID, &p.TenantID, &sourceID, &p.SourceName, &p.ConnectorKey, &p.ConnectorVersion,
		&externalID, &p.Title, &p.Slug, &desc, &sku, &brandID, &brandName, &categoryID, &categoryName,
		&sellerID, &sellerName, &price, &orig, &p.Currency, &discount, &stock, &stockStatus, &rating,
		&reviews, &sold, &shipping, &p.ExtractionMethod, &p.SourceURL, &p.Status, &p.QualityScore,
		&dupOf, &attrs, &lastSynced, &p.CreatedAt, &p.UpdatedAt, &deleted)
	if err != nil {
		return nil, err
	}
	if sourceID.Valid {
		p.SourceID = &sourceID.String
	}
	p.ExternalProductID = externalID.String
	p.Description = desc.String
	p.SKU = sku.String
	if brandID.Valid {
		p.BrandID = &brandID.String
	}
	p.BrandName = brandName.String
	if categoryID.Valid {
		p.CategoryID = &categoryID.String
	}
	p.CategoryName = categoryName.String
	if sellerID.Valid {
		p.SellerID = &sellerID.String
	}
	p.SellerName = sellerName.String
	if price.Valid {
		p.Price = &price.Float64
	}
	if orig.Valid {
		p.OriginalPrice = &orig.Float64
	}
	if discount.Valid {
		p.DiscountPct = &discount.Float64
	}
	if stock.Valid {
		v := int(stock.Int64)
		p.Stock = &v
	}
	p.StockStatus = stockStatus.String
	if rating.Valid {
		p.Rating = &rating.Float64
	}
	if reviews.Valid {
		v := int(reviews.Int64)
		p.ReviewCount = &v
	}
	if sold.Valid {
		v := int(sold.Int64)
		p.SoldCount = &v
	}
	p.ShippingInfo = shipping.String
	if dupOf.Valid {
		p.DuplicateOfID = &dupOf.String
	}
	if len(attrs) > 0 {
		_ = json.Unmarshal(attrs, &p.Attributes)
	}
	if lastSynced.Valid {
		t := lastSynced.Time
		p.LastSyncedAt = &t
	}
	if deleted.Valid {
		t := deleted.Time
		p.DeletedAt = &t
	}
	return &p, nil
}

func (r *Repo) Get(ctx context.Context, tenantID, id string) (*Product, error) {
	p, err := scanProduct(r.db.QueryRowContext(ctx, productSelect+` WHERE p.tenant_id=? AND p.id=?`, tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := r.attachChildren(ctx, tenantID, []*Product{p}, true); err != nil {
		return nil, err
	}
	return p, nil
}

func (r *Repo) findByURLHash(ctx context.Context, q queryer, tenantID, urlHash string) (*struct {
	ID       string
	Price    sql.NullFloat64
	Original sql.NullFloat64
	Stock    sql.NullInt64
	Title    string
	Status   string
	SKU      string
	SourceID sql.NullString
}, error) {
	var x struct {
		ID       string
		Price    sql.NullFloat64
		Original sql.NullFloat64
		Stock    sql.NullInt64
		Title    string
		Status   string
		SKU      string
		SourceID sql.NullString
	}
	err := q.QueryRowContext(ctx, `SELECT id, price, original_price, stock, title, status, COALESCE(sku,''), source_id
		FROM products WHERE tenant_id=? AND url_hash=? FOR UPDATE`, tenantID, urlHash).
		Scan(&x.ID, &x.Price, &x.Original, &x.Stock, &x.Title, &x.Status, &x.SKU, &x.SourceID)
	return &x, err
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Upsert writes a normalized product in its own transaction.
func (r *Repo) Upsert(ctx context.Context, tenantID string, n *domain.Normalized, sourceID *string, actorID, actorType string) (*UpsertResult, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	res, err := r.UpsertTx(ctx, tx, tenantID, n, sourceID, actorID, actorType)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	full, err := r.Get(ctx, tenantID, res.Product.ID)
	if err != nil {
		return nil, err
	}
	res.Product = full
	return res, nil
}

// UpsertTx writes a normalized product inside a caller-supplied transaction,
// merging duplicates by canonical URL, source external id, or SKU (the last
// one is flagged, never merged silently).
func (r *Repo) UpsertTx(ctx context.Context, tx *sql.Tx, tenantID string, n *domain.Normalized, sourceID *string, actorID, actorType string) (*UpsertResult, error) {
	now := time.Now().UTC()
	p := n.Product
	brandName := strings.TrimSpace(p.Brand)
	catPath := strings.TrimSpace(p.Category)
	sellerName := strings.TrimSpace(p.SellerName)

	brandID, err := ensureBrand(ctx, tx, tenantID, brandName)
	if err != nil {
		return nil, err
	}
	categoryID, err := ensureCategoryPath(ctx, tx, tenantID, catPath)
	if err != nil {
		return nil, err
	}
	sellerID, err := ensureSeller(ctx, tx, tenantID, sellerName, p.SellerURL)
	if err != nil {
		return nil, err
	}

	existing, err := r.findByURLHash(ctx, tx, tenantID, n.URLHash)
	if errors.Is(err, sql.ErrNoRows) {
		existing = nil
	} else if err != nil {
		return nil, err
	}
	if existing == nil && sourceID != nil && p.ExternalID != "" {
		var x struct {
			ID       string
			Price    sql.NullFloat64
			Original sql.NullFloat64
			Stock    sql.NullInt64
			Title    string
			Status   string
			SKU      string
			SourceID sql.NullString
		}
		err := tx.QueryRowContext(ctx, `SELECT id, price, original_price, stock, title, status, COALESCE(sku,''), source_id
			FROM products WHERE tenant_id=? AND source_id=? AND external_product_id=? FOR UPDATE`,
			tenantID, *sourceID, p.ExternalID).
			Scan(&x.ID, &x.Price, &x.Original, &x.Stock, &x.Title, &x.Status, &x.SKU, &x.SourceID)
		if err == nil {
			existing = &x
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}

	// Duplicate candidates by SKU within the same tenant (different URL).
	var duplicateOf *string
	if p.SKU != "" {
		var dupID string
		q := `SELECT id FROM products WHERE tenant_id=? AND sku=? AND deleted_at IS NULL`
		args := []any{tenantID, p.SKU}
		if existing != nil {
			q += ` AND id <> ?`
			args = append(args, existing.ID)
		}
		if err := tx.QueryRowContext(ctx, q+` LIMIT 1`, args...).Scan(&dupID); err == nil {
			duplicateOf = &dupID
		}
	}
	if existing != nil && existing.SourceID.Valid && sourceID != nil && existing.SourceID.String != *sourceID {
		// Preserve original provenance when the same URL appears via another source.
		sourceID = &existing.SourceID.String
	}

	var productID string
	created := existing == nil
	updatedFields := []string{}
	priceChanged := false
	stockChanged := false
	if created {
		productID = ids.New()
		insertSQL := `INSERT INTO products
			(id, tenant_id, source_id, connector_key, connector_version, external_product_id, title, slug, description,
			 sku, brand_id, category_id, seller_id, price, original_price, currency, discount_pct, stock, stock_status,
			 rating, review_count, sold_count, shipping_info, extraction_method, source_url, url_hash, status,
			 quality_score, duplicate_of_id, attributes, last_synced_at, created_at, updated_at)
			VALUES (` + strings.TrimSuffix(strings.Repeat("?,", 33), ",") + `)` // #nosec G202 -- fixed 33 placeholders; all values are bound parameters
		_, err = tx.ExecContext(ctx, insertSQL,
			productID, tenantID, nullStr(sourceID), p.Connector, connectorVersion(p), nullStr(strPtr(p.ExternalID)),
			p.Title, n.Slug, nullStr(strPtr(p.Description)), nullStr(strPtr(p.SKU)), nullStr(brandID), nullStr(categoryID),
			nullStr(sellerID), nullF(p.Price), nullF(p.OriginalPrice), p.Currency, nullF(n.DiscountPct), nullI(p.Stock),
			nullStr(strPtr(p.StockStatus)), nullF(p.Rating), nullI(p.ReviewCount), nullI(p.SoldCount),
			nullStr(strPtr(p.ShippingInfo)), p.Method, n.CanonicalURL, n.URLHash, "active", n.QualityScore,
			nullStr(duplicateOf), rawJSON(p.Attributes), now, now, now)
		if err != nil {
			return nil, err
		}
		if err := insertHistory(ctx, tx, tenantID, productID, "created", "", "", "", actorID, actorType); err != nil {
			return nil, err
		}
		updatedFields = append(updatedFields, "created")
	} else {
		productID = existing.ID
		changes := []struct {
			field string
			old   string
			new   string
			kind  string
		}{
			{"title", existing.Title, p.Title, "updated"},
			{"price", fmtFloat(existing.Price), fmtFloatPtr(p.Price), "price"},
			{"original_price", fmtFloat(existing.Original), fmtFloatPtr(p.OriginalPrice), "price"},
			{"stock", fmtInt(existing.Stock), fmtIntPtr(p.Stock), "stock"},
			{"sku", existing.SKU, p.SKU, "updated"},
		}
		_, err = tx.ExecContext(ctx, `UPDATE products SET connector_key=?, connector_version=?, external_product_id=?,
			title=?, slug=?, description=?, sku=?, brand_id=?, category_id=?, seller_id=?, price=?, original_price=?,
			currency=?, discount_pct=?, stock=?, stock_status=?, rating=?, review_count=?, sold_count=?, shipping_info=?,
			extraction_method=?, source_url=?, url_hash=?, quality_score=?, duplicate_of_id=?, attributes=?,
			last_synced_at=?, updated_at=?, deleted_at=NULL,
			status=IF(status='archived', status, 'active')
			WHERE id=? AND tenant_id=?`,
			p.Connector, connectorVersion(p), nullStr(strPtr(p.ExternalID)), p.Title, n.Slug,
			nullStr(strPtr(p.Description)), nullStr(strPtr(p.SKU)), nullStr(brandID), nullStr(categoryID), nullStr(sellerID),
			nullF(p.Price), nullF(p.OriginalPrice), p.Currency, nullF(n.DiscountPct), nullI(p.Stock),
			nullStr(strPtr(p.StockStatus)), nullF(p.Rating), nullI(p.ReviewCount), nullI(p.SoldCount),
			nullStr(strPtr(p.ShippingInfo)), p.Method, n.CanonicalURL, n.URLHash, n.QualityScore,
			nullStr(duplicateOf), rawJSON(p.Attributes), now, now, productID, tenantID)
		if err != nil {
			return nil, err
		}
		for _, c := range changes {
			if c.old != c.new {
				updatedFields = append(updatedFields, c.field)
				if err := insertHistory(ctx, tx, tenantID, productID, c.kind, c.field, c.old, c.new, actorID, actorType); err != nil {
					return nil, err
				}
				if c.field == "price" {
					priceChanged = true
				}
				if c.field == "stock" {
					stockChanged = true
				}
			}
		}
		if sourceID != nil {
			_, _ = tx.ExecContext(ctx, `UPDATE products SET source_id=? WHERE id=? AND tenant_id=? AND source_id IS NULL`, *sourceID, productID, tenantID)
		}
	}

	// Replace child rows, preserving mirrored image files by URL.
	existingFiles := map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT url, local_path FROM product_images WHERE product_id=? AND local_path IS NOT NULL`, productID)
	if err == nil {
		for rows.Next() {
			var u, lp string
			if rows.Scan(&u, &lp) == nil {
				existingFiles[u] = lp
			}
		}
		_ = rows.Close()
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_images WHERE product_id=?`, productID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_variants WHERE product_id=?`, productID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM product_attributes WHERE product_id=?`, productID); err != nil {
		return nil, err
	}
	for _, img := range p.Images {
		sum := sha256.Sum256([]byte(img.URL))
		var local any
		if lp, ok := existingFiles[img.URL]; ok {
			local = lp
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_images
			(id, tenant_id, product_id, url, url_hash, position, alt, local_path, created_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, ids.New(), tenantID, productID, img.URL, hex.EncodeToString(sum[:]),
			img.Position, nullStr(strPtr(img.Alt)), local, now); err != nil {
			return nil, err
		}
	}
	for _, v := range p.Variants {
		var attr any
		if len(v.Attributes) > 0 {
			if b, err := json.Marshal(v.Attributes); err == nil {
				attr = string(b)
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_variants
			(id, tenant_id, product_id, external_id, sku, title, price, original_price, stock, attributes, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`, ids.New(), tenantID, productID, nullStr(strPtr(v.ExternalID)),
			nullStr(strPtr(v.SKU)), nullStr(strPtr(v.Title)), nullF(v.Price), nullF(v.OriginalPrice),
			nullI(v.Stock), attr, now, now); err != nil {
			return nil, err
		}
	}
	for k, v := range p.Attributes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_attributes (id, tenant_id, product_id, name, value, created_at)
			VALUES (?,?,?,?,?,?)`, ids.New(), tenantID, productID, k, v, now); err != nil {
			return nil, err
		}
	}
	if created || priceChanged || stockChanged {
		reason := "change"
		switch {
		case created:
			reason = "created"
		case priceChanged:
			reason = "price"
		case stockChanged:
			reason = "stock"
		}
		currency := p.Currency
		if currency == "" {
			currency = "IDR"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO product_price_history
			(id, tenant_id, product_id, price, original_price, stock, currency, reason, captured_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, ids.New(), tenantID, productID, nullF(p.Price), nullF(p.OriginalPrice),
			nullI(p.Stock), currency, reason, now); err != nil {
			return nil, err
		}
	}
	res := &UpsertResult{Product: &Product{ID: productID}, Created: created, UpdatedFields: updatedFields,
		PriceChanged: priceChanged, StockChanged: stockChanged, DuplicateOfID: duplicateOf,
		NewPrice: p.Price, NewStock: p.Stock}
	if existing != nil {
		if existing.Price.Valid {
			v := existing.Price.Float64
			res.OldPrice = &v
		}
		if existing.Stock.Valid {
			v := int(existing.Stock.Int64)
			res.OldStock = &v
		}
	}
	return res, nil
}

func connectorVersion(p domain.Product) string {
	if p.Connector == "" {
		return "1.0.0"
	}
	return "1.0.0"
}

func (r *Repo) PriceHistory(ctx context.Context, tenantID, productID string, limit int) ([]PricePoint, error) {
	if limit <= 0 || limit > 365 {
		limit = 90
	}
	rows, err := r.db.QueryContext(ctx, `SELECT price, original_price, stock, currency, reason, captured_at
		FROM product_price_history WHERE tenant_id=? AND product_id=? ORDER BY captured_at DESC LIMIT ?`,
		tenantID, productID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PricePoint{}
	for rows.Next() {
		var p PricePoint
		var price, original sql.NullFloat64
		var stock sql.NullInt64
		if err := rows.Scan(&price, &original, &stock, &p.Currency, &p.Reason, &p.CapturedAt); err != nil {
			return nil, err
		}
		if price.Valid {
			p.Price = &price.Float64
		}
		if original.Valid {
			p.OriginalPrice = &original.Float64
		}
		if stock.Valid {
			v := int(stock.Int64)
			p.Stock = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ReviewQueue lists products that cannot be published safely without editing.
func (r *Repo) ReviewQueue(ctx context.Context, tenantID string, limit int) ([]ReviewItem, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	cond := `p.tenant_id=? AND p.deleted_at IS NULL AND (
		p.title='' OR p.price IS NULL OR p.price<=0 OR p.quality_score<50 OR
		NOT EXISTS (SELECT 1 FROM product_images pi WHERE pi.product_id=p.id))`
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products p WHERE `+cond, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, productSelect+` WHERE `+cond+`
		ORDER BY p.quality_score ASC, p.updated_at DESC LIMIT ?`, tenantID, limit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []ReviewItem{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, ReviewItem{Product: *p})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	ptrs := make([]*Product, 0, len(items))
	for i := range items {
		ptrs = append(ptrs, &items[i].Product)
	}
	if err := r.attachChildren(ctx, tenantID, ptrs, false); err != nil {
		return nil, 0, err
	}
	for i := range items {
		p := &items[i].Product
		if p.Title == "" {
			items[i].Issues = append(items[i].Issues, "title missing")
		}
		if p.Price == nil || *p.Price <= 0 {
			items[i].Issues = append(items[i].Issues, "price missing")
		}
		if len(p.Images) == 0 {
			items[i].Issues = append(items[i].Issues, "no images")
		}
		if p.QualityScore < 50 {
			items[i].Issues = append(items[i].Issues, "low quality score")
		}
	}
	return items, total, nil
}

func insertHistory(ctx context.Context, tx *sql.Tx, tenantID, productID, kind, field, oldV, newV, actorID, actorType string) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	if actorType == "" {
		actorType = "user"
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO product_history
		(id, tenant_id, product_id, change_type, field, old_value, new_value, actor_id, actor_type, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, productID, kind, nullStr(strPtr(field)), nullStr(strPtr(oldV)), nullStr(strPtr(newV)), actor, actorType)
	return err
}

// ------------------------------------------------------- taxonomy helpers ---

func ensureBrand(ctx context.Context, tx *sql.Tx, tenantID, name string) (*string, error) {
	if name == "" {
		return nil, nil
	}
	name = truncateStr(name, 190)
	slug := slugFor(name)
	if _, err := tx.ExecContext(ctx, `INSERT INTO brands (id, tenant_id, name, slug, created_at)
		VALUES (?,?,?,?,UTC_TIMESTAMP(3)) ON DUPLICATE KEY UPDATE name=VALUES(name)`, ids.New(), tenantID, name, slug); err != nil {
		return nil, err
	}
	var id string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM brands WHERE tenant_id=? AND slug=?`, tenantID, slug).Scan(&id); err != nil {
		return nil, err
	}
	return &id, nil
}

func ensureSeller(ctx context.Context, tx *sql.Tx, tenantID, name, sellerURL string) (*string, error) {
	if name == "" {
		return nil, nil
	}
	name = truncateStr(name, 190)
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id FROM sellers WHERE tenant_id=? AND name=?`, tenantID, name).Scan(&id)
	if err == nil {
		return &id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	id = ids.New()
	var u any
	if sellerURL != "" {
		u = truncateStr(sellerURL, 1000)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO sellers (id, tenant_id, name, url, created_at) VALUES (?,?,?,?,UTC_TIMESTAMP(3))`, id, tenantID, name, u)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			if e := tx.QueryRowContext(ctx, `SELECT id FROM sellers WHERE tenant_id=? AND name=?`, tenantID, name).Scan(&id); e == nil {
				return &id, nil
			}
		}
		return nil, err
	}
	return &id, nil
}

func ensureCategoryPath(ctx context.Context, tx *sql.Tx, tenantID, path string) (*string, error) {
	if path == "" {
		return nil, nil
	}
	sep := ">"
	if !strings.Contains(path, ">") {
		if strings.Contains(path, "›") {
			sep = "›"
		} else if strings.Contains(path, "|") {
			sep = "|"
		} else {
			sep = ""
		}
	}
	var segments []string
	var prefix []string
	if sep == "" {
		segments = []string{path}
	} else {
		for _, s := range strings.Split(path, sep) {
			if t := strings.TrimSpace(s); t != "" {
				segments = append(segments, t)
			}
		}
	}
	if len(segments) == 0 {
		return nil, nil
	}
	var parent *string
	var lastID string
	for _, seg := range segments {
		seg = truncateStr(seg, 190)
		prefix = append(prefix, seg)
		slug := slugFor(strings.Join(prefix, "-"))
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM categories WHERE tenant_id=? AND slug=?`, tenantID, slug).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			id = ids.New()
			_, err = tx.ExecContext(ctx, `INSERT INTO categories (id, tenant_id, parent_id, name, slug, created_at)
				VALUES (?,?,?,?,?,UTC_TIMESTAMP(3))`, id, tenantID, nullStr(parent), seg, slug)
		}
		if err != nil {
			return nil, err
		}
		lastID = id
		parent = &id
	}
	return &lastID, nil
}

func slugFor(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevDash = false
		case r == ' ' || r == '-' || r == '_' || r == '/' || r == '.':
			if !prevDash && b.Len() > 0 {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "item"
	}
	if len(out) > 120 {
		out = strings.Trim(out[:120], "-")
	}
	return out
}

func truncateStr(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// --------------------------------------------------------------- children ---

func (r *Repo) attachChildren(ctx context.Context, tenantID string, list []*Product, withVariants bool) error {
	if len(list) == 0 {
		return nil
	}
	byID := map[string]*Product{}
	idsList := make([]any, 0, len(list))
	for _, p := range list {
		byID[p.ID] = p
		p.Images = []Image{}
		idsList = append(idsList, p.ID)
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(idsList)), ",")
	args := append([]any{tenantID}, idsList...)
	rows, err := r.db.QueryContext(ctx, `SELECT id, product_id, url, COALESCE(alt,''), position, COALESCE(local_path,''),
		COALESCE(width,0), COALESCE(height,0) FROM product_images WHERE tenant_id=? AND product_id IN (`+ph+`)
		ORDER BY product_id, position, id`, args...) // #nosec G202 G701 -- placeholders come from strings.Repeat; values are bound
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, pid string
		var img Image
		if err := rows.Scan(&id, &pid, &img.URL, &img.Alt, &img.Position, &img.LocalPath, &img.Width, &img.Height); err != nil {
			_ = rows.Close()
			return err
		}
		img.ID = id
		if p, ok := byID[pid]; ok {
			p.Images = append(p.Images, img)
			if p.CoverImage == "" {
				p.CoverImage = img.URL
			}
		}
	}
	_ = rows.Close()
	for _, p := range list {
		p.ImageCount = len(p.Images)
	}
	if !withVariants {
		return nil
	}
	vrows, err := r.db.QueryContext(ctx, `SELECT id, product_id, COALESCE(external_id,''), COALESCE(sku,''),
		COALESCE(title,''), price, original_price, stock, attributes
		FROM product_variants WHERE tenant_id=? AND product_id IN (`+ph+`) ORDER BY product_id, id`, args...) // #nosec G202 G701 -- ph is only "?,?,?"; values are bound
	if err != nil {
		return err
	}
	defer vrows.Close()
	for vrows.Next() {
		var id, pid string
		var v Variant
		var price, orig sql.NullFloat64
		var stock sql.NullInt64
		var attrs []byte
		if err := vrows.Scan(&id, &pid, &v.ExternalID, &v.SKU, &v.Title, &price, &orig, &stock, &attrs); err != nil {
			return err
		}
		v.ID = id
		if price.Valid {
			v.Price = &price.Float64
		}
		if orig.Valid {
			v.OriginalPrice = &orig.Float64
		}
		if stock.Valid {
			x := int(stock.Int64)
			v.Stock = &x
		}
		if len(attrs) > 0 {
			_ = json.Unmarshal(attrs, &v.Attributes)
		}
		if p, ok := byID[pid]; ok {
			p.Variants = append(p.Variants, v)
		}
	}
	return vrows.Err()
}

// ------------------------------------------------------------------- list ---

func (r *Repo) List(ctx context.Context, tenantID string, f ListFilter) ([]Product, int, error) {
	where := []string{"p.tenant_id = ?"}
	args := []any{tenantID}
	if !f.IncludeDeleted {
		where = append(where, "p.deleted_at IS NULL")
	}
	if f.Query != "" {
		like := "%" + escapeLike(f.Query) + "%"
		where = append(where, "(p.title LIKE ? ESCAPE '\\\\' OR p.sku LIKE ? ESCAPE '\\\\' OR p.external_product_id LIKE ? ESCAPE '\\\\')")
		args = append(args, like, like, like)
	}
	if f.SourceID != "" {
		where = append(where, "p.source_id = ?")
		args = append(args, f.SourceID)
	}
	if f.CategoryID != "" {
		where = append(where, "p.category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.BrandID != "" {
		where = append(where, "p.brand_id = ?")
		args = append(args, f.BrandID)
	}
	if f.SellerID != "" {
		where = append(where, "p.seller_id = ?")
		args = append(args, f.SellerID)
	}
	if f.Status != "" {
		where = append(where, "p.status = ?")
		args = append(args, f.Status)
	}
	if f.StockStatus != "" {
		where = append(where, "p.stock_status = ?")
		args = append(args, f.StockStatus)
	}
	if f.Connector != "" {
		where = append(where, "p.connector_key = ?")
		args = append(args, f.Connector)
	}
	if f.MinPrice != nil {
		where = append(where, "p.price >= ?")
		args = append(args, *f.MinPrice)
	}
	if f.MaxPrice != nil {
		where = append(where, "p.price <= ?")
		args = append(args, *f.MaxPrice)
	}
	if f.MinQuality != nil {
		where = append(where, "p.quality_score >= ?")
		args = append(args, *f.MinQuality)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM products p WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	sortCol := "p.created_at"
	switch f.Sort {
	case "title", "price", "quality_score", "updated_at", "last_synced_at", "stock":
		sortCol = "p." + f.Sort
	case "created_at":
		sortCol = "p.created_at"
	}
	dir := "DESC"
	if strings.EqualFold(f.Order, "asc") {
		dir = "ASC"
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 25
	}
	if f.PerPage > 100 {
		f.PerPage = 100
	}
	query := productSelect + ` WHERE ` + cond + ` ORDER BY ` + sortCol + ` ` + dir + `, p.id DESC LIMIT ? OFFSET ?` // #nosec G202 -- all fragments are constants or whitelisted columns; values are bound
	args = append(args, f.PerPage, (f.Page-1)*f.PerPage)
	rows, err := r.db.QueryContext(ctx, query, args...) // #nosec G701 -- sort/direction are whitelisted; values are bound
	if err != nil {
		return nil, 0, err
	}
	list := []Product{}
	ptrs := []*Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			_ = rows.Close()
			return nil, 0, err
		}
		list = append(list, *p)
	}
	_ = rows.Close()
	for i := range list {
		ptrs = append(ptrs, &list[i])
	}
	if err := r.attachChildren(ctx, tenantID, ptrs, false); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

func escapeLike(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "%", "\\%")
	s = strings.ReplaceAll(s, "_", "\\_")
	return s
}

// ------------------------------------------------------------------ update --

func (r *Repo) Update(ctx context.Context, tenantID, id string, in UpdateInput, actorID, actorType string) (*Product, error) {
	cur, err := r.Get(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	sets := []string{}
	args := []any{}
	history := []struct{ field, oldV, newV, kind string }{}
	addS := func(col string, oldV string, newV *string, kind string) {
		if newV == nil {
			return
		}
		sets = append(sets, col+" = ?")
		args = append(args, *newV)
		if oldV != *newV {
			history = append(history, struct{ field, oldV, newV, kind string }{col, oldV, *newV, kind})
		}
	}
	if in.Title != nil {
		v := strings.TrimSpace(*in.Title)
		if len(v) < 2 || len(v) > 500 {
			return nil, apperr.InvalidField("title", "must be between 2 and 500 characters")
		}
		addS("title", cur.Title, &v, "updated")
	}
	if in.Description != nil {
		addS("description", cur.Description, in.Description, "updated")
	}
	if in.SKU != nil {
		addS("sku", cur.SKU, in.SKU, "updated")
	}
	if in.Currency != nil {
		v := strings.ToUpper(strings.TrimSpace(*in.Currency))
		if len(v) != 3 {
			return nil, apperr.InvalidField("currency", "must be a 3-letter ISO code")
		}
		addS("currency", cur.Currency, &v, "updated")
	}
	if in.StockStatus != nil {
		v := strings.ToLower(strings.TrimSpace(*in.StockStatus))
		if v != "" && v != "in_stock" && v != "out_of_stock" && v != "preorder" && v != "backorder" {
			return nil, apperr.InvalidField("stock_status", "must be in_stock, out_of_stock, preorder or backorder")
		}
		addS("stock_status", cur.StockStatus, &v, "stock")
	}
	if in.Status != nil {
		v := strings.ToLower(strings.TrimSpace(*in.Status))
		if v != "active" && v != "draft" && v != "archived" {
			return nil, apperr.InvalidField("status", "must be active, draft or archived")
		}
		if cur.Status != v {
			addS("status", cur.Status, &v, "status")
		}
	}
	if in.Price != nil {
		if *in.Price < 0 {
			return nil, apperr.InvalidField("price", "must be zero or positive")
		}
		sets = append(sets, "price = ?")
		args = append(args, *in.Price)
		if cur.Price == nil || *cur.Price != *in.Price {
			history = append(history, struct{ field, oldV, newV, kind string }{"price", fmtFloatPtr(cur.Price), fmt.Sprintf("%.2f", *in.Price), "price"})
		}
	}
	if in.OriginalPrice != nil {
		if *in.OriginalPrice < 0 {
			return nil, apperr.InvalidField("original_price", "must be zero or positive")
		}
		sets = append(sets, "original_price = ?")
		args = append(args, *in.OriginalPrice)
	}
	if in.Stock != nil {
		if *in.Stock < 0 {
			return nil, apperr.InvalidField("stock", "must be zero or positive")
		}
		sets = append(sets, "stock = ?")
		args = append(args, *in.Stock)
		if cur.Stock == nil || *cur.Stock != *in.Stock {
			history = append(history, struct{ field, oldV, newV, kind string }{"stock", fmtIntPtr(cur.Stock), fmt.Sprintf("%d", *in.Stock), "stock"})
		}
	}
	if in.BrandID != nil {
		if *in.BrandID != "" && !existsTenant(ctx, r.db, "brands", tenantID, *in.BrandID) {
			return nil, apperr.InvalidField("brand_id", "brand not found")
		}
		sets = append(sets, "brand_id = ?")
		args = append(args, nullStr(in.BrandID))
	}
	if in.CategoryID != nil {
		if *in.CategoryID != "" && !existsTenant(ctx, r.db, "categories", tenantID, *in.CategoryID) {
			return nil, apperr.InvalidField("category_id", "category not found")
		}
		sets = append(sets, "category_id = ?")
		args = append(args, nullStr(in.CategoryID))
	}
	if in.SellerID != nil {
		if *in.SellerID != "" && !existsTenant(ctx, r.db, "sellers", tenantID, *in.SellerID) {
			return nil, apperr.InvalidField("seller_id", "seller not found")
		}
		sets = append(sets, "seller_id = ?")
		args = append(args, nullStr(in.SellerID))
	}
	if in.Attributes != nil {
		sets = append(sets, "attributes = ?")
		args = append(args, rawJSON(in.Attributes))
	}
	if len(sets) == 0 {
		return cur, nil
	}
	sets = append(sets, "updated_at = UTC_TIMESTAMP(3)")
	args = append(args, id, tenantID)
	res, err := r.db.ExecContext(ctx, `UPDATE products SET `+strings.Join(sets, ", ")+` WHERE id=? AND tenant_id=?`, args...) // #nosec G202 -- sets are "col = ?" fragments; values are bound
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, apperr.ErrNotFound
	}
	for _, h := range history {
		_ = insertHistoryTx(ctx, r.db, tenantID, id, h.kind, h.field, h.oldV, h.newV, actorID, actorType)
	}
	priceChanged, stockChanged := false, false
	for _, h := range history {
		if h.field == "price" {
			priceChanged = true
		}
		if h.field == "stock" {
			stockChanged = true
		}
	}
	if priceChanged || stockChanged {
		var price, original sql.NullFloat64
		var stock sql.NullInt64
		var currency string
		if err := r.db.QueryRowContext(ctx, `SELECT price, original_price, stock, currency
			FROM products WHERE tenant_id=? AND id=?`, tenantID, id).
			Scan(&price, &original, &stock, &currency); err == nil {
			reason := "stock"
			if priceChanged {
				reason = "price"
			}
			_, _ = r.db.ExecContext(ctx, `INSERT INTO product_price_history
				(id, tenant_id, product_id, price, original_price, stock, currency, reason, captured_at)
				VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`,
				ids.New(), tenantID, id, price, original, stock, currency, reason)
		}
	}
	return r.Get(ctx, tenantID, id)
}

func (r *Repo) Delete(ctx context.Context, tenantID, id, actorID, actorType string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE products SET deleted_at=UTC_TIMESTAMP(3), status='archived', updated_at=UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=? AND deleted_at IS NULL`, id, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.ErrNotFound
	}
	_ = insertHistoryTx(ctx, r.db, tenantID, id, "deleted", "", "", "", actorID, actorType)
	return nil
}

func (r *Repo) Restore(ctx context.Context, tenantID, id string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE products SET deleted_at=NULL, status='active', updated_at=UTC_TIMESTAMP(3)
		WHERE id=? AND tenant_id=?`, id, tenantID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (r *Repo) BulkStatus(ctx context.Context, tenantID string, productIDs []string, action, actorID, actorType string) (int, error) {
	if len(productIDs) == 0 {
		return 0, apperr.InvalidField("ids", "at least one product id is required")
	}
	if len(productIDs) > 500 {
		return 0, apperr.InvalidField("ids", "at most 500 products per request")
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(productIDs)), ",")
	args := []any{tenantID}
	for _, id := range productIDs {
		args = append(args, id)
	}
	var query string
	switch action {
	case "archive":
		query = `UPDATE products SET status='archived', updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id IN (` + ph + `) AND deleted_at IS NULL`
	case "restore":
		query = `UPDATE products SET status='active', deleted_at=NULL, updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id IN (` + ph + `)`
	case "delete":
		query = `UPDATE products SET deleted_at=UTC_TIMESTAMP(3), status='archived', updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id IN (` + ph + `) AND deleted_at IS NULL`
	case "activate":
		query = `UPDATE products SET status='active', updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id IN (` + ph + `) AND deleted_at IS NULL`
	default:
		return 0, apperr.InvalidField("action", "action must be archive, restore, delete or activate")
	}
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	for _, id := range productIDs {
		_ = insertHistoryTx(ctx, r.db, tenantID, id, "status", "status", "", action, actorID, actorType)
	}
	return int(n), nil
}

func (r *Repo) History(ctx context.Context, tenantID, productID string, limit, offset int) ([]HistoryEntry, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, change_type, COALESCE(field,''), COALESCE(old_value,''), COALESCE(new_value,''),
		COALESCE(actor_id,''), actor_type, created_at FROM product_history
		WHERE tenant_id=? AND product_id=? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		tenantID, productID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var h HistoryEntry
		if err := rows.Scan(&h.ID, &h.ChangeType, &h.Field, &h.OldValue, &h.NewValue, &h.ActorID, &h.ActorType, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (r *Repo) Duplicates(ctx context.Context, tenantID, productID string) ([]Product, error) {
	rows, err := r.db.QueryContext(ctx, productSelect+` WHERE p.tenant_id=? AND p.duplicate_of_id=? AND p.deleted_at IS NULL ORDER BY p.created_at DESC LIMIT 50`, tenantID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (r *Repo) MergeDuplicate(ctx context.Context, tenantID, sourceID, targetID, actorID, actorType string) error {
	if sourceID == targetID {
		return apperr.InvalidField("id", "cannot merge a product into itself")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Move images that the target does not already have.
	rows, err := tx.QueryContext(ctx, `SELECT url, url_hash, position, COALESCE(alt,''), COALESCE(local_path,'')
		FROM product_images WHERE product_id=? AND tenant_id=?`, sourceID, tenantID)
	if err != nil {
		return err
	}
	type imgRow struct {
		url, hash, alt, local string
		pos                   int
	}
	var imgs []imgRow
	for rows.Next() {
		var x imgRow
		if err := rows.Scan(&x.url, &x.hash, &x.pos, &x.alt, &x.local); err != nil {
			_ = rows.Close()
			return err
		}
		imgs = append(imgs, x)
	}
	_ = rows.Close()
	for _, x := range imgs {
		var local any
		if x.local != "" {
			local = x.local
		}
		var alt any
		if x.alt != "" {
			alt = x.alt
		}
		if _, err := tx.ExecContext(ctx, `INSERT IGNORE INTO product_images
			(id, tenant_id, product_id, url, url_hash, position, alt, local_path, created_at)
			VALUES (?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`,
			ids.New(), tenantID, targetID, x.url, x.hash, x.pos, alt, local); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE products SET duplicate_of_id=?, deleted_at=UTC_TIMESTAMP(3), status='archived',
		updated_at=UTC_TIMESTAMP(3) WHERE id=? AND tenant_id=?`, targetID, sourceID, tenantID); err != nil {
		return err
	}
	if err := insertHistory(ctx, tx, tenantID, targetID, "merge_candidate", "merged_product", sourceID, targetID, actorID, actorType); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repo) Stats(ctx context.Context, tenantID string) (*Stats, error) {
	s := &Stats{}
	var avgQ sql.NullFloat64
	var avgP sql.NullFloat64
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(status='active' AND deleted_at IS NULL),0),
		COALESCE(SUM(status='archived' AND deleted_at IS NULL),0), COALESCE(SUM(status='draft' AND deleted_at IS NULL),0),
		COALESCE(AVG(quality_score),0), AVG(price), COALESCE(SUM(quality_score < 50 AND deleted_at IS NULL),0),
		COALESCE(SUM(created_at >= DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 7 DAY) AND deleted_at IS NULL),0)
		FROM products WHERE tenant_id=?`, tenantID).
		Scan(&s.Total, &s.Active, &s.Archived, &s.Drafts, &avgQ, &avgP, &s.LowQuality, &s.AddedLast7d)
	if err != nil {
		return nil, err
	}
	_ = r.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT product_id) FROM product_images WHERE tenant_id=?`, tenantID).Scan(&s.WithImages)
	if avgQ.Valid {
		s.AvgQuality = float64(int(avgQ.Float64*10+0.5)) / 10
	}
	if avgP.Valid {
		v := float64(int(avgP.Float64*100+0.5)) / 100
		s.AvgPrice = &v
	}
	rows, err := r.db.QueryContext(ctx, `SELECT p.connector_key, COUNT(*), AVG(p.price) FROM products p
		WHERE p.tenant_id=? AND p.deleted_at IS NULL GROUP BY p.connector_key ORDER BY COUNT(*) DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b CountBucket
		var avg sql.NullFloat64
		if err := rows.Scan(&b.Key, &b.Count, &avg); err != nil {
			_ = rows.Close()
			return nil, err
		}
		b.Label = b.Key
		if avg.Valid {
			v := avg.Float64
			b.AvgPrice = &v
		}
		s.ByConnector = append(s.ByConnector, b)
	}
	_ = rows.Close()
	srows, err := r.db.QueryContext(ctx, `SELECT COALESCE(s.name,'Direct'), COUNT(*), AVG(p.price) FROM products p
		LEFT JOIN sources s ON s.id=p.source_id AND s.tenant_id=p.tenant_id
		WHERE p.tenant_id=? AND p.deleted_at IS NULL GROUP BY s.name ORDER BY COUNT(*) DESC LIMIT 12`, tenantID)
	if err != nil {
		return nil, err
	}
	for srows.Next() {
		var b CountBucket
		var avg sql.NullFloat64
		if err := srows.Scan(&b.Label, &b.Count, &avg); err != nil {
			_ = srows.Close()
			return nil, err
		}
		b.Key = b.Label
		if avg.Valid {
			v := avg.Float64
			b.AvgPrice = &v
		}
		s.BySource = append(s.BySource, b)
	}
	_ = srows.Close()
	return s, srows.Err()
}

func existsTenant(ctx context.Context, db *sql.DB, table, tenantID, id string) bool {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE tenant_id=? AND id=?`, tenantID, id).Scan(&n)
	return err == nil && n > 0
}

// ---------------------------------------------------------------- utilities --

func insertHistoryTx(ctx context.Context, db *sql.DB, tenantID, productID, kind, field, oldV, newV, actorID, actorType string) error {
	var actor any
	if actorID != "" {
		actor = actorID
	}
	if actorType == "" {
		actorType = "user"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO product_history
		(id, tenant_id, product_id, change_type, field, old_value, new_value, actor_id, actor_type, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, productID, kind, nullStr(strPtr(field)), nullStr(strPtr(oldV)), nullStr(strPtr(newV)), actor, actorType)
	return err
}

func strPtr(s string) *string { return &s }

func nullStr(s *string) any {
	if s == nil || *s == "" {
		return nil
	}
	return *s
}

func nullF(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}

func nullI(i *int) any {
	if i == nil {
		return nil
	}
	return *i
}

func fmtFloat(v sql.NullFloat64) string {
	if !v.Valid {
		return ""
	}
	return fmt.Sprintf("%.2f", v.Float64)
}

func fmtFloatPtr(v *float64) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%.2f", *v)
}

func fmtInt(v sql.NullInt64) string {
	if !v.Valid {
		return ""
	}
	return fmt.Sprintf("%d", v.Int64)
}

func fmtIntPtr(v *int) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf("%d", *v)
}
