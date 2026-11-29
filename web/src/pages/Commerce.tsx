import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtMoney, statusTone } from "../lib/format";
import type { Order, OrderItem, Purchase, Sale, Store } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

const num = (value: string): number => {
  const n = Number.parseFloat(value);
  return Number.isFinite(n) ? n : 0;
};

const STATUSES = ["pending", "paid", "processing", "shipped", "completed", "canceled", "refunded"];

interface ItemDraft {
  title: string;
  sku: string;
  qty: string;
  price: string;
  discount: string;
  cost: string;
}

const blankItem = (): ItemDraft => ({ title: "", sku: "", qty: "1", price: "0", discount: "0", cost: "0" });

export function OrdersPage() {
  const { push } = useToast();
  const stores = useQuery<Store[]>("/stores");
  const [storeId, setStoreId] = useState("");
  const [status, setStatus] = useState("");
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState(false);
  const [detail, setDetail] = useState<Order | null>(null);
  const [shipping, setShipping] = useState({ carrier: "", tracking_number: "", tracking_url: "", status: "" });
  const [shippingBusy, setShippingBusy] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const list = useQuery<Order[]>(`/orders${buildQuery({ store_id: storeId, status, page, per_page: 25 })}`);
  const [form, setForm] = useState({ store_id: "", order_no: "", channel: "direct", status: "paid", customer_name: "", discount: "0", shipping: "0", tax: "0" });
  const [items, setItems] = useState<ItemDraft[]>([blankItem()]);

  const subtotal = items.reduce((sum, i) => sum + num(i.qty) * num(i.price), 0);
  const itemDiscount = items.reduce((sum, i) => sum + num(i.discount), 0);
  const total = subtotal - itemDiscount - num(form.discount) + num(form.shipping) + num(form.tax);

  const updateItem = (index: number, key: keyof ItemDraft, value: string) => {
    setItems((current) => current.map((item, i) => (i === index ? { ...item, [key]: value } : item)));
  };

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/orders", {
        store_id: form.store_id,
        order_no: form.order_no.trim(),
        channel: form.channel,
        status: form.status,
        customer_name: form.customer_name,
        discount: num(form.discount),
        shipping_cost: num(form.shipping),
        tax: num(form.tax),
        items: items
          .filter((i) => i.title.trim())
          .map((i) => ({
            title: i.title.trim(),
            sku: i.sku.trim() || undefined,
            qty: Number.parseInt(i.qty, 10) || 1,
            unit_price: num(i.price),
            discount: num(i.discount),
          })),
      });
      push("Order recorded", "success");
      setOpen(false);
      setItems([blankItem()]);
      setForm({ ...form, order_no: "", customer_name: "" });
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create order");
    } finally {
      setBusy(false);
    }
  };

  const changeStatus = async (order: Order, next: string) => {
    try {
      await api.patch(`/orders/${order.id}/status`, { status: next });
      push(`Order marked ${next}`, "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Status update failed", "error");
    }
  };

  const openDetail = async (order: Order) => {
    try {
      const res = await api.get<Order>(`/orders/${order.id}`);
      setDetail(res.data);
      setShipping({
        carrier: res.data.carrier ?? "",
        tracking_number: res.data.tracking_number ?? "",
        tracking_url: res.data.tracking_url ?? "",
        status: "",
      });
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not load order", "error");
    }
  };

  const saveShipping = async () => {
    if (!detail) return;
    setShippingBusy(true);
    try {
      const res = await api.patch<Order>(`/orders/${detail.id}/shipping`, {
        carrier: shipping.carrier,
        tracking_number: shipping.tracking_number,
        tracking_url: shipping.tracking_url,
        ...(shipping.status ? { status: shipping.status } : {}),
      });
      setDetail(res.data);
      setShipping({ ...shipping, status: "" });
      list.reload();
      push("Shipping details updated", "success");
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not update shipping", "error");
    } finally {
      setShippingBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Orders"
        description="Marketplace and direct orders. Moving an order into a stock-affecting status deducts inventory automatically."
        actions={<Button variant="primary" icon="plus" onClick={() => { setForm({ ...form, store_id: storeId || stores.data?.[0]?.id || "" }); setError(null); setOpen(true); }}>New order</Button>}
      />
      <Card padded={false}>
        <div style={{ padding: "14px 16px 4px" }}>
          <div className="toolbar">
            <select className="select" value={storeId} onChange={(e) => { setStoreId(e.target.value); setPage(1); }}>
              <option value="">All stores</option>
              {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
            <select className="select" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }}>
              <option value="">Any status</option>
              {STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
            </select>
          </div>
        </div>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(o) => o.id}
          onRowClick={(o) => void openDetail(o)}
          empty={<EmptyState icon="orders" title="No orders yet" description="Record marketplace or POS orders to connect revenue with inventory and profit." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>New order</Button>} />}
          columns={[
            { key: "no", header: "Order", render: (o) => <div className="cell-main"><strong className="mono">{o.order_no}</strong><span>{o.store_name} · {o.channel}</span></div> },
            { key: "customer", header: "Customer", render: (o) => o.customer_name || "—" },
            { key: "total", header: "Total", align: "right", className: "num", render: (o) => fmtMoney(o.total, o.currency) },
            { key: "status", header: "Status", render: (o) => (
              <select className="select" style={{ width: 120, padding: "3px 8px", fontSize: 11 }} value={o.status} onClick={(e) => e.stopPropagation()} onChange={(e) => void changeStatus(o, e.target.value)}>
                {STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
              </select>
            ) },
            { key: "date", header: "Ordered", render: (o) => <span className="muted small">{fmtDateTime(o.ordered_at)}</span> },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <div className="row-between muted small">
            <span>{list.meta?.pagination?.total ?? 0} orders</span>
            <div className="row">
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button size="sm" variant="ghost" disabled={page >= (list.meta?.pagination?.total_pages ?? 1)} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        </div>
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="New order" wide footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()}>Create order</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Store">
              <select className="select" value={form.store_id} onChange={(e) => setForm({ ...form, store_id: e.target.value })}>
                <option value="">Select store</option>
                {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </select>
            </Field>
            <Field label="Order number"><input className="input" value={form.order_no} onChange={(e) => setForm({ ...form, order_no: e.target.value })} placeholder="SO-2026-001" /></Field>
            <Field label="Channel"><input className="input" value={form.channel} onChange={(e) => setForm({ ...form, channel: e.target.value })} /></Field>
            <Field label="Status">
              <select className="select" value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
                {STATUSES.map((s) => <option key={s} value={s}>{s}</option>)}
              </select>
            </Field>
            <Field label="Customer" className="span-2"><input className="input" value={form.customer_name} onChange={(e) => setForm({ ...form, customer_name: e.target.value })} /></Field>
          </div>
          <div>
            <div className="row-between" style={{ marginBottom: 6 }}>
              <span className="field-label">Items</span>
              <Button size="sm" variant="ghost" icon="plus" onClick={() => setItems([...items, blankItem()])}>Add item</Button>
            </div>
            <div className="stack-sm">
              {items.map((item, index) => (
                <div className="row" key={index} style={{ alignItems: "flex-end" }}>
                  <Field label="Title" className="spacer"><input className="input" value={item.title} onChange={(e) => updateItem(index, "title", e.target.value)} /></Field>
                  <Field label="SKU"><input className="input" style={{ width: 110 }} value={item.sku} onChange={(e) => updateItem(index, "sku", e.target.value)} /></Field>
                  <Field label="Qty"><input className="input" style={{ width: 70 }} type="number" min="1" value={item.qty} onChange={(e) => updateItem(index, "qty", e.target.value)} /></Field>
                  <Field label="Unit price"><input className="input" style={{ width: 110 }} type="number" min="0" value={item.price} onChange={(e) => updateItem(index, "price", e.target.value)} /></Field>
                  <Field label="Discount"><input className="input" style={{ width: 100 }} type="number" min="0" value={item.discount} onChange={(e) => updateItem(index, "discount", e.target.value)} /></Field>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => setItems(items.filter((_, i) => i !== index))} />
                </div>
              ))}
            </div>
          </div>
          <div className="form-grid">
            <Field label="Order discount"><input className="input" type="number" min="0" value={form.discount} onChange={(e) => setForm({ ...form, discount: e.target.value })} /></Field>
            <Field label="Shipping"><input className="input" type="number" min="0" value={form.shipping} onChange={(e) => setForm({ ...form, shipping: e.target.value })} /></Field>
            <Field label="Tax"><input className="input" type="number" min="0" value={form.tax} onChange={(e) => setForm({ ...form, tax: e.target.value })} /></Field>
            <div className="info-tile"><span>Computed total</span><strong>{fmtMoney(total, "IDR")}</strong></div>
          </div>
        </div>
      </Modal>

      <Modal open={!!detail} onClose={() => setDetail(null)} title={`Order ${detail?.order_no ?? ""}`} wide footer={<Button onClick={() => setDetail(null)}>Close</Button>}>
        {detail && (
          <div className="stack">
            <div className="info-grid">
              <div className="info-tile"><span>Total</span><strong>{fmtMoney(detail.total, detail.currency)}</strong></div>
              <div className="info-tile"><span>COGS</span><strong>{fmtMoney(detail.cogs, detail.currency)}</strong></div>
              <div className="info-tile"><span>Status</span><strong><Badge tone={statusTone(detail.status)}>{detail.status}</Badge></strong></div>
              <div className="info-tile"><span>Ordered</span><strong>{fmtDateTime(detail.ordered_at)}</strong></div>
            </div>
            <div className="grid grid-2">
              <div className="kv-list">
                <div className="kv"><span>Carrier</span><strong>{detail.carrier || "—"}</strong></div>
                <div className="kv"><span>Tracking</span><strong className="mono">{detail.tracking_number || "—"}</strong></div>
                <div className="kv"><span>Shipped</span><strong>{fmtDateTime(detail.shipped_at)}</strong></div>
                <div className="kv"><span>Delivered</span><strong>{fmtDateTime(detail.delivered_at)}</strong></div>
                {detail.tracking_url && (
                  <div className="kv"><span>Tracking link</span><strong><a href={detail.tracking_url} target="_blank" rel="noreferrer noopener">Open</a></strong></div>
                )}
              </div>
              <div className="stack-sm">
                <div className="form-grid">
                  <Field label="Carrier"><input className="input" value={shipping.carrier} onChange={(e) => setShipping({ ...shipping, carrier: e.target.value })} placeholder="JNE / SiCepat / DHL" /></Field>
                  <Field label="Tracking number"><input className="input" value={shipping.tracking_number} onChange={(e) => setShipping({ ...shipping, tracking_number: e.target.value })} /></Field>
                  <Field label="Set status">
                    <select className="select" value={shipping.status} onChange={(e) => setShipping({ ...shipping, status: e.target.value })}>
                      <option value="">Keep current</option>
                      <option value="shipped">Shipped</option>
                      <option value="completed">Completed</option>
                    </select>
                  </Field>
                  <Field label="Tracking URL"><input className="input" value={shipping.tracking_url} onChange={(e) => setShipping({ ...shipping, tracking_url: e.target.value })} placeholder="https://…" /></Field>
                </div>
                <Button variant="primary" size="sm" loading={shippingBusy} onClick={() => void saveShipping()}>Save shipping</Button>
              </div>
            </div>
            <DataTable
              rows={detail.items ?? []}
              rowKey={(i) => i.id ?? i.title}
              empty={<p className="muted small">No line items.</p>}
              columns={[
                { key: "title", header: "Item", render: (i: OrderItem) => i.title },
                { key: "sku", header: "SKU", render: (i) => <span className="mono tiny">{i.sku || "—"}</span> },
                { key: "qty", header: "Qty", align: "right", render: (i) => i.qty },
                { key: "price", header: "Price", align: "right", render: (i) => fmtMoney(i.unit_price, detail.currency) },
                { key: "total", header: "Total", align: "right", render: (i) => fmtMoney(i.total ?? i.qty * i.unit_price, detail.currency) },
              ]}
            />
          </div>
        )}
      </Modal>
    </>
  );
}

interface LineDraft {
  title: string;
  sku: string;
  qty: string;
  cost: string;
}

export function PurchasesPage() {
  const { push } = useToast();
  const stores = useQuery<Store[]>("/stores");
  const list = useQuery<Purchase[]>("/purchases?per_page=50");
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [form, setForm] = useState({ purchase_no: "", supplier: "", store_id: "", shipping: "0", tax: "0" });
  const [lines, setLines] = useState<LineDraft[]>([{ title: "", sku: "", qty: "1", cost: "0" }]);

  const updateLine = (index: number, key: keyof LineDraft, value: string) => {
    setLines((current) => current.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  };

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/purchases", {
        purchase_no: form.purchase_no.trim(),
        supplier: form.supplier,
        store_id: form.store_id || undefined,
        shipping_cost: num(form.shipping),
        tax: num(form.tax),
        items: lines
          .filter((l) => l.title.trim())
          .map((l) => ({
            title: l.title.trim(),
            sku: l.sku.trim() || undefined,
            qty: Number.parseInt(l.qty, 10) || 1,
            unit_cost: num(l.cost),
          })),
      });
      push("Purchase created", "success");
      setOpen(false);
      setLines([{ title: "", sku: "", qty: "1", cost: "0" }]);
      setForm({ ...form, purchase_no: "", supplier: "" });
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create purchase");
    } finally {
      setBusy(false);
    }
  };

  const act = async (purchase: Purchase, verb: "receive" | "cancel") => {
    try {
      await api.post(`/purchases/${purchase.id}/${verb}`);
      push(`Purchase ${verb}d`, "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Action failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Purchases"
        description="Supplier purchasing and stock receipts. Receiving a purchase increases on-hand inventory at the moving average cost."
        actions={<Button variant="primary" icon="plus" onClick={() => { setError(null); setOpen(true); }}>New purchase</Button>}
      />
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(p) => p.id}
          empty={<EmptyState icon="purchases" title="No purchases recorded" description="Create a purchase to track supplier costs and receive stock." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>New purchase</Button>} />}
          columns={[
            { key: "no", header: "Purchase", render: (p) => <div className="cell-main"><strong className="mono">{p.purchase_no}</strong><span>{p.supplier || "No supplier"}</span></div> },
            { key: "total", header: "Total", align: "right", className: "num", render: (p) => fmtMoney(p.total, p.currency) },
            { key: "status", header: "Status", render: (p) => <Badge tone={statusTone(p.status)} dot>{p.status}</Badge> },
            { key: "ordered", header: "Ordered", render: (p) => <span className="muted small">{fmtDateTime(p.ordered_at)}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (p) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  {p.status !== "received" && p.status !== "canceled" && (
                    <Button size="sm" variant="primary" onClick={() => void act(p, "receive")}>Receive</Button>
                  )}
                  {p.status !== "canceled" && <Button size="sm" variant="ghost" onClick={() => void act(p, "cancel")}>Cancel</Button>}
                </div>
              ),
            },
          ]}
        />
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="New purchase" wide footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()}>Create purchase</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Purchase number"><input className="input" value={form.purchase_no} onChange={(e) => setForm({ ...form, purchase_no: e.target.value })} /></Field>
            <Field label="Supplier"><input className="input" value={form.supplier} onChange={(e) => setForm({ ...form, supplier: e.target.value })} /></Field>
            <Field label="Receive into store">
              <select className="select" value={form.store_id} onChange={(e) => setForm({ ...form, store_id: e.target.value })}>
                <option value="">Assign on receipt</option>
                {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </select>
            </Field>
            <Field label="Shipping"><input className="input" type="number" min="0" value={form.shipping} onChange={(e) => setForm({ ...form, shipping: e.target.value })} /></Field>
            <Field label="Tax"><input className="input" type="number" min="0" value={form.tax} onChange={(e) => setForm({ ...form, tax: e.target.value })} /></Field>
          </div>
          <div>
            <div className="row-between" style={{ marginBottom: 6 }}>
              <span className="field-label">Items</span>
              <Button size="sm" variant="ghost" icon="plus" onClick={() => setLines([...lines, { title: "", sku: "", qty: "1", cost: "0" }])}>Add item</Button>
            </div>
            <div className="stack-sm">
              {lines.map((line, index) => (
                <div className="row" key={index} style={{ alignItems: "flex-end" }}>
                  <Field label="Title" className="spacer"><input className="input" value={line.title} onChange={(e) => updateLine(index, "title", e.target.value)} /></Field>
                  <Field label="SKU"><input className="input" style={{ width: 120 }} value={line.sku} onChange={(e) => updateLine(index, "sku", e.target.value)} /></Field>
                  <Field label="Qty"><input className="input" style={{ width: 70 }} type="number" min="1" value={line.qty} onChange={(e) => updateLine(index, "qty", e.target.value)} /></Field>
                  <Field label="Unit cost"><input className="input" style={{ width: 110 }} type="number" min="0" value={line.cost} onChange={(e) => updateLine(index, "cost", e.target.value)} /></Field>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => setLines(lines.filter((_, i) => i !== index))} />
                </div>
              ))}
            </div>
          </div>
        </div>
      </Modal>
    </>
  );
}

interface SaleLineDraft {
  title: string;
  sku: string;
  qty: string;
  price: string;
  cost: string;
}

export function SalesPage() {
  const { push } = useToast();
  const stores = useQuery<Store[]>("/stores");
  const list = useQuery<Sale[]>("/sales?per_page=50");
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [form, setForm] = useState({ store_id: "", channel: "pos", reference: "", discount: "0", fees: "0" });
  const [lines, setLines] = useState<SaleLineDraft[]>([{ title: "", sku: "", qty: "1", price: "0", cost: "" }]);
  const gross = lines.reduce((sum, l) => sum + num(l.qty) * num(l.price), 0);

  const updateLine = (index: number, key: keyof SaleLineDraft, value: string) => {
    setLines((current) => current.map((line, i) => (i === index ? { ...line, [key]: value } : line)));
  };

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/sales", {
        store_id: form.store_id,
        channel: form.channel,
        reference: form.reference,
        discount: num(form.discount),
        fees: num(form.fees),
        items: lines
          .filter((l) => l.title.trim())
          .map((l) => ({
            title: l.title.trim(),
            sku: l.sku.trim() || undefined,
            qty: Number.parseInt(l.qty, 10) || 1,
            unit_price: num(l.price),
            ...(l.cost.trim() ? { unit_cost: num(l.cost) } : {}),
          })),
      });
      push("Sale recorded", "success");
      setOpen(false);
      setLines([{ title: "", sku: "", qty: "1", price: "0", cost: "" }]);
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not record sale");
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Sales"
        description="POS and marketplace sales with COGS capture. Selling a tracked SKU creates an inventory movement."
        actions={<Button variant="primary" icon="plus" onClick={() => { setForm({ ...form, store_id: stores.data?.[0]?.id ?? "" }); setError(null); setOpen(true); }}>Record sale</Button>}
      />
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(s) => s.id}
          empty={<EmptyState icon="sales" title="No sales recorded" description="Record POS or marketplace sales to build your P&L." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>Record sale</Button>} />}
          columns={[
            { key: "ref", header: "Sale", render: (s) => <div className="cell-main"><strong className="mono">{s.reference || s.id.slice(0, 10)}</strong><span>{s.store_name} · {s.channel}</span></div> },
            { key: "gross", header: "Gross", align: "right", className: "num", render: (s) => fmtMoney(s.gross, s.currency) },
            { key: "net", header: "Net", align: "right", className: "num", render: (s) => fmtMoney(s.net, s.currency) },
            { key: "cogs", header: "COGS", align: "right", className: "num", render: (s) => fmtMoney(s.cogs, s.currency) },
            { key: "fees", header: "Fees", align: "right", className: "num", render: (s) => fmtMoney(s.fees, s.currency) },
            { key: "sold", header: "Sold at", render: (s) => <span className="muted small">{fmtDateTime(s.sold_at)}</span> },
          ]}
        />
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="Record sale" wide footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()}>Record sale</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not record</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Store">
              <select className="select" value={form.store_id} onChange={(e) => setForm({ ...form, store_id: e.target.value })}>
                <option value="">Select store</option>
                {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </select>
            </Field>
            <Field label="Channel"><input className="input" value={form.channel} onChange={(e) => setForm({ ...form, channel: e.target.value })} /></Field>
            <Field label="Reference"><input className="input" value={form.reference} onChange={(e) => setForm({ ...form, reference: e.target.value })} /></Field>
            <Field label="Fees"><input className="input" type="number" min="0" value={form.fees} onChange={(e) => setForm({ ...form, fees: e.target.value })} /></Field>
            <Field label="Discount"><input className="input" type="number" min="0" value={form.discount} onChange={(e) => setForm({ ...form, discount: e.target.value })} /></Field>
            <div className="info-tile"><span>Gross</span><strong>{fmtMoney(gross, "IDR")}</strong></div>
          </div>
          <div className="stack-sm">
            {lines.map((line, index) => (
              <div className="row" key={index} style={{ alignItems: "flex-end" }}>
                <Field label="Title" className="spacer"><input className="input" value={line.title} onChange={(e) => updateLine(index, "title", e.target.value)} /></Field>
                <Field label="SKU"><input className="input" style={{ width: 110 }} value={line.sku} onChange={(e) => updateLine(index, "sku", e.target.value)} /></Field>
                <Field label="Qty"><input className="input" style={{ width: 65 }} type="number" min="1" value={line.qty} onChange={(e) => updateLine(index, "qty", e.target.value)} /></Field>
                <Field label="Unit price"><input className="input" style={{ width: 110 }} type="number" min="0" value={line.price} onChange={(e) => updateLine(index, "price", e.target.value)} /></Field>
                <Field label="Unit cost"><input className="input" style={{ width: 110 }} type="number" min="0" value={line.cost} onChange={(e) => updateLine(index, "cost", e.target.value)} /></Field>
                <Button size="sm" variant="ghost" icon="trash" onClick={() => setLines(lines.filter((_, i) => i !== index))} />
              </div>
            ))}
            <Button size="sm" variant="ghost" icon="plus" onClick={() => setLines([...lines, { title: "", sku: "", qty: "1", price: "0", cost: "" }])}>Add line</Button>
          </div>
        </div>
      </Modal>
    </>
  );
}
