import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDate, fmtDateTime, fmtMoney, fmtNumber, statusTone } from "../lib/format";
import type { PlatformStats, PlatformTenant } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Kpi, Modal, PageHeader, Tabs } from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useSearchParams } from "react-router-dom";
import { useAuth } from "../context/AuthContext";

interface PlatformInvoice {
  id: string;
  tenant_id: string;
  tenant_name: string;
  number: string;
  status: string;
  currency: string;
  total: number;
  description: string;
  issued_at: string;
  paid_at?: string;
}

interface PlatformPayment {
  id: string;
  tenant_id: string;
  tenant_name: string;
  invoice_id: string;
  invoice_number: string;
  provider: string;
  provider_ref: string;
  method: string;
  amount: number;
  currency: string;
  status: string;
  created_at: string;
}

export function PlatformPage() {
  const { isPlatformAdmin } = useAuth();
  const { push } = useToast();
  const [params] = useSearchParams();
  const requestedTab = params.get("tab");
  const [tab, setTab] = useState<"tenants" | "billing" | "system">(
    requestedTab === "billing" || requestedTab === "system" ? requestedTab : "tenants",
  );
  useEffect(() => {
    if (requestedTab === "billing" || requestedTab === "system" || requestedTab === "tenants") {
      setTab(requestedTab);
    }
  }, [requestedTab]);
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("");
  const stats = useQuery<PlatformStats>("/platform/stats");
  const tenants = useQuery<PlatformTenant[]>(`/platform/tenants${buildQuery({ q, status, per_page: 50 })}`);
  const invoices = useQuery<PlatformInvoice[]>("/platform/invoices?per_page=50");
  const payments = useQuery<PlatformPayment[]>("/platform/payments?status=pending");
  const system = useQuery<{ database_ok: boolean; queue: { queued: number; running: number; dead: number }; failed_jobs_24h: number; webhook_errors_24h: number; server_time: string }>("/platform/system");

  const [suspendTarget, setSuspendTarget] = useState<PlatformTenant | null>(null);
  const [reason, setReason] = useState("");
  const [planTarget, setPlanTarget] = useState<PlatformTenant | null>(null);
  const [planId, setPlanId] = useState("business");
  const [planInterval, setPlanInterval] = useState("monthly");
  const [planReason, setPlanReason] = useState("");
  const [payTarget, setPayTarget] = useState<PlatformPayment | null>(null);
  const [evidence, setEvidence] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  if (!isPlatformAdmin) {
    return <EmptyState icon="platform" title="Platform access only" description="This console is restricted to platform super administrators." />;
  }

  const act = async (fn: () => Promise<unknown>, message: string) => {
    setBusy(true);
    setError(null);
    try {
      await fn();
      push(message, "success");
      tenants.reload();
      stats.reload();
      invoices.reload();
      payments.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Action failed");
    } finally {
      setBusy(false);
    }
  };

  const s = stats.data;

  return (
    <>
      <PageHeader
        title="Platform console"
        description="Super-admin operations across every tenant: lifecycle, plans, invoices, payment verification and system health."
        actions={<Button icon="refresh" onClick={() => { stats.reload(); tenants.reload(); system.reload(); }}>Refresh</Button>}
        meta={s && <Badge tone="accent">{s.tenants} tenants · MRR {fmtMoney(s.mrr, "IDR")}</Badge>}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Tenants" value={fmtNumber(s?.tenants)} icon="stores" tone="accent" hint={`${s?.new_tenants_30d ?? 0} new in 30 days`} />
        <Kpi label="MRR" value={fmtMoney(s?.mrr, "IDR")} icon="billing" tone="success" hint={`ARR ${fmtMoney(s?.arr, "IDR")}`} />
        <Kpi label="Active" value={fmtNumber(s?.active_tenants)} icon="check" tone="info" hint={`${s?.suspended_tenants ?? 0} suspended`} />
        <Kpi label="Open invoices" value={fmtNumber(s?.open_invoices)} icon="sales" tone="warning" hint={`Outstanding ${fmtMoney(s?.outstanding_amount, "IDR")}`} />
        <Kpi label="Products (all)" value={fmtNumber(s?.products)} icon="products" tone="neutral" />
        <Kpi label="Dead jobs" value={fmtNumber(s?.jobs?.dead ?? 0)} icon="alert" tone={(s?.jobs?.dead ?? 0) > 0 ? "danger" : "neutral"} />
      </div>

      <div className="row" style={{ justifyContent: "space-between", marginBottom: 12 }}>
        <Tabs
          tabs={[
            { id: "tenants", label: "Tenants", count: s?.tenants },
            { id: "billing", label: "Billing", count: payments.data?.length },
            { id: "system", label: "System" },
          ]}
          active={tab}
          onChange={setTab}
        />
      </div>

      {tab === "tenants" && (
        <Card padded={false}>
          <div style={{ padding: "14px 16px 4px" }}>
            <div className="toolbar">
              <input className="input search" placeholder="Search tenant name or slug…" value={q} onChange={(e) => setQ(e.target.value)} />
              <select className="select" value={status} onChange={(e) => setStatus(e.target.value)}>
                <option value="">Any status</option>
                <option value="active">Active</option>
                <option value="suspended">Suspended</option>
                <option value="closed">Closed</option>
              </select>
            </div>
          </div>
          <DataTable
            rows={tenants.data ?? []}
            loading={tenants.loading}
            error={tenants.error?.message}
            rowKey={(t) => t.id}
            empty={<EmptyState icon="stores" title="No tenants" description="Tenants appear after registration." />}
            columns={[
              { key: "tenant", header: "Tenant", render: (t) => <div className="cell-main"><strong>{t.name}</strong><span className="mono">{t.slug}</span></div> },
              { key: "plan", header: "Plan", render: (t) => <div className="cell-main"><strong>{t.plan_name}</strong><span>{t.subscription_status} · {t.billing_interval}</span></div> },
              { key: "status", header: "Status", render: (t) => <Badge tone={statusTone(t.status)} dot>{t.status}</Badge> },
              { key: "products", header: "Products", align: "right", render: (t) => fmtNumber(t.products) },
              { key: "users", header: "Users", align: "right", render: (t) => t.users },
              { key: "credits", header: "Credits", align: "right", render: (t) => fmtNumber(t.credits) },
              { key: "mrr", header: "MRR", align: "right", render: (t) => fmtMoney(t.mrr, "IDR") },
              { key: "created", header: "Created", render: (t) => <span className="muted small">{fmtDate(t.created_at)}</span> },
              {
                key: "actions",
                header: "",
                align: "right",
                render: (t) => (
                  <div className="row" style={{ justifyContent: "flex-end", gap: 3 }}>
                    {t.status === "active" ? (
                      <Button size="sm" variant="ghost" onClick={() => { setReason(""); setSuspendTarget(t); setError(null); }}>Suspend</Button>
                    ) : (
                      <Button size="sm" variant="ghost" onClick={() => void act(() => api.post(`/platform/tenants/${t.id}/reactivate`), "Tenant reactivated")}>Reactivate</Button>
                    )}
                    <Button size="sm" variant="ghost" onClick={() => { setPlanTarget(t); setPlanId(t.plan); setPlanReason(""); setError(null); }}>Plan</Button>
                  </div>
                ),
              },
            ]}
          />
        </Card>
      )}

      {tab === "billing" && (
        <div className="stack">
          <Card title="Pending manual payments" subtitle="Verify bank transfers with evidence. Verification activates the plan and marks the invoice paid." padded={false}>
            <DataTable
              rows={payments.data ?? []}
              loading={payments.loading}
              rowKey={(p) => p.id}
              empty={<p className="muted small" style={{ padding: 14 }}>No pending payments.</p>}
              columns={[
                { key: "invoice", header: "Invoice", render: (p) => <span className="mono small">{p.invoice_number}</span> },
                { key: "tenant", header: "Tenant", render: (p) => p.tenant_name },
                { key: "provider", header: "Provider", render: (p) => <Badge tone="neutral">{p.provider}</Badge> },
                { key: "amount", header: "Amount", align: "right", render: (p) => fmtMoney(p.amount, p.currency) },
                { key: "created", header: "Created", render: (p) => <span className="muted small">{fmtDateTime(p.created_at)}</span> },
                { key: "actions", header: "", align: "right", render: (p) => (
                  <Button size="sm" variant="primary" onClick={() => { setPayTarget(p); setEvidence(""); setError(null); }}>Verify</Button>
                ) },
              ]}
            />
          </Card>
          <Card title="Invoices across tenants" padded={false}>
            <DataTable
              rows={invoices.data ?? []}
              loading={invoices.loading}
              rowKey={(i) => i.id}
              empty={<p className="muted small" style={{ padding: 14 }}>No invoices.</p>}
              columns={[
                { key: "number", header: "Invoice", render: (i) => <span className="mono small">{i.number}</span> },
                { key: "tenant", header: "Tenant", render: (i) => i.tenant_name },
                { key: "total", header: "Total", align: "right", render: (i) => fmtMoney(i.total, i.currency) },
                { key: "status", header: "Status", render: (i) => <Badge tone={statusTone(i.status)} dot>{i.status}</Badge> },
                { key: "issued", header: "Issued", render: (i) => <span className="muted small">{fmtDate(i.issued_at)}</span> },
              ]}
            />
          </Card>
        </div>
      )}

      {tab === "system" && (
        <div className="grid grid-2">
          <Card title="System health">
            <div className="kv-list">
              <div className="kv"><span>Database</span><strong><Badge tone={system.data?.database_ok ? "success" : "danger"}>{system.data?.database_ok ? "connected" : "unavailable"}</Badge></strong></div>
              <div className="kv"><span>Queue queued</span><strong>{system.data?.queue.queued ?? "—"}</strong></div>
              <div className="kv"><span>Queue running</span><strong>{system.data?.queue.running ?? "—"}</strong></div>
              <div className="kv"><span>Dead letters</span><strong>{system.data?.queue.dead ?? "—"}</strong></div>
              <div className="kv"><span>Failed jobs (24h)</span><strong>{system.data?.failed_jobs_24h ?? "—"}</strong></div>
              <div className="kv"><span>Webhook errors (24h)</span><strong>{system.data?.webhook_errors_24h ?? "—"}</strong></div>
              <div className="kv"><span>Server time</span><strong>{fmtDateTime(system.data?.server_time)}</strong></div>
            </div>
          </Card>
          <Card title="Usage this month">
            <div className="kv-list">
              <div className="kv"><span>Extractions</span><strong>{fmtNumber(s?.usage_this_month.extractions)}</strong></div>
              <div className="kv"><span>Credits consumed</span><strong>{fmtNumber(s?.usage_this_month.credits_consumed)}</strong></div>
            </div>
            <div className="divider" style={{ margin: "12px 0" }} />
            <h3 className="field-label">Plan mix</h3>
            <div className="stack-sm" style={{ marginTop: 8 }}>
              {(s?.plan_mix ?? []).map((p) => (
                <div className="row-between small" key={p.plan_id}>
                  <span>{p.plan}</span>
                  <span className="muted">{p.count} tenants · {fmtMoney(p.mrr, "IDR")}</span>
                </div>
              ))}
            </div>
          </Card>
        </div>
      )}

      <Modal open={!!suspendTarget} onClose={() => setSuspendTarget(null)} title={`Suspend ${suspendTarget?.name ?? ""}`} footer={<><Button onClick={() => setSuspendTarget(null)}>Cancel</Button><Button variant="danger" loading={busy} onClick={() => {
        if (!suspendTarget) return;
        void act(async () => {
          await api.post(`/platform/tenants/${suspendTarget.id}/suspend`, { reason });
          setSuspendTarget(null);
        }, "Tenant suspended");
      }}>Suspend tenant</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Action failed</strong><p>{error}</p></div></div>}
        <Field label="Reason" hint="Recorded in the platform audit trail and shown to support staff.">
          <textarea className="textarea" rows={3} value={reason} onChange={(e) => setReason(e.target.value)} />
        </Field>
      </Modal>

      <Modal open={!!planTarget} onClose={() => setPlanTarget(null)} title={`Plan override — ${planTarget?.name ?? ""}`} footer={<><Button onClick={() => setPlanTarget(null)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => {
        if (!planTarget) return;
        void act(async () => {
          await api.post(`/platform/tenants/${planTarget.id}/plan`, { plan_id: planId, interval: planInterval, reason: planReason });
          setPlanTarget(null);
        }, "Plan override applied");
      }}>Apply override</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Action failed</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Plan">
            <select className="select" value={planId} onChange={(e) => setPlanId(e.target.value)}>
              {["free", "pro", "business", "enterprise"].map((p) => <option key={p} value={p}>{p}</option>)}
            </select>
          </Field>
          <Field label="Interval">
            <select className="select" value={planInterval} onChange={(e) => setPlanInterval(e.target.value)}>
              <option value="monthly">Monthly</option>
              <option value="yearly">Yearly</option>
            </select>
          </Field>
          <Field label="Audit reason" hint="Required. Comped plans grant credits immediately and do not create an invoice.">
            <textarea className="textarea" rows={2} value={planReason} onChange={(e) => setPlanReason(e.target.value)} />
          </Field>
        </div>
      </Modal>

      <Modal open={!!payTarget} onClose={() => setPayTarget(null)} title="Verify manual payment" footer={<><Button onClick={() => setPayTarget(null)}>Cancel</Button><Button variant="success" loading={busy} onClick={() => {
        if (!payTarget) return;
        void act(async () => {
          await api.post(`/platform/payments/${payTarget.id}/verify`, { tenant_id: payTarget.tenant_id, evidence });
          setPayTarget(null);
        }, "Payment verified and invoice paid");
      }}>Verify payment</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Verification failed</strong><p>{error}</p></div></div>}
        {payTarget && (
          <div className="stack">
            <div className="kv-list">
              <div className="kv"><span>Invoice</span><strong className="mono">{payTarget.invoice_number}</strong></div>
              <div className="kv"><span>Tenant</span><strong>{payTarget.tenant_name}</strong></div>
              <div className="kv"><span>Amount</span><strong>{fmtMoney(payTarget.amount, payTarget.currency)}</strong></div>
            </div>
            <Field label="Evidence" hint="Bank reference, transfer receipt ID or verification note.">
              <input className="input" value={evidence} onChange={(e) => setEvidence(e.target.value)} />
            </Field>
            <p className="muted tiny">This action is audited. Only verify payments you have confirmed with the bank or gateway.</p>
          </div>
        )}
      </Modal>
    </>
  );
}
