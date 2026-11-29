package connectors

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

// Shopify extracts storefront product pages, including variant JSON islands.
type Shopify struct{}

func (Shopify) Key() string     { return "shopify" }
func (Shopify) Name() string    { return "Shopify" }
func (Shopify) Version() string { return "1.0.0" }
func (Shopify) Priority() int   { return 70 }

func (Shopify) Match(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return strings.HasSuffix(host, ".myshopify.com") || strings.Contains(u.Path, "/products/")
}

func (Shopify) Detect(p *extract.Page) bool {
	if p == nil {
		return false
	}
	if strings.Contains(strings.ToLower(p.HTML), "cdn.shopify.com") ||
		strings.Contains(p.HTML, "Shopify.theme") ||
		strings.Contains(p.HTML, "ShopifyAnalytics") ||
		strings.Contains(p.HTML, "ProductJson") ||
		strings.Contains(strings.ToLower(p.HTML), "shopify-section") {
		return true
	}
	return strings.Contains(strings.ToLower(p.Meta("generator")), "shopify")
}

func (Shopify) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	sel := extract.Selectors{
		Title:         []string{"h1.product__title", "h1[class*=product]", "h1"},
		Price:         []string{"[data-product-price]", ".price__regular .price-item", ".price .price-item--regular", "[class*=price]"},
		OriginalPrice: []string{".price__sale s", "s.price-item--regular", "[class*=compare-at]"},
		Description:   []string{".product__description", "[class*=product-description]", "#ProductDescription"},
		Images:        []string{".product__media img", "[class*=product-gallery] img", "img"},
		SKU:           []string{"[data-product-sku]", ".product-sku", "variant-sku"},
	}
	p, err := extractProduct(in, sel, "shopify")
	if err != nil {
		return nil, err
	}
	// Variant availability is exposed as JSON on many themes.
	page, perr := extract.Parse(in.HTML, in.ContentType, in.URL)
	if perr == nil {
		applyShopifyVariants(page, p)
	}
	if p.ExternalID == "" {
		p.ExternalID = shopifyProductID(in.URL)
	}
	return p, nil
}

func shopifyProductID(u *url.URL) string {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i, part := range parts {
		if part == "products" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

func applyShopifyVariants(p *extract.Page, prod *domain.Product) {
	if len(prod.Variants) > 0 {
		return
	}
	var raw struct {
		Variants []struct {
			ID                json.Number `json:"id"`
			Title             string      `json:"title"`
			SKU               string      `json:"sku"`
			Price             json.Number `json:"price"`
			CompareAtPrice    json.Number `json:"compare_at_price"`
			Available         bool        `json:"available"`
			InventoryQuantity *int        `json:"inventory_quantity"`
		} `json:"variants"`
	}
	found := false
	for _, script := range p.Scripts("", "ProductJson") {
		v, ok := extract.JSONBlob(script)
		if !ok {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			continue
		}
		if err := json.Unmarshal(b, &raw); err != nil || len(raw.Variants) == 0 {
			continue
		}
		found = true
		break
	}
	if !found {
		return
	}
	for _, v := range raw.Variants {
		out := domain.Variant{ExternalID: v.ID.String(), SKU: v.SKU, Title: v.Title}
		if f, err := v.Price.Float64(); err == nil && f > 0 {
			if f > 100000 && strings.EqualFold(prod.Currency, "IDR") {
				// Shopify stores prices in major units; no scaling.
			}
			out.Price = &f
		}
		if f, err := v.CompareAtPrice.Float64(); err == nil && f > 0 {
			out.OriginalPrice = &f
		}
		if v.InventoryQuantity != nil {
			out.Stock = v.InventoryQuantity
		} else {
			n := 0
			if v.Available {
				n = 1
			}
			out.Stock = &n
		}
		prod.Variants = append(prod.Variants, out)
	}
}
