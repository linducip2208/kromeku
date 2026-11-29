import { useEffect, useRef, useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtBytes, fmtDateTime, statusTone, timeAgo } from "../lib/format";
import type { ExportRecord, ImportRecord } from "../lib/types";
import { buildQuery, useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Icon, Modal, PageHeader, ProgressBar } from "../components/ui";
import { useToast } from "../context/ToastContext";

export function ImportsPage() {
  const { push } = useToast();
  const [page, setPage] = useState(1);
  const list = useQuery<ImportRecord[]>(`/imports${buildQuery({ page, per_page: 25 })}`);
  const [open, setOpen] = useState(false);
  const [format, setFormat] = useState<"csv" | "json">("csv");
  const [fileName, setFileName] = useState("products.csv");
  const [content, setContent] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [detail, setDetail] = useState<ImportRecord | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const active = (list.data ?? []).some((i) => i.status === "queued" || i.status === "running");
    if (!active) return;
    const timer = window.setTimeout(() => list.reload(), 3000);
    return () => window.clearTimeout(timer);
  }, [list]);

  const readFile = async (file: File) => {
    const text = await file.text();
    setContent(text);
    setFileName(file.name);
    if (file.name.toLowerCase().endsWith(".json")) setFormat("json");
    if (file.name.toLowerCase().endsWith(".csv")) setFormat("csv");
  };

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/imports", { format, file_name: fileName, content });
      push("Import queued. Progress appears in the table.", "success");
      setOpen(false);
      setContent("");
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Import failed");
    } finally {
      setBusy(false);
    }
  };

  const openDetail = async (record: ImportRecord) => {
    try {
      const res = await api.get<ImportRecord>(`/imports/${record.id}`);
      setDetail(res.data);
    } catch {
      setDetail(record);
    }
  };

  return (
    <>
      <PageHeader
        title="Imports"
        description="Bulk ingest products from CSV or JSON. Files are validated, queued and processed in the background with per-row error reporting."
        actions={<Button variant="primary" icon="imports" onClick={() => { setError(null); setOpen(true); }}>New import</Button>}
      />
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(i) => i.id}
          onRowClick={(i) => void openDetail(i)}
          empty={<EmptyState icon="imports" title="No imports yet" description="Upload a CSV with title,url,price,images columns or a JSON array of products." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>Import a file</Button>} />}
          columns={[
            { key: "file", header: "File", render: (i) => <div className="cell-main"><strong>{i.file_name || "Inline paste"}</strong><span>{i.format.toUpperCase()} · {timeAgo(i.created_at)}</span></div> },
            { key: "status", header: "Status", render: (i) => <Badge tone={statusTone(i.status)} dot>{i.status}</Badge> },
            { key: "progress", header: "Progress", render: (i) => (
              <div style={{ minWidth: 130 }}>
                <ProgressBar value={i.total_rows ? ((i.imported + i.failed) / i.total_rows) * 100 : 0} tone={i.failed > 0 ? "warning" : "accent"} />
                <span className="muted tiny">{i.imported} imported · {i.failed} failed · {i.total_rows} rows</span>
              </div>
            ) },
            { key: "finished", header: "Finished", render: (i) => <span className="muted small">{i.finished_at ? fmtDateTime(i.finished_at) : "—"}</span> },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <div className="row-between muted small">
            <span>{list.meta?.pagination?.total ?? 0} imports</span>
            <div className="row">
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button size="sm" variant="ghost" disabled={page >= (list.meta?.pagination?.total_pages ?? 1)} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        </div>
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="New import" wide footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void submit()} disabled={!content.trim()}>Queue import</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Import rejected</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Format">
              <select className="select" value={format} onChange={(e) => setFormat(e.target.value as "csv" | "json")}>
                <option value="csv">CSV</option>
                <option value="json">JSON</option>
              </select>
            </Field>
            <Field label="File name"><input className="input" value={fileName} onChange={(e) => setFileName(e.target.value)} /></Field>
          </div>
          <div className="dropzone" onClick={() => fileRef.current?.click()}>
            <input ref={fileRef} type="file" accept=".csv,.json,text/csv,application/json" onChange={(e) => { const f = e.target.files?.[0]; if (f) void readFile(f); }} />
            <Icon name="imports" size={18} /> Click to choose a CSV or JSON file (max 10 MB)
          </div>
          <Field label="Or paste content">
            <textarea className="textarea" rows={10} value={content} onChange={(e) => setContent(e.target.value)} placeholder='title,url,price,images\nExample product,https://shop.example.com/p/1,99000,https://shop.example.com/p/1.jpg' />
          </Field>
          <p className="muted tiny">
            CSV columns: title, url, price, original_price, currency, stock, stock_status, sku, external_id, brand, category,
            seller, description, images (pipe separated), source_id. JSON accepts an array or <code>{"{ products: [...] }"}</code>.
          </p>
        </div>
      </Modal>

      <Modal open={!!detail} onClose={() => setDetail(null)} title={`Import ${detail?.id.slice(0, 8) ?? ""}`} wide footer={<Button onClick={() => setDetail(null)}>Close</Button>}>
        {detail && (
          <div className="stack">
            <div className="info-grid">
              <div className="info-tile"><span>Status</span><strong><Badge tone={statusTone(detail.status)}>{detail.status}</Badge></strong></div>
              <div className="info-tile"><span>Imported</span><strong>{detail.imported}</strong></div>
              <div className="info-tile"><span>Failed</span><strong>{detail.failed}</strong></div>
              <div className="info-tile"><span>Total rows</span><strong>{detail.total_rows}</strong></div>
            </div>
            {(detail.errors ?? []).length === 0 ? (
              <p className="muted small">No row errors recorded.</p>
            ) : (
              <DataTable
                rows={detail.errors ?? []}
                rowKey={(e) => `${e.row}-${e.message}`}
                columns={[
                  { key: "row", header: "Row", render: (e) => e.row },
                  { key: "message", header: "Error", render: (e) => e.message },
                ]}
              />
            )}
          </div>
        )}
      </Modal>
    </>
  );
}

export function ExportsPage() {
  const { push } = useToast();
  const [page, setPage] = useState(1);
  const list = useQuery<ExportRecord[]>(`/exports${buildQuery({ page, per_page: 25 })}`);
  const [open, setOpen] = useState(false);
  const [format, setFormat] = useState<"csv" | "json">("csv");
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const active = (list.data ?? []).some((e) => e.status === "queued" || e.status === "running");
    if (!active) return;
    const timer = window.setTimeout(() => list.reload(), 2000);
    return () => window.clearTimeout(timer);
  }, [list]);

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/exports", { format, filters: { q } });
      push("Export queued", "success");
      setOpen(false);
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not queue export");
    } finally {
      setBusy(false);
    }
  };

  const download = async (record: ExportRecord) => {
    try {
      await api.download(`/exports/${record.id}/download`, `products-${record.id}.${record.format}`);
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Download failed", "error");
    }
  };

  const remove = async (record: ExportRecord) => {
    if (!window.confirm("Delete this export file?")) return;
    try {
      await api.del(`/exports/${record.id}`);
      push("Export deleted", "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Delete failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Exports"
        description="Generate downloadable CSV or JSON snapshots of your catalog. Files expire after seven days."
        actions={<Button variant="primary" icon="exports" onClick={() => { setError(null); setOpen(true); }}>New export</Button>}
      />
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(e) => e.id}
          empty={<EmptyState icon="exports" title="No exports yet" description="Create a catalog export to share data or feed another system." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>New export</Button>} />}
          columns={[
            { key: "id", header: "Export", render: (e) => <div className="cell-main"><strong className="mono">{e.id.slice(0, 10)}…</strong><span>{e.format.toUpperCase()} · {fmtBytes(e.file_size)}</span></div> },
            { key: "status", header: "Status", render: (e) => <Badge tone={statusTone(e.status)} dot>{e.status}</Badge> },
            { key: "rows", header: "Rows", align: "right", className: "num", render: (e) => e.row_count },
            { key: "created", header: "Created", render: (e) => <span className="muted small">{fmtDateTime(e.created_at)}</span> },
            { key: "expires", header: "Expires", render: (e) => <span className="muted small">{fmtDateTime(e.expires_at)}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (e) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" disabled={e.status !== "completed"} onClick={() => void download(e)}>Download</Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(e)} />
                </div>
              ),
            },
          ]}
        />
        <div style={{ padding: "0 16px 14px" }}>
          <div className="row-between muted small">
            <span>{list.meta?.pagination?.total ?? 0} exports</span>
            <div className="row">
              <Button size="sm" variant="ghost" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
              <Button size="sm" variant="ghost" disabled={page >= (list.meta?.pagination?.total_pages ?? 1)} onClick={() => setPage(page + 1)}>Next</Button>
            </div>
          </div>
        </div>
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="New export" footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()}>Queue export</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not queue</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Format">
            <select className="select" value={format} onChange={(e) => setFormat(e.target.value as "csv" | "json")}>
              <option value="csv">CSV</option>
              <option value="json">JSON</option>
            </select>
          </Field>
          <Field label="Filter by title / SKU" hint="Leave empty to export the whole catalog.">
            <input className="input" value={q} onChange={(e) => setQ(e.target.value)} />
          </Field>
        </div>
      </Modal>
    </>
  );
}
