import { useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { api, ApiError } from "../lib/api";
import { fmtDate, fmtDateTime, fmtNumber, statusTone } from "../lib/format";
import type { Campaign, PlanningSummary, PlanningTask, Product, PublishSchedule, User, WooStore } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Kpi, Modal, PageHeader, ProgressBar, Tabs } from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useAuth } from "../context/AuthContext";

type Tab = "calendar" | "campaigns" | "tasks";

function toLocalInput(date: Date) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function defaultRunAt() {
  return toLocalInput(new Date(Date.now() + 60 * 60 * 1000));
}

export function PlanningPage() {
  const { push } = useToast();
  const { can, user } = useAuth();
  const canWrite = can("planning:write");
  const [params, setParams] = useSearchParams();
  const initialTab = (params.get("tab") as Tab) || "calendar";
  const [tab, setTabState] = useState<Tab>(["calendar", "campaigns", "tasks"].includes(initialTab) ? initialTab : "calendar");
  const setTab = (next: Tab) => {
    setTabState(next);
    const p = new URLSearchParams(params);
    p.set("tab", next);
    setParams(p, { replace: true });
  };

  const summary = useQuery<PlanningSummary>("/planning/summary");
  const schedules = useQuery<PublishSchedule[]>("/planning/schedules");
  const campaigns = useQuery<Campaign[]>("/planning/campaigns");
  const tasks = useQuery<PlanningTask[]>("/planning/tasks");
  const products = useQuery<Product[]>("/products?per_page=100");
  const stores = useQuery<WooStore[]>("/woocommerce/stores");
  const members = useQuery<{ users: User[] }>("/users");

  const [scheduleOpen, setScheduleOpen] = useState(false);
  const [scheduleForm, setScheduleForm] = useState({ product_id: "", store_id: "", campaign_id: "", run_at: defaultRunAt() });
  const [campaignOpen, setCampaignOpen] = useState(false);
  const [campaignForm, setCampaignForm] = useState({ name: "", description: "", status: "active", starts_on: "", ends_on: "", target_margin_pct: 0 });
  const [detail, setDetail] = useState<Campaign | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  const [addIDs, setAddIDs] = useState<string[]>([]);
  const [taskOpen, setTaskOpen] = useState(false);
  const [taskForm, setTaskForm] = useState({ title: "", description: "", assignee_id: "", due_at: "", priority: "normal" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const activeProducts = useMemo(() => (products.data ?? []).filter((p) => !p.deleted_at), [products.data]);

  const reloadAll = () => {
    summary.reload();
    schedules.reload();
    campaigns.reload();
    tasks.reload();
  };

  const createSchedule = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/planning/schedules", {
        product_id: scheduleForm.product_id,
        store_id: scheduleForm.store_id,
        campaign_id: scheduleForm.campaign_id || undefined,
        run_at: new Date(scheduleForm.run_at).toISOString(),
      });
      push("Publish scheduled", "success");
      setScheduleOpen(false);
      setScheduleForm({ product_id: "", store_id: "", campaign_id: "", run_at: defaultRunAt() });
      reloadAll();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not schedule this publish");
    } finally {
      setBusy(false);
    }
  };

  const cancelSchedule = async (item: PublishSchedule) => {
    if (!window.confirm(`Cancel the scheduled publish of ${item.product_title}?`)) return;
    try {
      await api.patch(`/planning/schedules/${item.id}`, { status: "canceled" });
      push("Schedule canceled", "success");
      reloadAll();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not cancel", "error");
    }
  };

  const runNow = async (item: PublishSchedule) => {
    try {
      await api.patch(`/planning/schedules/${item.id}`, { run_at: new Date().toISOString() });
      push("Moved to the next dispatch window", "success");
      reloadAll();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not reschedule", "error");
    }
  };

  const createCampaign = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/planning/campaigns", campaignForm);
      push("Campaign created", "success");
      setCampaignOpen(false);
      setCampaignForm({ name: "", description: "", status: "active", starts_on: "", ends_on: "", target_margin_pct: 0 });
      campaigns.reload();
      summary.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create campaign");
    } finally {
      setBusy(false);
    }
  };

  const openCampaign = async (campaign: Campaign) => {
    try {
      const res = await api.get<Campaign>(`/planning/campaigns/${campaign.id}`);
      setDetail(res.data);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not load campaign", "error");
    }
  };

  const addProducts = async () => {
    if (!detail || addIDs.length === 0) return;
    setBusy(true);
    try {
      await api.post(`/planning/campaigns/${detail.id}/products`, { product_ids: addIDs });
      push(`${addIDs.length} product(s) added`, "success");
      setAddOpen(false);
      setAddIDs([]);
      await openCampaign(detail);
      campaigns.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not add products", "error");
    } finally {
      setBusy(false);
    }
  };

  const removeProduct = async (productID: string) => {
    if (!detail) return;
    try {
      await api.del(`/planning/campaigns/${detail.id}/products/${productID}`);
      await openCampaign(detail);
      campaigns.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not remove product", "error");
    }
  };

  const createTask = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/planning/tasks", {
        ...taskForm,
        due_at: taskForm.due_at ? new Date(taskForm.due_at).toISOString() : undefined,
      });
      push("Task created", "success");
      setTaskOpen(false);
      setTaskForm({ title: "", description: "", assignee_id: "", due_at: "", priority: "normal" });
      tasks.reload();
      summary.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create task");
    } finally {
      setBusy(false);
    }
  };

  const setTaskStatus = async (task: PlanningTask, status: string) => {
    try {
      await api.patch(`/planning/tasks/${task.id}`, { status });
      tasks.reload();
      summary.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not update task", "error");
    }
  };

  const detailProductIDs = new Set((detail?.products ?? []).map((p) => p.product_id));

  return (
    <>
      <PageHeader
        title="Planning"
        description="Campaigns, scheduled publishing and team tasks. Scheduled items go through the same preflight as a manual publish."
        actions={canWrite ? (
          <Button variant="primary" icon="plus" onClick={() => {
            setError(null);
            if (tab === "campaigns") setCampaignOpen(true);
            else if (tab === "tasks") setTaskOpen(true);
            else setScheduleOpen(true);
          }}>
            {tab === "campaigns" ? "New campaign" : tab === "tasks" ? "New task" : "Schedule publish"}
          </Button>
        ) : undefined}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Scheduled publishes" value={fmtNumber(summary.data?.scheduled)} icon="jobs" tone="accent" hint="Waiting or running" />
        <Kpi label="Active campaigns" value={fmtNumber(summary.data?.active_campaigns)} icon="exports" tone="info" />
        <Kpi label="Open tasks" value={fmtNumber(summary.data?.open_tasks)} icon="users" tone="warning" />
        <Kpi label="Overdue tasks" value={fmtNumber(summary.data?.overdue_tasks)} icon="alert" tone={summary.data?.overdue_tasks ? "danger" : "success"} />
      </div>

      <Tabs
        tabs={[
          { id: "calendar", label: "Publish calendar", count: schedules.data?.length },
          { id: "campaigns", label: "Campaigns", count: campaigns.data?.length },
          { id: "tasks", label: "Tasks", count: tasks.data?.filter((t) => t.status === "open").length },
        ]}
        active={tab}
        onChange={setTab}
      />

      {tab === "calendar" && (
        <Card title="Scheduled publishing" padded={false} className="stack" style={{ marginTop: 12 }}>
          <DataTable
            rows={schedules.data ?? []}
            loading={schedules.loading}
            error={schedules.error?.message}
            rowKey={(s) => s.id}
            empty={<EmptyState icon="jobs" title="Nothing scheduled" description="Plan a launch by scheduling products to one or many stores." />}
            columns={[
              { key: "when", header: "Run at", render: (s) => <div className="cell-main"><strong>{fmtDateTime(s.run_at)}</strong><span>{s.campaign_name || "No campaign"}</span></div> },
              { key: "product", header: "Product", render: (s) => s.product_title },
              { key: "store", header: "Store", render: (s) => s.store_name },
              { key: "status", header: "Status", render: (s) => (
                <div className="cell-main">
                  <Badge tone={statusTone(s.status)} dot>{s.status}</Badge>
                  {s.last_error && <span className="muted tiny">{s.last_error}</span>}
                </div>
              ) },
              { key: "actions", header: "", align: "right", render: (s) => canWrite && ["scheduled", "failed", "canceled"].includes(s.status) ? (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" onClick={() => void runNow(s)}>Run next</Button>
                  {s.status !== "canceled" && <Button size="sm" variant="ghost" onClick={() => void cancelSchedule(s)}>Cancel</Button>}
                </div>
              ) : null },
            ]}
          />
        </Card>
      )}

      {tab === "campaigns" && (
        <div className="grid grid-2" style={{ marginTop: 12 }}>
          {(campaigns.data ?? []).map((campaign) => (
            <Card key={campaign.id} title={campaign.name} subtitle={campaign.description || "No description"}>
              <div className="row-between" style={{ marginBottom: 10 }}>
                <Badge tone={statusTone(campaign.status)} dot>{campaign.status}</Badge>
                <span className="muted small">
                  {campaign.starts_on ? fmtDate(campaign.starts_on) : "—"} → {campaign.ends_on ? fmtDate(campaign.ends_on) : "—"}
                </span>
              </div>
              <ProgressBar value={campaign.product_count ? Math.round((campaign.published_count / campaign.product_count) * 100) : 0} />
              <p className="muted small" style={{ marginTop: 8 }}>
                {campaign.published_count} of {campaign.product_count} products published
                {campaign.target_margin_pct > 0 ? ` · target margin ${campaign.target_margin_pct}%` : ""}
              </p>
              <div className="row" style={{ marginTop: 12 }}>
                <Button size="sm" onClick={() => void openCampaign(campaign)}>Open</Button>
              </div>
            </Card>
          ))}
          {!campaigns.loading && (campaigns.data?.length ?? 0) === 0 && (
            <Card><EmptyState icon="exports" title="No campaigns" description="Group products into a launch or seasonal campaign." /></Card>
          )}
        </div>
      )}

      {tab === "tasks" && (
        <Card title="Team tasks" padded={false} style={{ marginTop: 12 }}>
          <DataTable
            rows={tasks.data ?? []}
            loading={tasks.loading}
            error={tasks.error?.message}
            rowKey={(t) => t.id}
            empty={<EmptyState icon="users" title="No tasks" description="Assign review or publishing work to your team." />}
            columns={[
              { key: "task", header: "Task", render: (t) => <div className="cell-main"><strong>{t.title}</strong><span>{t.description || "—"}</span></div> },
              { key: "assignee", header: "Assignee", render: (t) => t.assignee || <span className="muted">Unassigned</span> },
              { key: "due", header: "Due", render: (t) => t.due_at ? <span className={new Date(t.due_at) < new Date() && t.status === "open" ? "text-danger" : ""}>{fmtDateTime(t.due_at)}</span> : <span className="muted">—</span> },
              { key: "priority", header: "Priority", render: (t) => <Badge tone={t.priority === "high" ? "danger" : t.priority === "low" ? "neutral" : "warning"}>{t.priority}</Badge> },
              { key: "status", header: "Status", render: (t) => <Badge tone={statusTone(t.status)} dot>{t.status}</Badge> },
              { key: "actions", header: "", align: "right", render: (t) => canWrite && t.status === "open" ? (
                <Button size="sm" variant="ghost" onClick={() => void setTaskStatus(t, "done")}>Complete</Button>
              ) : null },
            ]}
          />
        </Card>
      )}

      <Modal open={scheduleOpen} onClose={() => setScheduleOpen(false)} title="Schedule a publish"
        description="The product is published with the store's default status at the chosen time."
        footer={<><Button onClick={() => setScheduleOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void createSchedule()} disabled={!scheduleForm.product_id || !scheduleForm.store_id}>Schedule</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not schedule</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Product">
            <select className="select" value={scheduleForm.product_id} onChange={(e) => setScheduleForm({ ...scheduleForm, product_id: e.target.value })}>
              <option value="">Select a product…</option>
              {activeProducts.map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}
            </select>
          </Field>
          <Field label="Store">
            <select className="select" value={scheduleForm.store_id} onChange={(e) => setScheduleForm({ ...scheduleForm, store_id: e.target.value })}>
              <option value="">Select a store…</option>
              {(stores.data ?? []).map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
          </Field>
          <Field label="Campaign (optional)">
            <select className="select" value={scheduleForm.campaign_id} onChange={(e) => setScheduleForm({ ...scheduleForm, campaign_id: e.target.value })}>
              <option value="">No campaign</option>
              {(campaigns.data ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </Field>
          <Field label="Run at" hint="Your local time. Scheduling requires the Pro plan or higher.">
            <input className="input" type="datetime-local" value={scheduleForm.run_at} onChange={(e) => setScheduleForm({ ...scheduleForm, run_at: e.target.value })} />
          </Field>
        </div>
      </Modal>

      <Modal open={campaignOpen} onClose={() => setCampaignOpen(false)} title="New campaign"
        footer={<><Button onClick={() => setCampaignOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void createCampaign()} disabled={campaignForm.name.trim().length < 2}>Create</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Name"><input className="input" value={campaignForm.name} onChange={(e) => setCampaignForm({ ...campaignForm, name: e.target.value })} placeholder="12.12 Flash Sale" /></Field>
          <Field label="Description"><input className="input" value={campaignForm.description} onChange={(e) => setCampaignForm({ ...campaignForm, description: e.target.value })} /></Field>
          <div className="grid grid-2">
            <Field label="Starts on"><input className="input" type="date" value={campaignForm.starts_on} onChange={(e) => setCampaignForm({ ...campaignForm, starts_on: e.target.value })} /></Field>
            <Field label="Ends on"><input className="input" type="date" value={campaignForm.ends_on} onChange={(e) => setCampaignForm({ ...campaignForm, ends_on: e.target.value })} /></Field>
          </div>
          <div className="grid grid-2">
            <Field label="Status">
              <select className="select" value={campaignForm.status} onChange={(e) => setCampaignForm({ ...campaignForm, status: e.target.value })}>
                {["draft", "active", "completed", "archived"].map((s) => <option key={s} value={s}>{s}</option>)}
              </select>
            </Field>
            <Field label="Target margin %"><input className="input" type="number" min="0" value={campaignForm.target_margin_pct} onChange={(e) => setCampaignForm({ ...campaignForm, target_margin_pct: Number(e.target.value) })} /></Field>
          </div>
        </div>
      </Modal>

      <Modal open={!!detail} onClose={() => setDetail(null)} wide title={detail?.name ?? "Campaign"}
        footer={<><Button onClick={() => setDetail(null)}>Close</Button>{canWrite && <Button variant="primary" onClick={() => { setAddIDs([]); setAddOpen(true); }}>Add products</Button>}</>}>
        {detail && (
          <div className="stack">
            <div className="row-between">
              <div className="row">
                <Badge tone={statusTone(detail.status)} dot>{detail.status}</Badge>
                <span className="muted small">{detail.product_count} products · {detail.published_count} published</span>
              </div>
              <span className="muted small">{detail.starts_on ? fmtDate(detail.starts_on) : "—"} → {detail.ends_on ? fmtDate(detail.ends_on) : "—"}</span>
            </div>
            <DataTable
              rows={detail.products ?? []}
              rowKey={(p) => p.product_id}
              empty={<p className="muted small">No products yet. Add products to plan this campaign.</p>}
              columns={[
                { key: "title", header: "Product", render: (p) => p.title },
                { key: "price", header: "Catalog price", align: "right", render: (p) => `${p.currency} ${fmtNumber(p.price)}` },
                { key: "status", header: "Status", render: (p) => <Badge tone={statusTone(p.status)}>{p.status}</Badge> },
                { key: "actions", header: "", align: "right", render: (p) => canWrite ? <Button size="sm" variant="ghost" onClick={() => void removeProduct(p.product_id)}>Remove</Button> : null },
              ]}
            />
          </div>
        )}
      </Modal>

      <Modal open={addOpen} onClose={() => setAddOpen(false)} wide title="Add products to campaign"
        footer={<><Button onClick={() => setAddOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void addProducts()} disabled={addIDs.length === 0}>Add {addIDs.length || ""}</Button></>}>
        <div className="stack" style={{ maxHeight: "55vh", overflowY: "auto" }}>
          {activeProducts.filter((p) => !detailProductIDs.has(p.id)).map((p) => (
            <label className="checkline" key={p.id}>
              <input type="checkbox" checked={addIDs.includes(p.id)} onChange={() => setAddIDs((cur) => cur.includes(p.id) ? cur.filter((id) => id !== p.id) : [...cur, p.id])} />
              <span>{p.title}<span className="muted tiny" style={{ display: "block" }}>{p.currency} {fmtNumber(p.price ?? 0)}</span></span>
            </label>
          ))}
          {activeProducts.length === 0 && <p className="muted small">No products in the catalog yet.</p>}
        </div>
      </Modal>

      <Modal open={taskOpen} onClose={() => setTaskOpen(false)} title="New task"
        footer={<><Button onClick={() => setTaskOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void createTask()} disabled={taskForm.title.trim().length < 2}>Create task</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Title"><input className="input" value={taskForm.title} onChange={(e) => setTaskForm({ ...taskForm, title: e.target.value })} placeholder="Review prices before launch" /></Field>
          <Field label="Description"><input className="input" value={taskForm.description} onChange={(e) => setTaskForm({ ...taskForm, description: e.target.value })} /></Field>
          <div className="grid grid-2">
            <Field label="Assignee">
              <select className="select" value={taskForm.assignee_id} onChange={(e) => setTaskForm({ ...taskForm, assignee_id: e.target.value })}>
                <option value="">Unassigned</option>
                {(members.data?.users ?? []).map((u) => <option key={u.id} value={u.id}>{u.name}{u.id === user?.id ? " (you)" : ""}</option>)}
              </select>
            </Field>
            <Field label="Priority">
              <select className="select" value={taskForm.priority} onChange={(e) => setTaskForm({ ...taskForm, priority: e.target.value })}>
                {["low", "normal", "high"].map((p) => <option key={p} value={p}>{p}</option>)}
              </select>
            </Field>
          </div>
          <Field label="Due"><input className="input" type="datetime-local" value={taskForm.due_at} onChange={(e) => setTaskForm({ ...taskForm, due_at: e.target.value })} /></Field>
        </div>
      </Modal>
    </>
  );
}
