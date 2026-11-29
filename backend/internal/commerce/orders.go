package commerce

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"universalscraper/internal/apperr"
	"universalscraper/internal/ids"
	"universalscraper/internal/security"
)

type Service struct {
	db     *sql.DB
	cipher *security.Cipher
}

func NewService(db *sql.DB, cipher *security.Cipher) *Service {
	return &Service{db: db, cipher: cipher}
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func (s *Service) storeCurrency(ctx context.Context, q queryRower, tenantID, storeID string) (string, error) {
	var currency string
	err := q.QueryRowContext(ctx, `SELECT currency FROM stores WHERE tenant_id=? AND id=?`, tenantID, storeID).Scan(&currency)
	if errors.Is(err, sql.ErrNoRows) {
		return "", apperr.InvalidField("store_id", "store not found")
	}
	return currency, err
}

type queryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (s *Service) tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// ------------------------------------------------------------------ orders --

type OrderItemInput struct {
	ProductID string  `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	Discount  float64 `json:"discount"`
}

type OrderInput struct {
	StoreID      string           `json:"store_id"`
	OrderNo      string           `json:"order_no"`
	Channel      string           `json:"channel"`
	Status       string           `json:"status"`
	CustomerName string           `json:"customer_name"`
	Currency     string           `json:"currency"`
	Discount     float64          `json:"discount"`
	ShippingCost float64          `json:"shipping_cost"`
	Tax          float64          `json:"tax"`
	OrderedAt    *time.Time       `json:"ordered_at"`
	Items        []OrderItemInput `json:"items"`
}

var orderStatuses = map[string]bool{"pending": true, "paid": true, "processing": true, "shipped": true, "completed": true, "canceled": true, "refunded": true}
var stockAffecting = map[string]bool{"paid": true, "processing": true, "shipped": true, "completed": true}

func (s *Service) CreateOrder(ctx context.Context, tenantID string, in OrderInput) (*Order, error) {
	in.OrderNo = strings.TrimSpace(in.OrderNo)
	in.StoreID = strings.TrimSpace(in.StoreID)
	if in.OrderNo == "" || len(in.OrderNo) > 120 {
		return nil, apperr.InvalidField("order_no", "order number is required (max 120 chars)")
	}
	if in.Status == "" {
		in.Status = "pending"
	}
	if !orderStatuses[in.Status] {
		return nil, apperr.InvalidField("status", "invalid order status")
	}
	if len(in.Items) == 0 {
		return nil, apperr.InvalidField("items", "at least one item is required")
	}
	if in.Channel == "" {
		in.Channel = "direct"
	}
	if in.Discount < 0 || in.ShippingCost < 0 || in.Tax < 0 {
		return nil, apperr.InvalidField("totals", "discount, shipping and tax must be non-negative")
	}
	now := time.Now().UTC()
	orderedAt := now
	if in.OrderedAt != nil && !in.OrderedAt.IsZero() {
		orderedAt = in.OrderedAt.UTC()
	}
	var subtotal, itemDiscounts, cogs float64
	for i := range in.Items {
		it := &in.Items[i]
		if it.Qty <= 0 || it.Qty > 100000 {
			return nil, apperr.InvalidField("items", "item quantity must be between 1 and 100000")
		}
		if it.UnitPrice < 0 || it.Discount < 0 {
			return nil, apperr.InvalidField("items", "item price and discount must be non-negative")
		}
		if strings.TrimSpace(it.Title) == "" {
			return nil, apperr.InvalidField("items", "every item needs a title")
		}
		line := round2(float64(it.Qty) * it.UnitPrice)
		if it.Discount > line {
			return nil, apperr.InvalidField("items", "item discount cannot exceed the line total")
		}
		subtotal += line
		itemDiscounts += it.Discount
		if cost, err := s.unitCost(ctx, tenantID, in.StoreID, it.SKU); err == nil {
			cogs += float64(it.Qty) * cost
		}
	}
	subtotal = round2(subtotal)
	cogs = round2(cogs)
	total := round2(subtotal - itemDiscounts - in.Discount + in.ShippingCost + in.Tax)
	if total < 0 {
		return nil, apperr.InvalidField("discount", "discount exceeds the order total")
	}
	currency := in.Currency
	if currency == "" {
		cur, err := s.storeCurrency(ctx, s.db, tenantID, in.StoreID)
		if err != nil {
			return nil, err
		}
		currency = cur
	}
	id := ids.New()
	var paidAt any
	if stockAffecting[in.Status] {
		paidAt = orderedAt
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO orders
			(id, tenant_id, store_id, order_no, channel, status, customer_name, currency, subtotal, discount,
			 shipping_cost, tax, total, cogs, ordered_at, paid_at, created_at, updated_at)
			VALUES (?,?,?,?,?,?,NULLIF(?,''),?,?,?,?,?,?,?,?,?,?,?)`,
			id, tenantID, in.StoreID, in.OrderNo, in.Channel, in.Status, in.CustomerName, currency,
			subtotal, round2(itemDiscounts+in.Discount), in.ShippingCost, in.Tax, total, cogs, orderedAt, paidAt, now, now); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				return apperr.New(http.StatusConflict, "order_exists", "An order with this number already exists for the store")
			}
			return err
		}
		for _, it := range in.Items {
			lineTotal := round2(float64(it.Qty)*it.UnitPrice - it.Discount)
			var lineCOGS float64
			if cost, err := s.unitCost(ctx, tenantID, in.StoreID, it.SKU); err == nil {
				lineCOGS = round2(float64(it.Qty) * cost)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO order_items (id, tenant_id, order_id, product_id, sku, title, qty, unit_price, discount, total, cogs)
				VALUES (?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?,?)`,
				ids.New(), tenantID, id, it.ProductID, it.SKU, it.Title, it.Qty, it.UnitPrice, it.Discount, lineTotal, lineCOGS); err != nil {
				return err
			}
			if stockAffecting[in.Status] && it.SKU != "" {
				if err := s.inventoryMovement(ctx, tx, tenantID, in.StoreID, it.SKU, it.Title, -it.Qty, 0, "order:"+in.OrderNo, "order created"); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, tenantID, id)
}

func (s *Service) unitCost(ctx context.Context, tenantID, storeID, sku string) (float64, error) {
	if sku == "" {
		return 0, errors.New("no sku")
	}
	var cost float64
	err := s.db.QueryRowContext(ctx, `SELECT unit_cost FROM inventory_items WHERE tenant_id=? AND store_id=? AND sku=?`, tenantID, storeID, sku).Scan(&cost)
	return cost, err
}

// inventoryMovement applies a signed quantity delta to a tracked inventory item.
// Items without inventory tracking are ignored so marketplace orders still work.
func (s *Service) inventoryMovement(ctx context.Context, tx *sql.Tx, tenantID, storeID, sku, name string, delta int, unitCost float64, ref, note string) error {
	if sku == "" {
		return nil
	}
	var id string
	var onHand int
	err := tx.QueryRowContext(ctx, `SELECT id, on_hand FROM inventory_items WHERE tenant_id=? AND store_id=? AND sku=? FOR UPDATE`, tenantID, storeID, sku).
		Scan(&id, &onHand)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // untracked SKU
	}
	if err != nil {
		return err
	}
	newQty := onHand + delta
	if newQty < 0 {
		return apperr.WithDetails(apperr.New(409, "insufficient_stock", "Insufficient stock for SKU "+sku),
			map[string]any{"sku": sku, "on_hand": onHand, "requested": -delta})
	}
	if _, err := tx.ExecContext(ctx, `UPDATE inventory_items SET on_hand=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`, newQty, id); err != nil {
		return err
	}
	typ := "out"
	if delta >= 0 {
		typ = "in"
	}
	qty := delta
	if qty < 0 {
		qty = -qty
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO inventory_movements (id, tenant_id, item_id, type, qty, unit_cost, reference, note, occurred_at, created_at)
		VALUES (?,?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, id, typ, qty, unitCost, ref, note); err != nil {
		return err
	}
	if unitCost > 0 && delta > 0 {
		// Moving average cost on stock receipts.
		if _, err := tx.ExecContext(ctx, `UPDATE inventory_items SET unit_cost = ROUND(((on_hand - ?) * unit_cost + ? * ?) / NULLIF(on_hand,0), 2)
			WHERE id=? AND on_hand > 0`, delta, delta, unitCost, id); err != nil {
			return err
		}
	}
	_ = name
	return nil
}

func (s *Service) GetOrder(ctx context.Context, tenantID, id string) (*Order, error) {
	var o Order
	var customer, carrier, trackingNo, trackingURL sql.NullString
	var paid, shipped, delivered sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT o.id, o.store_id, COALESCE(st.name,''), o.order_no, o.channel, o.status,
		COALESCE(o.customer_name,''), COALESCE(o.carrier,''), COALESCE(o.tracking_number,''), COALESCE(o.tracking_url,''),
		o.currency, o.subtotal, o.discount, o.shipping_cost, o.tax, o.total, o.cogs,
		o.ordered_at, o.paid_at, o.shipped_at, o.delivered_at, o.created_at
		FROM orders o LEFT JOIN stores st ON st.id=o.store_id AND st.tenant_id=o.tenant_id
		WHERE o.tenant_id=? AND o.id=?`, tenantID, id).
		Scan(&o.ID, &o.StoreID, &o.StoreName, &o.OrderNo, &o.Channel, &o.Status, &customer, &carrier, &trackingNo, &trackingURL,
			&o.Currency, &o.Subtotal, &o.Discount, &o.ShippingCost, &o.Tax, &o.Total, &o.COGS, &o.OrderedAt, &paid, &shipped, &delivered, &o.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("order")
	}
	if err != nil {
		return nil, err
	}
	o.CustomerName = customer.String
	o.Carrier = carrier.String
	o.TrackingNo = trackingNo.String
	o.TrackingURL = trackingURL.String
	if paid.Valid {
		t := paid.Time
		o.PaidAt = &t
	}
	if shipped.Valid {
		t := shipped.Time
		o.ShippedAt = &t
	}
	if delivered.Valid {
		t := delivered.Time
		o.DeliveredAt = &t
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, COALESCE(sku,''), title, qty, unit_price, discount, total, cogs
		FROM order_items WHERE tenant_id=? AND order_id=? ORDER BY id`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it OrderItem
		var pid sql.NullString
		if err := rows.Scan(&it.ID, &pid, &it.SKU, &it.Title, &it.Qty, &it.UnitPrice, &it.Discount, &it.Total, &it.COGS); err != nil {
			return nil, err
		}
		if pid.Valid {
			it.ProductID = &pid.String
		}
		o.Items = append(o.Items, it)
	}
	return &o, rows.Err()
}

func (s *Service) ListOrders(ctx context.Context, tenantID, storeID, status, query string, from, to time.Time, limit, offset int) ([]Order, int, error) {
	where := []string{"o.tenant_id=?"}
	args := []any{tenantID}
	if storeID != "" {
		where = append(where, "o.store_id=?")
		args = append(args, storeID)
	}
	if status != "" {
		where = append(where, "o.status=?")
		args = append(args, status)
	}
	if query != "" {
		where = append(where, "(o.order_no LIKE ? OR o.customer_name LIKE ?)")
		like := "%" + query + "%"
		args = append(args, like, like)
	}
	if !from.IsZero() {
		where = append(where, "o.ordered_at >= ?")
		args = append(args, from)
	}
	if !to.IsZero() {
		where = append(where, "o.ordered_at < ?")
		args = append(args, to.AddDate(0, 0, 1))
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orders o WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, `SELECT o.id, o.store_id, COALESCE(st.name,''), o.order_no, o.channel, o.status,
		COALESCE(o.customer_name,''), o.currency, o.subtotal, o.discount, o.shipping_cost, o.tax, o.total, o.cogs,
		o.ordered_at, o.paid_at, o.created_at
		FROM orders o LEFT JOIN stores st ON st.id=o.store_id AND st.tenant_id=o.tenant_id
		WHERE `+cond+` ORDER BY o.ordered_at DESC LIMIT ? OFFSET ?`, args...) // #nosec G202 -- cond is built from fixed fragments; values are bound
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		var o Order
		var customer sql.NullString
		var paid sql.NullTime
		if err := rows.Scan(&o.ID, &o.StoreID, &o.StoreName, &o.OrderNo, &o.Channel, &o.Status, &customer, &o.Currency,
			&o.Subtotal, &o.Discount, &o.ShippingCost, &o.Tax, &o.Total, &o.COGS, &o.OrderedAt, &paid, &o.CreatedAt); err != nil {
			return nil, 0, err
		}
		o.CustomerName = customer.String
		if paid.Valid {
			t := paid.Time
			o.PaidAt = &t
		}
		out = append(out, o)
	}
	return out, total, rows.Err()
}

func (s *Service) UpdateOrderStatus(ctx context.Context, tenantID, id, status string) (*Order, error) {
	if !orderStatuses[status] {
		return nil, apperr.InvalidField("status", "invalid order status")
	}
	err := s.tx(ctx, func(tx *sql.Tx) error {
		var cur string
		var storeID, orderNo string
		if err := tx.QueryRowContext(ctx, `SELECT status, store_id, order_no FROM orders WHERE tenant_id=? AND id=? FOR UPDATE`, tenantID, id).
			Scan(&cur, &storeID, &orderNo); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return apperr.NotFound("order")
			}
			return err
		}
		if cur == status {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT COALESCE(sku,''), title, qty FROM order_items WHERE tenant_id=? AND order_id=?`, tenantID, id)
		if err != nil {
			return err
		}
		type line struct {
			sku, title string
			qty        int
		}
		var lines []line
		for rows.Next() {
			var l line
			if err := rows.Scan(&l.sku, &l.title, &l.qty); err != nil {
				_ = rows.Close()
				return err
			}
			lines = append(lines, l)
		}
		_ = rows.Close()
		delta := 0
		if stockAffecting[status] && !stockAffecting[cur] {
			delta = -1
		} else if !stockAffecting[status] && stockAffecting[cur] {
			delta = 1
		}
		if delta != 0 {
			for _, l := range lines {
				if err := s.inventoryMovement(ctx, tx, tenantID, storeID, l.sku, l.title, delta*l.qty, 0, "order:"+orderNo, "status "+cur+" -> "+status); err != nil {
					return err
				}
			}
		}
		paidAt := "paid_at"
		var paidValue any
		if stockAffecting[status] {
			paidValue = time.Now().UTC()
		}
		query := `UPDATE orders SET status=?, updated_at=UTC_TIMESTAMP(3)`
		args := []any{status}
		if paidValue != nil {
			query += `, ` + paidAt + `=COALESCE(paid_at, ?)`
			args = append(args, paidValue)
		}
		args = append(args, tenantID, id)
		_, err = tx.ExecContext(ctx, query+` WHERE tenant_id=? AND id=?`, args...)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, tenantID, id)
}

// ---------------------------------------------------------------- shipping --

type ShippingInput struct {
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"tracking_number"`
	TrackingURL    string `json:"tracking_url"`
	Status         string `json:"status,omitempty"`
}

// UpdateShipping stores carrier/tracking data and stamps shipped/delivered
// timestamps. Status transitions still go through the inventory-aware path.
func (s *Service) UpdateShipping(ctx context.Context, tenantID, orderID string, in ShippingInput) (*Order, error) {
	in.Carrier = strings.TrimSpace(in.Carrier)
	in.TrackingNumber = strings.TrimSpace(in.TrackingNumber)
	in.TrackingURL = strings.TrimSpace(in.TrackingURL)
	if len(in.Carrier) > 80 || len(in.TrackingNumber) > 190 || len(in.TrackingURL) > 500 {
		return nil, apperr.InvalidField("shipping", "carrier/tracking values are too long")
	}
	if in.TrackingURL != "" {
		u, err := url.Parse(in.TrackingURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, apperr.InvalidField("tracking_url", "must be a valid http(s) URL")
		}
	}
	if in.Status != "" {
		if _, err := s.UpdateOrderStatus(ctx, tenantID, orderID, in.Status); err != nil {
			return nil, err
		}
	}
	var carrier, tracking, trackingURL any
	if in.Carrier != "" {
		carrier = in.Carrier
	}
	if in.TrackingNumber != "" {
		tracking = in.TrackingNumber
	}
	if in.TrackingURL != "" {
		trackingURL = in.TrackingURL
	}
	_, err := s.db.ExecContext(ctx, `UPDATE orders SET
		carrier=COALESCE(?, carrier),
		tracking_number=COALESCE(?, tracking_number),
		tracking_url=COALESCE(?, tracking_url),
		shipped_at=CASE WHEN status IN ('shipped','completed') THEN COALESCE(shipped_at, UTC_TIMESTAMP(3)) ELSE shipped_at END,
		delivered_at=CASE WHEN status='completed' THEN COALESCE(delivered_at, UTC_TIMESTAMP(3)) ELSE delivered_at END,
		updated_at=UTC_TIMESTAMP(3)
		WHERE tenant_id=? AND id=?`, carrier, tracking, trackingURL, tenantID, orderID)
	if err != nil {
		return nil, err
	}
	return s.GetOrder(ctx, tenantID, orderID)
}

// ---------------------------------------------------------------- purchases --

type PurchaseItemInput struct {
	ProductID string  `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitCost  float64 `json:"unit_cost"`
}

type PurchaseInput struct {
	StoreID      string              `json:"store_id,omitempty"`
	PurchaseNo   string              `json:"purchase_no"`
	Supplier     string              `json:"supplier"`
	Currency     string              `json:"currency"`
	ShippingCost float64             `json:"shipping_cost"`
	Tax          float64             `json:"tax"`
	OrderedAt    *time.Time          `json:"ordered_at"`
	Items        []PurchaseItemInput `json:"items"`
}

func (s *Service) CreatePurchase(ctx context.Context, tenantID string, in PurchaseInput) (*Purchase, error) {
	in.PurchaseNo = strings.TrimSpace(in.PurchaseNo)
	if in.PurchaseNo == "" {
		return nil, apperr.InvalidField("purchase_no", "purchase number is required")
	}
	if len(in.Items) == 0 {
		return nil, apperr.InvalidField("items", "at least one item is required")
	}
	if in.Currency == "" {
		in.Currency = "IDR"
	}
	var subtotal float64
	for _, it := range in.Items {
		if it.Qty <= 0 {
			return nil, apperr.InvalidField("items", "quantity must be positive")
		}
		if it.UnitCost < 0 {
			return nil, apperr.InvalidField("items", "unit cost must be non-negative")
		}
		if strings.TrimSpace(it.Title) == "" {
			return nil, apperr.InvalidField("items", "every item needs a title")
		}
		subtotal += float64(it.Qty) * it.UnitCost
	}
	subtotal = round2(subtotal)
	total := round2(subtotal + in.ShippingCost + in.Tax)
	now := time.Now().UTC()
	orderedAt := now
	if in.OrderedAt != nil && !in.OrderedAt.IsZero() {
		orderedAt = in.OrderedAt.UTC()
	}
	id := ids.New()
	err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO purchases
			(id, tenant_id, store_id, purchase_no, supplier, status, currency, subtotal, shipping_cost, tax, total, ordered_at, created_at, updated_at)
			VALUES (?,?,NULLIF(?,''),?,NULLIF(?,''),'ordered',?,?,?,?,?,?,?,?)`,
			id, tenantID, in.StoreID, in.PurchaseNo, in.Supplier, in.Currency, subtotal, in.ShippingCost, in.Tax, total, orderedAt, now, now); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				return apperr.New(http.StatusConflict, "purchase_exists", "A purchase with this number already exists")
			}
			return err
		}
		for _, it := range in.Items {
			if _, err := tx.ExecContext(ctx, `INSERT INTO purchase_items (id, tenant_id, purchase_id, product_id, sku, title, qty, unit_cost, total)
				VALUES (?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?)`,
				ids.New(), tenantID, id, it.ProductID, it.SKU, it.Title, it.Qty, it.UnitCost, round2(float64(it.Qty)*it.UnitCost)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchase(ctx, tenantID, id)
}

func (s *Service) GetPurchase(ctx context.Context, tenantID, id string) (*Purchase, error) {
	var p Purchase
	var storeID, supplier sql.NullString
	var received sql.NullTime
	err := s.db.QueryRowContext(ctx, `SELECT id, store_id, purchase_no, COALESCE(supplier,''), status, currency,
		subtotal, shipping_cost, tax, total, ordered_at, received_at, created_at
		FROM purchases WHERE tenant_id=? AND id=?`, tenantID, id).
		Scan(&p.ID, &storeID, &p.PurchaseNo, &supplier, &p.Status, &p.Currency, &p.Subtotal, &p.ShippingCost,
			&p.Tax, &p.Total, &p.OrderedAt, &received, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.NotFound("purchase")
	}
	if err != nil {
		return nil, err
	}
	if storeID.Valid {
		p.StoreID = &storeID.String
	}
	p.Supplier = supplier.String
	if received.Valid {
		t := received.Time
		p.ReceivedAt = &t
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, product_id, COALESCE(sku,''), title, qty, unit_cost, total
		FROM purchase_items WHERE tenant_id=? AND purchase_id=? ORDER BY id`, tenantID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it PurchaseItem
		var pid sql.NullString
		if err := rows.Scan(&it.ID, &pid, &it.SKU, &it.Title, &it.Qty, &it.UnitCost, &it.Total); err != nil {
			return nil, err
		}
		if pid.Valid {
			it.ProductID = &pid.String
		}
		p.Items = append(p.Items, it)
	}
	return &p, rows.Err()
}

func (s *Service) ListPurchases(ctx context.Context, tenantID string, limit, offset int) ([]Purchase, int, error) {
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM purchases WHERE tenant_id=?`, tenantID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, store_id, purchase_no, COALESCE(supplier,''), status, currency,
		subtotal, shipping_cost, tax, total, ordered_at, received_at, created_at
		FROM purchases WHERE tenant_id=? ORDER BY ordered_at DESC LIMIT ? OFFSET ?`, tenantID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Purchase{}
	for rows.Next() {
		var p Purchase
		var storeID, supplier sql.NullString
		var received sql.NullTime
		if err := rows.Scan(&p.ID, &storeID, &p.PurchaseNo, &supplier, &p.Status, &p.Currency, &p.Subtotal,
			&p.ShippingCost, &p.Tax, &p.Total, &p.OrderedAt, &received, &p.CreatedAt); err != nil {
			return nil, 0, err
		}
		if storeID.Valid {
			p.StoreID = &storeID.String
		}
		p.Supplier = supplier.String
		if received.Valid {
			t := received.Time
			p.ReceivedAt = &t
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

// ReceivePurchase adds purchased stock to inventory.
func (s *Service) ReceivePurchase(ctx context.Context, tenantID, id string) (*Purchase, error) {
	p, err := s.GetPurchase(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if p.Status == "received" {
		return nil, apperr.New(409, "already_received", "This purchase has already been received")
	}
	if p.Status == "canceled" {
		return nil, apperr.New(409, "canceled", "Canceled purchases cannot be received")
	}
	storeID := ""
	if p.StoreID != nil {
		storeID = *p.StoreID
	}
	if storeID == "" {
		return nil, apperr.InvalidField("store_id", "assign a store before receiving stock")
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		for _, it := range p.Items {
			if it.SKU == "" {
				continue
			}
			if err := s.upsertInventory(ctx, tx, tenantID, storeID, it.SKU, it.Title, it.Qty, it.UnitCost, "purchase:"+p.PurchaseNo); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE purchases SET status='received', received_at=UTC_TIMESTAMP(3), updated_at=UTC_TIMESTAMP(3)
			WHERE tenant_id=? AND id=?`, tenantID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchase(ctx, tenantID, id)
}

func (s *Service) upsertInventory(ctx context.Context, tx *sql.Tx, tenantID, storeID, sku, name string, qty int, unitCost float64, ref string) error {
	var itemID string
	var onHand int
	var existingCost float64
	err := tx.QueryRowContext(ctx, `SELECT id, on_hand, unit_cost FROM inventory_items WHERE tenant_id=? AND store_id=? AND sku=? FOR UPDATE`, tenantID, storeID, sku).
		Scan(&itemID, &onHand, &existingCost)
	if errors.Is(err, sql.ErrNoRows) {
		itemID = ids.New()
		_, err = tx.ExecContext(ctx, `INSERT INTO inventory_items (id, tenant_id, store_id, sku, name, on_hand, reserved, reorder_point, unit_cost, updated_at)
			VALUES (?,?,?,?,?,?,0,0,?,UTC_TIMESTAMP(3))`, itemID, tenantID, storeID, sku, name, qty, unitCost)
		if err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else {
		newQty := onHand + qty
		newCost := existingCost
		if unitCost > 0 && newQty > 0 {
			newCost = round2(((float64(onHand) * existingCost) + (float64(qty) * unitCost)) / float64(newQty))
		}
		if _, err := tx.ExecContext(ctx, `UPDATE inventory_items SET on_hand=?, unit_cost=?, name=?, updated_at=UTC_TIMESTAMP(3) WHERE id=?`,
			newQty, newCost, name, itemID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO inventory_movements (id, tenant_id, item_id, type, qty, unit_cost, reference, note, occurred_at, created_at)
		VALUES (?,?,?,'in',?,?,NULLIF(?,''),'purchase received',UTC_TIMESTAMP(3),UTC_TIMESTAMP(3))`,
		ids.New(), tenantID, itemID, qty, unitCost, ref)
	return err
}

func (s *Service) CancelPurchase(ctx context.Context, tenantID, id string) (*Purchase, error) {
	p, err := s.GetPurchase(ctx, tenantID, id)
	if err != nil {
		return nil, err
	}
	if p.Status == "canceled" {
		return p, nil
	}
	storeID := ""
	if p.StoreID != nil {
		storeID = *p.StoreID
	}
	err = s.tx(ctx, func(tx *sql.Tx) error {
		if p.Status == "received" {
			for _, it := range p.Items {
				if it.SKU == "" {
					continue
				}
				if err := s.inventoryMovement(ctx, tx, tenantID, storeID, it.SKU, it.Title, -it.Qty, 0, "purchase:"+p.PurchaseNo, "purchase canceled"); err != nil {
					return err
				}
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE purchases SET status='canceled', updated_at=UTC_TIMESTAMP(3) WHERE tenant_id=? AND id=?`, tenantID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchase(ctx, tenantID, id)
}
