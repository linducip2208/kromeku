import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtMoney, qualityTone, statusTone, timeAgo } from "../lib/format";
import type { HistoryEntry, PricePoint, Product, Watch } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Icon, Modal, PageHeader, Stars } from "../components/ui";
import { useToast } from "../context/ToastContext";

interface TaxonomyNode {
  id: string;
  name: string;
}

export function ProductDetailPage() {
  const { id } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const { push } = useToast();
  const product = useQuery<Product>(id ? `/products/${id}` : null);
  const history = useQuery<HistoryEntry[]>(id ? `/products/${id}/history?per_page=30` : null);
  const priceHistory = useQuery<PricePoint[]>(id ? `/products/${id}/price-history?limit=30` : null);
  const watch = useQuery<Watch | null>(id ? `/products/${id}/watch` : null);
  const [watchBusy, setWatchBusy] = useState(false);
  const duplicates = useQuery<Product[]>(id ? `/products/${id}/duplicates` : null);
  const categories = useQuery<TaxonomyNode[]>("/categories");
  const brands = useQuery<TaxonomyNode[]>("/brands");
  const sellers = useQuery<TaxonomyNode[]>("/sellers");

  const [editOpen, setEditOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [form, setForm] = useState({
    title: "",
    price: "",
    original_price: "",
    currency: "IDR",
    stock: "",
    status: "active",
    sku: "",
    description: "",
    category_id: "",
    brand_id: "",
    seller_id: "",
  });

  useEffect(() => {
    if (!product.data) return;
    setForm({
      title: product.data.title,
      price: product.data.price !== undefined ? String(product.data.price) : "",
      original_price: product.data.original_price !== undefined ? String(product.data.original_price) : "",
      currency: product.data.currency,
      stock: product.data.stock !== undefined ? String(product.data.stock) : "",
      status: product.data.status,
      sku: product.data.sku ?? "",
      description: product.data.description ?? "",
      category_id: product.data.category_id ?? "",
      brand_id: product.data.brand_id ?? "",
      seller_id: product.data.seller_id ?? "",
    });
  }, [product.data]);

  if (product.error) {
    return (
      <EmptyState
        icon="products"
        title="Product not found"
        description={product.error.message}
        action={<Button onClick={() => navigate("/products")}>Back to products</Button>}
      />
    );
  }

  const p = product.data;

  const toggleWatch = async () => {
    if (!id) return;
    setWatchBusy(true);
    try {
      if (watch.data) {
        await api.del(`/products/${id}/watch`);
        push("Removed from watchlist", "success");
      } else {
        await api.put(`/products/${id}/watch`, { interval_hours: 24, enabled: true });
        push("Added to watchlist (checked every 24h)", "success");
      }
      watch.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not update watchlist", "error");
    } finally {
      setWatchBusy(false);
    }
  };

  const save = async () => {    if (!id) return;
    setSaving(true);
    setError(null);
    try {
      await api.patch(`/products/${id}`, {
        title: form.title,
        price: form.price === "" ? undefined : Number(form.price),
        original_price: form.original_price === "" ? undefined : Number(form.original_price),
        currency: form.currency,
        stock: form.stock === "" ? undefined : Number.parseInt(form.stock, 10),
        status: form.status,
        sku: form.sku,
        description: form.description,
        category_id: form.category_id,
        brand_id: form.brand_id,
        seller_id: form.seller_id,
      });
      push("Product updated", "success");
      setEditOpen(false);
      product.reload();
      history.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Update failed");
    } finally {
      setSaving(false);
    }
  };

  const archive = async () => {
    if (!p || !window.confirm(`Archive "${p.title}"?`)) return;
    try {
      await api.del(`/products/${p.id}`);
      push("Product archived", "success");
      navigate("/products");
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Archive failed", "error");
    }
  };

  const merge = async (duplicateId: string) => {
    if (!id) return;
    if (!window.confirm("Merge this duplicate into the current product? Images are moved and the duplicate is archived.")) return;
    try {
      await api.post(`/products/${duplicateId}/merge`, { target_id: id });
      push("Duplicate merged", "success");
      duplicates.reload();
      product.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Merge failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title={p?.title ?? "Loading product…"}
        description={p ? `${p.connector} · ${p.source_name || "direct ingestion"} · ${p.extraction_method}` : undefined}
        actions={
          <>
            <Button icon="products" onClick={() => navigate("/products")}>Back</Button>
            {p?.source_url && (
              <a className="btn" href={p.source_url} target="_blank" rel="noreferrer noopener">
                <Icon name="external" size={14} /> Source page
              </a>
            )}
            <Button variant="primary" loading={watchBusy} onClick={() => void toggleWatch()}>
              {watch.data ? "Unwatch" : "Watch price/stock"}
            </Button>
            <Button variant="primary" onClick={() => setEditOpen(true)}>Edit product</Button>
            <Button variant="danger" icon="trash" onClick={() => void archive()}>Archive</Button>
          </>
        }
        meta={
          p ? (
            <>
              <Badge tone={statusTone(p.status)} dot>{p.status}</Badge>
              <Badge tone={qualityTone(p.quality_score)}>Quality {p.quality_score}/100</Badge>
              {p.stock_status && <Badge tone={statusTone(p.stock_status)}>{p.stock_status.replace(/_/g, " ")}</Badge>}
              <span className="muted small">Updated {timeAgo(p.updated_at)}</span>
            </>
          ) : undefined
        }
      />

      <div className="grid grid-side" style={{ marginBottom: 16 }}>
        <div className="stack">
          <Card title="Catalog record">
            <div className="grid grid-2">
              <div className="kv-list">
                <div className="kv"><span>Price</span><strong>{fmtMoney(p?.price, p?.currency)}</strong></div>
                <div className="kv"><span>Original price</span><strong>{p?.original_price ? fmtMoney(p.original_price, p.currency) : "—"}</strong></div>
                <div className="kv"><span>Discount</span><strong>{p?.discount_pct ? `${p.discount_pct.toFixed(1)}%` : "—"}</strong></div>
                <div className="kv"><span>Stock</span><strong>{p?.stock !== undefined ? `${p.stock} pcs` : "—"}</strong></div>
                <div className="kv"><span>SKU</span><strong>{p?.sku || "—"}</strong></div>
                <div className="kv"><span>External ID</span><strong>{p?.external_id || "—"}</strong></div>
              </div>
              <div className="kv-list">
                <div className="kv"><span>Brand</span><strong>{p?.brand || "—"}</strong></div>
                <div className="kv"><span>Category</span><strong>{p?.category || "—"}</strong></div>
                <div className="kv"><span>Seller</span><strong>{p?.seller || "—"}</strong></div>
                <div className="kv"><span>Rating</span><strong><Stars rating={p?.rating} /></strong></div>
                <div className="kv"><span>Reviews</span><strong>{p?.review_count ?? "—"}</strong></div>
                <div className="kv"><span>Sold</span><strong>{p?.sold_count ?? "—"}</strong></div>
              </div>
            </div>
            {p?.description && (
              <>
                <h3 style={{ fontSize: 12, textTransform: "uppercase", letterSpacing: "0.05em", color: "var(--muted)", margin: "18px 0 8px" }}>
                  Description
                </h3>
                <p className="small" style={{ whiteSpace: "pre-wrap", color: "var(--text-2)" }}>{p.description}</p>
              </>
            )}
          </Card>

          <Card title="Images" subtitle={`${p?.images.length ?? 0} stored images`}>
            {(p?.images.length ?? 0) === 0 ? (
              <p className="muted small">No images were extracted for this product.</p>
            ) : (
              <div className="image-grid">
                {p!.images.map((img) => (
                  <a key={img.id} href={img.url} target="_blank" rel="noreferrer noopener" title={img.alt}>
                    <img src={img.url} alt={img.alt ?? p!.title} loading="lazy" />
                  </a>
                ))}
              </div>
            )}
          </Card>

          <Card title="Variants" subtitle={`${p?.variants?.length ?? 0} variants captured`}>
            <DataTable
              rows={p?.variants ?? []}
              rowKey={(v) => v.id}
              empty={<p className="muted small">No variants recorded.</p>}
              columns={[
                { key: "title", header: "Variant", render: (v) => v.title || "—" },
                { key: "sku", header: "SKU", render: (v) => <span className="mono">{v.sku || "—"}</span> },
                { key: "price", header: "Price", align: "right", render: (v) => fmtMoney(v.price, p?.currency ?? "IDR") },
                { key: "stock", header: "Stock", align: "right", render: (v) => (v.stock !== undefined ? v.stock : "—") },
              ]}
            />
          </Card>
        </div>

        <div className="stack">
          <Card title="Price history" subtitle={`${priceHistory.data?.length ?? 0} snapshots captured on change`}>
            {priceHistory.loading ? (
              <p className="muted small">Loading price history…</p>
            ) : (priceHistory.data?.length ?? 0) === 0 ? (
              <p className="muted small">No price changes recorded yet. A snapshot is written on create and whenever price or stock changes.</p>
            ) : (
              <div className="table-wrap">
                <table className="table">
                  <thead><tr><th>When</th><th>Price</th><th>Stock</th><th>Reason</th></tr></thead>
                  <tbody>
                    {(priceHistory.data ?? []).map((point, index) => (
                      <tr key={`${point.captured_at}-${index}`}>
                        <td><span className="muted small">{fmtDateTime(point.captured_at)}</span></td>
                        <td className="num">{fmtMoney(point.price, point.currency)}</td>
                        <td>{point.stock ?? "—"}</td>
                        <td><Badge tone="neutral">{point.reason}</Badge></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Card>

          <Card title="Data quality" subtitle="Weighted completeness of the universal schema">
            <div className="row" style={{ gap: 14 }}>
              <span className={`kpi-icon kpi-icon-${qualityTone(p?.quality_score ?? 0)}`} style={{ width: 54, height: 54, fontSize: 18, fontWeight: 700 }}>
                {p?.quality_score ?? "—"}
              </span>
              <div>
                <strong>{p && p.quality_score >= 80 ? "Excellent" : p && p.quality_score >= 60 ? "Good" : p && p.quality_score >= 40 ? "Fair" : "Needs attention"}</strong>
                <p className="muted small">Normalized at ingestion, recomputed on edits.</p>
              </div>
            </div>
            <div className="divider" style={{ margin: "14px 0" }} />
            <div className="kv-list">
              <div className="kv"><span>Connector</span><strong>{p?.connector}</strong></div>
              <div className="kv"><span>Connector version</span><strong>{p?.connector_version}</strong></div>
              <div className="kv"><span>Last synced</span><strong>{fmtDateTime(p?.last_synced_at)}</strong></div>
              <div className="kv"><span>Created</span><strong>{fmtDateTime(p?.created_at)}</strong></div>
            </div>
          </Card>

          <Card title="Attributes">
            {Object.keys(p?.attributes ?? {}).length === 0 ? (
              <p className="muted small">No structured attributes captured.</p>
            ) : (
              <div className="kv-list">
                {Object.entries(p!.attributes ?? {}).map(([key, value]) => (
                  <div className="kv" key={key}><span>{key}</span><strong>{value}</strong></div>
                ))}
              </div>
            )}
          </Card>

          <Card title="Duplicate signals" subtitle="Same SKU, different URL">
            {(duplicates.data ?? []).length === 0 ? (
              <p className="muted small">No duplicate candidates detected.</p>
            ) : (
              <div className="stack-sm">
                {duplicates.data!.map((dup) => (
                  <div key={dup.id} className="row-between">
                    <div className="cell-main">
                      <Link to={`/products/${dup.id}`}><strong>{dup.title}</strong></Link>
                      <span>{dup.sku} · {dup.source_name || "direct"}</span>
                    </div>
                    <Button size="sm" onClick={() => void merge(dup.id)}>Merge here</Button>
                  </div>
                ))}
              </div>
            )}
          </Card>
        </div>
      </div>

      <Card title="Change history" subtitle="Every field change is recorded for audit">
        {history.loading ? (
          <p className="muted small">Loading history…</p>
        ) : (history.data ?? []).length === 0 ? (
          <p className="muted small">No changes recorded yet.</p>
        ) : (
          <ul className="timeline">
            {history.data!.map((entry) => (
              <li key={entry.id}>
                <strong>
                  {entry.change_type}
                  {entry.field ? ` · ${entry.field}` : ""}
                </strong>
                <span>
                  {fmtDateTime(entry.created_at)} · {entry.actor_type}
                  {entry.old_value || entry.new_value
                    ? ` · ${entry.old_value || "∅"} → ${entry.new_value || "∅"}`
                    : ""}
                </span>
              </li>
            ))}
          </ul>
        )}
      </Card>

      <Modal
        open={editOpen}
        onClose={() => setEditOpen(false)}
        title="Edit product"
        description="Manual edits are recorded in the product change history."
        wide
        footer={
          <>
            <Button onClick={() => setEditOpen(false)}>Cancel</Button>
            <Button variant="primary" loading={saving} onClick={() => void save()}>Save changes</Button>
          </>
        }
      >
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Update failed</strong><p>{error}</p></div></div>}
        <div className="form-grid">
          <Field label="Title" className="span-2">
            <input className="input" value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} />
          </Field>
          <Field label="Price">
            <input className="input" type="number" step="0.01" value={form.price} onChange={(e) => setForm({ ...form, price: e.target.value })} />
          </Field>
          <Field label="Original price">
            <input className="input" type="number" step="0.01" value={form.original_price} onChange={(e) => setForm({ ...form, original_price: e.target.value })} />
          </Field>
          <Field label="Currency">
            <input className="input" maxLength={3} value={form.currency} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} />
          </Field>
          <Field label="Stock">
            <input className="input" type="number" value={form.stock} onChange={(e) => setForm({ ...form, stock: e.target.value })} />
          </Field>
          <Field label="SKU">
            <input className="input" value={form.sku} onChange={(e) => setForm({ ...form, sku: e.target.value })} />
          </Field>
          <Field label="Status">
            <select className="select" value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
              <option value="active">Active</option>
              <option value="draft">Draft</option>
              <option value="archived">Archived</option>
            </select>
          </Field>
          <Field label="Category">
            <select className="select" value={form.category_id} onChange={(e) => setForm({ ...form, category_id: e.target.value })}>
              <option value="">Uncategorized</option>
              {(categories.data ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </Field>
          <Field label="Brand">
            <select className="select" value={form.brand_id} onChange={(e) => setForm({ ...form, brand_id: e.target.value })}>
              <option value="">Unbranded</option>
              {(brands.data ?? []).map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
            </select>
          </Field>
          <Field label="Seller">
            <select className="select" value={form.seller_id} onChange={(e) => setForm({ ...form, seller_id: e.target.value })}>
              <option value="">No seller</option>
              {(sellers.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
          </Field>
          <Field label="Description" className="span-2">
            <textarea className="textarea" rows={5} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          </Field>
        </div>
      </Modal>
    </>
  );
}
