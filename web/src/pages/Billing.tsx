import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtBytes, fmtDate, fmtDateTime, fmtMoney, fmtNumber, statusTone } from "../lib/format";
import type { Addon, BillingPreview, CheckoutResult, CreditEntry, Entitlements, Invoice, Payment, Plan, SubscriptionView, UsageSummary } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, CopyButton, DataTable, EmptyState, Field, Kpi, Modal, PageHeader, ProgressBar } from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useAuth } from "../context/AuthContext";

export function BillingPage() {
  const { push } = useToast();
  const { reload } = useAuth();
  const subscription = useQuery<{ subscription: SubscriptionView; entitlements: Entitlements; credits_balance: number; billing_credit_balance?: number }>("/subscriptions");
  const plans = useQuery<Plan[]>("/plans");
  const usage = useQuery<{ usage: UsageSummary; credit_history: CreditEntry[] }>("/usage");
  const invoices = useQuery<Invoice[]>("/invoices?per_page=25");
  const payments = useQuery<Payment[]>("/payments?per_page=25");
  const billingConfig = useQuery<{ tax_rate_percent: number }>("/billing/config");
  const addons = useQuery<Addon[]>("/billing/addons");

  const [checkoutPlan, setCheckoutPlan] = useState<Plan | null>(null);
  const [interval, setInterval] = useState<"monthly" | "yearly">("monthly");
  const [provider, setProvider] = useState("manual");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [result, setResult] = useState<CheckoutResult | null>(null);
  const [invoiceDetail, setInvoiceDetail] = useState<Invoice | null>(null);
  const [preview, setPreview] = useState<BillingPreview | null>(null);
  const [previewBusy, setPreviewBusy] = useState(false);
  const [topup, setTopup] = useState<Addon | null>(null);
  const [topupQty, setTopupQty] = useState(1);

  useEffect(() => {
    if (!checkoutPlan) {
      setPreview(null);
      return;
    }
    let cancelled = false;
    setPreviewBusy(true);
    api
      .get<BillingPreview>(`/billing/change-preview?plan_id=${encodeURIComponent(checkoutPlan.id)}&interval=${interval}`)
      .then((res) => { if (!cancelled) setPreview(res.data); })
      .catch(() => { if (!cancelled) setPreview(null); })
      .finally(() => { if (!cancelled) setPreviewBusy(false); });
    return () => { cancelled = true; };
  }, [checkoutPlan, interval]);

  const current = subscription.data?.subscription;
  const entitlements = subscription.data?.entitlements;
  const summary = usage.data?.usage;

  const startCheckout = async () => {
    if (!checkoutPlan) return;
    setBusy(true);
    setError(null);
    try {
      const res = await api.post<CheckoutResult>("/subscriptions/checkout", {
        plan_id: checkoutPlan.id,
        interval,
        provider,
      });
      setResult(res.data);
      setCheckoutPlan(null);
      subscription.reload();
      invoices.reload();
      usage.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Checkout failed");
    } finally {
      setBusy(false);
    }
  };

  const startTopup = async () => {
    if (!topup) return;
    setBusy(true);
    setError(null);
    try {
      const res = await api.post<CheckoutResult>("/billing/addons/checkout", {
        addon_id: topup.id,
        quantity: topupQty,
        provider,
      });
      setResult(res.data);
      setTopup(null);
      setTopupQty(1);
      subscription.reload();
      invoices.reload();
      usage.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Top-up failed");
    } finally {
      setBusy(false);
    }
  };

  const cancel = async () => {
    if (!window.confirm("Cancel renewal? Access continues until the end of the current period.")) return;
    try {
      await api.post("/subscriptions/cancel");
      push("Cancellation scheduled", "success");
      subscription.reload();
      await reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Cancellation failed", "error");
    }
  };

  const openInvoice = async (invoice: Invoice) => {
    try {
      const res = await api.get<Invoice>(`/invoices/${invoice.id}`);
      setInvoiceDetail(res.data);
    } catch {
      setInvoiceDetail(invoice);
    }
  };

  const metric = (name: string) => summary?.metrics[name];
  const creditUsed = summary?.credits_used_period ?? 0;
  const creditBalance = summary?.credits_balance ?? 0;
  const creditPct = creditUsed + creditBalance > 0 ? Math.round((creditUsed / (creditUsed + creditBalance)) * 100) : 0;

  return (
    <>
      <PageHeader
        title="Subscription & billing"
        description="Plan entitlements, credits, invoices and verified payments. Quotas are enforced by the API on every write."
        actions={current && current.status !== "canceled" && current.plan_id !== "free" ? <Button variant="danger" onClick={() => void cancel()}>Cancel renewal</Button> : undefined}
        meta={
          current && (
            <>
              <Badge tone={statusTone(current.status)} dot>{current.plan_name} · {current.status}</Badge>
              <span className="muted small">
                {current.status === "trialing" ? `Trial ends ${fmtDate(current.trial_ends_at)}` : `Renews ${fmtDate(current.current_period_end)}`}
              </span>
            </>
          )
        }
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Credits balance" value={fmtNumber(subscription.data?.credits_balance)} icon="billing" tone="accent" hint={`${fmtNumber(entitlements?.monthly_credits)} granted per period`} />
        <Kpi label="Products" value={`${fmtNumber(summary?.products.used)} / ${fmtNumber(summary?.products.limit)}`} icon="products" tone="info" />
        <Kpi label="Extractions this month" value={`${fmtNumber(metric("extractions")?.used ?? 0)} / ${fmtNumber(metric("extractions")?.limit ?? entitlements?.max_jobs_per_month)}`} icon="jobs" tone="warning" />
        <Kpi label="Storage" value={summary ? fmtBytes(summary.storage_bytes) : "—"} icon="inventory" tone="neutral" hint={summary ? `Limit ${fmtBytes(summary.storage_limit)}` : undefined} />
        <Kpi label="Account credit" value={fmtMoney(subscription.data?.billing_credit_balance ?? 0, "IDR")} icon="billing" tone="success" hint="Applied to the next invoice" />
      </div>

      <Card title="Plans" subtitle="Upgrades activate on verified payment. Downgrades apply at the end of the current period." className="stack">
        <div className="plan-grid">
          {(plans.data ?? []).map((plan) => {
            const isCurrent = current?.plan_id === plan.id;
            return (
              <div className={`plan-card ${isCurrent ? "current" : ""}`} key={plan.id}>
                <div className="row-between">
                  <span className="plan-name">{plan.name}</span>
                  {isCurrent && <Badge tone="accent">Current</Badge>}
                </div>
                <div className="plan-price">
                  {fmtMoney(plan.price_monthly, plan.currency)}
                  <span> / month</span>
                </div>
                <div className="plan-limits">
                  {fmtNumber(plan.max_products)} products · {fmtNumber(plan.monthly_credits)} credits · {plan.max_seats} seats
                </div>
                <ul className="plan-features">
                  {plan.features.slice(0, 6).map((f) => <li key={f}>{f.replace(/_/g, " ")}</li>)}
                </ul>
                <div style={{ marginTop: "auto" }}>
                  <Button
                    variant={isCurrent ? "ghost" : "primary"}
                    size="sm"
                    disabled={isCurrent}
                    onClick={() => {
                      setCheckoutPlan(plan);
                      setInterval("monthly");
                      setProvider("manual");
                      setError(null);
                    }}
                  >
                    {isCurrent ? "Active plan" : plan.price_monthly === 0 ? "Switch to Free" : "Choose plan"}
                  </Button>
                </div>
              </div>
            );
          })}
        </div>
      </Card>

      {(addons.data?.length ?? 0) > 0 && (
        <Card title="Credit top-ups" subtitle="One-time packs. Credits are added after a verified payment and never expire with the plan." style={{ marginTop: 16 }}>
          <div className="plan-grid">
            {(addons.data ?? []).map((addon) => (
              <div className="plan-card" key={addon.id}>
                <div className="row-between">
                  <span className="plan-name">{addon.name}</span>
                  <Badge tone="accent">+{fmtNumber(addon.credits)}</Badge>
                </div>
                <div className="plan-price">
                  {fmtMoney(addon.price, addon.currency)}
                  <span> one-time</span>
                </div>
                <p className="muted small" style={{ minHeight: 34 }}>{addon.description}</p>
                <Button variant="primary" onClick={() => { setError(null); setTopup(addon); setTopupQty(1); }}>Buy credits</Button>
              </div>
            ))}
          </div>
        </Card>
      )}

      <div className="grid grid-side" style={{ marginTop: 16 }}>
        <Card title="Invoices" padded={false}>
          <DataTable
            rows={invoices.data ?? []}
            loading={invoices.loading}
            error={invoices.error?.message}
            rowKey={(i) => i.id}
            onRowClick={(i) => void openInvoice(i)}
            empty={<EmptyState icon="billing" title="No invoices" description="Invoices are generated for paid plans and renewals." />}
            columns={[
              { key: "number", header: "Invoice", render: (i) => <span className="mono small">{i.number}</span> },
              { key: "total", header: "Total", align: "right", render: (i) => fmtMoney(i.total, i.currency) },
              { key: "status", header: "Status", render: (i) => <Badge tone={statusTone(i.status)} dot>{i.status}</Badge> },
              { key: "issued", header: "Issued", render: (i) => <span className="muted small">{fmtDate(i.issued_at)}</span> },
            ]}
          />
        </Card>

        <Card title="Usage this period" subtitle={summary ? `${summary.period_start} → ${summary.period_end}` : undefined}>
          <div className="stack">
            {[
              { label: "Products", used: summary?.products.used, limit: summary?.products.limit },
              { label: "Extractions", used: metric("extractions")?.used, limit: metric("extractions")?.limit },
              { label: "Credits", used: creditUsed, limit: creditUsed + creditBalance, pct: creditPct },
              { label: "Storage", used: summary?.storage_bytes, limit: summary?.storage_limit },
            ].map((row) => {
              const pct = row.pct ?? (row.used !== undefined && row.limit ? Math.min(100, Math.round((row.used / row.limit) * 100)) : 0);
              return (
                <div key={row.label}>
                  <div className="row-between small" style={{ marginBottom: 4 }}>
                    <span>{row.label}</span>
                    <span className="muted">
                      {row.label === "Storage"
                        ? `${fmtBytes(row.used)} / ${fmtBytes(row.limit)}`
                        : row.label === "Credits"
                          ? `${fmtNumber(summary?.credits_used_period ?? 0)} used · ${fmtNumber(summary?.credits_balance)} left`
                          : `${fmtNumber(row.used)} / ${fmtNumber(row.limit)}`}
                    </span>
                  </div>
                  <ProgressBar value={pct} tone={pct > 90 ? "danger" : pct > 70 ? "warning" : "accent"} />
                </div>
              );
            })}
          </div>
          <div className="divider" style={{ margin: "14px 0" }} />
          <h3 className="field-label">Credit history</h3>
          <div className="stack-sm" style={{ marginTop: 6 }}>
            {(usage.data?.credit_history ?? []).slice(0, 8).map((entry) => (
              <div className="row-between small" key={entry.id}>
                <span className="muted">{entry.reason.replace(/_/g, " ")}</span>
                <span style={{ color: entry.delta >= 0 ? "var(--success)" : "var(--danger)" }}>
                  {entry.delta >= 0 ? "+" : ""}{entry.delta}
                </span>
              </div>
            ))}
            {(usage.data?.credit_history ?? []).length === 0 && <p className="muted small">No credit activity yet.</p>}
          </div>
        </Card>
      </div>

      <Card title="Payments" subtitle="Only verified payments or signed gateway webhooks can mark an invoice paid." className="stack" style={{ marginTop: 16 }}>
        <DataTable
          rows={payments.data ?? []}
          loading={payments.loading}
          rowKey={(p) => p.id}
          empty={<p className="muted small">No payments recorded.</p>}
          columns={[
            { key: "invoice", header: "Invoice", render: (p) => <span className="mono small">{p.invoice_number}</span> },
            { key: "provider", header: "Provider", render: (p) => <Badge tone="neutral">{p.provider}</Badge> },
            { key: "amount", header: "Amount", align: "right", render: (p) => fmtMoney(p.amount, p.currency) },
            { key: "status", header: "Status", render: (p) => <Badge tone={statusTone(p.status)} dot>{p.status}</Badge> },
            { key: "verified", header: "Verified", render: (p) => <span className="muted small">{fmtDateTime(p.verified_at)}</span> },
          ]}
        />
      </Card>

      <Modal
        open={!!checkoutPlan}
        onClose={() => setCheckoutPlan(null)}
        title={`Choose ${checkoutPlan?.name ?? ""}`}
        description="A payment is required before a paid plan activates. Invoices can be settled by bank transfer or a configured gateway."
        footer={<><Button onClick={() => setCheckoutPlan(null)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void startCheckout()}>Continue</Button></>}
      >
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Checkout failed</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Billing interval">
            <select className="select" value={interval} onChange={(e) => setInterval(e.target.value as "monthly" | "yearly")}>
              <option value="monthly">Monthly</option>
              <option value="yearly">Yearly</option>
            </select>
          </Field>
          <Field label="Payment provider" hint="Only providers configured on the server are accepted; others return a clear validation error.">
            <select className="select" value={provider} onChange={(e) => setProvider(e.target.value)}>
              <option value="manual">Manual bank transfer (verified by platform admin)</option>
              <option value="midtrans">Midtrans</option>
              <option value="xendit">Xendit</option>
              <option value="hmac">Signed webhook bridge</option>
            </select>
          </Field>
          <div className="info-tile">
            <span>Amount due</span>
            {previewBusy && !preview ? (
              <strong className="muted small">Calculating…</strong>
            ) : preview ? (
              <>
                <strong>{fmtMoney(preview.total, preview.currency)}</strong>
                <p className="muted small" style={{ marginTop: 6 }}>
                  {fmtMoney(preview.subtotal, preview.currency)} − credit {fmtMoney(preview.credit_applied, preview.currency)}
                  {preview.tax > 0 ? ` + tax ${fmtMoney(preview.tax, preview.currency)}` : ""}
                </p>
                {preview.credit_applied > 0 && (
                  <p className="muted tiny" style={{ marginTop: 4 }}>
                    Unused time {fmtMoney(preview.unused_amount, preview.currency)} · account credit {fmtMoney(preview.available_credit, preview.currency)}
                  </p>
                )}
                <p className="muted tiny" style={{ marginTop: 4 }}>{preview.message}</p>
              </>
            ) : (
              (() => {
                const base = checkoutPlan ? (interval === "yearly" ? checkoutPlan.price_yearly : checkoutPlan.price_monthly) : 0;
                const rate = billingConfig.data?.tax_rate_percent ?? 0;
                const tax = Math.round(base * rate) / 100;
                const total = Math.round((base + tax) * 100) / 100;
                return (
                  <>
                    <strong>{checkoutPlan ? fmtMoney(total, checkoutPlan.currency) : "—"}</strong>
                    {rate > 0 && (
                      <p className="muted small" style={{ marginTop: 6 }}>
                        {fmtMoney(base, checkoutPlan?.currency ?? "IDR")} + {rate}% tax {fmtMoney(tax, checkoutPlan?.currency ?? "IDR")}
                      </p>
                    )}
                  </>
                );
              })()
            )}
          </div>
          <p className="muted tiny">
            Yearly billing is prepaid for twelve months. Downgrades take effect at the end of the current period.
          </p>
        </div>
      </Modal>

      <Modal open={!!topup} onClose={() => setTopup(null)} title={`Buy ${topup?.name ?? "credits"}`}
        description="A one-time invoice. Credits appear in the balance as soon as a payment is verified."
        footer={<><Button onClick={() => setTopup(null)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void startTopup()}>Create invoice</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Top-up failed</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Packs" hint={`${fmtNumber(topup?.credits ?? 0)} credits per pack`}>
            <select className="select" value={topupQty} onChange={(e) => setTopupQty(Number(e.target.value))}>
              {[1, 2, 3, 5, 10].map((n) => <option key={n} value={n}>{n} pack{n > 1 ? "s" : ""}</option>)}
            </select>
          </Field>
          <Field label="Payment provider">
            <select className="select" value={provider} onChange={(e) => setProvider(e.target.value)}>
              <option value="manual">Manual bank transfer (verified by platform admin)</option>
              <option value="midtrans">Midtrans</option>
              <option value="xendit">Xendit</option>
              <option value="hmac">Signed webhook bridge</option>
            </select>
          </Field>
          <div className="info-tile">
            <span>Total</span>
            <strong>{topup ? fmtMoney(Math.round(topup.price * topupQty * (1 + (billingConfig.data?.tax_rate_percent ?? 0) / 100)), topup.currency) : "—"}</strong>
            <p className="muted tiny" style={{ marginTop: 4 }}>
              {fmtNumber((topup?.credits ?? 0) * topupQty)} credits · tax follows the workspace configuration
            </p>
          </div>
        </div>
      </Modal>

      <Modal open={!!result} onClose={() => setResult(null)} title={result?.scheduled ? "Plan change scheduled" : "Complete your payment"} footer={<Button onClick={() => setResult(null)}>Close</Button>}>
        {result && (
          <div className="stack">
            {result.message && <p className="small">{result.message}</p>}
            {result.invoice && (
              <div className="kv-list">
                <div className="kv"><span>Invoice</span><strong className="mono">{result.invoice.number}</strong></div>
                <div className="kv"><span>Total</span><strong>{fmtMoney(result.invoice.total, result.invoice.currency)}</strong></div>
                <div className="kv"><span>Status</span><strong><Badge tone={statusTone(result.invoice.status)}>{result.invoice.status}</Badge></strong></div>
                <div className="kv"><span>Due</span><strong>{fmtDate(result.invoice.due_at)}</strong></div>
              </div>
            )}
            {result.checkout?.instructions && (
              <div className="info-tile">
                <span>Payment instructions</span>
                <strong>{result.checkout.instructions.message}</strong>
                <p className="muted small" style={{ marginTop: 6 }}>Reference: <span className="mono">{result.checkout.instructions.invoice}</span></p>
                <CopyButton value={result.checkout.instructions.invoice ?? ""} label="Copy reference" />
              </div>
            )}
            {result.checkout?.redirect_url && (
              <a className="btn btn-primary" href={result.checkout.redirect_url} target="_blank" rel="noreferrer noopener">
                Open payment page
              </a>
            )}
            <p className="muted tiny">
              Activation occurs automatically after a verified payment. Manual transfers are verified by a platform administrator.
            </p>
          </div>
        )}
      </Modal>

      <Modal open={!!invoiceDetail} onClose={() => setInvoiceDetail(null)} title={`Invoice ${invoiceDetail?.number ?? ""}`} wide footer={<><Button icon="exports" onClick={() => { if (invoiceDetail) void api.download(`/invoices/${invoiceDetail.id}/pdf`, `${invoiceDetail.number}.pdf`); }}>Download PDF</Button><Button onClick={() => setInvoiceDetail(null)}>Close</Button></>}>
        {invoiceDetail && (
          <div className="stack">
            <div className="info-grid">
              <div className="info-tile"><span>Subtotal</span><strong>{fmtMoney(invoiceDetail.subtotal, invoiceDetail.currency)}</strong></div>
              {(invoiceDetail.credit_applied ?? 0) > 0 && <div className="info-tile"><span>Credit applied</span><strong>−{fmtMoney(invoiceDetail.credit_applied ?? 0, invoiceDetail.currency)}</strong></div>}
              {invoiceDetail.tax > 0 && <div className="info-tile"><span>Tax</span><strong>{fmtMoney(invoiceDetail.tax, invoiceDetail.currency)}</strong></div>}
              <div className="info-tile"><span>Total</span><strong>{fmtMoney(invoiceDetail.total, invoiceDetail.currency)}</strong></div>
              <div className="info-tile"><span>Status</span><strong><Badge tone={statusTone(invoiceDetail.status)}>{invoiceDetail.status}</Badge></strong></div>
              <div className="info-tile"><span>Period</span><strong>{fmtDate(invoiceDetail.period_start)} → {fmtDate(invoiceDetail.period_end)}</strong></div>
              <div className="info-tile"><span>Paid</span><strong>{fmtDateTime(invoiceDetail.paid_at)}</strong></div>
            </div>
            <DataTable
              rows={invoiceDetail.items ?? []}
              rowKey={(i) => i.id}
              empty={<p className="muted small">No line items.</p>}
              columns={[
                { key: "desc", header: "Description", render: (i) => i.description },
                { key: "qty", header: "Qty", align: "right", render: (i) => i.quantity },
                { key: "amount", header: "Amount", align: "right", render: (i) => fmtMoney(i.amount, invoiceDetail.currency) },
              ]}
            />
            <h3 className="field-label">Payments</h3>
            <DataTable
              rows={invoiceDetail.payments ?? []}
              rowKey={(p) => p.id}
              empty={<p className="muted small">No payment attempts.</p>}
              columns={[
                { key: "provider", header: "Provider", render: (p) => p.provider },
                { key: "status", header: "Status", render: (p) => <Badge tone={statusTone(p.status)}>{p.status}</Badge> },
                { key: "amount", header: "Amount", align: "right", render: (p) => fmtMoney(p.amount, p.currency) },
                { key: "verified", header: "Verified", render: (p) => <span className="muted small">{fmtDateTime(p.verified_at)}</span> },
              ]}
            />
          </div>
        )}
      </Modal>
    </>
  );
}
