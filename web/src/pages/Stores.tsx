import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, statusTone } from "../lib/format";
import type { Store } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

const PLATFORMS = ["shopee", "tokopedia", "shopify", "woocommerce", "wordpress", "tiktok", "lazada", "offline", "pos", "custom"];

interface StoreForm {
  id?: string;
  name: string;
  platform: string;
  url: string;
  currency: string;
  timezone: string;
  status: string;
}

const blank: StoreForm = { name: "", platform: "offline", url: "", currency: "IDR", timezone: "Asia/Jakarta", status: "active" };

export function StoresPage() {
  const { push } = useToast();
  const stores = useQuery<Store[]>("/stores");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<StoreForm>(blank);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      const payload = {
        name: form.name.trim(),
        platform: form.platform,
        url: form.url.trim(),
        currency: form.currency.toUpperCase(),
        timezone: form.timezone,
        status: form.status,
      };
      if (form.id) await api.patch(`/stores/${form.id}`, payload);
      else await api.post("/stores", payload);
      push(form.id ? "Store updated" : "Store created", "success");
      setOpen(false);
      stores.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not save store");
    } finally {
      setBusy(false);
    }
  };

  const remove = async (store: Store) => {
    if (!window.confirm(`Delete store "${store.name}"?`)) return;
    try {
      await api.del(`/stores/${store.id}`);
      push("Store deleted", "success");
      stores.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Delete failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Stores"
        description="Multi-store management for marketplace, web and offline channels. Orders, sales and inventory are scoped to a store."
        actions={<Button variant="primary" icon="plus" onClick={() => { setForm(blank); setError(null); setOpen(true); }}>Add store</Button>}
        meta={<Badge tone="neutral">{stores.data?.length ?? 0} stores</Badge>}
      />
      <Card padded={false}>
        <DataTable
          rows={stores.data ?? []}
          loading={stores.loading}
          error={stores.error?.message}
          rowKey={(s) => s.id}
          empty={<EmptyState icon="stores" title="No stores yet" description="Add at least one store before recording orders, sales or inventory." action={<Button size="sm" variant="primary" onClick={() => { setForm(blank); setOpen(true); }}>Add store</Button>} />}
          columns={[
            { key: "name", header: "Store", render: (s) => <div className="cell-main"><strong>{s.name}</strong><span>{s.url || "No URL"}</span></div> },
            { key: "platform", header: "Platform", render: (s) => <Badge tone="accent">{s.platform}</Badge> },
            { key: "currency", header: "Currency", render: (s) => s.currency },
            { key: "timezone", header: "Timezone", render: (s) => <span className="muted small">{s.timezone}</span> },
            { key: "status", header: "Status", render: (s) => <Badge tone={statusTone(s.status)} dot>{s.status}</Badge> },
            { key: "created", header: "Created", render: (s) => <span className="muted small">{fmtDateTime(s.created_at)}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (s) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" onClick={() => {
                    setForm({ id: s.id, name: s.name, platform: s.platform, url: s.url ?? "", currency: s.currency, timezone: s.timezone, status: s.status });
                    setError(null);
                    setOpen(true);
                  }}>Edit</Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(s)} />
                </div>
              ),
            },
          ]}
        />
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title={form.id ? "Edit store" : "Add store"} footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void save()}>Save store</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not save</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Name"><input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></Field>
          <div className="form-grid">
            <Field label="Platform">
              <select className="select" value={form.platform} onChange={(e) => setForm({ ...form, platform: e.target.value })}>
                {PLATFORMS.map((p) => <option key={p} value={p}>{p}</option>)}
              </select>
            </Field>
            <Field label="Status">
              <select className="select" value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
                <option value="active">Active</option>
                <option value="paused">Paused</option>
                <option value="closed">Closed</option>
              </select>
            </Field>
            <Field label="Currency"><input className="input" maxLength={3} value={form.currency} onChange={(e) => setForm({ ...form, currency: e.target.value.toUpperCase() })} /></Field>
            <Field label="Timezone"><input className="input" value={form.timezone} onChange={(e) => setForm({ ...form, timezone: e.target.value })} /></Field>
          </div>
          <Field label="Store URL"><input className="input" value={form.url} onChange={(e) => setForm({ ...form, url: e.target.value })} placeholder="https://shop.example.com" /></Field>
        </div>
      </Modal>
    </>
  );
}
