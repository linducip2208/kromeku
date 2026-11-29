import { Link, useNavigate } from "react-router-dom";
import { api } from "../lib/api";
import { useQuery } from "../lib/useQuery";
import type { ExportRecord, ImportRecord, Source } from "../lib/types";
import { Badge, Button, Card, Icon, PageHeader } from "../components/ui";
import { useAuth } from "../context/AuthContext";
import { useToast } from "../context/ToastContext";

export function OnboardingPage() {
  const { tenant, entitlements, reload } = useAuth();
  const { push } = useToast();
  const navigate = useNavigate();
  const sources = useQuery<Source[]>("/sources");
  const imports = useQuery<ImportRecord[]>("/imports?per_page=5");
  const exports = useQuery<ExportRecord[]>("/exports?per_page=5");

  const steps = [
    {
      title: "Create your first source",
      description: "Bind a storefront or marketplace domain to a connector so products keep provenance.",
      done: (sources.data?.length ?? 0) > 0,
      to: "/sources",
      action: "Add source",
      icon: "sources",
    },
    {
      title: "Install the Chrome extension",
      description: "Extract public product data while browsing, preview and edit it before submitting.",
      done: false,
      to: "/extension",
      action: "Open guide",
      icon: "extension",
    },
    {
      title: "Ingest products",
      description: "Use the extension, import a CSV/JSON file, or call the API with a scoped key.",
      done: (imports.data?.length ?? 0) > 0 || (exports.data?.length ?? 0) > 0,
      to: "/imports",
      action: "Import file",
      icon: "imports",
    },
    {
      title: "Review your plan",
      description: "Your trial includes Pro limits. Choose Free, Pro, Business or Enterprise at any time.",
      done: !!entitlements?.plan_id,
      to: "/billing",
      action: "View plans",
      icon: "billing",
    },
  ];

  const complete = async () => {
    try {
      await api.post("/organization/onboarding/complete");
      await reload();
      push("Workspace setup complete", "success");
      navigate("/overview");
    } catch {
      push("Could not complete onboarding", "error");
    }
  };

  const completed = steps.filter((s) => s.done).length;

  return (
    <>
      <PageHeader
        title={`Welcome${tenant ? `, ${tenant.name}` : ""}`}
        description="A short, real setup checklist. Every step links to the feature it configures — nothing is simulated."
        meta={<Badge tone="accent">{completed} of {steps.length} steps started</Badge>}
        actions={<Button variant="primary" onClick={() => void complete()}>Mark setup complete</Button>}
      />

      <div className="grid grid-2">
        {steps.map((step, index) => (
          <Card key={step.title}>
            <div className="row" style={{ alignItems: "flex-start", gap: 12 }}>
              <span className="kpi-icon kpi-icon-accent" style={{ width: 34, height: 34 }}>
                <Icon name={step.icon} size={17} />
              </span>
              <div style={{ flex: 1 }}>
                <div className="row-between">
                  <strong className="small">{index + 1}. {step.title}</strong>
                  <Badge tone={step.done ? "success" : "neutral"}>{step.done ? "Started" : "Not started"}</Badge>
                </div>
                <p className="muted small" style={{ marginTop: 4 }}>{step.description}</p>
                <Link className="btn btn-ghost btn-sm" to={step.to} style={{ marginTop: 8, paddingLeft: 0 }}>
                  {step.action} <Icon name="arrow" size={13} />
                </Link>
              </div>
            </div>
          </Card>
        ))}
      </div>

      <Card title="What happens next" style={{ marginTop: 16 }}>
        <div className="grid grid-3">
          <div>
            <strong className="small">Quotas are enforced server-side</strong>
            <p className="muted small">Products, jobs, sources, seats, storage and credits are checked on every write. The UI only reflects the API state.</p>
          </div>
          <div>
            <strong className="small">Tenant isolation is structural</strong>
            <p className="muted small">Every query is scoped by tenant ID extracted from the authenticated principal, never from the request body.</p>
          </div>
          <div>
            <strong className="small">Billing is verifiable</strong>
            <p className="muted small">Invoices are only paid by signed gateway webhooks or human-verified transfers with an audit trail.</p>
          </div>
        </div>
      </Card>
    </>
  );
}

export function NotFoundPage() {
  return (
    <div className="empty" style={{ paddingTop: 80 }}>
      <span className="empty-icon"><Icon name="search" size={22} /></span>
      <h3>Page not found</h3>
      <p>The page you requested does not exist in this workspace.</p>
      <div className="empty-action">
        <Link className="btn btn-primary" to="/overview">Back to overview</Link>
      </div>
    </div>
  );
}
