import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDateTime, timeAgo } from "../lib/format";
import type { ExtensionToken, Source } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, DataTable, EmptyState, Icon, Kpi, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";

const STEPS = [
  {
    title: "Download or build the extension",
    body: "Use the install page to download the signed ZIP, or build it yourself. The unpacked build is written to extension/dist.",
    code: "npm run package   → universal-scraper-1.0.0.zip",
  },
  {
    title: "Load it in Chrome",
    body: "Open chrome://extensions, enable Developer mode, choose “Load unpacked”, and select the extracted folder (or extension/dist).",
    code: "chrome://extensions → Load unpacked → folder",
  },
  {
    title: "Point it at this API",
    body: "Open the extension options page and enter the API base URL shown below, then sign in with your workspace credentials.",
    code: `${window.location.origin}`,
  },
  {
    title: "Extract your first product",
    body: "Open a product page in a supported store, open the popup, review the preview, and send it to the workspace.",
    code: "Popup → Product → Send to workspace",
  },
];

export function ExtensionPage() {
  const { push } = useToast();
  const tokens = useQuery<ExtensionToken[]>("/extension/tokens");
  const sources = useQuery<Source[]>("/sources");
  const [revoking, setRevoking] = useState<string | null>(null);

  const revoke = async (token: ExtensionToken) => {
    if (!window.confirm(`Revoke the extension session "${token.device_label}"? The browser must sign in again.`)) return;
    setRevoking(token.id);
    try {
      await api.del(`/extension/tokens/${token.id}`);
      push("Extension session revoked", "success");
      tokens.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Revoke failed", "error");
    } finally {
      setRevoking(null);
    }
  };

  return (
    <>
      <PageHeader
        title="Chrome extension"
        description="Manifest V3 extraction client. It extracts public product data in the browser and submits it through a revocable, scoped token."
        meta={<Badge tone="neutral">API {window.location.origin}</Badge>}
      />

      <div className="kpi-grid" style={{ marginBottom: 16 }}>
        <Kpi label="Active sessions" value={(tokens.data ?? []).filter((t) => !t.revoked_at).length} icon="extension" tone="accent" />
        <Kpi label="Sources" value={sources.data?.length ?? 0} icon="sources" tone="info" />
        <Kpi label="Connectors" value="7" icon="connectors" tone="success" hint="Shopee, Tokopedia, Shopify, WooCommerce, WordPress, Generic, Custom" />
      </div>

      <div className="grid grid-2" style={{ marginBottom: 16 }}>
        <Card title="Installation" subtitle="Download, load in Chrome, then sign in">
          <div className="stack">
            {STEPS.map((step, index) => (
              <div key={step.title} className="row" style={{ alignItems: "flex-start", gap: 12 }}>
                <span className="avatar" style={{ width: 26, height: 26 }}>{index + 1}</span>
                <div style={{ flex: 1 }}>
                  <strong className="small">{step.title}</strong>
                  <p className="muted small">{step.body}</p>
                  <pre className="json-block" style={{ marginTop: 6, padding: "8px 10px" }}>{step.code}</pre>
                </div>
              </div>
            ))}
            <a className="btn btn-primary" href="/install">
              <Icon name="imports" size={15} /> Download the extension
            </a>
          </div>
        </Card>

        <div className="stack">
          <Card title="Security model">
            <div className="stack-sm small" style={{ color: "var(--text-2)" }}>
              <p><Icon name="check" size={13} /> Extension tokens are separate from user sessions, scoped, expiring and revocable per device.</p>
              <p><Icon name="check" size={13} /> Only public page data is read through the DOM, JSON-LD, Open Graph and microdata. No credentials, cookies or private endpoints are touched.</p>
              <p><Icon name="check" size={13} /> CAPTCHA and anti-bot challenges are never bypassed. The popup reports them and suggests browser extraction instead.</p>
              <p><Icon name="check" size={13} /> Pending submissions and duplicates are persisted locally; interrupted tasks resume after a service-worker restart.</p>
            </div>
          </Card>
          <Card title="Extraction features">
            <div className="pill-row">
              {["single product", "listing cards", "auto-scroll", "lazy images", "edit preview", "queue URLs", "retry + backoff", "dedupe window", "history", "revocable auth"].map((f) => (
                <span className="cap" key={f}>{f}</span>
              ))}
            </div>
          </Card>
        </div>
      </div>

      <Card title="Extension sessions" subtitle="Each browser installation holds one token. Revoke any session you no longer trust." padded={false}>
        <DataTable
          rows={tokens.data ?? []}
          loading={tokens.loading}
          error={tokens.error?.message}
          rowKey={(t) => t.id}
          empty={<EmptyState icon="extension" title="No extension sessions" description="Sign in from the extension options page to create a revocable device token." />}
          columns={[
            { key: "device", header: "Device", render: (t) => <div className="cell-main"><strong>{t.device_label || "Chrome extension"}</strong><span>{t.browser || "Chrome"} · created {timeAgo(t.created_at)}</span></div> },
            { key: "last", header: "Last seen", render: (t) => <span className="muted small">{t.last_seen_at ? timeAgo(t.last_seen_at) : "Never"}</span> },
            { key: "expires", header: "Expires", render: (t) => <span className="muted small">{fmtDateTime(t.expires_at)}</span> },
            { key: "status", header: "Status", render: (t) => t.revoked_at ? <Badge tone="danger">revoked</Badge> : <Badge tone="success" dot>active</Badge> },
            { key: "actions", header: "", align: "right", render: (t) => !t.revoked_at && (
              <Button size="sm" variant="ghost" loading={revoking === t.id} onClick={() => void revoke(t)}>Revoke</Button>
            ) },
          ]}
        />
      </Card>
    </>
  );
}
