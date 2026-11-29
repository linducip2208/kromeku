// Package commerce implements multi-store orders, purchases, sales, inventory,
// expenses, POS integrations and profit & loss reporting.
package commerce

import (
	"database/sql"
	"encoding/json"
	"time"
)

type Order struct {
	ID           string      `json:"id"`
	StoreID      string      `json:"store_id"`
	StoreName    string      `json:"store_name,omitempty"`
	OrderNo      string      `json:"order_no"`
	Channel      string      `json:"channel"`
	Status       string      `json:"status"`
	CustomerName string      `json:"customer_name,omitempty"`
	Carrier      string      `json:"carrier,omitempty"`
	TrackingNo   string      `json:"tracking_number,omitempty"`
	TrackingURL  string      `json:"tracking_url,omitempty"`
	Currency     string      `json:"currency"`
	Subtotal     float64     `json:"subtotal"`
	Discount     float64     `json:"discount"`
	ShippingCost float64     `json:"shipping_cost"`
	Tax          float64     `json:"tax"`
	Total        float64     `json:"total"`
	COGS         float64     `json:"cogs"`
	OrderedAt    time.Time   `json:"ordered_at"`
	PaidAt       *time.Time  `json:"paid_at,omitempty"`
	ShippedAt    *time.Time  `json:"shipped_at,omitempty"`
	DeliveredAt  *time.Time  `json:"delivered_at,omitempty"`
	CreatedAt    time.Time   `json:"created_at"`
	Items        []OrderItem `json:"items,omitempty"`
}

type OrderItem struct {
	ID        string  `json:"id"`
	ProductID *string `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	Discount  float64 `json:"discount"`
	Total     float64 `json:"total"`
	COGS      float64 `json:"cogs"`
}

type Purchase struct {
	ID           string         `json:"id"`
	StoreID      *string        `json:"store_id,omitempty"`
	PurchaseNo   string         `json:"purchase_no"`
	Supplier     string         `json:"supplier,omitempty"`
	Status       string         `json:"status"`
	Currency     string         `json:"currency"`
	Subtotal     float64        `json:"subtotal"`
	ShippingCost float64        `json:"shipping_cost"`
	Tax          float64        `json:"tax"`
	Total        float64        `json:"total"`
	OrderedAt    time.Time      `json:"ordered_at"`
	ReceivedAt   *time.Time     `json:"received_at,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	Items        []PurchaseItem `json:"items,omitempty"`
}

type PurchaseItem struct {
	ID        string  `json:"id"`
	ProductID *string `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitCost  float64 `json:"unit_cost"`
	Total     float64 `json:"total"`
}

type Sale struct {
	ID        string     `json:"id"`
	StoreID   string     `json:"store_id"`
	StoreName string     `json:"store_name,omitempty"`
	Channel   string     `json:"channel"`
	Reference string     `json:"reference,omitempty"`
	Currency  string     `json:"currency"`
	Gross     float64    `json:"gross"`
	Discount  float64    `json:"discount"`
	Net       float64    `json:"net"`
	COGS      float64    `json:"cogs"`
	Fees      float64    `json:"fees"`
	SoldAt    time.Time  `json:"sold_at"`
	CreatedAt time.Time  `json:"created_at"`
	Items     []SaleItem `json:"items,omitempty"`
}

type SaleItem struct {
	ProductID *string `json:"product_id,omitempty"`
	SKU       string  `json:"sku,omitempty"`
	Title     string  `json:"title"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	UnitCost  float64 `json:"unit_cost"`
	Total     float64 `json:"total"`
}

type InventoryItem struct {
	ID           string    `json:"id"`
	StoreID      string    `json:"store_id"`
	StoreName    string    `json:"store_name,omitempty"`
	ProductID    *string   `json:"product_id,omitempty"`
	SKU          string    `json:"sku"`
	Name         string    `json:"name"`
	OnHand       int       `json:"on_hand"`
	Reserved     int       `json:"reserved"`
	ReorderPoint int       `json:"reorder_point"`
	UnitCost     float64   `json:"unit_cost"`
	Available    int       `json:"available"`
	LowStock     bool      `json:"low_stock"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Movement struct {
	ID         string    `json:"id"`
	ItemID     string    `json:"item_id"`
	SKU        string    `json:"sku,omitempty"`
	Type       string    `json:"type"`
	Qty        int       `json:"qty"`
	UnitCost   float64   `json:"unit_cost"`
	Reference  string    `json:"reference,omitempty"`
	Note       string    `json:"note,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}

type Expense struct {
	ID          string    `json:"id"`
	StoreID     *string   `json:"store_id,omitempty"`
	Category    string    `json:"category"`
	Description string    `json:"description,omitempty"`
	Amount      float64   `json:"amount"`
	Currency    string    `json:"currency"`
	IncurredOn  string    `json:"incurred_on"`
	CreatedAt   time.Time `json:"created_at"`
}

type POSIntegration struct {
	ID         string     `json:"id"`
	StoreID    *string    `json:"store_id,omitempty"`
	Provider   string     `json:"provider"`
	Name       string     `json:"name"`
	BaseURL    string     `json:"base_url,omitempty"`
	Status     string     `json:"status"`
	HasAPIKey  bool       `json:"has_api_key"`
	Config     any        `json:"config,omitempty"`
	LastSyncAt *time.Time `json:"last_sync_at,omitempty"`
	LastError  string     `json:"last_error,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type PnL struct {
	From        string     `json:"from"`
	To          string     `json:"to"`
	Revenue     float64    `json:"revenue"`
	COGS        float64    `json:"cogs"`
	GrossProfit float64    `json:"gross_profit"`
	Fees        float64    `json:"fees"`
	Expenses    float64    `json:"expenses"`
	NetProfit   float64    `json:"net_profit"`
	MarginPct   float64    `json:"margin_pct"`
	Orders      int        `json:"orders"`
	Series      []PnLPoint `json:"series"`
	ByExpense   []Bucket   `json:"expenses_by_category"`
}

type PnLPoint struct {
	Date     string  `json:"date"`
	Revenue  float64 `json:"revenue"`
	COGS     float64 `json:"cogs"`
	Expenses float64 `json:"expenses"`
	Profit   float64 `json:"profit"`
}

type Bucket struct {
	Key   string  `json:"key"`
	Total float64 `json:"total"`
}

func decodeJSON(raw []byte, dst any) {
	if len(raw) == 0 {
		return
	}
	_ = json.Unmarshal(raw, dst)
}

var _ = sql.ErrNoRows
