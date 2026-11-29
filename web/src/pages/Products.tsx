import { useDeferredValue, useEffect, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtMoney, qualityTone, statusTone } from "../lib/format";
import type { Product, Source } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Icon, Modal, PageHeader, Pagination } from "../components/ui";
import { useToast } from "../context/ToastContext";

interface ProductForm {
  title: string;
  url: string;
  price: string;
  original_price: string;
  currency: string;
  sku: string;
  brand: string;
  category: string;
  seller_name: string;
  stock: string;
  description: string;
  images: string;
  source_id: string;
}

const emptyForm: ProductForm = {
  title: "",
  url: "",
  price: "",
  original_price: "",
  currency: "IDR",
  sku: "",
  brand: "",
  category: "",
  seller_name: "",
  stock: "",
  description: "",
  images: "",
  source_id: "",
};

export function ProductsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const { push } = useToast();
  const [page, setPage] = useState(1);
  const [q, setQ] = useState(params.get("q") ?? "");
  const deferredQ = useDeferredValue(q);
  const [status, setStatus] = useState("");
  const [sourceId, setSourceId] = useState("");
  const [sort, setSort] = useState("created_at");
  const [order, setOrder] = useState<"asc" | "desc">("desc");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [modalOpen, setModalOpen] = useState(params.get("new") === "1");
  const [form, setForm] = useState<ProductForm>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const sources = useQuery<Source[]>("/sources");
  const path = `/products${buildQuery({ q: deferredQ, status, source_id: sourceId, sort, order, page, per_page: 25 })}`;
  const list = useQuery<Product[]>(path);

  useEffect(() => {
    setPage(1);
    setSelected(new Set());
  }, [deferredQ, status, sourceId, sort, order]);

  useEffect(() => {
    if (params.get("new") === "1") {
      setModalOpen(true);
      params.delete("new");
      setParams(params, { replace: true });
    }
  }, [params, setParams]);

  const pagination = list.meta?.pagination;
  const rows = list.data ?? [];

  const toggleAll = () => {
    if (selected.size === rows.length) setSelected(new Set());
    else setSelected(new Set(rows.map((r) => r.id)));
  };

  const toggle = (id: string) => {
    setSelected((current) => {
      const next = new Set(current);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const bulk = async (action: "archive" | "delete" | "activate") => {
    if (selected.size === 0) return;
    if (action === "delete" && !window.confirm(`Delete ${selected.size} product(s)? They are archived and can be restored from the API.`)) return;
    try {
      await api.post("/products/bulk", { ids: [...selected], action });
      push(`${selected.size} product(s) ${action}d`, "success");
      setSelected(new Set());
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Bulk action failed", "error");
    }
  };

  const createProduct = async () => {
    setError(null);
    if (!form.title.trim() || !form.url.trim()) {
      setError("Title and product URL are required");
      return;
    }
    setSaving(true);
    try {
      const price = form.price.trim() ? Number(form.price) : undefined;
      const stock = form.stock.trim() ? Number.parseInt(form.stock, 10) : undefined;
      await api.post("/products", {
        title: form.title.trim(),
        url: form.url.trim(),
        price,
        original_price: form.original_price.trim() ? Number(form.original_price) : undefined,
        currency: form.currency.toUpperCase() || "IDR",
        sku: form.sku.trim() || undefined,
        brand: form.brand.trim() || undefined,
        category: form.category.trim() || undefined,
        seller_name: form.seller_name.trim() || undefined,
        stock,
        description: form.description.trim() || undefined,
        source_id: form.source_id || undefined,
        connector: "manual",
        extraction_method: "dom",
        extracted_at: new Date().toISOString(),
        images: form.images
          .split(/\s+/)
          .map((s) => s.trim())
          .filter(Boolean)
          .map((url, position) => ({ url, position })),
      });
      push("Product added to the catalog", "success");
      setModalOpen(false);
      setForm(emptyForm);
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create product");
    } finally {
      setSaving(false);
    }
  };

  const exportProducts = async () => {
    try {
      await api.post("/exports", {
        format: "csv",
        filters: { q: deferredQ, status, source_id: sourceId },
      });
      push("Export queued. Download it from Exports when ready.", "success");
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Export failed", "error");
    }
  };

  const removeProduct = async (product: Product) => {
    if (!window.confirm(`Archive "${product.title}"?`)) return;
    try {
      await api.del(`/products/${product.id}`);
      push("Product archived", "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Delete failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Products"
        description="The universal product catalog. Every row is tenant-scoped and normalized against a single schema."
        actions={
          <>
            <Button icon="exports" onClick={() => void exportProducts()}>Export</Button>
            <Button variant="primary" icon="plus" onClick={() => setModalOpen(true)}>Add product</Button>
          </>
        }
        meta={
          <>
            <Badge tone="neutral">{pagination?.total ?? rows.length} products</Badge>
            {sources.data && <span className="muted small">{sources.data.length} sources connected</span>}
          </>
        }
      />

      <Card padded={false}>
        <div style={{ padding: "14px 16px 4px" }}>
          <div className="toolbar">
            <input
              className="input search"
              placeholder="Search title, SKU or external id…"
              value={q}
              onChange={(e) => setQ(e.target.value)}
            />
            <select className="select" value={sourceId} onChange={(e) => setSourceId(e.target.value)}>
              <option value="">All sources</option>
              {(sources.data ?? []).map((s) => (
                <option key={s.id} value={s.id}>{s.name}</option>
              ))}
            </select>
            <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="">Any status</option>
              <option value="active">Active</option>
              <option value="draft">Draft</option>
              <option value="archived">Archived</option>
            </select>
            <select className="select" value={`${sort}:${order}`} onChange={(e) => {
              const [s, o] = e.target.value.split(":");
              setSort(s ?? "created_at");
              setOrder(o === "asc" ? "asc" : "desc");
            }}>
              <option value="created_at:desc">Newest first</option>
              <option value="created_at:asc">Oldest first</option>
              <option value="price:desc">Price high → low</option>
              <option value="price:asc">Price low → high</option>
              <option value="quality_score:desc">Best quality</option>
              <option value="title:asc">Title A → Z</option>
            </select>
            <div className="spacer" />
            {selected.size > 0 && (
              <div className="row">
                <span className="muted small">{selected.size} selected</span>
                <Button size="sm" onClick={() => void bulk("archive")}>Archive</Button>
                <Button size="sm" onClick={() => void bulk("activate")}>Activate</Button>
                <Button size="sm" variant="danger" icon="trash" onClick={() => void bulk("delete")}>Delete</Button>
              </div>
            )}
          </div>
        </div>

        <DataTable
          rows={rows}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(p) => p.id}
          onRowClick={(p) => navigate(`/products/${p.id}`)}
          empty={
            <EmptyState
              icon="products"
              title={deferredQ || status || sourceId ? "No products match these filters" : "Your catalog is empty"}
              description={
                deferredQ || status || sourceId
                  ? "Try clearing the search or selecting another source."
                  : "Extract a product with the Chrome extension, ingest one manually, or import a CSV/JSON file."
              }
              action={
                <div className="row">
                  <Button size="sm" variant="primary" onClick={() => setModalOpen(true)}>Add product</Button>
                  <Button size="sm" onClick={() => navigate("/imports")}>Import file</Button>
                </div>
              }
            />
          }
          columns={[
            {
              key: "select",
              header: <input className="checkbox" type="checkbox" checked={rows.length > 0 && selected.size === rows.length} onChange={toggleAll} aria-label="Select all" />,
              width: "34px",
              render: (p) => (
                <input
                  className="checkbox"
                  type="checkbox"
                  checked={selected.has(p.id)}
                  onClick={(e) => e.stopPropagation()}
                  onChange={() => toggle(p.id)}
                  aria-label={`Select ${p.title}`}
                />
              ),
            },
            {
              key: "product",
              header: "Product",
              render: (p) => (
                <div className="product-cell">
                  {p.cover_image ? <img className="thumb" src={p.cover_image} alt="" loading="lazy" /> : <span className="thumb-placeholder"><Icon name="products" size={16} /></span>}
                  <div className="cell-main">
                    <strong>{p.title}</strong>
                    <span>{p.sku || p.external_id || "no SKU"} · {p.connector} · {p.source_name || "direct"}</span>
                  </div>
                </div>
              ),
            },
            { key: "price", header: "Price", align: "right", className: "num", render: (p) => (
              <div className="cell-main" style={{ alignItems: "flex-end" }}>
                <strong>{fmtMoney(p.price, p.currency)}</strong>
                {p.discount_pct ? <span>{p.discount_pct.toFixed(1)}% off</span> : null}
              </div>
            ) },
            {
              key: "stock",
              header: "Stock",
              align: "center",
              render: (p) => (
                <Badge tone={p.stock_status === "out_of_stock" ? "danger" : p.stock === undefined ? "neutral" : "success"}>
                  {p.stock_status ? p.stock_status.replace(/_/g, " ") : p.stock !== undefined ? `${p.stock} pcs` : "unknown"}
                </Badge>
              ),
            },
            { key: "quality", header: "Quality", align: "center", render: (p) => <Badge tone={qualityTone(p.quality_score)}>{p.quality_score}</Badge> },
            { key: "status", header: "Status", align: "center", render: (p) => <Badge tone={statusTone(p.status)} dot>{p.status}</Badge> },
            { key: "synced", header: "Last sync", align: "right", render: (p) => <span className="muted small">{p.last_synced_at ? fmtDateTime(p.last_synced_at) : "—"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (p) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 2 }}>
                  <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); navigate(`/products/${p.id}`); }}>
                    Open
                  </Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={(e) => { e.stopPropagation(); void removeProduct(p); }} />
                </div>
              ),
            },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <Pagination page={page} totalPages={pagination?.total_pages ?? 1} total={pagination?.total} onChange={setPage} />
        </div>
      </Card>

      <Modal
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title="Add a product manually"
        description="Useful for backfilling catalog entries. Source fields are normalized by the same pipeline as extracted products."
        wide
        footer={
          <>
            <Button onClick={() => setModalOpen(false)}>Cancel</Button>
            <Button variant="primary" loading={saving} onClick={() => void createProduct()}>Create product</Button>
          </>
        }
      >
        {error && <div className="error-state" style={{ marginBottom: 14 }}><div><strong>Check the form</strong><p>{error}</p></div></div>}
        <div className="form-grid">
          <Field label="Title" className="span-2">
            <input className="input" value={form.title} onChange={(e) => setForm({ ...form, title: e.target.value })} placeholder="Product title" />
          </Field>
          <Field label="Product URL" className="span-2">
            <input className="input" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} placeholder="https://shop.example.com/product/123" />
          </Field>
          <Field label="Price">
            <input className="input" type="number" min="0" step="0.01" value={form.price} onChange={(e) => setForm({ ...form, price: e.target.value })} />
          </Field>
          <Field label="Currency">
            <input className="input" maxLength={3} value={form.currency} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} />
          </Field>
          <Field label="Original price">
            <input className="input" type="number" min="0" step="0.01" value={form.original_price} onChange={(e) => setForm({ ...form, original_price: e.target.value })} />
          </Field>
          <Field label="Stock">
            <input className="input" type="number" min="0" step="1" value={form.stock} onChange={(e) => setForm({ ...form, stock: e.target.value })} />
          </Field>
          <Field label="SKU">
            <input className="input" value={form.sku} onChange={(e) => setForm({ ...form, sku: e.target.value })} />
          </Field>
          <Field label="Brand">
            <input className="input" value={form.brand} onChange={(e) => setForm({ ...form, brand: e.target.value })} />
          </Field>
          <Field label="Category">
            <input className="input" value={form.category} onChange={(e) => setForm({ ...form, category: e.target.value })} placeholder="Home > Kitchen" />
          </Field>
          <Field label="Seller">
            <input className="input" value={form.seller_name} onChange={(e) => setForm({ ...form, seller_name: e.target.value })} />
          </Field>
          <Field label="Source">
            <select className="select" value={form.source_id} onChange={(e) => setForm({ ...form, source_id: e.target.value })}>
              <option value="">No source</option>
              {(sources.data ?? []).map((s) => (
                <option key={s.id} value={s.id}>{s.name}</option>
              ))}
            </select>
          </Field>
          <Field label="Image URLs" className="span-2" hint="One URL per line or separated by spaces.">
            <textarea className="textarea" rows={2} value={form.images} onChange={(e) => setForm({ ...form, images: e.target.value })} />
          </Field>
          <Field label="Description" className="span-2">
            <textarea className="textarea" rows={3} value={form.description} onChange={(e) => setForm({ ...form, description: e.target.value })} />
          </Field>
        </div>
      </Modal>
    </>
  );
}
