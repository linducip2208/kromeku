package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
)

// ------------------------------------------------------------------- sales --

type SaleItemInput struct {
	ProductID string  `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	UnitCost  float64 `json:"unit_cost"`
}

type SaleInput struct {
	StoreID   string          `json:"store_id"`
	Channel   string          `json:"channel"`
	Reference string          `json:"reference"`
	Currency  string          `json:"currency"`
	Gross     float64         `json:"gross"`
	Discount  float64         `json:"discount"`
	Fees      float64         `json:"fees"`
	SoldAt    *time.Time      `json:"sold_at"`
	Items     []SaleItemInput `json:"items"`
}

func (s *Service) CreateSale(ctx context.Context, tenantID string, in SaleInput) (*Sale, error) {
	if strings.TrimSpace(in.StoreID) == "" {
		return nil, apperr.InvalidField("store_id", "store_id is required")
	}
	if in.Channel == "" {
		in.Channel = "pos"
	}
	if in.Discount < 0 || in.Fees < 0 {
		return nil, apperr.InvalidField("totals", "discount and fees must be non-negative")
	}
	now := time.Now().UTC()
	soldAt := now
	if in.SoldAt != nil && !in.SoldAt.IsZero() {
		soldAt = in.SoldAt.UTC()
	}
	gross := in.Gross
	var cogs float64
	if len(in.Items) > 0 {
		gross = 0
		for i := range in.Items {
			it := &in.Items[i]
			if it.Qty <= 0 {
				return nil, apperr.InvalidField("items", "quantity must be positive")
			}
			if it.UnitPrice < 0 || it.UnitCost < 0 {
				return nil, apperr.InvalidField("items", "prices must be non-negative")
			}
			if strings.TrimSpace(it.Title) == "" {
				return nil, apperr.InvalidField("items", "every item needs a title")
			}
			gross += float64(it.Qty) * it.UnitPrice
			cost := it.UnitCost
			if cost == 0 && it.SKU != "" {
				if c, err := s.unitCost(ctx, tenantID, in.StoreID, it.SKU); err == nil {
					cost = c
				}
			}
			cogs += float64(it.Qty) * cost
		}
	}
	gross = round2(gross)
	cogs = round2(cogs)
	net := round2(gross - in.Discount)
	currency := in.Currency
	if currency == "" {
		cur, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID)
		if err != nil {
			return nil, err
		}
		currency = cur
	}
	id := ids.New()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO sales
			(id, tenant_id, store_id, channel, reference, currency, gross, discount, net, cogs, fees, sold_at, created_at)
			VALUES (?,?,?,?,NULLIF(?,''),?,?,?,?,?,?,?,?)`,
			id, tenantID, in.StoreID, in.Channel, in.Reference, currency, gross, in.Discount, net, cogs, in.Fees, soldAt, now); err != nil {
			return err
		}
		for _, it := range in.Items {
			cost := it.UnitCost
			if cost == 0 && it.SKU != "" {
				if c, err := s.unitCost(ctx, tenantID, in.StoreID, it.SKU); err == nil {
					cost = c
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO sale_items (id, tenant_id, sale_id, product_id, sku, title, qty, unit_price, unit_cost, total)
				VALUES (?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?)`,
				ids.New(), tenantID, id, it.ProductID, it.SKU, it.Title, it.Qty, it.UnitPrice, cost, round2(float64(it.Qty)*it.UnitPrice)); err != nil {
				return err
			}
			if it.SKU != "" {
				if err := s.inventoryMovement(ctx, tx, tenantID, in.StoreID, it.SKU, it.Title, -it.Qty, cost, "sale:"+id, "sale recorded"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetSale(ctx, tenantID, id)
}

func (s *Service) GetSale(ctx context.Context, tenantID, id string) (*Sale, error) {
	var x Sale
	err := s.db.QueryRowContext(ctx, `SELECT s.id, s.store_id, COALESCE(st.name,''), s.channel, COALESCE(s.reference,''),
		s.currency, s.gross, s.discount, s.net, s.cogs, s.fees, s.sold_at, s.created_at
		FROM sales s LEFT JOIN stores st ON st.id=s.store_id AND st.tenant_id=s.tenant_id
		WHERE s.tenant_id=? AND s.id=?`, tenantID, id).
		Scan(&x.ID, &x.StoreID, &x.StoreName, &x.Channel, &x.Reference, &x.Currency, &x.Gross, &x.Discount,
			&x.Net, &x.COGS, &x.Fees, &x.SoldAt, &x.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("sale")
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT product_id, COALESCE(sku,''), title, qty, unit_price, unit_cost, total
		FROM sale_items WHERE tenant_id=? AND sale_id=? ORDER BY id`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it SaleItem
		var pid sql.NullString
		if err := rows.Scan(&pid, &it.SKU, &it.Title, &it.Qty, &it.UnitPrice, &it.UnitCost, &it.Total); err != nil {
			return nil, err
		}
		if pid.Valid {
			it.ProductID = &pid.String
		}
		x.Items = append(x.Items, it)
	}
	return &x, rows.Err()
}

func (s *Service) ListSales(ctx context.Context, tenantID string, from, to time.Time, limit, offset int) ([]Sale, int, error) {
	where := []string{"tenant_id=?"}
	args := []any{tenantID}
	if !from.IsZero() {
		where = append(where, "sold_at >= ?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, "sold_at < ?")
		args = append(args, to.AddDate(0, 0, 1))
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sales WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT s.id, s.store_id, COALESCE(st.name,''), s.channel, COALESCE(s.reference,''),
		s.currency, s.gross, s.discount, s.net, s.cogs, s.fees, s.sold_at, s.created_at
		FROM sales s LEFT JOIN stores st ON st.id=s.store_id AND st.tenant_id=s.tenant_id
		WHERE `+strings.ReplaceAll(cond, "tenant_id", "s.tenant_id")+` ORDER BY s.sold_at DESC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Sale{}
	for rows.Next() {
		var x Sale
		if err := rows.Scan(&x.ID, &x.StoreID, &x.StoreName, &x.Channel, &x.Reference, &x.Currency, &x.Gross,
			&x.Discount, &x.Net, &x.COGS, &x.Fees, &x.SoldAt, &x.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, x)
	}
	return out, total, rows.Err()
}

// --------------------------------------------------------------- inventory --

type InventoryInput struct {
	StoreID      string  `json:"store_id"`
	ProductID    string  `json:"product_id,omitempty"`
	SKU          string  `json:"sku"`
	Name         string  `json:"name"`
	OnHand       int     `json:"on_hand"`
	ReorderPoint int     `json:"reorder_point"`
	UnitCost     float64 `json:"unit_cost"`
}

func (s *Service) CreateInventoryItem(ctx context.Context, tenantID string, in InventoryInput) (*InventoryItem, error) {
	in.SKU = strings.TrimSpace(in.SKU)
	in.Name = strings.TrimSpace(in.Name)
	if in.StoreID == "" {
		return nil, apperr.InvalidField("store_id", "store_id is required")
	}
	if in.SKU == "" || len(in.SKU) > 190 {
		return nil, apperr.InvalidField("sku", "sku is required (max 190 chars)")
	}
	if in.Name == "" {
		return nil, apperr.InvalidField("name", "name is required")
	}
	if in.OnHand < 0 || in.ReorderPoint < 0 || in.UnitCost < 0 {
		return nil, apperr.InvalidField("values", "quantities and cost must be non-negative")
	}
	if _, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID); err != nil {
		return nil, err
	}
	id := ids.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO inventory_items
		(id, tenant_id, store_id, product_id, sku, name, on_hand, reserved, reorder_point, unit_cost, updated_at)
		VALUES (?,?,?,NULLIF(?,''),?,?,?,0,?,?,UTC_TIMESTAMP(3))`,
		id, tenantID, in.StoreID, in.ProductID, in.SKU, in.Name, in.OnHand, in.ReorderPoint, in.UnitCost)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, apperr.New(http.StatusConflict, "sku_exists", "An inventory item with this SKU already exists for the store")
		}
		return nil, err
	}
	if in.OnHand > 0 {
		_, _ = s.db.ExecContext(ctx, `INSERT INTO inventory_movements (id, tenant_id, item_id, type, qty, unit_cost, note, occurred_at, created_at)
			VALUES (?,?,?,'in',?,?,'opening balance',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
			ids.New(), tenantID, id, in.OnHand, in.UnitCost)
	}
	return s.GetInventoryItem(ctx, tenantID, id)
}

func (s *Service) GetInventoryItem(ctx context.Context, tenantID, id string) (*InventoryItem, error) {
	var it InventoryItem
	err := s.db.QueryRowContext(ctx, `SELECT i.id, i.store_id, COALESCE(st.name,''), i.product_id, i.sku, i.name,
		i.on_hand, i.reserved, i.reorder_point, i.unit_cost, i.updated_at
		FROM inventory_items i LEFT JOIN stores st ON st.id=i.store_id AND st.tenant_id=i.tenant_id
		WHERE i.tenant_id=? AND i.id=?`, tenantID, id).
		Scan(&it.ID, &it.StoreID, &it.StoreName, &it.ProductID, &it.SKU, &it.Name, &it.OnHand, &it.Reserved,
			&it.ReorderPoint, &it.UnitCost, &it.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("inventory item")
	}
	if err != nil {
		return nil, err
	}
	it.Available = it.OnHand - it.Reserved
	it.LowStock = it.Available <= it.ReorderPoint
	return &it, nil
}

func (s *Service) ListInventory(ctx context.Context, tenantID, storeID, query string, lowStock bool, limit, offset int) ([]InventoryItem, int, error) {
	where := []string{"i.tenant_id=?"}
	args := []any{tenantID}
	if storeID != "" {
		where = append(where, "i.store_id=?")
		args = append(args, storeID)
	}
	if query != "" {
		where = append(where, "(i.sku LIKE ? OR i.name LIKE ?)")
		like := "%" + query + "%"
		args = append(args, like, like)
	}
	if lowStock {
		where = append(where, "i.on_hand - i.reserved <= i.reorder_point")
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_items i WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT i.id, i.store_id, COALESCE(st.name,''), i.product_id, i.sku, i.name,
		i.on_hand, i.reserved, i.reorder_point, i.unit_cost, i.updated_at
		FROM inventory_items i LEFT JOIN stores st ON st.id=i.store_id AND st.tenant_id=i.tenant_id
		WHERE `+cond+` ORDER BY (i.on_hand - i.reserved) ASC, i.name ASC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []InventoryItem{}
	for rows.Next() {
		var it InventoryItem
		if err := rows.Scan(&it.ID, &it.StoreID, &it.StoreName, &it.ProductID, &it.SKU, &it.Name, &it.OnHand,
			&it.Reserved, &it.ReorderPoint, &it.UnitCost, &it.UpdatedAt); err != nil {
			return nil, 0, err
		}
		it.Available = it.OnHand - it.Reserved
		it.LowStock = it.Available <= it.ReorderPoint
		out = append(out, it)
	}
	return out, total, rows.Err()
}

type AdjustInput struct {
	Type      string  `json:"type"`
	Qty       int     `json:"qty"`
	UnitCost  float64 `json:"unit_cost"`
	Reference string  `json:"reference"`
	Note      string  `json:"note"`
}

func (s *Service) AdjustInventory(ctx context.Context, tenantID, itemID string, in AdjustInput) (*InventoryItem, error) {
	if in.Qty == 0 {
		return nil, apperr.InvalidField("qty", "qty must not be zero")
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var onHand, reserved int
		var sku string
		if err := tx.QueryRowContext(ctx, `SELECT on_hand, reserved, sku FROM inventory_items WHERE tenant_id=? AND id=? FOR UPDATE`,
			tenantID, itemID).Scan(&onHand, &reserved, &sku); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return apperr.NotFound("inventory item")
			}
			return err
		}
		newOnHand, newReserved := onHand, reserved
		movementType := ""
		switch in.Type {
		case "in":
			if in.Qty < 0 {
				return apperr.InvalidField("qty", "incoming qty must be positive")
			}
			newOnHand += in.Qty
			movementType = "in"
		case "out":
			if in.Qty < 0 {
				return apperr.InvalidField("qty", "outgoing qty must be positive")
			}
			if onHand-in.Qty < 0 {
				return apperr.New(409, "insufficient_stock", "Stock cannot go negative")
			}
			newOnHand -= in.Qty
			movementType = "out"
		case "adjustment":
			newOnHand += in.Qty
			if newOnHand < 0 {
				return apperr.New(409, "insufficient_stock", "Stock cannot go negative")
			}
			movementType = "adjustment"
		case "reserve":
			if in.Qty < 0 || reserved+in.Qty > onHand {
				return apperr.New(409, "invalid_reservation", "Cannot reserve more than available stock")
			}
			newReserved += in.Qty
			movementType = "reserve"
		case "release":
			if in.Qty < 0 || reserved-in.Qty < 0 {
				return apperr.New(409, "invalid_release", "Cannot release more than reserved stock")
			}
			newReserved -= in.Qty
			movementType = "release"
		default:
			return apperr.InvalidField("type", "type must be in, out, adjustment, reserve or release")
		}
		cost := in.UnitCost
		if cost < 0 {
			return apperr.InvalidField("unit_cost", "unit cost must be non-negative")
		}
		if cost > 0 {
			_, _ = tx.ExecContext(ctx, `UPDATE inventory_items SET unit_cost=? WHERE id=?`, cost, itemID)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inventory_items SET on_hand=?, reserved=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`,
			newOnHand, newReserved, itemID); err != nil {
			return err
		}
		delta := in.Qty
		if delta < 0 {
			delta = -delta
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO inventory_movements
			(id, tenant_id, item_id, type, qty, unit_cost, reference, note, occurred_at, created_at)
			VALUES (?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
			ids.New(), tenantID, itemID, movementType, delta, cost, in.Reference, in.Note)
		_ = sku
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetInventoryItem(ctx, tenantID, itemID)
}

func (s *Service) Movements(ctx context.Context, tenantID, itemID string, limit, offset int) ([]Movement, int, error) {
	where := "m.tenant_id=?"
	args := []any{tenantID}
	if itemID != "" {
		where += " AND m.item_id=?"
		args = append(args, itemID)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM inventory_movements m WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT m.id, m.item_id, i.sku, m.type, m.qty, m.unit_cost,
		COALESCE(m.reference,''), COALESCE(m.note,''), m.occurred_at
		FROM inventory_movements m LEFT JOIN inventory_items i ON i.id=m.item_id
		WHERE `+where+` ORDER BY m.occurred_at DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Movement{}
	for rows.Next() {
		var m Movement
		if err := rows.Scan(&m.ID, &m.ItemID, &m.SKU, &m.Type, &m.Qty, &m.UnitCost, &m.Reference, &m.Note, &m.OccurredAt); err != nil {
			return nil, 0, err
		}
		out = append(out, m)
	}
	return out, total, rows.Err()
}

// --------------------------------------------------------------- expenses --

type ExpenseInput struct {
	StoreID     string  `json:"store_id,omitempty"`
	Category    string  `json:"category"`
	Description string  `json:"description"`
	Amount      float64 `json:"amount"`
	Currency    string  `json:"currency"`
	IncurredOn  string  `json:"incurred_on"`
}

func (s *Service) CreateExpense(ctx context.Context, tenantID string, in ExpenseInput) (*Expense, error) {
	in.Category = strings.TrimSpace(in.Category)
	if in.Category == "" {
		return nil, apperr.InvalidField("category", "category is required")
	}
	if in.Amount <= 0 {
		return nil, apperr.InvalidField("amount", "amount must be positive")
	}
	if in.Currency == "" {
		in.Currency = "IDR"
	}
	date := time.Now().UTC().Format("2006-01-02")
	if in.IncurredOn != "" {
		if _, err := time.Parse("2006-01-02", in.IncurredOn); err != nil {
			return nil, apperr.InvalidField("incurred_on", "must be YYYY-MM-DD")
		}
		date = in.IncurredOn
	}
	if in.StoreID != "" {
		if _, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID); err != nil {
			return nil, err
		}
	}
	id := ids.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO expenses (id, tenant_id, store_id, category, description, amount, currency, incurred_on, created_at)
		VALUES (?,?,NULLIF(?,''),?,NULLIF(?,''),?,?,?,UTC_TIMESTAMP(3))`,
		id, tenantID, in.StoreID, in.Category, in.Description, in.Amount, in.Currency, date)
	if err != nil {
		return nil, err
	}
	return &Expense{ID: id, StoreID: nilIfEmpty(in.StoreID), Category: in.Category, Description: in.Description,
		Amount: in.Amount, Currency: in.Currency, IncurredOn: date, CreatedAt: time.Now().UTC()}, nil
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *Service) ListExpenses(ctx context.Context, tenantID string, from, to time.Time, limit, offset int) ([]Expense, int, error) {
	where := "tenant_id=?"
	args := []any{tenantID}
	if !from.IsZero() {
		where += " AND incurred_on >= ?"
		args = append(args, from.Format("2006-01-02"))
	}
	if !to.IsZero() {
		where += " AND incurred_on <= ?"
		args = append(args, to.Format("2006-01-02"))
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM expenses WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT id, store_id, category, COALESCE(description,''), amount, currency,
		DATE_FORMAT(incurred_on,'%Y-%m-%d'), created_at FROM expenses WHERE `+where+` ORDER BY incurred_on DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Expense{}
	for rows.Next() {
		var e Expense
		var storeID sql.NullString
		if err := rows.Scan(&e.ID, &storeID, &e.Category, &e.Description, &e.Amount, &e.Currency, &e.IncurredOn, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		if storeID.Valid {
			e.StoreID = &storeID.String
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

func (s *Service) DeleteExpense(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM expenses WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("expense")
	}
	return nil
}

// ---------------------------------------------------------- POS integrations --

type POSInput struct {
	StoreID  string          `json:"store_id,omitempty"`
	Provider string          `json:"provider"`
	Name     string          `json:"name"`
	BaseURL  string          `json:"base_url,omitempty"`
	APIKey   string          `json:"api_key,omitempty"`
	Config   json.RawMessage `json:"config,omitempty"`
}

func (s *Service) CreatePOS(ctx context.Context, tenantID string, in POSInput) (*POSIntegration, error) {
	in.Provider = strings.ToLower(strings.TrimSpace(in.Provider))
	in.Name = strings.TrimSpace(in.Name)
	if in.Provider == "" || in.Name == "" {
		return nil, apperr.InvalidField("provider", "provider and name are required")
	}
	if in.StoreID != "" {
		if _, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID); err != nil {
			return nil, err
		}
	}
	var encKey any
	if in.APIKey != "" {
		if s.cipher == nil {
			return nil, apperr.New(500, "encryption_unavailable", "Credential encryption is not configured")
		}
		enc, err := s.cipher.Encrypt([]byte(in.APIKey))
		if err != nil {
			return nil, err
		}
		encKey = enc
	}
	var cfg any
	if len(in.Config) > 0 {
		cfg = string(in.Config)
	}
	id := ids.New()
	_, err := s.db.ExecContext(ctx, `INSERT INTO pos_integrations
		(id, tenant_id, store_id, provider, name, base_url, api_key_encrypted, status, config, created_at, updated_at)
		VALUES (?,?,NULLIF(?,''),?,?,NULLIF(?,''),?,'disconnected',?,?,?)`,
		id, tenantID, in.StoreID, in.Provider, in.Name, in.BaseURL, encKey, cfg, time.Now().UTC(), time.Now().UTC())
	if err != nil {
		return nil, err
	}
	return s.GetPOS(ctx, tenantID, id)
}

func (s *Service) GetPOS(ctx context.Context, tenantID, id string) (*POSIntegration, error) {
	var p POSIntegration
	var storeID sql.NullString
	var baseURL, lastErr sql.NullString
	var hasKey int
	var cfg []byte
	var lastSync sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, store_id, provider, name, base_url, status,
		IF(api_key_encrypted IS NULL, 0, 1), config, last_sync_at, last_error, created_at
		FROM pos_integrations WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&p.ID, &storeID, &p.Provider, &p.Name, &baseURL, &p.Status, &hasKey, &cfg, &lastSync, &lastErr, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("POS integration")
	}
	if err != nil {
		return nil, err
	}
	if storeID.Valid {
		p.StoreID = &storeID.String
	}
	p.BaseURL = baseURL.String
	p.HasAPIKey = hasKey == 1
	p.LastError = lastErr.String
	if len(cfg) > 0 {
		var v any
		if json.Unmarshal(cfg, &v) == nil {
			p.Config = v
		}
	}
	if lastSync.Valid {
		t := lastSync.Time
		p.LastSyncAt = &t
	}
	return &p, nil
}

func (s *Service) ListPOS(ctx context.Context, tenantID string) ([]POSIntegration, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM pos_integrations WHERE tenant_id=? ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	var idsList []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			idsList = append(idsList, id)
		}
	}
	_ = rows.Close()
	out := make([]POSIntegration, 0, len(idsList))
	for _, id := range idsList {
		p, err := s.GetPOS(ctx, tenantID, id)
		if err == nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (s *Service) DeletePOS(ctx context.Context, tenantID, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM pos_integrations WHERE tenant_id=? AND id=?`, tenantID, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return apperr.NotFound("POS integration")
	}
	return nil
}

// UpdatePOS updates an integration; the API key is replaced only when supplied.
func (s *Service) UpdatePOS(ctx context.Context, tenantID, id string, in POSInput) (*POSIntegration, error) {
	cur, err := s.GetPOS(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if in.Name == "" {
		in.Name = cur.Name
	}
	if in.Provider == "" {
		in.Provider = cur.Provider
	}
	if in.BaseURL == "" {
		in.BaseURL = cur.BaseURL
	}
	if in.StoreID == "" && cur.StoreID != nil {
		in.StoreID = *cur.StoreID
	}
	if in.StoreID != "" {
		if _, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID); err != nil {
			return nil, err
		}
	}
	var cfg any
	if len(in.Config) > 0 {
		cfg = string(in.Config)
	}
	sets := []string{"name=?", "provider=?", "base_url=NULLIF(?,'')", "store_id=NULLIF(?,'')", "config=COALESCE(?, config)", "updated_at=UTC_TIMESTAMP(3)"}
	args := []any{in.Name, in.Provider, in.BaseURL, in.StoreID, cfg}
	if in.APIKey != "" {
		if s.cipher == nil {
			return nil, apperr.New(500, "encryption_unavailable", "Credential encryption is not configured")
		}
		enc, err := s.cipher.Encrypt([]byte(in.APIKey))
		if err != nil {
			return nil, err
		}
		sets = append(sets, "api_key_encrypted=?", "status='disconnected'")
		args = append(args, enc)
	}
	args = append(args, tenantID, id)
	if _, err := s.db.ExecContext(ctx, `UPDATE pos_integrations SET `+strings.Join(sets, ", ")+` WHERE tenant_id=? AND id=?`, args...); err != nil { // #nosec G202 -- sets are "col = ?" fragments; values are bound
		return nil, err
	}
	return s.GetPOS(ctx, tenantID, id)
}

// --------------------------------------------------------------------- P&L --

func (s *Service) ProfitAndLoss(ctx context.Context, tenantID string, from, to time.Time) (*PnL, error) {
	if from.IsZero() {
		from = time.Now().UTC().AddDate(0, 0, -30)
	}
	if to.IsZero() {
		to = time.Now().UTC()
	}
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	toEnd := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
	out := &PnL{From: from.Format("2006-01-02"), To: to.Format("2006-01-02")}
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(net),0), COALESCE(SUM(cogs),0), COALESCE(SUM(fees),0)
		FROM sales WHERE tenant_id=? AND sold_at>=? AND sold_at<?`, tenantID, from, toEnd).
		Scan(&out.Revenue, &out.COGS, &out.Fees)
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount),0) FROM expenses WHERE tenant_id=?
		AND incurred_on>=? AND incurred_on<?`, tenantID, from.Format("2006-01-02"), toEnd.Format("2006-01-02")).Scan(&out.Expenses)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders WHERE tenant_id=? AND ordered_at>=? AND ordered_at<?`,
		tenantID, from, toEnd).Scan(&out.Orders)
	out.GrossProfit = round2(out.Revenue - out.COGS)
	out.NetProfit = round2(out.GrossProfit - out.Fees - out.Expenses)
	if out.Revenue > 0 {
		out.MarginPct = round2(out.NetProfit / out.Revenue * 100)
	}
	series := map[string]*PnLPoint{}
	rows, err := s.db.QueryContext(ctx, `SELECT DATE_FORMAT(sold_at,'%Y-%m-%d'), SUM(net), SUM(cogs) FROM sales
		WHERE tenant_id=? AND sold_at>=? AND sold_at<? GROUP BY DATE_FORMAT(sold_at,'%Y-%m-%d')`, tenantID, from, toEnd)
	if err == nil {
		for rows.Next() {
			var d string
			var rev, cogs float64
			if rows.Scan(&d, &rev, &cogs) == nil {
				series[d] = &PnLPoint{Date: d, Revenue: rev, COGS: cogs}
			}
		}
		_ = rows.Close()
	}
	erows, err := s.db.QueryContext(ctx, `SELECT DATE_FORMAT(incurred_on,'%Y-%m-%d'), SUM(amount) FROM expenses
		WHERE tenant_id=? AND incurred_on>=? AND incurred_on<? GROUP BY DATE_FORMAT(incurred_on,'%Y-%m-%d')`,
		tenantID, from.Format("2006-01-02"), toEnd.Format("2006-01-02"))
	if err == nil {
		for erows.Next() {
			var d string
			var amt float64
			if erows.Scan(&d, &amt) == nil {
				if pt, ok := series[d]; ok {
					pt.Expenses = amt
				} else {
					series[d] = &PnLPoint{Date: d, Expenses: amt}
				}
			}
		}
		_ = erows.Close()
	}
	for _, pt := range series {
		pt.Profit = round2(pt.Revenue - pt.COGS - pt.Expenses)
		pt.Revenue = round2(pt.Revenue)
		pt.COGS = round2(pt.COGS)
	}
	for i := 0; i < int(toEnd.Sub(from).Hours()/24); i++ {
		d := from.AddDate(0, 0, i).Format("2006-01-02")
		if _, ok := series[d]; !ok {
			series[d] = &PnLPoint{Date: d}
		}
	}
	for _, pt := range series {
		out.Series = append(out.Series, *pt)
	}
	sortSeries(out.Series)
	crows, err := s.db.QueryContext(ctx, `SELECT category, SUM(amount) FROM expenses WHERE tenant_id=?
		AND incurred_on>=? AND incurred_on<? GROUP BY category ORDER BY 2 DESC`, tenantID, from.Format("2006-01-02"), toEnd.Format("2006-01-02"))
	if err == nil {
		for crows.Next() {
			var b Bucket
			if crows.Scan(&b.Key, &b.Total) == nil {
				out.ByExpense = append(out.ByExpense, b)
			}
		}
		_ = crows.Close()
	}
	return out, nil
}

func sortSeries(s []PnLPoint) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].Date < s[j-1].Date; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

var _ = fmt.Sprintf
