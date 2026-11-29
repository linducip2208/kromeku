// Package domain holds transport-agnostic commerce types shared by connectors,
// normalization, persistence and the HTTP layer.
package domain

import "time"

type Image struct {
	URL      string `json:"url"`
	Alt      string `json:"alt,omitempty"`
	Position int    `json:"position"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

type Variant struct {
	ExternalID    string            `json:"external_id,omitempty"`
	SKU           string            `json:"sku,omitempty"`
	Title         string            `json:"title,omitempty"`
	Price         *float64          `json:"price,omitempty"`
	OriginalPrice *float64          `json:"original_price,omitempty"`
	Stock         *int              `json:"stock,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
}

// Product is the universal extraction result. Optional fields are pointers so
// that "unknown" is distinguishable from zero (a free item or zero stock).
type Product struct {
	Title         string            `json:"title"`
	Description   string            `json:"description,omitempty"`
	URL           string            `json:"url"`
	ExternalID    string            `json:"external_id,omitempty"`
	SKU           string            `json:"sku,omitempty"`
	Price         *float64          `json:"price,omitempty"`
	OriginalPrice *float64          `json:"original_price,omitempty"`
	Currency      string            `json:"currency,omitempty"`
	Stock         *int              `json:"stock,omitempty"`
	StockStatus   string            `json:"stock_status,omitempty"`
	Images        []Image           `json:"images,omitempty"`
	Variants      []Variant         `json:"variants,omitempty"`
	Attributes    map[string]string `json:"attributes,omitempty"`
	Category      string            `json:"category,omitempty"`
	Brand         string            `json:"brand,omitempty"`
	SellerName    string            `json:"seller_name,omitempty"`
	SellerURL     string            `json:"seller_url,omitempty"`
	Rating        *float64          `json:"rating,omitempty"`
	ReviewCount   *int              `json:"review_count,omitempty"`
	SoldCount     *int              `json:"sold_count,omitempty"`
	ShippingInfo  string            `json:"shipping_info,omitempty"`
	SourceName    string            `json:"source_name,omitempty"`
	Connector     string            `json:"connector"`
	Method        string            `json:"extraction_method"`
	ExtractedAt   time.Time         `json:"extracted_at"`
	Warnings      []string          `json:"warnings,omitempty"`
}

// Discount returns the percentage off original price when both are present.
func (p *Product) Discount() *float64 {
	if p.Price == nil || p.OriginalPrice == nil || *p.OriginalPrice <= 0 || *p.Price >= *p.OriginalPrice {
		return nil
	}
	d := (*p.OriginalPrice - *p.Price) / *p.OriginalPrice * 100
	d = round2(d)
	return &d
}

// Normalized is a product ready for persistence, with canonical identifiers.
type Normalized struct {
	Product       Product
	CanonicalURL  string
	URLHash       string
	Slug          string
	QualityScore  int
	MissingFields []string
	DiscountPct   *float64
}

func round2(f float64) float64 {
	return float64(int64(f*100+0.5)) / 100
}
