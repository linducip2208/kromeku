package woocommerce

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
)

type DiffResult struct {
	StoreID     string   `json:"store_id"`
	ProductID   string   `json:"product_id"`
	Title       string   `json:"title"`
	Published   bool     `json:"published"`
	RemoteID    *int64   `json:"remote_id,omitempty"`
	RemoteURL   string   `json:"remote_url,omitempty"`
	LocalPrice  *float64 `json:"local_price,omitempty"`
	RemotePrice *float64 `json:"remote_regular_price,omitempty"`
	RemoteSale  *float64 `json:"remote_sale_price,omitempty"`
	LocalStock  *int     `json:"local_stock,omitempty"`
	RemoteStock *int     `json:"remote_stock,omitempty"`
	RemoteState string   `json:"remote_status,omitempty"`
	Changes     []string `json:"changes"`
	Error       string   `json:"error,omitempty"`
}

// Diff compares the local catalog with the remote WooCommerce product for a
// selected store. It never writes to the store.
func (s *Service) Diff(ctx context.Context, tenantID, storeID string, productIDs []string) ([]DiffResult, error) {
	store, err := s.GetStore(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	client, _, err := s.clientFor(ctx, tenantID, storeID)
	if err != nil {
		return nil, err
	}
	out := make([]DiffResult, 0, len(productIDs))
	for _, productID := range productIDs {
		local, err := s.loadProduct(ctx, tenantID, productID)
		if err != nil {
			return nil, err
		}
		res := DiffResult{StoreID: storeID, ProductID: productID, Title: local.Title, Changes: []string{}}
		if local.Price.Valid {
			p := local.Price.Float64
			res.LocalPrice = &p
		}
		if local.Stock.Valid {
			v := int(local.Stock.Int64)
			res.LocalStock = &v
		}
		var remoteID int64
		err = s.db.QueryRowContext(ctx, `SELECT COALESCE(remote_id,0) FROM woocommerce_product_map
			WHERE tenant_id=? AND store_id=? AND product_id=?`, tenantID, storeID, productID).Scan(&remoteID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if remoteID == 0 {
			res.Changes = append(res.Changes, "not_published")
			out = append(out, res)
			continue
		}
		res.Published = true
		res.RemoteID = &remoteID
		remote, err := client.GetProduct(ctx, remoteID)
		if isAPIStatus(err, 404) {
			res.Changes = append(res.Changes, "remote_missing")
			out = append(out, res)
			continue
		}
		if err != nil {
			res.Error = truncate(err.Error(), 300)
			res.Changes = append(res.Changes, "remote_error")
			out = append(out, res)
			continue
		}
		res.RemoteURL = remote.Permalink
		res.RemoteState = remote.Status
		if p := parseMoney(remote.RegularPrice); p != nil {
			res.RemotePrice = p
		}
		if p := parseMoney(remote.SalePrice); p != nil {
			res.RemoteSale = p
		}
		if remote.StockQuantity != nil {
			v := *remote.StockQuantity
			res.RemoteStock = &v
		}
		variants, _ := s.loadVariants(ctx, tenantID, productID)
		if !variableReady(variants) && local.Price.Valid {
			var original *float64
			if local.Original.Valid && local.Original.Float64 > local.Price.Float64 {
				original = &local.Original.Float64
			}
			regular, sale := storePrices(local.Price.Float64, original, store)
			if !sameMoney(regular, res.RemotePrice) {
				res.Changes = append(res.Changes, "price")
			}
			if !sameMoneyPtr(sale, res.RemoteSale) && (sale != nil || res.RemoteSale != nil) {
				res.Changes = append(res.Changes, "sale_price")
			}
		}
		if !variableReady(variants) && local.Stock.Valid && res.RemoteStock != nil && int(local.Stock.Int64) != *res.RemoteStock {
			res.Changes = append(res.Changes, "stock")
		}
		out = append(out, res)
	}
	return out, nil
}

func parseMoney(s string) *float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func sameMoney(local float64, remote *float64) bool {
	if remote == nil {
		return false
	}
	return local-*remote < 0.01 && *remote-local < 0.01
}

func sameMoneyPtr(local, remote *float64) bool {
	if local == nil || remote == nil {
		return local == nil && remote == nil
	}
	return sameMoney(*local, remote)
}
