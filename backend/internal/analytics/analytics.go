// Package analytics exposes tenant dashboards built from real stored data.
package analytics

import (
	"database/sql"
	"math"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"universalscraper/internal/httpx"
	"universalscraper/internal/identity"
)

type Handler struct{ db *sql.DB }

func NewHandler(db *sql.DB) *Handler { return &Handler{db: db} }

func (h *Handler) Routes(r chi.Router) {
	r.Get("/analytics/overview", h.overview)
	r.Get("/analytics/products", h.productAnalytics)
	r.Get("/analytics/prices", h.priceAnalytics)
}

type Overview struct {
	Products          int          `json:"products"`
	Products7d        int          `json:"products_last_7d"`
	ActiveProducts    int          `json:"active_products"`
	AvgQuality        float64      `json:"avg_quality"`
	LowQuality        int          `json:"low_quality"`
	AvgPrice          *float64     `json:"avg_price,omitempty"`
	Sources           int          `json:"sources"`
	Stores            int          `json:"stores"`
	Extractions30d    int          `json:"extractions_30d"`
	ExtractionSuccess int          `json:"extraction_succeeded_30d"`
	ExtractionFailed  int          `json:"extraction_failed_30d"`
	CreditsBalance    int64        `json:"credits_balance"`
	CreditsUsed30d    int64        `json:"credits_used_30d"`
	DailyAdded        []DailyPoint `json:"daily_added"`
	BySource          []Bucket     `json:"by_source"`
	ByConnector       []Bucket     `json:"by_connector"`
	Orders30d         int          `json:"orders_30d"`
	Revenue30d        float64      `json:"revenue_30d"`
	LowStock          int          `json:"low_stock_items"`
	OpenJobs          int          `json:"open_jobs"`
}

type DailyPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type Bucket struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Count int     `json:"count"`
	Value float64 `json:"value,omitempty"`
}

func (h *Handler) overview(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	ctx := r.Context()
	o := Overview{DailyAdded: []DailyPoint{}, BySource: []Bucket{}, ByConnector: []Bucket{}}
	q := func(sqlText string, dst ...any) {
		_ = h.db.QueryRowContext(ctx, sqlText, p.TenantID).Scan(dst...)
	}
	var avgQ, avgP sql.NullFloat64
	_ = h.db.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(AVG(quality_score),0), COALESCE(SUM(quality_score<50),0),
		COALESCE(SUM(created_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 7 DAY)),0), COALESCE(SUM(status='active' AND deleted_at IS NULL),0),
		AVG(price) FROM products WHERE tenant_id=? AND deleted_at IS NULL`, p.TenantID).
		Scan(&o.Products, &avgQ, &o.LowQuality, &o.Products7d, &o.ActiveProducts, &avgP)
	if avgQ.Valid {
		o.AvgQuality = math.Round(avgQ.Float64*10) / 10
	}
	if avgP.Valid {
		o.AvgPrice = &avgP.Float64
	}
	q(`SELECT COUNT(*) FROM sources WHERE tenant_id=?`, &o.Sources)
	q(`SELECT COUNT(*) FROM stores WHERE tenant_id=?`, &o.Stores)
	q(`SELECT COUNT(*), COALESCE(SUM(status='completed'),0), COALESCE(SUM(status='failed'),0)
		FROM extraction_sessions WHERE tenant_id=? AND created_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)`,
		&o.Extractions30d, &o.ExtractionSuccess, &o.ExtractionFailed)
	q(`SELECT COALESCE((SELECT balance FROM credit_accounts WHERE tenant_id=?),0)`, &o.CreditsBalance)
	q(`SELECT COALESCE(SUM(-delta),0) FROM credit_ledger WHERE tenant_id=? AND delta<0
		AND created_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)`, &o.CreditsUsed30d)
	q(`SELECT COUNT(*) FROM orders WHERE tenant_id=? AND ordered_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)`, &o.Orders30d)
	q(`SELECT COALESCE(SUM(net),0) FROM sales WHERE tenant_id=? AND sold_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)`, &o.Revenue30d)
	q(`SELECT COUNT(*) FROM inventory_items WHERE tenant_id=? AND on_hand<=reorder_point`, &o.LowStock)
	q(`SELECT COUNT(*) FROM jobs WHERE tenant_id=? AND status IN ('queued','running')`, &o.OpenJobs)

	rows, err := h.db.QueryContext(ctx, `SELECT DATE(created_at), COUNT(*) FROM products
		WHERE tenant_id=? AND deleted_at IS NULL AND created_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)
		GROUP BY DATE(created_at) ORDER BY 1`, p.TenantID)
	if err == nil {
		for rows.Next() {
			var d time.Time
			var c int
			if rows.Scan(&d, &c) == nil {
				o.DailyAdded = append(o.DailyAdded, DailyPoint{Date: d.Format("2006-01-02"), Count: c})
			}
		}
		_ = rows.Close()
	}
	srows, err := h.db.QueryContext(ctx, `SELECT COALESCE(s.name,'Direct'), COUNT(*), COALESCE(AVG(p.price),0)
		FROM products p LEFT JOIN sources s ON s.id=p.source_id AND s.tenant_id=p.tenant_id
		WHERE p.tenant_id=? AND p.deleted_at IS NULL GROUP BY s.name ORDER BY 2 DESC LIMIT 10`, p.TenantID)
	if err == nil {
		for srows.Next() {
			var b Bucket
			if srows.Scan(&b.Label, &b.Count, &b.Value) == nil {
				b.Key = b.Label
				o.BySource = append(o.BySource, b)
			}
		}
		_ = srows.Close()
	}
	crows, err := h.db.QueryContext(ctx, `SELECT connector_key, COUNT(*), COALESCE(AVG(quality_score),0)
		FROM products WHERE tenant_id=? AND deleted_at IS NULL GROUP BY connector_key ORDER BY 2 DESC`, p.TenantID)
	if err == nil {
		for crows.Next() {
			var b Bucket
			if crows.Scan(&b.Key, &b.Count, &b.Value) == nil {
				b.Label = b.Key
				o.ByConnector = append(o.ByConnector, b)
			}
		}
		_ = crows.Close()
	}
	httpx.OK(w, r, o, nil)
}

func (h *Handler) productAnalytics(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	ctx := r.Context()
	out := map[string]any{}
	section := func(key, query string) {
		rows, err := h.db.QueryContext(ctx, query, p.TenantID)
		if err != nil {
			out[key] = []Bucket{}
			return
		}
		defer rows.Close()
		list := []Bucket{}
		for rows.Next() {
			var b Bucket
			if rows.Scan(&b.Key, &b.Count, &b.Value) == nil {
				b.Label = b.Key
				list = append(list, b)
			}
		}
		out[key] = list
	}
	section("by_category", `SELECT COALESCE(c.name,'Uncategorized'), COUNT(*), COALESCE(AVG(p.price),0)
		FROM products p LEFT JOIN categories c ON c.id=p.category_id AND c.tenant_id=p.tenant_id
		WHERE p.tenant_id=? AND p.deleted_at IS NULL GROUP BY c.name ORDER BY 2 DESC LIMIT 12`)
	section("by_brand", `SELECT COALESCE(b.name,'Unbranded'), COUNT(*), COALESCE(AVG(p.price),0)
		FROM products p LEFT JOIN brands b ON b.id=p.brand_id AND b.tenant_id=p.tenant_id
		WHERE p.tenant_id=? AND p.deleted_at IS NULL GROUP BY b.name ORDER BY 2 DESC LIMIT 12`)
	section("by_stock", `SELECT COALESCE(NULLIF(stock_status,''),'unknown'), COUNT(*), COALESCE(AVG(price),0)
		FROM products WHERE tenant_id=? AND deleted_at IS NULL GROUP BY stock_status ORDER BY 2 DESC`)
	section("by_quality", `SELECT CASE WHEN quality_score>=80 THEN 'excellent (80+)'
		WHEN quality_score>=60 THEN 'good (60-79)' WHEN quality_score>=40 THEN 'fair (40-59)' ELSE 'poor (<40)' END,
		COUNT(*), COALESCE(AVG(price),0) FROM products WHERE tenant_id=? AND deleted_at IS NULL GROUP BY 1 ORDER BY 1`)
	section("price_bands", `SELECT CASE
		WHEN price IS NULL THEN 'unknown'
		WHEN price<50000 THEN 'under 50k' WHEN price<100000 THEN '50k-100k'
		WHEN price<500000 THEN '100k-500k' WHEN price<1000000 THEN '500k-1M'
		WHEN price<5000000 THEN '1M-5M' ELSE '5M+' END,
		COUNT(*), COALESCE(AVG(quality_score),0)
		FROM products WHERE tenant_id=? AND deleted_at IS NULL GROUP BY 1 ORDER BY 1`)
	httpx.OK(w, r, out, nil)
}

func (h *Handler) priceAnalytics(w http.ResponseWriter, r *http.Request) {
	p := identity.Must(r.Context())
	rows, err := h.db.QueryContext(r.Context(), `SELECT ph.created_at, p.title, ph.old_value, ph.new_value
		FROM product_history ph JOIN products p ON p.id=ph.product_id
		WHERE ph.tenant_id=? AND ph.change_type='price' ORDER BY ph.created_at DESC LIMIT 50`, p.TenantID)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var title, oldV, newV string
		if rows.Scan(&at, &title, &oldV, &newV) == nil {
			out = append(out, map[string]any{"changed_at": at, "title": title, "old": oldV, "new": newV})
		}
	}
	var stats struct {
		Tracked    int      `json:"tracked_products"`
		Changes30d int      `json:"price_changes_30d"`
		AvgDrop    *float64 `json:"avg_discount_pct"`
	}
	_ = h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM products WHERE tenant_id=? AND deleted_at IS NULL AND price IS NOT NULL`, p.TenantID).Scan(&stats.Tracked)
	_ = h.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM product_history WHERE tenant_id=? AND change_type='price'
		AND created_at>=DATE_SUB(UTC_TIMESTAMP(3), INTERVAL 30 DAY)`, p.TenantID).Scan(&stats.Changes30d)
	_ = h.db.QueryRowContext(r.Context(), `SELECT AVG(discount_pct) FROM products WHERE tenant_id=? AND deleted_at IS NULL AND discount_pct IS NOT NULL`, p.TenantID).Scan(&stats.AvgDrop)
	httpx.OK(w, r, map[string]any{"recent_changes": out, "summary": stats}, nil)
}
