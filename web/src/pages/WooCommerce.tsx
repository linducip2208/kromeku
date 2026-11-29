import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtNumber, statusTone } from "../lib/format";
import type { Product, WooCategory, WooCategoryMap, WooProductMap, WooStats, WooStore } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, ErrorState, Field, Kpi, Modal, PageHeader, Tabs } from "../components/ui";
import { useToast } from "../context/ToastContext";

type Tab = "stores" | "publish" | "mappings" | "activity";

interface StoreForm {
  id?: string;
  name: string;
  base_url: string;
  consumer_key: string;
  consumer_secret: string;
  api_version: string;
  default_status: string;
  verify_ssl: boolean;
  sync_price: boolean;
  sync_stock: boolean;
  sync_description: boolean;
  sync_images: boolean;
}

const blankStore: StoreForm = {
  name: "",
  base_url: "",
  consumer_key: "",
  consumer_secret: "",
  api_version: "wc/v3",
  default_status: "draft",
  verify_ssl: true,
  sync_price: true,
  sync_stock: true,
  sync_description: false,
  sync_images: false,
};

export function WooCommercePage() {
  const { push } = useToast();
  const [params, setParams] = useSearchParams();
  const tabParam = params.get("tab");
  const tab: Tab = tabParam === "publish" || tabParam === "mappings" || tabParam === "activity" || tabParam === "stores" ? tabParam : "stores";
  const setTab = (next: Tab) => setParams(next === "stores" ? {} : { tab: next }, { replace: true });
  const stores = useQuery<WooStore[]>("/woocommerce/stores");
  const stats = useQuery<WooStats>("/woocommerce/stats");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<StoreForm>(blankStore);
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [testing, setTesting] = useState<string | null>(null);

  const storeList = stores.data ?? [];
  const activeStores = storeList.filter((s) => s.status === "active");

  const saveStore = async () => {
    setBusy(true);
    setFormError(null);
    try {
      const payload: Record<string, unknown> = {
        name: form.name.trim(),
        base_url: form.base_url.trim(),
        api_version: form.api_version,
        default_status: form.default_status,
        verify_ssl: form.verify_ssl,
        sync_price: form.sync_price,
        sync_stock: form.sync_stock,
        sync_description: form.sync_description,
        sync_images: form.sync_images,
      };
      if (form.consumer_key.trim()) payload.consumer_key = form.consumer_key.trim();
      if (form.consumer_secret.trim()) payload.consumer_secret = form.consumer_secret.trim();
      if (form.id) await api.patch(`/woocommerce/stores/${form.id}`, payload);
      else await api.post("/woocommerce/stores", payload);
      push(form.id ? "Store updated" : "Store connected", "success");
      setOpen(false);
      stores.reload();
      stats.reload();
    } catch (err) {
      setFormError(err instanceof ApiError ? err.message : "Could not save the store");
    } finally {
      setBusy(false);
    }
  };

  const testStore = async (store: WooStore) => {
    setTesting(store.id);
    try {
      const res = await api.post<{ ok: boolean; latency_ms: number }>(`/woocommerce/stores/${store.id}/test`);
      push(`Connected to ${store.name} in ${res.data.latency_ms} ms`, "success");
      stores.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Connection test failed", "error");
      stores.reload();
    } finally {
      setTesting(null);
    }
  };

  const removeStore = async (store: WooStore) => {
    if (!window.confirm(`Remove "${store.name}" and its product mappings?`)) return;
    try {
      await api.del(`/woocommerce/stores/${store.id}`);
      push("Store removed", "success");
      stores.reload();
      stats.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not remove the store", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="WooCommerce"
        description="Publish scraped products to one or many WooCommerce stores through the official REST API."
        actions={<Button variant="primary" icon="plus" onClick={() => { setForm(blankStore); setFormError(null); setOpen(true); }}>Connect store</Button>}
        meta={<Badge tone="neutral">{storeList.length} stores</Badge>}
      />

      <div className="grid grid-kpi" style={{ marginBottom: 24 }}>
        <Kpi label="Stores" value={fmtNumber(stats.data?.stores ?? 0)} icon="stores" />
        <Kpi label="Published" value={fmtNumber(stats.data?.published ?? 0)} icon="check" />
        <Kpi label="Failed" value={fmtNumber(stats.data?.failed ?? 0)} icon="alert" />
        <Kpi label="Pending" value={fmtNumber(stats.data?.pending ?? 0)} icon="jobs" />
      </div>

      <Tabs<Tab>
        tabs={[
          { id: "stores", label: "Stores", count: storeList.length },
          { id: "publish", label: "Publish" },
          { id: "mappings", label: "Category mapping" },
          { id: "activity", label: "Sync activity" },
        ]}
        active={tab}
        onChange={setTab}
      />

      {tab === "stores" && (
        <Card padded={false}>
          <DataTable
            rows={storeList}
            loading={stores.loading}
            error={stores.error?.message}
            rowKey={(s) => s.id}
            empty={<EmptyState icon="stores" title="No WooCommerce store connected" description="Add a store URL and REST API keys from WooCommerce Settings > Advanced > REST API." action={<Button size="sm" variant="primary" onClick={() => { setForm(blankStore); setOpen(true); }}>Connect store</Button>} />}
            columns={[
              {
                key: "name",
                header: "Store",
                render: (s) => (
                  <div className="cell-main">
                    <strong>{s.name}</strong>
                    <span>{s.base_url}</span>
                  </div>
                ),
              },
              { key: "api", header: "API", render: (s) => <span className="mono small">{s.api_version}</span> },
              { key: "default", header: "Default status", render: (s) => <Badge tone="neutral">{s.default_status}</Badge> },
              {
                key: "sync",
                header: "Sync fields",
                render: (s) => (
                  <span className="muted small">
                    {[s.sync_price && "price", s.sync_stock && "stock", s.sync_description && "description", s.sync_images && "images"].filter(Boolean).join(", ") || "none"}
                  </span>
                ),
              },
              {
                key: "status",
                header: "Status",
                render: (s) => (
                  <div className="stack" style={{ gap: 2 }}>
                    <Badge tone={statusTone(s.status)} dot>{s.status}</Badge>
                    {s.last_error && <span className="small" style={{ color: "var(--danger)" }}>{s.last_error}</span>}
                  </div>
                ),
              },
              {
                key: "checked",
                header: "Last check",
                render: (s) => <span className="muted small">{s.last_checked_at ? fmtDateTime(s.last_checked_at) : "never"}</span>,
              },
              {
                key: "actions",
                header: "",
                align: "right",
                render: (s) => (
                  <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                    <Button size="sm" variant="ghost" loading={testing === s.id} onClick={() => void testStore(s)}>Test</Button>
                    <Button size="sm" variant="ghost" onClick={() => {
                      setForm({
                        id: s.id,
                        name: s.name,
                        base_url: s.base_url,
                        consumer_key: "",
                        consumer_secret: "",
                        api_version: s.api_version,
                        default_status: s.default_status,
                        verify_ssl: s.verify_ssl,
                        sync_price: s.sync_price,
                        sync_stock: s.sync_stock,
                        sync_description: s.sync_description,
                        sync_images: s.sync_images,
                      });
                      setFormError(null);
                      setOpen(true);
                    }}>Edit</Button>
                    <Button size="sm" variant="ghost" icon="trash" onClick={() => void removeStore(s)} />
                  </div>
                ),
              },
            ]}
          />
        </Card>
      )}

      {tab === "publish" && <PublishPanel stores={activeStores} onQueued={() => { stats.reload(); }} />}
      {tab === "mappings" && <MappingPanel stores={activeStores} />}
      {tab === "activity" && <ActivityPanel stores={storeList} onRetry={() => stats.reload()} />}

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={form.id ? "Edit store" : "Connect WooCommerce store"}
        footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void saveStore()}>Save store</Button></>}
      >
        {formError && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not save</strong><p>{formError}</p></div></div>}
        <div className="stack">
          <Field label="Store name"><input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="My WooCommerce shop" /></Field>
          <Field label="Store URL" hint="HTTPS store root, without /wp-json"><input className="input" value={form.base_url} onChange={(e) => setForm({ ...form, base_url: e.target.value })} placeholder="https://shop.example.com" /></Field>
          <div className="form-grid">
            <Field label="Consumer key" hint={form.id ? "Leave blank to keep the current key" : undefined}><input className="input" value={form.consumer_key} onChange={(e) => setForm({ ...form, consumer_key: e.target.value })} autoComplete="off" /></Field>
            <Field label="Consumer secret" hint={form.id ? "Leave blank to keep the current secret" : undefined}><input className="input" type="password" value={form.consumer_secret} onChange={(e) => setForm({ ...form, consumer_secret: e.target.value })} autoComplete="new-password" /></Field>
            <Field label="API version">
              <select className="select" value={form.api_version} onChange={(e) => setForm({ ...form, api_version: e.target.value })}>
                <option value="wc/v3">wc/v3</option>
                <option value="wc/v2">wc/v2</option>
              </select>
            </Field>
            <Field label="Publish as">
              <select className="select" value={form.default_status} onChange={(e) => setForm({ ...form, default_status: e.target.value })}>
                <option value="draft">Draft</option>
                <option value="pending">Pending review</option>
                <option value="publish">Published</option>
              </select>
            </Field>
          </div>
          <div className="stack" style={{ gap: 8 }}>
            {([
              ["sync_price", "Synchronise price"],
              ["sync_stock", "Synchronise stock"],
              ["sync_description", "Synchronise description"],
              ["sync_images", "Synchronise images"],
              ["verify_ssl", "Verify TLS certificate"],
            ] as const).map(([key, label]) => (
              <label key={key} className="row" style={{ gap: 8, alignItems: "center" }}>
                <input type="checkbox" checked={form[key]} onChange={(e) => setForm({ ...form, [key]: e.target.checked })} />
                <span className="small">{label}</span>
              </label>
            ))}
          </div>
        </div>
      </Modal>
    </>
  );
}

function PublishPanel({ stores, onQueued }: { stores: WooStore[]; onQueued: () => void }) {
  const { push } = useToast();
  const [search, setSearch] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [storeID, setStoreID] = useState("");
  const [status, setStatus] = useState("draft");
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<number | null>(null);
  const path = useMemo(() => `/products${buildQuery({ q: search.trim(), per_page: 25, sort: "updated_at", order: "desc" })}`, [search]);
  const products = useQuery<Product[]>(path);

  const toggle = (id: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const selectedStore = storeID || stores[0]?.id || "";

  const publish = async () => {
    if (!selectedStore) {
      push("Connect a WooCommerce store first", "error");
      return;
    }
    if (selected.size === 0) {
      push("Select at least one product", "error");
      return;
    }
    setBusy(true);
    setResult(null);
    try {
      const res = await api.post<{ queued: number }>("/woocommerce/publish", {
        store_ids: [selectedStore],
        product_ids: [...selected],
        status,
      });
      setResult(res.data.queued);
      push(`${res.data.queued} product(s) queued for publishing`, "success");
      onQueued();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not queue publishing", "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack" style={{ gap: 16 }}>
      <Card>
        <div className="form-grid">
          <Field label="Store">
            <select className="select" value={selectedStore} onChange={(e) => setStoreID(e.target.value)}>
              {stores.length === 0 && <option value="">No active store</option>}
              {stores.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
          </Field>
          <Field label="Publish as">
            <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="draft">Draft</option>
              <option value="pending">Pending review</option>
              <option value="publish">Published</option>
            </select>
          </Field>
        </div>
        <div className="row" style={{ justifyContent: "space-between", alignItems: "center", marginTop: 8 }}>
          <span className="muted small">{selected.size} product(s) selected</span>
          <div className="row" style={{ gap: 8 }}>
            <Button variant="ghost" size="sm" onClick={() => setSelected(new Set())} disabled={selected.size === 0}>Clear</Button>
            <Button variant="primary" icon="exports" loading={busy} onClick={() => void publish()}>Queue publish</Button>
          </div>
        </div>
        {result !== null && <p className="small muted" style={{ marginTop: 8 }}>{result} job(s) queued. Progress appears under Sync activity.</p>}
      </Card>

      <Card padded={false}>
        <div style={{ padding: 16 }}>
          <Field label="Find products">
            <input className="input" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search by title or SKU" />
          </Field>
        </div>
        <DataTable
          rows={products.data ?? []}
          loading={products.loading}
          error={products.error?.message}
          rowKey={(p) => p.id}
          empty={<EmptyState icon="products" title="No products" description="Import products first, then publish them here." />}
          columns={[
            {
              key: "pick",
              header: "",
              width: "44px",
              render: (p) => (
                <input
                  type="checkbox"
                  checked={selected.has(p.id)}
                  onChange={() => toggle(p.id)}
                  aria-label={`Select ${p.title}`}
                />
              ),
            },
            { key: "title", header: "Product", render: (p) => <div className="cell-main"><strong>{p.title}</strong><span>{p.sku || p.source_url}</span></div> },
            { key: "price", header: "Price", render: (p) => <span className="mono">{p.price != null ? `${p.currency} ${fmtNumber(p.price)}` : "—"}</span> },
            { key: "stock", header: "Stock", render: (p) => <Badge tone={p.stock_status === "out_of_stock" ? "danger" : "neutral"}>{p.stock_status || (p.stock ?? "—")}</Badge> },
            { key: "category", header: "Category", render: (p) => <span className="muted small">{p.category || "unmapped"}</span> },
          ]}
        />
      </Card>
    </div>
  );
}

function MappingPanel({ stores }: { stores: WooStore[] }) {
  const { push } = useToast();
  const [storeID, setStoreID] = useState("");
  const selectedStore = storeID || stores[0]?.id || "";
  const categories = useQuery<WooCategory[]>(selectedStore ? `/woocommerce/stores/${selectedStore}/categories` : null);
  const mappings = useQuery<WooCategoryMap[]>(selectedStore ? `/woocommerce/stores/${selectedStore}/mappings` : null);
  const [source, setSource] = useState("");
  const [remoteID, setRemoteID] = useState("");
  const [busy, setBusy] = useState(false);

  const save = async () => {
    const category = categories.data?.find((c) => String(c.id) === remoteID);
    if (!source.trim() || !category) {
      push("Choose a source category and a remote category", "error");
      return;
    }
    setBusy(true);
    try {
      await api.post(`/woocommerce/stores/${selectedStore}/mappings`, {
        source_category: source.trim(),
        remote_category_id: category.id,
        remote_category_name: category.name,
      });
      push("Category mapped", "success");
      setSource("");
      setRemoteID("");
      mappings.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not save the mapping", "error");
    } finally {
      setBusy(false);
    }
  };

  const remove = async (m: WooCategoryMap) => {
    try {
      await api.del(`/woocommerce/stores/${selectedStore}/mappings/${m.id}`);
      push("Mapping removed", "success");
      mappings.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not remove the mapping", "error");
    }
  };

  return (
    <div className="stack" style={{ gap: 16 }}>
      <Card>
        <Field label="Store">
          <select className="select" value={selectedStore} onChange={(e) => setStoreID(e.target.value)}>
            {stores.length === 0 && <option value="">No active store</option>}
            {stores.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </Field>
        <div className="form-grid" style={{ marginTop: 12 }}>
          <Field label="Source category" hint="Exact category name stored on the product">
            <input className="input" value={source} onChange={(e) => setSource(e.target.value)} placeholder="e.g. Women / Dresses" />
          </Field>
          <Field label="WooCommerce category">
            <select className="select" value={remoteID} onChange={(e) => setRemoteID(e.target.value)}>
              <option value="">{categories.loading ? "Loading…" : "Select category"}</option>
              {(categories.data ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </Field>
        </div>
        {categories.error && <ErrorState message={`Categories unavailable: ${categories.error.message}`} onRetry={categories.reload} />}
        <div className="row" style={{ justifyContent: "flex-end", marginTop: 8 }}>
          <Button variant="primary" loading={busy} onClick={() => void save()}>Save mapping</Button>
        </div>
      </Card>

      <Card padded={false}>
        <DataTable
          rows={mappings.data ?? []}
          loading={mappings.loading}
          error={mappings.error?.message}
          rowKey={(m) => m.id}
          empty={<EmptyState icon="connectors" title="No category mappings" description="Products publish without a category until a mapping exists." />}
          columns={[
            { key: "source", header: "Source category", render: (m) => <strong>{m.source_category}</strong> },
            { key: "remote", header: "WooCommerce category", render: (m) => <span>{m.remote_category_name} <span className="muted small">#{m.remote_category_id}</span></span> },
            { key: "updated", header: "Updated", render: (m) => <span className="muted small">{fmtDateTime(m.updated_at)}</span> },
            { key: "actions", header: "", align: "right", render: (m) => <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(m)} /> },
          ]}
        />
      </Card>
    </div>
  );
}

function ActivityPanel({ stores, onRetry }: { stores: WooStore[]; onRetry: () => void }) {
  const { push } = useToast();
  const [storeID, setStoreID] = useState("");
  const [status, setStatus] = useState("");
  const path = useMemo(() => `/woocommerce/products${buildQuery({ store_id: storeID, status, per_page: 50 })}`, [storeID, status]);
  const maps = useQuery<WooProductMap[]>(path);
  const [busy, setBusy] = useState<string | null>(null);
  const [syncBusy, setSyncBusy] = useState(false);

  const syncMapped = async () => {
    const ids = storeID ? [storeID] : stores.map((s) => s.id);
    if (ids.length === 0) {
      push("Connect a store first", "error");
      return;
    }
    setSyncBusy(true);
    try {
      const res = await api.post<{ queued: number }>("/woocommerce/sync", { store_ids: ids });
      push(`${res.data.queued} mapped product(s) queued for sync`, "success");
      window.setTimeout(() => { maps.reload(); onRetry(); }, 2500);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not queue the sync", "error");
    } finally {
      setSyncBusy(false);
    }
  };

  const retry = async (m: WooProductMap) => {
    setBusy(m.id);
    try {
      await api.post("/woocommerce/publish", { store_ids: [m.store_id], product_ids: [m.product_id], status: "draft" });
      push("Re-queued for publishing", "success");
      window.setTimeout(() => { maps.reload(); onRetry(); }, 2500);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not queue the retry", "error");
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="stack" style={{ gap: 16 }}>
      <Card>
        <div className="form-grid">
          <Field label="Store">
            <select className="select" value={storeID} onChange={(e) => setStoreID(e.target.value)}>
              <option value="">All stores</option>
              {stores.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
          </Field>
          <Field label="Status">
            <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
              <option value="">Any status</option>
              <option value="published">Published</option>
              <option value="updated">Updated</option>
              <option value="pending">Pending</option>
              <option value="failed">Failed</option>
            </select>
          </Field>
        </div>
        <div className="row" style={{ justifyContent: "flex-end", marginTop: 8 }}>
          <Button variant="secondary" icon="refresh" loading={syncBusy} onClick={() => void syncMapped()}>
            Sync mapped products
          </Button>
        </div>
      </Card>
      <Card padded={false}>
        <DataTable
          rows={maps.data ?? []}
          loading={maps.loading}
          error={maps.error?.message}
          rowKey={(m) => m.id}
          empty={<EmptyState icon="jobs" title="No publishing activity" description="Queued publishes appear here with their result." />}
          columns={[
            { key: "product", header: "Product", render: (m) => <div className="cell-main"><strong>{m.product_title || m.product_id}</strong><span>{m.store_name || m.store_id}</span></div> },
            { key: "remote", header: "Remote", render: (m) => m.remote_url ? <a className="link small" href={m.remote_url} target="_blank" rel="noreferrer">#{m.remote_id}</a> : <span className="muted small">—</span> },
            { key: "status", header: "Status", render: (m) => <Badge tone={statusTone(m.status)} dot>{m.status}</Badge> },
            { key: "sync", header: "Last sync", render: (m) => <span className="muted small">{m.last_synced_at ? fmtDateTime(m.last_synced_at) : "—"}</span> },
            { key: "error", header: "Error", render: (m) => <span className="small" style={{ color: m.last_error ? "var(--danger)" : undefined }}>{m.last_error || "—"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (m) => <Button size="sm" variant="ghost" loading={busy === m.id} onClick={() => void retry(m)}>Publish again</Button>,
            },
          ]}
        />
      </Card>
    </div>
  );
}
