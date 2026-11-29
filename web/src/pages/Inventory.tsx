import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtMoney, statusTone } from "../lib/format";
import type { InventoryItem, Movement, Store } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

export function InventoryPage() {
  const { push } = useToast();
  const stores = useQuery<Store[]>("/stores");
  const [storeId, setStoreId] = useState("");
  const [q, setQ] = useState("");
  const [lowStock, setLowStock] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [adjustItem, setAdjustItem] = useState<InventoryItem | null>(null);
  const [moveItem, setMoveItem] = useState<InventoryItem | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const list = useQuery<InventoryItem[]>(`/inventory${buildQuery({ store_id: storeId, q, low_stock: lowStock, per_page: 100 })}`);
  const movements = useQuery<Movement[]>(moveItem ? `/inventory/movements?item_id=${moveItem.id}&per_page=50` : null);
  const [form, setForm] = useState({ store_id: "", sku: "", name: "", on_hand: "0", unit_cost: "0", reorder_point: "0" });
  const [adjust, setAdjust] = useState({ type: "in", qty: "1", unit_cost: "", note: "" });

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/inventory", {
        store_id: form.store_id,
        sku: form.sku.trim(),
        name: form.name.trim(),
        on_hand: Number.parseInt(form.on_hand, 10) || 0,
        unit_cost: Number(form.unit_cost) || 0,
        reorder_point: Number.parseInt(form.reorder_point, 10) || 0,
      });
      push("Inventory item created", "success");
      setCreateOpen(false);
      setForm({ store_id: form.store_id, sku: "", name: "", on_hand: "0", unit_cost: "0", reorder_point: "0" });
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create item");
    } finally {
      setBusy(false);
    }
  };

  const submitAdjust = async () => {
    if (!adjustItem) return;
    setBusy(true);
    setError(null);
    try {
      await api.post(`/inventory/${adjustItem.id}/adjust`, {
        type: adjust.type,
        qty: Number.parseInt(adjust.qty, 10) || 0,
        unit_cost: adjust.unit_cost ? Number(adjust.unit_cost) : 0,
        note: adjust.note,
      });
      push("Stock adjusted", "success");
      setAdjustItem(null);
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Adjustment failed");
    } finally {
      setBusy(false);
    }
  };

  const rows = list.data ?? [];

  return (
    <>
      <PageHeader
        title="Inventory"
        description="Stock is tracked per store and SKU. Orders, purchases and sales create immutable movements."
        actions={<Button variant="primary" icon="plus" onClick={() => { setForm({ ...form, store_id: storeId || stores.data?.[0]?.id || "" }); setError(null); setCreateOpen(true); }}>Add item</Button>}
        meta={<Badge tone={rows.some((r) => r.low_stock) ? "warning" : "success"}>{rows.filter((r) => r.low_stock).length} low-stock items</Badge>}
      />

      <Card padded={false}>
        <div style={{ padding: "14px 16px 4px" }}>
          <div className="toolbar">
            <input className="input search" placeholder="Search SKU or name…" value={q} onChange={(e) => setQ(e.target.value)} />
            <select className="select" value={storeId} onChange={(e) => setStoreId(e.target.value)}>
              <option value="">All stores</option>
              {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
            <label className="checkline"><input type="checkbox" checked={lowStock} onChange={(e) => setLowStock(e.target.checked)} /> Low stock only</label>
          </div>
        </div>
        <DataTable
          rows={rows}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(i) => i.id}
          empty={<EmptyState icon="inventory" title="No inventory tracked" description="Add stock items to connect orders and sales with real availability." action={<Button size="sm" variant="primary" onClick={() => setCreateOpen(true)}>Add item</Button>} />}
          columns={[
            { key: "item", header: "Item", render: (i) => <div className="cell-main"><strong>{i.name}</strong><span className="mono">{i.sku} · {i.store_name}</span></div> },
            { key: "onhand", header: "On hand", align: "right", className: "num", render: (i) => i.on_hand },
            { key: "reserved", header: "Reserved", align: "right", className: "num", render: (i) => i.reserved },
            { key: "available", header: "Available", align: "right", render: (i) => <Badge tone={i.low_stock ? "warning" : "success"}>{i.available}</Badge> },
            { key: "reorder", header: "Reorder at", align: "right", className: "num", render: (i) => i.reorder_point },
            { key: "cost", header: "Unit cost", align: "right", className: "num", render: (i) => fmtMoney(i.unit_cost, "IDR") },
            { key: "updated", header: "Updated", render: (i) => <span className="muted small">{fmtDateTime(i.updated_at)}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (i) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" onClick={() => { setAdjust({ type: "in", qty: "1", unit_cost: "", note: "" }); setError(null); setAdjustItem(i); }}>Adjust</Button>
                  <Button size="sm" variant="ghost" onClick={() => { setMoveItem(i); movements.reload(); }}>History</Button>
                </div>
              ),
            },
          ]}
        />
      </Card>

      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title="Add inventory item" footer={<><Button onClick={() => setCreateOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()}>Create</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Store">
            <select className="select" value={form.store_id} onChange={(e) => setForm({ ...form, store_id: e.target.value })}>
              <option value="">Select a store</option>
              {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
          </Field>
          <div className="form-grid">
            <Field label="SKU"><input className="input" value={form.sku} onChange={(e) => setForm({ ...form, sku: e.target.value })} /></Field>
            <Field label="Name"><input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></Field>
            <Field label="Opening stock"><input className="input" type="number" min="0" value={form.on_hand} onChange={(e) => setForm({ ...form, on_hand: e.target.value })} /></Field>
            <Field label="Unit cost"><input className="input" type="number" min="0" step="0.01" value={form.unit_cost} onChange={(e) => setForm({ ...form, unit_cost: e.target.value })} /></Field>
            <Field label="Reorder point"><input className="input" type="number" min="0" value={form.reorder_point} onChange={(e) => setForm({ ...form, reorder_point: e.target.value })} /></Field>
          </div>
        </div>
      </Modal>

      <Modal open={!!adjustItem} onClose={() => setAdjustItem(null)} title={`Adjust stock — ${adjustItem?.sku ?? ""}`} footer={<><Button onClick={() => setAdjustItem(null)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void submitAdjust()}>Apply adjustment</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Adjustment rejected</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Movement type">
              <select className="select" value={adjust.type} onChange={(e) => setAdjust({ ...adjust, type: e.target.value })}>
                <option value="in">Stock in</option>
                <option value="out">Stock out</option>
                <option value="adjustment">Delta adjustment</option>
                <option value="reserve">Reserve</option>
                <option value="release">Release</option>
              </select>
            </Field>
            <Field label="Quantity"><input className="input" type="number" value={adjust.qty} onChange={(e) => setAdjust({ ...adjust, qty: e.target.value })} /></Field>
            <Field label="Unit cost (optional)"><input className="input" type="number" min="0" step="0.01" value={adjust.unit_cost} onChange={(e) => setAdjust({ ...adjust, unit_cost: e.target.value })} /></Field>
            <Field label="Note"><input className="input" value={adjust.note} onChange={(e) => setAdjust({ ...adjust, note: e.target.value })} /></Field>
          </div>
          <p className="muted small">Stock cannot go negative. Reservations cannot exceed on-hand quantity.</p>
        </div>
      </Modal>

      <Modal open={!!moveItem} onClose={() => setMoveItem(null)} title={`Movement history — ${moveItem?.sku ?? ""}`} wide footer={<Button onClick={() => setMoveItem(null)}>Close</Button>}>
        {movements.error && <div className="error-state"><div><strong>Could not load</strong><p>{movements.error.message}</p></div></div>}
        <DataTable
          rows={movements.data ?? []}
          loading={movements.loading}
          rowKey={(m) => m.id}
          empty={<p className="muted small">No movements recorded.</p>}
          columns={[
            { key: "type", header: "Type", render: (m) => <Badge tone={statusTone(m.type === "in" ? "completed" : m.type === "out" ? "failed" : "pending")}>{m.type}</Badge> },
            { key: "qty", header: "Qty", align: "right", render: (m) => m.qty },
            { key: "ref", header: "Reference", render: (m) => <span className="mono tiny">{m.reference || "—"}</span> },
            { key: "note", header: "Note", render: (m) => <span className="muted small">{m.note || "—"}</span> },
            { key: "at", header: "When", render: (m) => <span className="muted small">{fmtDateTime(m.occurred_at)}</span> },
          ]}
        />
      </Modal>
    </>
  );
}
