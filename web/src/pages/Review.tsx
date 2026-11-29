import { useNavigate } from "react-router-dom";
import { Badge, Button, Card, DataTable, EmptyState, PageHeader } from "../components/ui";
import { fmtDateTime, fmtNumber, qualityTone } from "../lib/format";
import type { ReviewItem } from "../lib/types";
import { useQuery } from "../lib/useQuery";

export function ReviewQueuePage() {
  const navigate = useNavigate();
  const queue = useQuery<{ items: ReviewItem[]; total: number }>("/products/review-queue?limit=100");
  const items = queue.data?.items ?? [];

  return (
    <>
      <PageHeader
        title="Review queue"
        description="Products that cannot be published safely yet: missing title or price, no images, or a low quality score. Fix them before they reach WooCommerce."
        actions={<Button variant="secondary" icon="refresh" onClick={queue.reload}>Refresh</Button>}
        meta={<Badge tone={items.length > 0 ? "warning" : "success"}>{queue.data?.total ?? 0} need review</Badge>}
      />
      <Card padded={false}>
        <DataTable
          rows={items}
          loading={queue.loading}
          error={queue.error?.message}
          rowKey={(item) => item.product.id}
          onRowClick={(item) => navigate(`/products/${item.product.id}`)}
          empty={<EmptyState icon="check" title="Nothing to review" description="Every active product has a title, price, at least one image and a passing quality score." />}
          columns={[
            {
              key: "product",
              header: "Product",
              render: (item) => (
                <div className="cell-main">
                  <strong>{item.product.title || "Untitled product"}</strong>
                  <span>{item.product.source_url}</span>
                </div>
              ),
            },
            {
              key: "issues",
              header: "Issues",
              render: (item) => (
                <div className="row" style={{ gap: 4, flexWrap: "wrap" }}>
                  {item.issues.map((issue) => <Badge key={issue} tone="danger">{issue}</Badge>)}
                </div>
              ),
            },
            {
              key: "price",
              header: "Price",
              render: (item) => (
                <span className="mono">
                  {item.product.price != null ? `${item.product.currency} ${fmtNumber(item.product.price)}` : "—"}
                </span>
              ),
            },
            {
              key: "quality",
              header: "Quality",
              render: (item) => <Badge tone={qualityTone(item.product.quality_score)}>{item.product.quality_score}</Badge>,
            },
            {
              key: "updated",
              header: "Updated",
              render: (item) => <span className="muted small">{fmtDateTime(item.product.updated_at)}</span>,
            },
            {
              key: "open",
              header: "",
              align: "right",
              render: (item) => (
                <Button size="sm" variant="ghost" onClick={() => navigate(`/products/${item.product.id}`)}>Open</Button>
              ),
            },
          ]}
        />
      </Card>
    </>
  );
}
