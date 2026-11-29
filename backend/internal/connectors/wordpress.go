package connectors

import (
	"context"
	"net/url"
	"strings"

	"universalscraper/internal/domain"
	"universalscraper/internal/extract"
)

// WordPress targets content/business sites built on WordPress. Product pages
// are handled by WooCommerce when detected; this connector covers sites that
// publish products without WooCommerce (e.g. catalog pages, Elementor sites).
type WordPress struct{}

func (WordPress) Key() string     { return "wordpress" }
func (WordPress) Name() string    { return "WordPress" }
func (WordPress) Version() string { return "1.0.0" }
func (WordPress) Priority() int   { return 20 }

func (WordPress) Match(u *url.URL) bool {
	if u == nil {
		return false
	}
	path := strings.ToLower(u.Path)
	return strings.Contains(path, "/product/") || strings.Contains(path, "/produk/") ||
		strings.Contains(path, "/shop/")
}

func (WordPress) Detect(p *extract.Page) bool {
	if p == nil {
		return false
	}
	if strings.Contains(strings.ToLower(p.Meta("generator")), "wordpress") {
		return true
	}
	return strings.Contains(strings.ToLower(p.HTML), "/wp-content/")
}

func (WordPress) Extract(ctx context.Context, in Input) (*domain.Product, error) {
	sel := extract.Selectors{
		Title:       []string{"h1.entry-title", "h1.product_title", "h1"},
		Price:       []string{"[itemprop=price]", ".price", ".harga", "[class*=price]"},
		Description: []string{".entry-content", ".woocommerce-product-details__short-description", "#tab-description"},
		Images:      []string{".entry-content img", ".woocommerce-product-gallery img", "img.wp-post-image"},
		Category:    []string{".cat-links a", ".posted_in a"},
		Brand:       []string{"[class*=brand]"},
	}
	p, err := extractProduct(in, sel, "wordpress")
	if err != nil {
		return nil, err
	}
	return p, nil
}
