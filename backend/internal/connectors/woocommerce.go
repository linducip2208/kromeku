package connectors

import (
	"context"
	"net/url"
	"strings"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

// WooCommerce extracts WordPress/WooCommerce single product pages.
type WooCommerce struct{}

func (WooCommerce) Key() string     { return "woocommerce" }
func (WooCommerce) Name() string    { return "WooCommerce" }
func (WooCommerce) Version() string { return "1.0.0" }
func (WooCommerce) Priority() int   { return 60 }

func (WooCommerce) Match(u *url.URL) bool {
	return u != nil && strings.Contains(strings.ToLower(u.Path), "/product/")
}

func (WooCommerce) Detect(p *extract.Page) bool {
	if p == nil {
		return false
	}
	html := strings.ToLower(p.HTML)
	if strings.Contains(html, "woocommerce-page") || strings.Contains(html, "class=\"product type-product") {
		return true
	}
	if strings.Contains(strings.ToLower(p.Meta("generator")), "woocommerce") {
		return true
	}
	return strings.Contains(html, "wp-content/plugins/woocommerce")
}

func (WooCommerce) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	sel := extract.Selectors{
		Title:         []string{"h1.product_title", ".product_title", "h1"},
		Price:         []string{".summary .price ins .woocommerce-Price-amount", ".summary .price .woocommerce-Price-amount", ".woocommerce-Price-amount", "[itemprop=price]"},
		OriginalPrice: []string{".summary .price del .woocommerce-Price-amount", "del .woocommerce-Price-amount"},
		Description:   []string{"#tab-description", ".woocommerce-Tabs-panel--description", ".woocommerce-product-details__short-description"},
		Images:        []string{".woocommerce-product-gallery img", ".product-images img"},
		SKU:           []string{".sku"},
		Category:      []string{".posted_in a", ".product_meta .posted_in"},
		Stock:         []string{".stock"},
	}
	p, err := extractProduct(in, sel, "woocommerce")
	if err != nil {
		return nil, err
	}
	if p.SellerName == "" {
		if vendor := in.URL.Hostname(); vendor != "" {
			p.SellerName = strings.TrimPrefix(strings.TrimPrefix(vendor, "www."), "shop.")
		}
	}
	return p, nil
}
