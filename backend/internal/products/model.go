// Package products owns product persistence, normalization, deduplication and
// change history.
package products

import (
	"encoding/json"
	"time"
)

type Product struct {
	ID                string            `json:"id"`
	TenantID          string            `json:"tenant_id"`
	SourceID          *string           `json:"source_id,omitempty"`
	SourceName        string            `json:"source_name,omitempty"`
	ConnectorKey      string            `json:"connector"`
	ConnectorVersion  string            `json:"connector_version"`
	ExternalProductID string            `json:"external_id,omitempty"`
	Title             string            `json:"title"`
	Slug              string            `json:"slug"`
	Description       string            `json:"description,omitempty"`
	SKU               string            `json:"sku,omitempty"`
	BrandID           *string           `json:"brand_id,omitempty"`
	BrandName         string            `json:"brand,omitempty"`
	CategoryID        *string           `json:"category_id,omitempty"`
	CategoryName      string            `json:"category,omitempty"`
	SellerID          *string           `json:"seller_id,omitempty"`
	SellerName        string            `json:"seller,omitempty"`
	Price             *float64          `json:"price,omitempty"`
	OriginalPrice     *float64          `json:"original_price,omitempty"`
	Currency          string            `json:"currency"`
	DiscountPct       *float64          `json:"discount_pct,omitempty"`
	Stock             *int              `json:"stock,omitempty"`
	StockStatus       string            `json:"stock_status,omitempty"`
	Rating            *float64          `json:"rating,omitempty"`
	ReviewCount       *int              `json:"review_count,omitempty"`
	SoldCount         *int              `json:"sold_count,omitempty"`
	ShippingInfo      string            `json:"shipping_info,omitempty"`
	ExtractionMethod  string            `json:"extraction_method"`
	SourceURL         string            `json:"source_url"`
	Status            string            `json:"status"`
	QualityScore      int               `json:"quality_score"`
	DuplicateOfID     *string           `json:"duplicate_of_id,omitempty"`
	Attributes        map[string]string `json:"attributes,omitempty"`
	LastSyncedAt      *time.Time        `json:"last_synced_at,omitempty"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	Images            []Image           `json:"images"`
	ImageCount        int               `json:"image_count"`
	Variants          []Variant         `json:"variants,omitempty"`
	CoverImage        string            `json:"cover_image,omitempty"`
	DeletedAt         *time.Time        `json:"deleted_at,omitempty"`
}

type Image struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	Alt       string `json:"alt,omitempty"`
	Position  int    `json:"position"`
	LocalPath string `json:"local_path,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
}

type Variant struct {
	ID            string            `json:"id"`
	ExternalID    string            `json:"external_id,omitempty"`
	SKU           string            `json:"sku,omitempty"`
	Title         string            `json:"title,omitempty"`
	Price         *float64          `json:"price,omitempty"`
	OriginalPrice *float64          `json:"original_price,omitempty"`
	Stock         *int              `json:"stock,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
}

type HistoryEntry struct {
	ID         string    `json:"id"`
	ChangeType string    `json:"change_type"`
	Field      string    `json:"field,omitempty"`
	OldValue   string    `json:"old_value,omitempty"`
	NewValue   string    `json:"new_value,omitempty"`
	ActorID    string    `json:"actor_id,omitempty"`
	ActorType  string    `json:"actor_type"`
	CreatedAt  time.Time `json:"created_at"`
}

type PricePoint struct {
	Price         *float64  `json:"price,omitempty"`
	OriginalPrice *float64  `json:"original_price,omitempty"`
	Stock         *int      `json:"stock,omitempty"`
	Currency      string    `json:"currency"`
	Reason        string    `json:"reason"`
	CapturedAt    time.Time `json:"captured_at"`
}

type ReviewItem struct {
	Product Product  `json:"product"`
	Issues  []string `json:"issues"`
}

type ListFilter struct {
	Query          string
	SourceID       string
	CategoryID     string
	BrandID        string
	SellerID       string
	Status         string
	StockStatus    string
	Connector      string
	MinPrice       *float64
	MaxPrice       *float64
	MinQuality     *int
	Sort           string
	Order          string
	Page           int
	PerPage        int
	IncludeDeleted bool
}

type UpsertResult struct {
	Product       *Product `json:"product"`
	Created       bool     `json:"created"`
	UpdatedFields []string `json:"updated_fields,omitempty"`
	PriceChanged  bool     `json:"price_changed"`
	StockChanged  bool     `json:"stock_changed"`
	OldPrice      *float64 `json:"old_price,omitempty"`
	NewPrice      *float64 `json:"new_price,omitempty"`
	OldStock      *int     `json:"old_stock,omitempty"`
	NewStock      *int     `json:"new_stock,omitempty"`
	DuplicateOfID *string  `json:"duplicate_of_id,omitempty"`
}

type UpdateInput struct {
	Title         *string           `json:"title,omitempty"`
	Description   *string           `json:"description,omitempty"`
	SKU           *string           `json:"sku,omitempty"`
	Price         *float64          `json:"price,omitempty"`
	OriginalPrice *float64          `json:"original_price,omitempty"`
	Currency      *string           `json:"currency,omitempty"`
	Stock         *int              `json:"stock,omitempty"`
	StockStatus   *string           `json:"stock_status,omitempty"`
	Status        *string           `json:"status,omitempty"`
	BrandID       *string           `json:"brand_id,omitempty"`
	CategoryID    *string           `json:"category_id,omitempty"`
	SellerID      *string           `json:"seller_id,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
}

type Stats struct {
	Total        int           `json:"total"`
	Active       int           `json:"active"`
	Archived     int           `json:"archived"`
	Drafts       int           `json:"drafts"`
	AvgQuality   float64       `json:"avg_quality"`
	AvgPrice     *float64      `json:"avg_price,omitempty"`
	LowQuality   int           `json:"low_quality"`
	AddedLast7d  int           `json:"added_last_7d"`
	WithImages   int           `json:"with_images"`
	BySource     []CountBucket `json:"by_source"`
	ByConnector  []CountBucket `json:"by_connector"`
	PriceBuckets []PriceBucket `json:"price_buckets"`
}

type CountBucket struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Count    int      `json:"count"`
	AvgPrice *float64 `json:"avg_price,omitempty"`
}

type PriceBucket struct {
	Label string  `json:"label"`
	Count int     `json:"count"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
}

func rawJSON(m map[string]string) []byte {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}
