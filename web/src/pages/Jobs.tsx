import { useEffect, useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, statusTone, timeAgo } from "../lib/format";
import type { Job, JobStats } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Kpi, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

export function JobsPage() {
  const { push } = useToast();
  const [status, setStatus] = useState("");
  const [type, setType] = useState("");
  const [page, setPage] = useState(1);
  const [openJob, setOpenJob] = useState<Job | null>(null);
  const list = useQuery<Job[]>(`/extraction-jobs${buildQuery({ status, type, page, per_page: 25 })}`);
  const stats = useQuery<JobStats>("/extraction-jobs/stats");

  useEffect(() => {
    const timer = window.setInterval(() => {
      list.reload();
      stats.reload();
    }, 5000);
    return () => window.clearInterval(timer);
  }, [list, stats]);

  const act = async (job: Job, action: "cancel" | "retry") => {
    try {
      await api.post(`/extraction-jobs/${job.id}/${action}`);
      push(`Job ${action === "cancel" ? "canceled" : "requeued"}`, "success");
      list.reload();
      stats.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Action failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Extraction jobs"
        description="Durable queue with exponential backoff, tenant concurrency caps and dead-letter handling. This view refreshes every 5 seconds."
        actions={<Button icon="refresh" onClick={() => { list.reload(); stats.reload(); }}>Refresh</Button>}
        meta={<Badge tone={statusTone(stats.data?.running ? "running" : "queued")} dot>{stats.data?.running ?? 0} running · {stats.data?.queued ?? 0} queued</Badge>}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Queued" value={stats.data?.queued ?? 0} icon="history" tone="info" hint={`Oldest wait ${stats.data?.oldest_queued_seconds ?? 0}s`} />
        <Kpi label="Running" value={stats.data?.running ?? 0} icon="jobs" tone="accent" />
        <Kpi label="Succeeded" value={stats.data?.succeeded ?? 0} icon="check" tone="success" />
        <Kpi label="Dead letters" value={stats.data?.dead ?? 0} icon="alert" tone={stats.data && stats.data.dead > 0 ? "danger" : "neutral"} />
      </div>

      <Card padded={false}>
        <div style={{ padding: "14px 16px 4px" }}>
          <div className="toolbar">
            <select className="select" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }}>
              <option value="">Any status</option>
              <option value="queued">Queued</option>
              <option value="running">Running</option>
              <option value="succeeded">Succeeded</option>
              <option value="failed">Failed</option>
              <option value="dead">Dead</option>
              <option value="canceled">Canceled</option>
            </select>
            <select className="select" value={type} onChange={(e) => { setType(e.target.value); setPage(1); }}>
              <option value="">All job types</option>
              <option value="extraction.url">extraction.url</option>
            </select>
          </div>
        </div>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(j) => j.id}
          onRowClick={(j) => setOpenJob(j)}
          empty={<EmptyState icon="jobs" title="No extraction jobs" description="Queue product URLs from the extension or the batch API to see them here." />}
          columns={[
            { key: "id", header: "Job", render: (j) => <span className="mono tiny">{j.id.slice(0, 10)}…</span> },
            { key: "type", header: "Type", render: (j) => <span className="mono small">{j.type}</span> },
            { key: "status", header: "Status", render: (j) => <Badge tone={statusTone(j.status)} dot>{j.status}</Badge> },
            { key: "attempts", header: "Attempts", align: "center", render: (j) => <span className="num">{j.attempts}/{j.max_attempts}</span> },
            { key: "session", header: "Session", render: (j) => <span className="mono tiny">{j.session_id ? `${j.session_id.slice(0, 8)}…` : "—"}</span> },
            { key: "queued", header: "Created", render: (j) => <span className="muted small">{timeAgo(j.created_at)}</span> },
            { key: "error", header: "Last error", render: (j) => <span className="muted small ellipsis" style={{ maxWidth: 240, display: "inline-block" }}>{j.last_error ?? "—"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (j) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  {["queued", "running", "failed"].includes(j.status) && (
                    <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); void act(j, "cancel"); }}>Cancel</Button>
                  )}
                  {["dead", "failed", "canceled"].includes(j.status) && (
                    <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); void act(j, "retry"); }}>Retry</Button>
                  )}
                </div>
              ),
            },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <div className="row-between muted small">
            <span>{list.meta?.pagination?.total ?? 0} jobs · page {page} of {list.meta?.pagination?.total_pages ?? 1}</span>
            <div className="row">
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button size="sm" variant="ghost" disabled={page >= (list.meta?.pagination?.total_pages ?? 1)} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        </div>
      </Card>

      <Modal open={!!openJob} onClose={() => setOpenJob(null)} title="Job detail" wide footer={<Button onClick={() => setOpenJob(null)}>Close</Button>}>
        {openJob && (
          <div className="stack">
            <div className="kv-list">
              <div className="kv"><span>ID</span><strong className="mono">{openJob.id}</strong></div>
              <div className="kv"><span>Status</span><strong><Badge tone={statusTone(openJob.status)}>{openJob.status}</Badge></strong></div>
              <div className="kv"><span>Queue</span><strong>{openJob.queue}</strong></div>
              <div className="kv"><span>Attempts</span><strong>{openJob.attempts} of {openJob.max_attempts}</strong></div>
              <div className="kv"><span>Run at</span><strong>{fmtDateTime(openJob.run_at)}</strong></div>
              <div className="kv"><span>Finished</span><strong>{fmtDateTime(openJob.finished_at)}</strong></div>
            </div>
            {openJob.last_error && (
              <div>
                <h3 className="field-label">Last error</h3>
                <pre className="json-block">{openJob.last_error}</pre>
              </div>
            )}
            <div>
              <h3 className="field-label">Payload</h3>
              <pre className="json-block">{JSON.stringify(openJob.payload, null, 2)}</pre>
            </div>
            {Boolean(openJob.result) && (
              <div>
                <h3 className="field-label">Result</h3>
                <pre className="json-block">{JSON.stringify(openJob.result, null, 2)}</pre>
              </div>
            )}
          </div>
        )}
      </Modal>
    </>
  );
}

interface SessionRow {
  id: string;
  mode: string;
  status: string;
  page_url?: string;
  total: number;
  succeeded: number;
  failed: number;
  created_at: string;
  finished_at?: string;
}

export function HistoryPage() {
  const { push } = useToast();
  const [status, setStatus] = useState("");
  const [page, setPage] = useState(1);
  const [openId, setOpenId] = useState<string | null>(null);
  const [detail, setDetail] = useState<{ session: SessionRow; jobs: Job[] } | null>(null);
  const list = useQuery<SessionRow[]>(`/extractions/history${buildQuery({ status, page, per_page: 25 })}`);
  const pagination = list.meta?.pagination;

  const openSession = async (id: string) => {
    setOpenId(id);
    setDetail(null);
    try {
      const res = await api.get<{ session: SessionRow; jobs: Job[] }>(`/extractions/sessions/${id}`);
      setDetail(res.data);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not load session", "error");
    }
  };

  const action = async (id: string, verb: "pause" | "resume" | "cancel") => {
    try {
      await api.post(`/extractions/sessions/${id}/${verb}`);
      push(`Session ${verb}d`, "success");
      list.reload();
      if (openId === id) await openSession(id);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Action failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Extraction history"
        description="Every synchronous and batch extraction is grouped into a session with success/failure counters."
        actions={<Button icon="refresh" onClick={() => list.reload()}>Refresh</Button>}
      />
      <Card padded={false}>
        <div style={{ padding: "14px 16px 4px" }}>
          <div className="toolbar">
            <select className="select" value={status} onChange={(e) => { setStatus(e.target.value); setPage(1); }}>
              <option value="">Any status</option>
              <option value="pending">Pending</option>
              <option value="running">Running</option>
              <option value="paused">Paused</option>
              <option value="completed">Completed</option>
              <option value="failed">Failed</option>
              <option value="canceled">Canceled</option>
            </select>
          </div>
        </div>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(s) => s.id}
          onRowClick={(s) => void openSession(s.id)}
          empty={<EmptyState icon="history" title="No extraction sessions yet" description="Sessions are created by single extractions and batch jobs." />}
          columns={[
            { key: "id", header: "Session", render: (s) => <span className="mono tiny">{s.id.slice(0, 10)}…</span> },
            { key: "mode", header: "Mode", render: (s) => <Badge tone="neutral">{s.mode}</Badge> },
            { key: "status", header: "Status", render: (s) => <Badge tone={statusTone(s.status)} dot>{s.status}</Badge> },
            { key: "progress", header: "Progress", render: (s) => <span className="num small">{s.succeeded + s.failed}/{s.total}</span> },
            { key: "ok", header: "Succeeded", align: "right", render: (s) => <span className="num">{s.succeeded}</span> },
            { key: "failed", header: "Failed", align: "right", render: (s) => <span className="num" style={{ color: s.failed ? "var(--danger)" : undefined }}>{s.failed}</span> },
            { key: "created", header: "Started", render: (s) => <span className="muted small">{timeAgo(s.created_at)}</span> },
            { key: "url", header: "Page", render: (s) => <span className="muted tiny ellipsis" style={{ maxWidth: 220, display: "inline-block" }}>{s.page_url || "Batch"}</span> },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <div className="row-between muted small">
            <span>{pagination?.total ?? 0} sessions</span>
            <div className="row">
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button size="sm" variant="ghost" disabled={page >= (pagination?.total_pages ?? 1)} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        </div>
      </Card>

      <Modal open={!!openId} onClose={() => setOpenId(null)} title="Session detail" wide footer={<Button onClick={() => setOpenId(null)}>Close</Button>}>
        {!detail ? (
          <p className="muted small">Loading…</p>
        ) : (
          <div className="stack">
            <div className="kv-list">
              <div className="kv"><span>Session</span><strong className="mono">{detail.session.id}</strong></div>
              <div className="kv"><span>Status</span><strong><Badge tone={statusTone(detail.session.status)}>{detail.session.status}</Badge></strong></div>
              <div className="kv"><span>Mode</span><strong>{detail.session.mode}</strong></div>
              <div className="kv"><span>Progress</span><strong>{detail.session.succeeded} succeeded · {detail.session.failed} failed · {detail.session.total} total</strong></div>
              <div className="kv"><span>Started</span><strong>{fmtDateTime(detail.session.created_at)}</strong></div>
            </div>
            <div className="row">
              {["running", "pending"].includes(detail.session.status) && (
                <Button size="sm" onClick={() => void action(detail.session.id, "pause")}>Pause</Button>
              )}
              {detail.session.status === "paused" && (
                <Button size="sm" variant="primary" onClick={() => void action(detail.session.id, "resume")}>Resume</Button>
              )}
              {!["completed", "canceled"].includes(detail.session.status) && (
                <Button size="sm" variant="danger" onClick={() => void action(detail.session.id, "cancel")}>Cancel remaining</Button>
              )}
            </div>
            <DataTable
              rows={detail.jobs}
              rowKey={(j) => j.id}
              empty={<p className="muted small">No jobs for this session.</p>}
              columns={[
                { key: "id", header: "Job", render: (j) => <span className="mono tiny">{j.id.slice(0, 10)}…</span> },
                { key: "status", header: "Status", render: (j) => <Badge tone={statusTone(j.status)}>{j.status}</Badge> },
                { key: "attempts", header: "Attempts", align: "center", render: (j) => `${j.attempts}/${j.max_attempts}` },
                { key: "error", header: "Error", render: (j) => <span className="muted tiny">{j.last_error || "—"}</span> },
              ]}
            />
          </div>
        )}
      </Modal>
    </>
  );
}
