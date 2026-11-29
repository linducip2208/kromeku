import { Link, useNavigate } from "react-router-dom";
import { AreaChart, BarList, Donut } from "../components/charts";
import { Badge, Button, Card, DataTable, EmptyState, Kpi, PageHeader, ProgressBar, Skeleton } from "../components/ui";
import { fmtCompact, fmtMoney, qualityTone, statusTone, timeAgo } from "../lib/format";
import type { Job, Overview as OverviewData, Product, UsageSummary } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { useAuth } from "../context/AuthContext";
import { Icon } from "../components/ui";

export function OverviewPage() {
  const { tenant, entitlements } = useAuth();
  const navigate = useNavigate();
  const overview = useQuery<OverviewData>("/analytics/overview");
  const products = useQuery<Product[]>("/products?per_page=5&sort=created_at&order=desc");
  const jobs = useQuery<Job[]>("/extraction-jobs?per_page=5");
  const usage = useQuery<{ usage: UsageSummary; credit_history: unknown[] }>("/usage");

  const data = overview.data;
  const daily = (data?.daily_added ?? []).map((d) => ({ label: d.date.slice(5), value: d.count }));
  const creditUsed = usage.data?.usage.credits_used_period ?? 0;
  const creditBalance = usage.data?.usage.credits_balance ?? 0;
  const creditPercent = creditUsed + creditBalance > 0 ? Math.round((creditUsed / (creditUsed + creditBalance)) * 100) : 0;

  return (
    <>
      <PageHeader
        title={`Good to see you, ${tenant?.name ?? "there"}`}
        description="Live operational snapshot from your catalog, extraction queue and commerce data."
        actions={
          <>
            <Button icon="plus" onClick={() => navigate("/products?new=1")}>
              Add product
            </Button>
            <Button variant="primary" icon="extension" onClick={() => navigate("/extension")}>
              Connect extension
            </Button>
          </>
        }
        meta={
          <>
            <Badge tone={statusTone(entitlements?.status)} dot>
              {entitlements?.plan_name ?? "—"} · {entitlements?.status ?? "loading"}
            </Badge>
            <span className="muted small">
              {data ? `${fmtCompact(data.products)} products · ${fmtCompact(data.extractions_30d)} extractions in 30 days` : "Loading workspace metrics…"}
            </span>
          </>
        }
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Products" value={overview.loading ? <Skeleton width={70} height={24} /> : fmtCompact(data?.products)} icon="products" tone="accent" hint={data ? `${data.products_last_7d} added in the last 7 days` : undefined} />
        <Kpi label="Avg. data quality" value={overview.loading ? <Skeleton width={54} height={24} /> : `${data?.avg_quality ?? 0}`} icon="analytics" tone={qualityTone(data?.avg_quality ?? 0)} hint={data ? `${data.low_quality} products below 50` : undefined} />
        <Kpi label="Extractions (30d)" value={overview.loading ? <Skeleton width={60} height={24} /> : fmtCompact(data?.extractions_30d)} icon="jobs" tone="info" hint={data ? `${data.extraction_succeeded_30d} completed · ${data.extraction_failed_30d} failed` : undefined} />
        <Kpi label="Credits balance" value={usage.loading ? <Skeleton width={60} height={24} /> : fmtCompact(usage.data?.usage.credits_balance)} icon="billing" tone="success" hint={usage.data ? `${creditUsed} used this period` : undefined} />
        <Kpi label="Open jobs" value={overview.loading ? <Skeleton width={40} height={24} /> : fmtCompact(data?.open_jobs)} icon="connectors" tone={data && data.open_jobs > 0 ? "warning" : "neutral"} hint="Queued or running extraction work" />
        <Kpi label="Revenue (30d)" value={overview.loading ? <Skeleton width={80} height={24} /> : fmtMoney(data?.revenue_30d ?? 0, "IDR")} icon="pnl" tone="success" hint={data ? `${data.orders_30d} orders recorded` : undefined} />
      </div>

      <div className="grid grid-side" style={{ marginBottom: 16 }}>
        <Card
          title="Catalog growth"
          subtitle="Products added per day over the last 30 days"
          actions={usage.data && <span className="muted small">{Math.round(creditPercent)}% credits used</span>}
        >
          {overview.loading ? <Skeleton height={200} /> : <AreaChart data={daily} height={210} />}
          {usage.data && (
            <div style={{ marginTop: 14 }}>
              <div className="row-between small muted" style={{ marginBottom: 5 }}>
                <span>Credits used this period</span>
                <span>
                  {fmtCompact(creditUsed)} used · {fmtCompact(creditBalance)} remaining
                </span>
              </div>
              <ProgressBar value={creditPercent} tone={creditPercent > 85 ? "danger" : creditPercent > 65 ? "warning" : "accent"} />
            </div>
          )}
        </Card>

        <Card title="Source mix" subtitle="Where your catalog comes from">
          {overview.loading ? (
            <Skeleton height={160} />
          ) : (data?.by_source?.length ?? 0) > 0 ? (
            <Donut
              segments={data!.by_source.slice(0, 6).map((b) => ({ label: b.label, value: b.count }))}
              center={fmtCompact(data!.products)}
              caption="products"
            />
          ) : (
            <EmptyState icon="sources" title="No sources yet" description="Add a source to attribute extracted products." action={<Button size="sm" onClick={() => navigate("/sources")}>Add source</Button>} />
          )}
        </Card>
      </div>

      <div className="grid grid-2" style={{ marginBottom: 16 }}>
        <Card
          title="Recent products"
          subtitle="Newest entries in the universal catalog"
          actions={<Link className="btn btn-ghost btn-sm" to="/products">View all</Link>}
          padded={false}
        >
          <DataTable
            rows={products.data ?? []}
            loading={products.loading}
            error={products.error?.message}
            rowKey={(p) => p.id}
            onRowClick={(p) => navigate(`/products/${p.id}`)}
            columns={[
              {
                key: "title",
                header: "Product",
                render: (p: Product) => (
                  <div className="product-cell">
                    {p.cover_image ? <img className="thumb" src={p.cover_image} alt="" loading="lazy" /> : <span className="thumb-placeholder"><Icon name="products" size={16} /></span>}
                    <div className="cell-main">
                      <strong>{p.title}</strong>
                      <span>{p.brand || p.connector} · {p.source_name || "direct"}</span>
                    </div>
                  </div>
                ),
              },
              { key: "price", header: "Price", align: "right", className: "num", render: (p) => fmtMoney(p.price, p.currency) },
              { key: "quality", header: "Quality", align: "center", render: (p) => <Badge tone={qualityTone(p.quality_score)}>{p.quality_score}</Badge> },
              { key: "added", header: "Added", align: "right", render: (p) => <span className="muted small">{timeAgo(p.created_at)}</span> },
            ]}
            empty={<EmptyState icon="products" title="Your catalog is empty" description="Ingest a product from the extension or add one manually." action={<Button size="sm" variant="primary" onClick={() => navigate("/products?new=1")}>Add product</Button>} />}
          />
        </Card>

        <Card
          title="Extraction queue"
          subtitle="Latest background jobs"
          actions={<Link className="btn btn-ghost btn-sm" to="/jobs">Open queue</Link>}
          padded={false}
        >
          <div style={{ padding: "6px 0" }}>
            {(jobs.data ?? []).length === 0 && !jobs.loading && (
              <EmptyState icon="jobs" title="No jobs yet" description="Queued URLs and sync work appear here with retry status." />
            )}
            {(jobs.data ?? []).map((job) => (
              <div key={job.id} className="row-between" style={{ padding: "10px 18px", borderBottom: "1px solid #eef1f7" }}>
                <div className="cell-main">
                  <strong className="mono">{job.type}</strong>
                  <span>{timeAgo(job.created_at)} · attempt {job.attempts}/{job.max_attempts}</span>
                </div>
                <Badge tone={statusTone(job.status)} dot>{job.status}</Badge>
              </div>
            ))}
            {jobs.loading && <div style={{ padding: 18 }}><Skeleton height={60} /></div>}
          </div>
        </Card>
      </div>

      <div className="grid grid-3">
        <Card title="Quick actions">
          <div className="stack-sm">
            <Button icon="sources" onClick={() => navigate("/sources")}>Configure a source</Button>
            <Button icon="imports" onClick={() => navigate("/imports")}>Import a product file</Button>
            <Button icon="api" onClick={() => navigate("/api-keys")}>Create an API key</Button>
            <Button icon="users" onClick={() => navigate("/users")}>Invite a teammate</Button>
          </div>
        </Card>
        <Card title="Connector coverage">
          {overview.loading ? <Skeleton height={120} /> : <BarList items={(data?.by_connector ?? []).map((b) => ({ label: b.label, value: b.count }))} />}
          <div style={{ marginTop: 12 }}>
            <Link className="btn btn-ghost btn-sm" to="/connectors">Browse connectors</Link>
          </div>
        </Card>
        <Card title="Commerce health">
          <div className="kv-list">
            <div className="kv"><span>Stores</span><strong>{data?.stores ?? "—"}</strong></div>
            <div className="kv"><span>Orders (30d)</span><strong>{data?.orders_30d ?? "—"}</strong></div>
            <div className="kv"><span>Revenue (30d)</span><strong>{fmtMoney(data?.revenue_30d ?? 0, "IDR")}</strong></div>
            <div className="kv"><span>Low stock items</span><strong><Badge tone={(data?.low_stock_items ?? 0) > 0 ? "warning" : "success"}>{data?.low_stock_items ?? 0}</Badge></strong></div>
          </div>
        </Card>
      </div>
    </>
  );
}
