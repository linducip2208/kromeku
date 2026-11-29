package extract

import (
	"encoding/json"
	"strconv"
	"strings"

	"universalscraper/internal/catalog"
	"universalscraper/internal/domain"
)

// fromEmbedded inspects public server-rendered state blobs (Next.js, Shopify,
// JSON islands). It never executes JavaScript and never calls undocumented APIs.
func (b *builder) fromEmbedded() {
	var candidates []map[string]any
	// Next.js data
	for _, raw := range b.p.Scripts("", "__NEXT_DATA__") {
		if v, ok := JSONBlob(raw); ok {
			candidates = append(candidates, findProductCandidates(v)...)
		}
	}
	// JSON islands (application/json), excluding Shopify variant payloads.
	for _, raw := range b.p.JSONIslands() {
		if v, ok := JSONBlob(raw); ok {
			candidates = append(candidates, findProductCandidates(v)...)
		}
	}
	if len(candidates) == 0 {
		// Fall back to scanning inline scripts for a product-shaped JSON blob.
		for _, raw := range b.p.Scripts("", "") {
			if len(raw) < 40 || len(raw) > 2<<20 {
				continue
			}
			lower := strings.ToLower(raw)
			if !strings.Contains(lower, "product") && !strings.Contains(lower, "harga") {
				continue
			}
			if !strings.ContainsAny(raw, "{") {
				continue
			}
			if v, ok := JSONBlob(raw); ok {
				candidates = append(candidates, findProductCandidates(v)...)
				if len(candidates) > 0 {
					break
				}
			}
		}
	}
	if len(candidates) == 0 {
		return
	}
	best := pickEmbeddedCandidate(candidates)
	if best == nil {
		return
	}
	applyEmbedded(b, best)
}

func findProductCandidates(v any) []map[string]any {
	var out []map[string]any
	WalkJSON(v, func(m map[string]any) {
		if embeddedScore(m) >= 5 {
			out = append(out, m)
		}
	})
	return out
}

func embeddedScore(m map[string]any) int {
	score := 0
	hasName := Str(m, "name", "title", "product_name", "item_name") != ""
	if !hasName {
		return 0
	}
	_, hasPrice := Num(m, "price", "price_min", "lowPrice", "sale_price", "priceValue")
	hasMedia := m["images"] != nil || Str(m, "image", "image_url", "thumbnail", "img_url") != ""
	hasDescription := Str(m, "description", "description_html", "short_description") != ""
	// Variant objects look like products but must not become the main product.
	if _, ok := m["available"].(bool); ok && hasPrice && !hasMedia && !hasDescription &&
		Str(m, "option1", "variant_id", "compare_at_price", "inventory_quantity") != "" {
		return 0
	}
	score = 3
	if hasPrice {
		score += 3
	}
	if hasMedia {
		score += 2
	}
	if hasDescription {
		score++
	}
	if Str(m, "sku", "item_id", "product_id", "id") != "" {
		score++
	}
	if Str(m, "shop_name", "store_name", "seller_name") != "" {
		score++
	}
	if _, ok := Num(m, "rating", "rating_star", "ratingValue", "average_rating"); ok {
		score++
	}
	// Reject obvious non-product objects such as blog posts: articles have
	// author/body but no price.
	if strings.Contains(strings.ToLower(Str(m, "type", "content_type", "@type")), "article") {
		return 0
	}
	return score
}

func pickEmbeddedCandidate(list []map[string]any) map[string]any {
	var best map[string]any
	bestScore := 0
	for _, m := range list {
		s := embeddedScore(m)
		// Prefer candidates that expose a formatted price (visible, trustworthy).
		if Str(m, "price_formatted", "price_display", "price_formatted_min") != "" {
			s += 2
		}
		if s > bestScore {
			bestScore = s
			best = m
		}
	}
	return best
}

func applyEmbedded(b *builder, m map[string]any) {
	b.setTitle(Str(m, "name", "title", "product_name", "item_name"))
	b.setDescription(Str(m, "description", "description_html", "short_description"))
	if v := Str(m, "sku", "master_sku"); v != "" && b.prod.SKU == "" {
		b.prod.SKU = v
	}
	if v := Str(m, "item_id", "product_id", "external_id", "id"); v != "" && b.prod.ExternalID == "" {
		b.prod.ExternalID = v
	}
	if cur := Str(m, "currency", "price_currency"); len(cur) == 3 && b.prod.Currency == "" {
		b.prod.Currency = strings.ToUpper(cur)
	}
	if s := Str(m, "price_formatted", "price_display", "price_formatted_min"); s != "" {
		if f, cur, ok := catalog.ParsePrice(s); ok {
			b.setPrice(&f, cur)
		}
	} else if f, ok := Num(m, "price", "price_min", "lowPrice", "sale_price", "priceValue"); ok {
		b.setPrice(&f, "")
	}
	if f, ok := Num(m, "original_price", "price_before_discount", "compare_at_price", "list_price", "price_original"); ok {
		b.setOriginal(&f)
	}
	if n, ok := Num(m, "stock", "stock_qty", "quantity", "inventory_quantity"); ok {
		x := int(n)
		if x >= 0 {
			b.prod.Stock = &x
			if b.prod.StockStatus == "" {
				if x == 0 {
					b.prod.StockStatus = "out_of_stock"
				} else {
					b.prod.StockStatus = "in_stock"
				}
			}
		}
	} else if av, ok := m["available"].(bool); ok {
		if av {
			b.prod.StockStatus = "in_stock"
		} else {
			b.prod.StockStatus = "out_of_stock"
		}
	}
	if n, ok := Num(m, "sold", "historical_sold", "sold_count", "total_sold"); ok {
		x := int(n)
		b.prod.SoldCount = &x
	}
	rating := m["item_rating"]
	if rm, ok := rating.(map[string]any); ok {
		if f, ok := Num(rm, "rating_star", "rating"); ok && b.prod.Rating == nil {
			b.prod.Rating = &f
		}
		if n, ok := Num(rm, "rating_count", "review_count"); ok && b.prod.ReviewCount == nil {
			x := int(n)
			b.prod.ReviewCount = &x
		}
	}
	if f, ok := Num(m, "rating", "rating_star", "ratingValue", "average_rating"); ok && f > 0 && f <= 5 && b.prod.Rating == nil {
		b.prod.Rating = &f
	}
	if n, ok := Num(m, "review_count", "reviews_count", "rating_count"); ok && b.prod.ReviewCount == nil {
		x := int(n)
		b.prod.ReviewCount = &x
	}
	if b.prod.SellerName == "" {
		b.prod.SellerName = Str(m, "shop_name", "store_name", "seller_name")
	}
	if b.prod.SellerURL == "" {
		if u := Str(m, "shop_url", "store_url", "seller_url"); u != "" {
			b.prod.SellerURL = b.p.Abs(u)
		}
	}
	if b.prod.Brand == "" {
		switch v := m["brand"].(type) {
		case string:
			b.prod.Brand = clean(v)
		case map[string]any:
			b.prod.Brand = clean(Str(v, "name"))
		}
	}
	if b.prod.Category == "" {
		b.prod.Category = Str(m, "category", "category_name", "category_path")
	}
	addImagesFrom(m, b)
	applyEmbeddedVariants(m, b)
	if b.prod.ShippingInfo == "" {
		b.prod.ShippingInfo = truncateRunes(Str(m, "shipping_info", "shipping", "shipping_fee"), 255)
	}
	b.addMethod("embedded")
}

func addImagesFrom(m map[string]any, b *builder) {
	switch v := m["images"].(type) {
	case []any:
		for _, x := range v {
			switch t := x.(type) {
			case string:
				b.addImage(t, "")
			case map[string]any:
				b.addImage(Str(t, "url", "image_url", "src", "path", "file_id"), Str(t, "alt"))
			}
		}
	case string:
		b.addImage(v, "")
	}
	for _, key := range []string{"image", "image_url", "thumbnail", "img_url", "thumbnail_url"} {
		if s := Str(m, key); s != "" {
			b.addImage(s, "")
		}
	}
}

func applyEmbeddedVariants(m map[string]any, b *builder) {
	arr, ok := m["variants"].([]any)
	if !ok {
		return
	}
	for _, x := range arr {
		vm, ok := x.(map[string]any)
		if !ok {
			continue
		}
		v := domain.Variant{
			ExternalID: Str(vm, "id", "variant_id"),
			SKU:        Str(vm, "sku"),
			Title:      clean(Str(vm, "name", "title", "option1", "public_name")),
		}
		if f, ok := Num(vm, "price", "sale_price"); ok {
			f = roundPrice(f, Str(vm, "currency"))
			v.Price = &f
		}
		if f, ok := Num(vm, "compare_at_price", "original_price"); ok {
			f = roundPrice(f, Str(vm, "currency"))
			v.OriginalPrice = &f
		}
		if n, ok := Num(vm, "stock", "inventory_quantity", "quantity"); ok {
			iv := int(n)
			v.Stock = &iv
		} else if av, ok := vm["available"].(bool); ok {
			iv := 0
			if av {
				iv = 1
			}
			v.Stock = &iv
		}
		if v.Title != "" || v.SKU != "" {
			b.prod.Variants = append(b.prod.Variants, v)
		}
	}
}

func roundPrice(f float64, currency string) float64 {
	if currency == "" {
		if f == float64(int64(f)) {
			return f
		}
	}
	return f
}

func numericToInt(v any) (int, bool) {
	switch t := v.(type) {
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	case float64:
		return int(t), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(t))
		return n, err == nil
	}
	return 0, false
}
