package woocommerce

import (
	"context"
	"sort"
	"strings"
	"unicode"
)

type PreflightResult struct {
	StoreID      string   `json:"store_id"`
	ProductID    string   `json:"product_id"`
	Title        string   `json:"title"`
	Ready        bool     `json:"ready"`
	Variable     bool     `json:"variable"`
	VariantCount int      `json:"variant_count"`
	Errors       []string `json:"errors,omitempty"`
	Warnings     []string `json:"warnings,omitempty"`
}

type CategorySuggestion struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Slug  string  `json:"slug"`
	Score float64 `json:"score"`
}

// Preflight validates products before they are queued for publishing.
func (s *Service) Preflight(ctx context.Context, tenantID, storeID string, productIDs []string) ([]PreflightResult, error) {
	if _, err := s.GetStore(ctx, tenantID, storeID); err != nil {
		return nil, err
	}
	out := make([]PreflightResult, 0, len(productIDs))
	for _, id := range productIDs {
		res, err := s.validateProduct(ctx, tenantID, storeID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *res)
	}
	return out, nil
}

func (s *Service) validateProduct(ctx context.Context, tenantID, storeID, productID string) (*PreflightResult, error) {
	product, err := s.loadProduct(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	variants, err := s.loadVariants(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	images, err := s.productImages(ctx, tenantID, productID)
	if err != nil {
		return nil, err
	}
	_, hasCategory, err := s.categoryRemoteID(ctx, tenantID, storeID, product.Category)
	if err != nil {
		return nil, err
	}
	res := &PreflightResult{
		StoreID: storeID, ProductID: productID, Title: product.Title,
		VariantCount: len(variants), Variable: variableReady(variants),
	}
	if strings.TrimSpace(product.Title) == "" {
		res.Errors = append(res.Errors, "title is empty")
	}
	if res.Variable {
		for i, v := range variants {
			if len(v.Attrs) == 0 {
				res.Errors = append(res.Errors, "variant "+itoa(i+1)+" has no option attributes")
			}
			if price, _ := variantPrice(v, product, nil); price <= 0 {
				res.Errors = append(res.Errors, "variant "+itoa(i+1)+" has no price")
			}
		}
	} else {
		if !product.Price.Valid || product.Price.Float64 <= 0 {
			res.Errors = append(res.Errors, "price is missing or zero")
		}
		if len(variants) > 0 {
			res.Warnings = append(res.Warnings, "variants have no option attributes; publish will use a simple product")
		}
	}
	if len(images) == 0 {
		res.Warnings = append(res.Warnings, "no product images")
	}
	if strings.TrimSpace(product.Category) != "" && !hasCategory {
		res.Warnings = append(res.Warnings, "category is not mapped for this store")
	}
	if !product.Stock.Valid && product.StockStatus == "" && !res.Variable {
		res.Warnings = append(res.Warnings, "stock is unknown")
	}
	if product.SKU == "" && !res.Variable {
		res.Warnings = append(res.Warnings, "SKU is empty")
	}
	res.Ready = len(res.Errors) == 0
	return res, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

var categoryStopwords = map[string]bool{
	"and": true, "the": true, "for": true, "with": true, "dan": true, "untuk": true, "yang": true,
	"di": true, "ke": true, "of": true, "in": true, "on": true, "to": true, "other": true, "lainnya": true,
}

func categoryTokens(value string) []string {
	fields := strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len([]rune(f)) >= 2 && !categoryStopwords[f] {
			out = append(out, f)
		}
	}
	return out
}

func suggestionScore(source, candidate string) float64 {
	src := categoryTokens(source)
	cand := categoryTokens(candidate)
	if len(src) == 0 || len(cand) == 0 {
		return 0
	}
	set := map[string]bool{}
	for _, t := range cand {
		set[t] = true
	}
	overlap := 0
	for _, t := range src {
		if set[t] {
			overlap++
		}
	}
	score := float64(overlap) / float64(len(src)+len(cand)-overlap)
	lowerSource := strings.ToLower(strings.TrimSpace(source))
	lowerCandidate := strings.ToLower(strings.TrimSpace(candidate))
	if lowerSource != "" && (strings.Contains(lowerCandidate, lowerSource) || strings.Contains(lowerSource, lowerCandidate)) {
		score += 0.5
	}
	return score
}

// SuggestCategories ranks remote WooCommerce categories against a source
// category and optional product title. It never assigns a mapping automatically.
func (s *Service) SuggestCategories(ctx context.Context, tenantID, storeID, source, title string, limit int) ([]CategorySuggestion, error) {
	client, _, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	categories, err := client.Categories(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 20 {
		limit = 5
	}
	query := strings.TrimSpace(source + " " + title)
	out := []CategorySuggestion{}
	for _, c := range categories {
		score := suggestionScore(query, c.Name)
		if score <= 0 {
			continue
		}
		out = append(out, CategorySuggestion{ID: c.ID, Name: c.Name, Slug: c.Slug, Score: score})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].Name < out[j].Name
		}
		return out[i].Score > out[j].Score
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
