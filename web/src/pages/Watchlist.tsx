import { useNavigate } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtNumber } from "../lib/format";
import type { Watch } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

export function WatchlistPage() {
  const navigate = useNavigate();
  const { push } = useToast();
  const list = useQuery<Watch[]>("/watchlist");
  const items = list.data ?? [];

  const remove = async (watch: Watch) => {
    try {
      await api.del(`/products/${watch.product_id}/watch`);
      push("Removed from watchlist", "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not remove the watch", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Watchlist"
        description="Products re-scraped on a schedule. Price/stock changes create a notification and can auto-sync to WooCommerce."
        actions={<Button variant="secondary" icon="refresh" onClick={list.reload}>Refresh</Button>}
        meta={<Badge tone="neutral">{items.length} watched</Badge>}
      />
      <Card padded={false}>
        <DataTable
          rows={items}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(w) => w.product_id}
          onRowClick={(w) => navigate(`/products/${w.product_id}`)}
          empty={<EmptyState icon="history" title="No watched products" description="Open a product and choose Watch price/stock to monitor changes." />}
          columns={[
            {
              key: "product",
              header: "Product",
              render: (w) => (
                <div className="cell-main">
                  <strong>{w.product_title || w.product_id}</strong>
                  <span>{w.product_url}</span>
                </div>
              ),
            },
            { key: "interval", header: "Every", render: (w) => <Badge tone="neutral">{w.interval_hours}h</Badge> },
            { key: "price", header: "Last price", render: (w) => <span className="mono">{w.last_price != null ? fmtNumber(w.last_price) : "—"}</span> },
            { key: "stock", header: "Last stock", render: (w) => <span>{w.last_stock ?? "—"}</span> },
            { key: "checked", header: "Last checked", render: (w) => <span className="muted small">{w.last_checked_at ? fmtDateTime(w.last_checked_at) : "never"}</span> },
            { key: "notified", header: "Last alert", render: (w) => <span className="muted small">{w.last_notified_at ? fmtDateTime(w.last_notified_at) : "—"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (w) => (
                <div className="row" style={{ gap: 4, justifyContent: "flex-end" }}>
                  <Button size="sm" variant="ghost" onClick={() => navigate(`/products/${w.product_id}`)}>Open</Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(w)} />
                </div>
              ),
            },
          ]}
        />
      </Card>
    </>
  );
}
