import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, fmtNumber, statusTone, timeAgo } from "../lib/format";
import type { AdapterHealth, ConnectorInfo, Source } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Field, Icon, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

interface FormState {
  id?: string;
  name: string;
  connector: string;
  base_url: string;
  external_ref: string;
  status: string;
  config: string;
}

const blank: FormState = { name: "", connector: "auto", base_url: "", external_ref: "", status: "active", config: "" };

export function SourcesPage() {
  const { push } = useToast();
  const sources = useQuery<Source[]>("/sources");
  const connectors = useQuery<ConnectorInfo[]>("/connectors");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<FormState>(blank);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [testResult, setTestResult] = useState<Record<string, string> | null>(null);
  const [testing, setTesting] = useState<string | null>(null);

  const openCreate = () => {
    setForm(blank);
    setError(null);
    setOpen(true);
  };

  const openEdit = (source: Source) => {
    setForm({
      id: source.id,
      name: source.name,
      connector: source.connector,
      base_url: source.base_url,
      external_ref: source.external_ref ?? "",
      status: source.status,
      config: source.config ? JSON.stringify(source.config, null, 2) : "",
    });
    setError(null);
    setOpen(true);
  };

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      let config: unknown = undefined;
      if (form.config.trim()) {
        try {
          config = JSON.parse(form.config);
        } catch {
          throw new Error("Connector configuration must be valid JSON");
        }
      }
      const payload = {
        name: form.name.trim(),
        connector: form.connector,
        base_url: form.base_url.trim(),
        external_ref: form.external_ref.trim(),
        status: form.status,
        ...(config !== undefined ? { config } : {}),
      };
      if (form.id) await api.patch(`/sources/${form.id}`, payload);
      else await api.post("/sources", payload);
      push(form.id ? "Source updated" : "Source created", "success");
      setOpen(false);
      sources.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : err instanceof Error ? err.message : "Could not save source");
    } finally {
      setBusy(false);
    }
  };

  const remove = async (source: Source) => {
    if (!window.confirm(`Delete source "${source.name}"? Products keep their data but lose the source link.`)) return;
    try {
      await api.del(`/sources/${source.id}`);
      push("Source deleted", "success");
      sources.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Delete failed", "error");
    }
  };

  const test = async (source: Source) => {
    setTesting(source.id);
    setTestResult(null);
    try {
      const res = await api.post<{ reachable: boolean; status_code: number; final_url: string; page_title?: string; detected?: string; product_detected: boolean; warnings?: string[] }>(`/sources/${source.id}/test`);
      const data = res.data;
      setTestResult({
        source: source.name,
        reachable: data.reachable ? "Yes" : "No",
        status: String(data.status_code),
        final_url: data.final_url,
        detected: data.detected ?? "none",
        product: data.product_detected ? "Product data detected" : "No product data on the base URL",
        ...(data.warnings?.length ? { warnings: data.warnings.join(" · ") } : {}),
      });
      sources.reload();
    } catch (err) {
      setTestResult({ source: source.name, reachable: "No", error: err instanceof ApiError ? err.message : "Test failed" });
    } finally {
      setTesting(null);
    }
  };

  return (
    <>
      <PageHeader
        title="Sources"
        description="Sources bind a website to a connector. The generic connector covers most public storefronts; a custom connector accepts CSS selector rules."
        actions={<Button variant="primary" icon="plus" onClick={openCreate}>Add source</Button>}
        meta={<Badge tone="neutral">{sources.data?.length ?? 0} sources</Badge>}
      />

      <Card padded={false}>
        <DataTable
          rows={sources.data ?? []}
          loading={sources.loading}
          error={sources.error?.message}
          rowKey={(s) => s.id}
          empty={
            <EmptyState
              icon="sources"
              title="No sources configured"
              description="Add your storefront or marketplace domain to attribute products and scope extraction jobs."
              action={<Button size="sm" variant="primary" onClick={openCreate}>Add your first source</Button>}
            />
          }
          columns={[
            {
              key: "name",
              header: "Source",
              render: (s) => (
                <div className="cell-main">
                  <strong>{s.name}</strong>
                  <span className="mono">{s.base_url}</span>
                </div>
              ),
            },
            { key: "connector", header: "Connector", render: (s) => <Badge tone="accent">{s.connector}</Badge> },
            { key: "products", header: "Products", align: "right", className: "num", render: (s) => s.product_count },
            { key: "status", header: "Status", render: (s) => <Badge tone={statusTone(s.status)} dot>{s.status}</Badge> },
            { key: "checked", header: "Last test", render: (s) => <span className="muted small">{s.last_checked_at ? timeAgo(s.last_checked_at) : "Never"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (s) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" loading={testing === s.id} onClick={() => void test(s)}>Test</Button>
                  <Button size="sm" variant="ghost" onClick={() => openEdit(s)}>Edit</Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(s)} />
                </div>
              ),
            },
          ]}
        />
      </Card>

      <div className="grid grid-2" style={{ marginTop: 16 }}>
        <Card title="How source attribution works">
          <div className="stack-sm small" style={{ color: "var(--text-2)" }}>
            <p>Each extracted product is linked to the source it came from. Source status controls whether new jobs may target it.</p>
            <p>The base URL is used for the connection test and as a hint for the connector engine. Individual product URLs are validated independently.</p>
            <p>Custom connectors require a selector configuration. Open the Connectors page for the supported rule fields.</p>
          </div>
        </Card>
        <Card title="Recent connector detection">
          {(connectors.data ?? []).slice(0, 6).map((c) => (
            <div key={c.key} className="row-between" style={{ padding: "7px 0", borderBottom: "1px solid #eef1f7" }}>
              <span className="small">{c.name}</span>
              <span className="muted tiny mono">v{c.version}</span>
            </div>
          ))}
        </Card>
      </div>

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={form.id ? "Edit source" : "Add source"}
        description="Connector selection can stay on auto to let the engine detect the platform from the page."
        footer={
          <>
            <Button onClick={() => setOpen(false)}>Cancel</Button>
            <Button variant="primary" loading={busy} onClick={() => void save()}>Save source</Button>
          </>
        }
      >
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not save</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Name">
            <input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="Main storefront" />
          </Field>
          <Field label="Base URL">
            <input className="input" value={form.base_url} onChange={(e) => setForm({ ...form, base_url: e.target.value })} placeholder="https://shop.example.com" />
          </Field>
          <div className="form-grid">
            <Field label="Connector">
              <select className="select" value={form.connector} onChange={(e) => setForm({ ...form, connector: e.target.value })}>
                <option value="auto">Auto-detect</option>
                {(connectors.data ?? []).map((c) => (
                  <option key={c.key} value={c.key}>{c.name}</option>
                ))}
              </select>
            </Field>
            <Field label="Status">
              <select className="select" value={form.status} onChange={(e) => setForm({ ...form, status: e.target.value })}>
                <option value="active">Active</option>
                <option value="paused">Paused</option>
              </select>
            </Field>
          </div>
          <Field label="External reference" hint="Optional merchant or store identifier.">
            <input className="input" value={form.external_ref} onChange={(e) => setForm({ ...form, external_ref: e.target.value })} />
          </Field>
          {form.connector === "custom" && (
            <Field label="Custom connector rules (JSON)" hint='Example: {"selectors":{"title":["h1"],"price":[".price"]},"currency":"IDR"}'>
              <textarea className="textarea" rows={6} value={form.config} onChange={(e) => setForm({ ...form, config: e.target.value })} />
            </Field>
          )}
        </div>
      </Modal>

      <Modal
        open={!!testResult}
        onClose={() => setTestResult(null)}
        title="Connection test"
        footer={<Button onClick={() => setTestResult(null)}>Close</Button>}
      >
        {testResult && (
          <div className="kv-list">
            {Object.entries(testResult).map(([key, value]) => (
              <div className="kv" key={key}><span>{key.replace(/_/g, " ")}</span><strong>{value}</strong></div>
            ))}
          </div>
        )}
        <p className="muted tiny" style={{ marginTop: 12 }}>
          <Icon name="alert" size={12} /> The test performs one SSRF-hardened request. It never bypasses bot protection.
        </p>
      </Modal>
    </>
  );
}

export function ConnectorsPage() {
  const connectors = useQuery<ConnectorInfo[]>("/connectors");
  const health = useQuery<AdapterHealth[]>("/connectors/health");
  return (
    <>
      <PageHeader
        title="Connectors"
        description="Versioned extraction adapters. New sites can be supported by registering an adapter or by configuring CSS selector rules on a source."
        meta={<Badge tone="neutral">{connectors.data?.length ?? 0} connectors</Badge>}
      />
      <div className="grid grid-3">
        {(connectors.data ?? []).map((c) => (
          <div className="connector-card" key={c.key}>
            <div className="connector-head">
              <div className="row" style={{ gap: 10 }}>
                <span className="connector-logo">{c.name.slice(0, 2).toUpperCase()}</span>
                <div className="cell-main">
                  <strong>{c.name}</strong>
                  <span className="mono">{c.key} · v{c.version}</span>
                </div>
              </div>
              <Badge tone={c.key === "generic" ? "neutral" : "accent"}>{c.priority}</Badge>
            </div>
            <div className="cap-list">
              {c.capabilities.map((cap) => <span className="cap" key={cap}>{cap}</span>)}
            </div>
            <p className="muted tiny">
              {c.key === "custom"
                ? "Requires selector configuration on a source."
                : c.key === "shopee" || c.key === "tokopedia"
                  ? "Public pages only. Browser-rendered pages are extracted by the extension."
                  : "Uses JSON-LD, Open Graph, microdata and DOM fallbacks."}
            </p>
          </div>
        ))}
        {connectors.loading && <Card><p className="muted small">Loading connectors…</p></Card>}
      </div>
      <Card title="Adapter health" subtitle="Success and failure counts recorded per tenant, connector and host" padded={false}>
        <DataTable
          rows={health.data ?? []}
          loading={health.loading}
          error={health.error?.message}
          rowKey={(h) => `${h.connector}:${h.host}`}
          empty={<EmptyState icon="connectors" title="No extraction activity yet" description="Run a single extraction or a batch; health is recorded automatically." />}
          columns={[
            { key: "connector", header: "Connector", render: (h) => <Badge tone="accent">{h.connector}</Badge> },
            { key: "host", header: "Host", render: (h) => <span className="mono small">{h.host}</span> },
            { key: "success", header: "Success", render: (h) => <span className="num">{fmtNumber(h.successes)}</span> },
            { key: "failure", header: "Failed", render: (h) => <span className="num">{fmtNumber(h.failures)}</span> },
            {
              key: "rate",
              header: "Success rate",
              render: (h) => <Badge tone={h.success_rate >= 95 ? "success" : h.success_rate >= 70 ? "warning" : "danger"}>{h.success_rate.toFixed(1)}%</Badge>,
            },
            {
              key: "last",
              header: "Last error",
              render: (h) => h.last_error
                ? <div className="cell-main"><strong className="small">{h.last_error_code}</strong><span>{h.last_error}</span></div>
                : <span className="muted small">None</span>,
            },
          ]}
        />
      </Card>
      <Card title="Adding a connector" className="stack" >
        <p className="small" style={{ color: "var(--text-2)" }}>
          Backend connectors implement a small Go interface (Key, Name, Version, Match, Extract). Register the adapter in
          <code> internal/connectors/builtin.go</code>, add fixture tests, and document the public fields it maps. Tenant-specific
          selectors can be supplied through the <code>custom</code> connector without a deploy.
        </p>
        <p className="muted small">
          Last test run: <span className="mono">{fmtDateTime(new Date().toISOString())}</span> · registry is loaded from the API process.
        </p>
      </Card>
    </>
  );
}
