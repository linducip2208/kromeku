package woocommerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type variantRow struct {
	ID        string
	External  string
	SKU       string
	Title     string
	Price     sql.NullFloat64
	Original  sql.NullFloat64
	Stock     sql.NullInt64
	Attrs     map[string]string
	rowNumber int
}

func (s *Service) loadVariants(ctx context.Context, tenantID, productID string) ([]variantRow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, COALESCE(external_id,''), COALESCE(sku,''), COALESCE(title,''),
		price, original_price, stock, attributes
		FROM product_variants WHERE tenant_id=? AND product_id=? ORDER BY created_at, id`, tenantID, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []variantRow{}
	for rows.Next() {
		var v variantRow
		var raw []byte
		if err := rows.Scan(&v.ID, &v.External, &v.SKU, &v.Title, &v.Price, &v.Original, &v.Stock, &raw); err != nil {
			return nil, err
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &v.Attrs)
		}
		v.rowNumber = len(out) + 1
		out = append(out, v)
	}
	return out, rows.Err()
}

// variableReady reports whether the extracted variants can be published as a
// WooCommerce variable product. Variants without option attributes fall back to
// a simple product instead of producing an invalid variation payload.
func variableReady(variants []variantRow) bool {
	if len(variants) < 2 {
		return false
	}
	for _, v := range variants {
		if len(v.Attrs) == 0 {
			return false
		}
	}
	return true
}

func variantKey(v variantRow, index int) string {
	if strings.TrimSpace(v.External) != "" {
		return "ext:" + v.External
	}
	if strings.TrimSpace(v.SKU) != "" {
		return "sku:" + v.SKU
	}
	return fmt.Sprintf("row:%d", index)
}

func variantAttributes(v variantRow) []map[string]any {
	names := make([]string, 0, len(v.Attrs))
	for name := range v.Attrs {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]any{"name": name, "option": v.Attrs[name]})
	}
	return out
}

// parentAttributes aggregates variant options into WooCommerce attribute rows.
func parentAttributes(variants []variantRow) []map[string]any {
	order := []string{}
	options := map[string][]string{}
	seen := map[string]map[string]bool{}
	for _, v := range variants {
		names := make([]string, 0, len(v.Attrs))
		for name := range v.Attrs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			value := strings.TrimSpace(v.Attrs[name])
			if name == "" || value == "" {
				continue
			}
			if _, ok := options[name]; !ok {
				order = append(order, name)
				seen[name] = map[string]bool{}
			}
			if !seen[name][value] {
				seen[name][value] = true
				options[name] = append(options[name], value)
			}
		}
	}
	out := make([]map[string]any, 0, len(order))
	for _, name := range order {
		out = append(out, map[string]any{
			"name": name, "visible": true, "variation": true, "options": options[name],
		})
	}
	return out
}

func variationPayload(v variantRow, parent *productRow, store *Store, update bool) map[string]any {
	payload := map[string]any{"attributes": variantAttributes(v)}
	price, sale := variantPrice(v, parent, store)
	if price > 0 {
		payload["regular_price"] = money(price)
	}
	if sale != nil && *sale > 0 {
		payload["sale_price"] = money(*sale)
	}
	if v.SKU != "" {
		payload["sku"] = v.SKU
	}
	if v.Stock.Valid {
		payload["manage_stock"] = true
		payload["stock_quantity"] = v.Stock.Int64
		if v.Stock.Int64 <= 0 {
			payload["stock_status"] = "outofstock"
		}
	}
	if update && store != nil {
		if !store.SyncPrice {
			delete(payload, "regular_price")
			delete(payload, "sale_price")
		}
		if !store.SyncStock {
			delete(payload, "manage_stock")
			delete(payload, "stock_quantity")
			delete(payload, "stock_status")
		}
	}
	return payload
}

func variantPrice(v variantRow, parent *productRow, store *Store) (float64, *float64) {
	if v.Price.Valid && v.Price.Float64 > 0 {
		var original *float64
		if v.Original.Valid && v.Original.Float64 > v.Price.Float64 {
			original = &v.Original.Float64
		}
		return storePrices(v.Price.Float64, original, store)
	}
	if parent.Price.Valid && parent.Price.Float64 > 0 {
		var original *float64
		if parent.Original.Valid && parent.Original.Float64 > parent.Price.Float64 {
			original = &parent.Original.Float64
		}
		return storePrices(parent.Price.Float64, original, store)
	}
	return 0, nil
}

// syncVariations creates or updates remote variations and removes variations
// that no longer exist in the catalog. The returned map is persisted so the next
// run updates instead of creating duplicates.
func (s *Service) syncVariations(ctx context.Context, client *Client, parentID int64, variants []variantRow, parent *productRow, store *Store, existing map[string]int64, update bool) (map[string]int64, error) {
	result := map[string]int64{}
	for i, v := range variants {
		key := variantKey(v, i)
		payload := variationPayload(v, parent, store, update && existing[key] > 0)
		var remoteID int64
		if id := existing[key]; id > 0 {
			res, err := client.UpdateVariation(ctx, parentID, id, payload)
			if isAPIStatus(err, 404) {
				res, err = client.CreateVariation(ctx, parentID, payload)
			}
			if err != nil {
				return nil, fmt.Errorf("variant %d: %w", i+1, err)
			}
			remoteID = res.ID
		} else {
			res, err := client.CreateVariation(ctx, parentID, payload)
			if err != nil {
				return nil, fmt.Errorf("variant %d: %w", i+1, err)
			}
			remoteID = res.ID
		}
		if remoteID == 0 {
			return nil, fmt.Errorf("variant %d: woocommerce returned no variation id", i+1)
		}
		result[key] = remoteID
	}
	if update {
		for key, id := range existing {
			if _, keep := result[key]; keep {
				continue
			}
			if err := client.DeleteVariation(ctx, parentID, id); err != nil {
				return nil, fmt.Errorf("remove stale variation %d: %w", id, err)
			}
		}
	}
	return result, nil
}

func parseVariationMap(raw []byte) map[string]int64 {
	out := map[string]int64{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func encodeVariationMap(m map[string]int64) any {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return string(b)
}
