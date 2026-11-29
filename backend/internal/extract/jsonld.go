package extract

import (
	"strconv"
	"strings"

	"universalscraper/internal/catalog"
	"universalscraper/internal/domain"
)

func (b *builder) fromJSONLD() {
	nodes := b.p.JSONLD()
	if len(nodes) == 0 {
		return
	}
	var products []map[string]any
	for _, n := range nodes {
		products = append(products, collectProductNodes(n)...)
	}
	if len(products) == 0 {
		return
	}
	best := pickBestProduct(products)
	if best == nil {
		return
	}
	applied := false
	if v := Str(best, "name"); v != "" {
		b.setTitle(v)
		applied = true
	}
	if v := Str(best, "description"); v != "" {
		b.setDescription(v)
		applied = true
	}
	if v := Str(best, "sku"); v != "" && b.prod.SKU == "" {
		b.prod.SKU = v
	}
	if v := Str(best, "mpn", "gtin13", "gtin", "productID", "productId"); v != "" {
		b.addAttr("MPN", v)
	}
	if v := Str(best, "category"); v != "" && b.prod.Category == "" {
		b.prod.Category = v
	}
	if brand := brandName(best); brand != "" {
		b.prod.Brand = brand
	}
	b.imagesFromJSON(best)
	if applied {
		b.addMethod("jsonld")
	}
	// Offers: price, currency, availability, seller, variants.
	offers := offerList(best)
	if len(offers) > 0 {
		primary := offers[0]
		if p := Obj(primary, "priceSpecification"); p != nil {
			priceFromMap(b, p)
		} else {
			priceFromMap(b, primary)
		}
		if cur := Str(primary, "priceCurrency"); cur != "" && b.prod.Currency == "" {
			b.prod.Currency = strings.ToUpper(cur)
		}
		if av := Str(primary, "availability", "itemCondition"); av != "" && strings.Contains(strings.ToLower(av), "condition") {
			// itemCondition is not availability; ignore.
		} else if av != "" {
			b.applyAvailability(av)
		}
		if seller := Obj(primary, "seller", "offeredBy"); seller != nil {
			if n := Str(seller, "name"); n != "" {
				b.prod.SellerName = n
			}
			if u := Str(seller, "url"); u != "" {
				b.prod.SellerURL = b.p.Abs(u)
			}
		}
		if sd := Obj(primary, "shippingDetails"); sd != nil {
			if d := Str(sd, "description"); d != "" {
				b.prod.ShippingInfo = truncateRunes(d, 255)
			}
		}
		if price := Str(primary, "price"); price != "" && b.prod.Method == "" {
			// price currency might be missing but price present
			_ = price
		}
		// Variants from multiple offers.
		if len(offers) > 1 {
			for _, o := range offers {
				v := domain.Variant{
					ExternalID: Str(o, "sku", "productID"),
					SKU:        Str(o, "sku"),
					Title:      clean(Str(o, "name", "description")),
				}
				if f, ok := Num(o, "price", "lowPrice"); ok {
					x := f
					v.Price = &x
				}
				if av := Str(o, "availability"); av != "" {
					zero, one := 0, 1
					if strings.Contains(strings.ToLower(av), "outofstock") {
						v.Stock = &zero
					} else {
						v.Stock = &one
					}
				}
				if v.Title != "" || v.SKU != "" {
					b.prod.Variants = append(b.prod.Variants, v)
				}
			}
		}
	}
	// AggregateOffer
	if agg := Obj(best, "offers"); agg != nil {
		if HasType(agg, "AggregateOffer") {
			if f, ok := Num(agg, "lowPrice", "price"); ok {
				b.setPrice(&f, Str(agg, "priceCurrency"))
			}
			if hf, ok := Num(agg, "highPrice"); ok && b.prod.OriginalPrice == nil && b.prod.Price != nil && hf > *b.prod.Price {
				// highPrice of a range is not a discount; keep as attribute.
				b.addAttr("Price range", strings.TrimSpace(Str(agg, "priceCurrency")+" "+formatFloat(hf)))
			}
		}
	}
	if rating := Obj(best, "aggregateRating"); rating != nil {
		if f, ok := Num(rating, "ratingValue"); ok && f >= 0 && f <= 5 && b.prod.Rating == nil {
			b.prod.Rating = &f
		}
		if n, ok := Num(rating, "reviewCount", "ratingCount"); ok && b.prod.ReviewCount == nil {
			x := int(n)
			b.prod.ReviewCount = &x
		}
	}
	for _, prop := range Arr(best, "additionalProperty") {
		if m, ok := prop.(map[string]any); ok {
			b.addAttr(Str(m, "name"), Str(m, "value"))
		}
	}
	for _, key := range []string{"color", "size", "material", "pattern", "model"} {
		if v := Str(best, key); v != "" {
			b.addAttr(key, v)
		}
	}
	if v := Str(best, "weight"); v != "" {
		b.addAttr("Weight", v)
	}
}

func priceFromMap(b *builder, m map[string]any) {
	if f, ok := Num(m, "price", "lowPrice"); ok {
		b.setPrice(&f, Str(m, "priceCurrency"))
	}
}

func brandName(m map[string]any) string {
	switch v := m["brand"].(type) {
	case string:
		return clean(v)
	case map[string]any:
		return clean(Str(v, "name"))
	case []any:
		if len(v) > 0 {
			if o, ok := v[0].(map[string]any); ok {
				return clean(Str(o, "name"))
			}
			if s, ok := v[0].(string); ok {
				return clean(s)
			}
		}
	}
	return ""
}

func (b *builder) imagesFromJSON(m map[string]any) {
	var add func(any)
	add = func(v any) {
		switch t := v.(type) {
		case string:
			b.addImage(t, "")
		case map[string]any:
			b.addImage(Str(t, "url", "contentUrl", "src"), Str(t, "caption", "name"))
		case []any:
			for _, x := range t {
				add(x)
			}
		}
	}
	if v, ok := m["image"]; ok {
		add(v)
	}
	if v, ok := m["thumbnailUrl"]; ok {
		add(v)
	}
}

func offerList(m map[string]any) []map[string]any {
	var out []map[string]any
	switch v := m["offers"].(type) {
	case map[string]any:
		out = append(out, v)
	case []any:
		for _, x := range v {
			if o, ok := x.(map[string]any); ok {
				out = append(out, o)
			}
		}
	}
	if len(out) == 0 {
		switch v := m["hasVariant"].(type) {
		case []any:
			for _, x := range v {
				if o, ok := x.(map[string]any); ok {
					out = append(out, o)
				}
			}
		case map[string]any:
			out = append(out, v)
		}
	}
	return out
}

func collectProductNodes(v any) []map[string]any {
	var out []map[string]any
	WalkJSON(v, func(m map[string]any) {
		if HasType(m, "Product") {
			out = append(out, m)
		}
	})
	return out
}

func pickBestProduct(list []map[string]any) map[string]any {
	var best map[string]any
	bestScore := 0
	for _, m := range list {
		score := 0
		if Str(m, "name") != "" {
			score += 4
		}
		if len(offerList(m)) > 0 {
			score += 4
		}
		if Str(m, "image") != "" || m["image"] != nil {
			score += 2
		}
		if Str(m, "description") != "" {
			score++
		}
		if Str(m, "sku") != "" {
			score++
		}
		if score > bestScore {
			bestScore = score
			best = m
		}
	}
	if bestScore < 4 {
		return nil
	}
	return best
}

func formatFloat(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return catalog.FormatMoney(f, "USD")
}
