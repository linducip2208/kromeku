import { useState } from "react";
import { AreaChart, BarList, Donut } from "../components/charts";
import { Badge, Button, Card, DataTable, EmptyState, Kpi, PageHeader, Skeleton } from "../components/ui";
import { fmtCompact, fmtMoney } from "../lib/format";
import type { Overview, PnL } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";

interface AnalyticsProducts {
  by_category: { key: string; label: string; count: number; value: number }[];
  by_brand: { key: string; label: string; count: number; value: number }[];
  by_stock: { key: string; label: string; count: number; value: number }[];
  by_quality: { key: string; label: string; count: number; value: number }[];
  price_bands: { key: string; label: string; count: number; value: number }[];
}

interface PriceAnalytics {
  recent_changes: { changed_at: string; title: string; old: string; new: string }[];
  summary: { tracked_products: number; price_changes_30d: number; avg_discount_pct?: number };
}

export function AnalyticsPage() {
  const overview = useQuery<Overview>("/analytics/overview");
  const products = useQuery<AnalyticsProducts>("/analytics/products");
  const prices = useQuery<PriceAnalytics>("/analytics/prices");
  const data = overview.data;

  return (
    <>
      <PageHeader
        title="Analytics"
        description="Real aggregations from your catalog, extraction activity and commerce data. No synthetic series."
        meta={data && <Badge tone="neutral">{fmtCompact(data.products)} products analyzed</Badge>}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Extraction success" value={data ? `${Math.round((data.extraction_succeeded_30d / Math.max(1, data.extractions_30d)) * 100)}%` : "—"} icon="check" tone="success" hint={`${fmtCompact(data?.extractions_30d)} runs in 30 days`} />
        <Kpi label="Avg. quality" value={data?.avg_quality ?? 0} icon="analytics" tone="info" hint={`${data?.low_quality ?? 0} below threshold`} />
        <Kpi label="Average price" value={fmtMoney(data?.avg_price, "IDR")} icon="billing" tone="accent" />
        <Kpi label="Credits used (30d)" value={fmtCompact(data?.credits_used_30d)} icon="jobs" tone="warning" hint={`${fmtCompact(data?.credits_balance)} remaining`} />
      </div>

      <div className="grid grid-side" style={{ marginBottom: 16 }}>
        <Card title="Catalog growth" subtitle="Daily product additions (30 days)">
          {overview.loading ? <Skeleton height={210} /> : <AreaChart data={(data?.daily_added ?? []).map((d) => ({ label: d.date.slice(5), value: d.count }))} height={220} />}
        </Card>
        <Card title="Stock coverage" subtitle="Products by stock status">
          {products.loading ? <Skeleton height={150} /> : (
            <Donut
              segments={(products.data?.by_stock ?? []).map((b) => ({ label: b.label.replace(/_/g, " "), value: b.count }))}
              center={fmtCompact(data?.products)}
              caption="products"
            />
          )}
        </Card>
      </div>

      <div className="grid grid-2" style={{ marginBottom: 16 }}>
        <Card title="Top categories" subtitle="Product count by category">
          {products.loading ? <Skeleton height={160} /> : <BarList items={(products.data?.by_category ?? []).map((b) => ({ label: b.label, value: b.count }))} />}
        </Card>
        <Card title="Top brands" subtitle="Product count by brand">
          {products.loading ? <Skeleton height={160} /> : <BarList items={(products.data?.by_brand ?? []).map((b) => ({ label: b.label, value: b.count }))} color="#0ea5e9" />}
        </Card>
      </div>

      <div className="grid grid-2">
        <Card title="Price bands" subtitle="Catalog distribution">
          <DataTable
            rows={products.data?.price_bands ?? []}
            loading={products.loading}
            rowKey={(b) => b.key}
            empty={<p className="muted small">No priced products yet.</p>}
            columns={[
              { key: "band", header: "Band", render: (b) => b.label },
              { key: "count", header: "Products", align: "right", render: (b) => b.count },
              { key: "quality", header: "Avg quality", align: "right", render: (b) => b.value.toFixed(1) },
            ]}
          />
        </Card>
        <Card title="Recent price changes" subtitle={`${prices.data?.summary.price_changes_30d ?? 0} changes in 30 days`}>
          {(prices.data?.recent_changes ?? []).length === 0 ? (
            <EmptyState icon="analytics" title="No price changes" description="Re-extracting a product with a different price records history." />
          ) : (
            <DataTable
              rows={prices.data!.recent_changes.slice(0, 10)}
              rowKey={(r) => `${r.changed_at}-${r.title}`}
              columns={[
                { key: "title", header: "Product", render: (r) => <span className="ellipsis" style={{ display: "inline-block", maxWidth: 220 }}>{r.title}</span> },
                { key: "old", header: "Old", align: "right", render: (r) => r.old },
                { key: "new", header: "New", align: "right", render: (r) => r.new },
              ]}
            />
          )}
        </Card>
      </div>
    </>
  );
}

function isoDaysAgo(days: number): string {
  return new Date(Date.now() - days * 86_400_000).toISOString().slice(0, 10);
}

export function ProfitLossPage() {
  const [from, setFrom] = useState(isoDaysAgo(30));
  const [to, setTo] = useState(new Date().toISOString().slice(0, 10));
  const pnl = useQuery<PnL>(`/finance/pnl${buildQuery({ from, to })}`);
  const data = pnl.data;

  return (
    <>
      <PageHeader
        title="Profit & loss"
        description="Revenue net of discounts, cost of goods sold, marketplace fees and operating expenses."
        actions={
          <div className="row">
            <input className="input" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
            <span className="muted small">to</span>
            <input className="input" type="date" value={to} onChange={(e) => setTo(e.target.value)} />
            <Button icon="refresh" onClick={() => pnl.reload()}>Apply</Button>
          </div>
        }
        meta={data && <Badge tone={data.net_profit >= 0 ? "success" : "danger"}>{data.net_profit >= 0 ? "Profitable" : "Loss"} · margin {data.margin_pct}%</Badge>}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Revenue" value={data ? fmtMoney(data.revenue, "IDR") : "—"} icon="pnl" tone="accent" hint={`${data?.orders ?? 0} orders`} />
        <Kpi label="COGS" value={data ? fmtMoney(data.cogs, "IDR") : "—"} icon="inventory" tone="warning" />
        <Kpi label="Gross profit" value={data ? fmtMoney(data.gross_profit, "IDR") : "—"} icon="analytics" tone="info" />
        <Kpi label="Fees + expenses" value={data ? fmtMoney((data.fees ?? 0) + data.expenses, "IDR") : "—"} icon="sales" tone="danger" />
        <Kpi label="Net profit" value={data ? fmtMoney(data.net_profit, "IDR") : "—"} icon="check" tone={data && data.net_profit >= 0 ? "success" : "danger"} />
      </div>

      <div className="grid grid-2" style={{ marginBottom: 16 }}>
        <Card title="Revenue" subtitle={`${from} → ${to}`}>
          {pnl.loading ? <Skeleton height={200} /> : <AreaChart data={(data?.series ?? []).map((s) => ({ label: s.date.slice(5), value: s.revenue }))} valueFormat={(v) => fmtCompact(v)} />}
        </Card>
        <Card title="Profit" subtitle="Revenue − COGS − expenses">
          {pnl.loading ? <Skeleton height={200} /> : <AreaChart data={(data?.series ?? []).map((s) => ({ label: s.date.slice(5), value: s.profit }))} color="#059669" valueFormat={(v) => fmtCompact(v)} />}
        </Card>
      </div>

      <div className="grid grid-side">
        <Card title="Daily breakdown">
          <DataTable
            rows={(data?.series ?? []).slice().reverse().slice(0, 15)}
            loading={pnl.loading}
            rowKey={(s) => s.date}
            empty={<p className="muted small">No activity in this range.</p>}
            columns={[
              { key: "date", header: "Date", render: (s) => s.date },
              { key: "rev", header: "Revenue", align: "right", render: (s) => fmtMoney(s.revenue, "IDR") },
              { key: "cogs", header: "COGS", align: "right", render: (s) => fmtMoney(s.cogs, "IDR") },
              { key: "exp", header: "Expenses", align: "right", render: (s) => fmtMoney(s.expenses, "IDR") },
              { key: "profit", header: "Profit", align: "right", render: (s) => <span style={{ color: s.profit >= 0 ? "var(--success)" : "var(--danger)" }}>{fmtMoney(s.profit, "IDR")}</span> },
            ]}
          />
        </Card>
        <Card title="Expenses by category">
          {pnl.loading ? <Skeleton height={150} /> : <BarList items={(data?.expenses_by_category ?? []).map((e) => ({ label: e.key, value: e.total }))} color="#b45309" valueFormat={(v) => fmtMoney(v, "IDR")} />}
          <p className="muted tiny" style={{ marginTop: 12 }}>
            Add expenses under Sales → Expenses via the API, or record supplier purchases to feed COGS.
          </p>
        </Card>
      </div>
    </>
  );
}
