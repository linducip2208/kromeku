import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, statusTone } from "../lib/format";
import type { ApiKey, POSIntegration } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, CopyButton, DataTable, EmptyState, Field, Icon, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useAuth } from "../context/AuthContext";
import { Link } from "react-router-dom";

export function IntegrationsPage() {
  const { push } = useToast();
  const list = useQuery<POSIntegration[]>("/pos-integrations");
  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<POSIntegration | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [form, setForm] = useState({ provider: "custom", name: "", base_url: "", api_key: "", config: "" });

  const openCreate = () => {
    setEditing(null);
    setForm({ provider: "custom", name: "", base_url: "", api_key: "", config: "" });
    setError(null);
    setOpen(true);
  };

  const openEdit = (integration: POSIntegration) => {
    setEditing(integration);
    setForm({
      provider: integration.provider,
      name: integration.name,
      base_url: integration.base_url ?? "",
      api_key: "",
      config: integration.config ? JSON.stringify(integration.config, null, 2) : "",
    });
    setError(null);
    setOpen(true);
  };

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      let config: unknown;
      if (form.config.trim()) {
        try {
          config = JSON.parse(form.config);
        } catch {
          throw new Error("Configuration must be valid JSON");
        }
      }
      const payload = {
        provider: form.provider,
        name: form.name.trim(),
        base_url: form.base_url.trim(),
        ...(form.api_key.trim() ? { api_key: form.api_key.trim() } : {}),
        ...(config !== undefined ? { config } : {}),
      };
      if (editing) await api.patch(`/pos-integrations/${editing.id}`, payload);
      else await api.post("/pos-integrations", payload);
      push(editing ? "Integration updated" : "Integration saved", "success");
      setOpen(false);
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : err instanceof Error ? err.message : "Could not save integration");
    } finally {
      setBusy(false);
    }
  };

  const remove = async (integration: POSIntegration) => {
    if (!window.confirm(`Delete integration "${integration.name}"?`)) return;
    try {
      await api.del(`/pos-integrations/${integration.id}`);
      push("Integration deleted", "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Delete failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="Integrations"
        description="POS and external commerce integrations. Credentials are encrypted at rest with AES-256-GCM and never returned by the API."
        actions={<Button variant="primary" icon="plus" onClick={openCreate}>Add integration</Button>}
      />
      <div className="banner" style={{ background: "var(--surface-2)", borderColor: "var(--border)", color: "var(--text-2)" }}>
        <Icon name="alert" size={16} />
        <span>
          Integrations store connection settings only. A provider is never marked connected until its adapter has performed a
          successful authenticated sync — no simulated connections are shown.
        </span>
      </div>
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(i) => i.id}
          empty={<EmptyState icon="integrations" title="No integrations" description="Connect a POS or external system to prepare order and stock synchronization." action={<Button size="sm" variant="primary" onClick={openCreate}>Add integration</Button>} />}
          columns={[
            { key: "name", header: "Integration", render: (i) => <div className="cell-main"><strong>{i.name}</strong><span>{i.provider} · {i.base_url || "no endpoint"}</span></div> },
            { key: "status", header: "Status", render: (i) => <Badge tone={statusTone(i.status)} dot>{i.status}</Badge> },
            { key: "key", header: "Credential", render: (i) => <Badge tone={i.has_api_key ? "success" : "neutral"}>{i.has_api_key ? "API key stored" : "No key"}</Badge> },
            { key: "sync", header: "Last sync", render: (i) => <span className="muted small">{i.last_sync_at ? fmtDateTime(i.last_sync_at) : "Never"}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (i) => (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  <Button size="sm" variant="ghost" onClick={() => openEdit(i)}>Edit</Button>
                  <Button size="sm" variant="ghost" icon="trash" onClick={() => void remove(i)} />
                </div>
              ),
            },
          ]}
        />
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title={editing ? "Edit integration" : "Add integration"} footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void save()}>Save</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not save</strong><p>{error}</p></div></div>}
        <div className="stack">
          <div className="form-grid">
            <Field label="Provider"><input className="input" value={form.provider} onChange={(e) => setForm({ ...form, provider: e.target.value })} placeholder="custom" /></Field>
            <Field label="Name"><input className="input" value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} /></Field>
          </div>
          <Field label="Base URL"><input className="input" value={form.base_url} onChange={(e) => setForm({ ...form, base_url: e.target.value })} /></Field>
          <Field label={editing?.has_api_key ? "Replace API key (optional)" : "API key"} hint="Encrypted before storage. Leave empty to keep the existing key.">
            <input className="input" type="password" value={form.api_key} onChange={(e) => setForm({ ...form, api_key: e.target.value })} />
          </Field>
          <Field label="Configuration (JSON)">
            <textarea className="textarea" rows={4} value={form.config} onChange={(e) => setForm({ ...form, config: e.target.value })} />
          </Field>
        </div>
      </Modal>
    </>
  );
}

const SCOPES = [
  "products:read",
  "products:write",
  "extractions:read",
  "extractions:write",
  "sources:read",
  "sources:write",
  "analytics:read",
  "imports:write",
  "exports:write",
  "commerce:read",
  "commerce:write",
];

export function ApiKeysPage() {
  const { push } = useToast();
  const { entitlements } = useAuth();
  const apiAllowed = entitlements?.features?.includes("api_access") ?? true;
  const list = useQuery<ApiKey[]>("/api-keys");
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [scopes, setScopes] = useState<string[]>(["products:read", "products:write", "extractions:write"]);
  const [expires, setExpires] = useState("90");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [created, setCreated] = useState<{ token: string; key: ApiKey } | null>(null);

  const create = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await api.post<{ token: string; key: ApiKey; warning: string }>("/api-keys", {
        name: name.trim(),
        scopes,
        expires_in_days: Number.parseInt(expires, 10) || 0,
      });
      setCreated({ token: res.data.token, key: res.data.key });
      setOpen(false);
      setName("");
      list.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create key");
    } finally {
      setBusy(false);
    }
  };

  const revoke = async (key: ApiKey) => {
    if (!window.confirm(`Revoke API key "${key.name}"? Clients using it will stop working immediately.`)) return;
    try {
      await api.del(`/api-keys/${key.id}`);
      push("API key revoked", "success");
      list.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Revoke failed", "error");
    }
  };

  return (
    <>
      <PageHeader
        title="API keys"
        description="Scoped credentials for server-to-server access. Tokens are shown once and stored as SHA-256 digests."
        actions={<Button variant="primary" icon="plus" disabled={!apiAllowed} onClick={() => { setError(null); setOpen(true); }}>Create key</Button>}
      />
      {!apiAllowed && (
        <div className="banner warning">
          <Icon name="alert" size={16} />
          <span>API access is available on the Pro plan and above. Existing keys keep working, but new keys are blocked.</span>
          <div className="banner-action">
            <Link className="btn btn-primary btn-sm" to="/billing">Upgrade</Link>
          </div>
        </div>
      )}
      <Card padded={false}>
        <DataTable
          rows={list.data ?? []}
          loading={list.loading}
          error={list.error?.message}
          rowKey={(k) => k.id}
          empty={<EmptyState icon="api" title="No API keys" description="Create a scoped key to automate ingestion, exports or commerce writes." action={<Button size="sm" variant="primary" onClick={() => setOpen(true)}>Create key</Button>} />}
          columns={[
            { key: "name", header: "Key", render: (k) => <div className="cell-main"><strong>{k.name}</strong><span className="mono">{k.prefix}_…</span></div> },
            { key: "scopes", header: "Scopes", render: (k) => <div className="pill-row">{k.scopes.map((s) => <span className="cap" key={s}>{s}</span>)}</div> },
            { key: "last", header: "Last used", render: (k) => <span className="muted small">{k.last_used_at ? fmtDateTime(k.last_used_at) : "Never"}</span> },
            { key: "expires", header: "Expires", render: (k) => <span className="muted small">{k.expires_at ? fmtDateTime(k.expires_at) : "Never"}</span> },
            {
              key: "status",
              header: "Status",
              render: (k) => <Badge tone={k.revoked_at ? "danger" : "success"} dot>{k.revoked_at ? "revoked" : "active"}</Badge>,
            },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (k) => !k.revoked_at && <Button size="sm" variant="ghost" onClick={() => void revoke(k)}>Revoke</Button>,
            },
          ]}
        />
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} title="Create API key" footer={<><Button onClick={() => setOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void create()} disabled={!name.trim() || scopes.length === 0}>Create key</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Name"><input className="input" value={name} onChange={(e) => setName(e.target.value)} placeholder="Warehouse sync" /></Field>
          <Field label="Expiry (days, 0 = never)"><input className="input" type="number" min="0" max="730" value={expires} onChange={(e) => setExpires(e.target.value)} /></Field>
          <div>
            <span className="field-label">Scopes</span>
            <div className="pill-row" style={{ marginTop: 6 }}>
              {SCOPES.map((scope) => (
                <label key={scope} className="checkline" style={{ border: "1px solid var(--border)", padding: "5px 8px", borderRadius: 7 }}>
                  <input
                    type="checkbox"
                    checked={scopes.includes(scope)}
                    onChange={(e) => setScopes(e.target.checked ? [...scopes, scope] : scopes.filter((s) => s !== scope))}
                  />
                  <span className="mono tiny">{scope}</span>
                </label>
              ))}
            </div>
          </div>
        </div>
      </Modal>

      <Modal open={!!created} onClose={() => setCreated(null)} title="API key created" description="Copy it now — the full token cannot be retrieved later.">
        {created && (
          <div className="stack">
            <pre className="json-block">{created.token}</pre>
            <div className="row">
              <CopyButton value={created.token} label="Copy token" />
              <Badge tone="warning">Shown once</Badge>
            </div>
            <p className="muted small">
              Use it as <code>Authorization: Bearer &lt;token&gt;</code>. Scoped keys cannot exceed the permissions of the user who
              created them.
            </p>
          </div>
        )}
      </Modal>
    </>
  );
}
