import { useState } from "react";
import { api, ApiError } from "../lib/api";
import { fmtDate, fmtDateTime, statusTone } from "../lib/format";
import type { AuditEntry, Entitlements, PermissionDef, RoleDef, Tenant, User } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { Badge, Button, Card, CopyButton, DataTable, EmptyState, Field, Modal, PageHeader } from "../components/ui";
import { useToast } from "../context/ToastContext";
import { useAuth } from "../context/AuthContext";

interface Invitation {
  id: string;
  email: string;
  role: string;
  expires_at: string;
  created_at: string;
}

export function UsersPage() {
  const { push } = useToast();
  const { user: me, isAdmin, reload } = useAuth();
  const users = useQuery<{ users: User[]; invitations: Invitation[] }>("/users");
  const roles = useQuery<RoleDef[]>("/roles");
  const catalog = useQuery<PermissionDef[]>("/permissions");
  const [inviteOpen, setInviteOpen] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);
  const [invite, setInvite] = useState({ email: "", role: "analyst" });
  const [create, setCreate] = useState({ name: "", email: "", password: "", role: "analyst" });
  const [inviteResult, setInviteResult] = useState<{ accept_url: string; invite_token: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [editRole, setEditRole] = useState<RoleDef | null>(null);
  const [rolePerms, setRolePerms] = useState<string[]>([]);
  const [roleBusy, setRoleBusy] = useState(false);

  const sendInvite = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await api.post<{ accept_url: string; invite_token: string; invitation: Invitation }>("/users/invitations", invite);
      setInviteResult({ accept_url: res.data.accept_url, invite_token: res.data.invite_token });
      setInviteOpen(false);
      setInvite({ email: "", role: "analyst" });
      users.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Invite failed");
    } finally {
      setBusy(false);
    }
  };

  const createUser = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.post("/users", create);
      push("User created", "success");
      setCreateOpen(false);
      setCreate({ name: "", email: "", password: "", role: "analyst" });
      users.reload();
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not create user");
    } finally {
      setBusy(false);
    }
  };

  const update = async (user: User, patch: { role?: string; status?: string }) => {
    try {
      await api.patch(`/users/${user.id}`, patch);
      push("User updated", "success");
      users.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Update failed", "error");
    }
  };

  const revoke = async (invitation: Invitation) => {
    try {
      await api.del(`/users/invitations/${invitation.id}`);
      push("Invitation revoked", "success");
      users.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Revoke failed", "error");
    }
  };

  const transferOwner = async (user: User) => {
    if (!window.confirm(`Make ${user.name} the workspace owner? You will become an admin and will be signed out of other sessions.`)) return;
    try {
      await api.post(`/users/${user.id}/transfer-owner`);
      push("Ownership transferred", "success");
      users.reload();
      await reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Transfer failed", "error");
    }
  };

  const openRole = (role: RoleDef) => {
    setEditRole(role);
    setRolePerms([...role.permissions]);
  };

  const togglePerm = (key: string) => {
    setRolePerms((current) => current.includes(key) ? current.filter((p) => p !== key) : [...current, key]);
  };

  const saveRole = async () => {
    if (!editRole) return;
    setRoleBusy(true);
    try {
      await api.patch(`/roles/${editRole.key}`, { permissions: rolePerms });
      push(`${editRole.name} permissions updated`, "success");
      setEditRole(null);
      roles.reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not save role", "error");
    } finally {
      setRoleBusy(false);
    }
  };

  const permissionGroups = (catalog.data ?? []).reduce<Record<string, PermissionDef[]>>((acc, p) => {
    (acc[p.group] ??= []).push(p);
    return acc;
  }, {});

  return (
    <>
      <PageHeader
        title="Users & access"
        description="Role-based access control for the workspace. Seats are limited by the active plan."
        actions={
          isAdmin ? (
            <>
              <Button icon="users" onClick={() => { setError(null); setCreateOpen(true); }}>Create user</Button>
              <Button variant="primary" icon="plus" onClick={() => { setError(null); setInviteOpen(true); }}>Invite member</Button>
            </>
          ) : undefined
        }
        meta={<Badge tone="neutral">{(users.data?.users.length ?? 0)} users · {users.data?.invitations.length ?? 0} pending invites</Badge>}
      />

      <Card title="Team members" padded={false}>
        <DataTable
          rows={users.data?.users ?? []}
          loading={users.loading}
          error={users.error?.message}
          rowKey={(u) => u.id}
          empty={<EmptyState icon="users" title="No users" description="Invite a teammate to collaborate." />}
          columns={[
            { key: "user", header: "User", render: (u) => <div className="cell-main"><strong>{u.name}{u.id === me?.id ? " (you)" : ""}</strong><span>{u.email}</span></div> },
            { key: "role", header: "Role", render: (u) => (
              isAdmin && u.id !== me?.id && u.role !== "owner" ? (
                <select className="select" style={{ width: 120, padding: "3px 8px", fontSize: 11 }} value={u.role} onChange={(e) => void update(u, { role: e.target.value })}>
                  {["admin", "manager", "analyst", "viewer"].map((r) => <option key={r} value={r}>{r}</option>)}
                </select>
              ) : <Badge tone="accent">{u.role}</Badge>
            ) },
            { key: "status", header: "Status", render: (u) => <Badge tone={statusTone(u.status)} dot>{u.status}</Badge> },
            { key: "last", header: "Last login", render: (u) => <span className="muted small">{u.last_login_at ? fmtDateTime(u.last_login_at) : "Never"}</span> },
            { key: "created", header: "Joined", render: (u) => <span className="muted small">{fmtDate(u.created_at)}</span> },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (u) => isAdmin && u.id !== me?.id && u.role !== "owner" ? (
                <div className="row" style={{ justifyContent: "flex-end", gap: 4 }}>
                  {me?.role === "owner" && u.status === "active" && (
                    <Button size="sm" variant="ghost" onClick={() => void transferOwner(u)}>Make owner</Button>
                  )}
                  {u.status === "active"
                    ? <Button size="sm" variant="ghost" onClick={() => void update(u, { status: "disabled" })}>Disable</Button>
                    : <Button size="sm" variant="ghost" onClick={() => void update(u, { status: "active" })}>Enable</Button>}
                </div>
              ) : null,
            },
          ]}
        />
      </Card>

      <Card title="Pending invitations" style={{ marginTop: 16 }} padded={false}>
        <DataTable
          rows={users.data?.invitations ?? []}
          rowKey={(i) => i.id}
          empty={<p className="muted small" style={{ padding: 14 }}>No pending invitations.</p>}
          columns={[
            { key: "email", header: "Email", render: (i) => i.email },
            { key: "role", header: "Role", render: (i) => <Badge tone="accent">{i.role}</Badge> },
            { key: "expires", header: "Expires", render: (i) => <span className="muted small">{fmtDateTime(i.expires_at)}</span> },
            { key: "actions", header: "", align: "right", render: (i) => isAdmin && <Button size="sm" variant="ghost" onClick={() => void revoke(i)}>Revoke</Button> },
          ]}
        />
      </Card>

      <Card title="Roles & permissions" subtitle="Tune what each role can do. The owner role always keeps full access." style={{ marginTop: 16 }} padded={false}>
        <DataTable
          rows={roles.data ?? []}
          loading={roles.loading}
          error={roles.error?.message}
          rowKey={(r) => r.key}
          empty={<p className="muted small" style={{ padding: 14 }}>Role catalogue unavailable.</p>}
          columns={[
            {
              key: "role",
              header: "Role",
              render: (r) => (
                <div className="cell-main">
                  <strong>{r.name}</strong>
                  <span>{r.description}</span>
                </div>
              ),
            },
            { key: "members", header: "Members", render: (r) => <Badge tone="neutral">{r.members}</Badge> },
            {
              key: "permissions",
              header: "Access",
              render: (r) => r.permissions.includes("*")
                ? <Badge tone="accent">Full access</Badge>
                : <span className="muted small">{r.permissions.length} permissions</span>,
            },
            {
              key: "actions",
              header: "",
              align: "right",
              render: (r) => r.editable && isAdmin
                ? <Button size="sm" variant="ghost" onClick={() => openRole(r)}>Edit</Button>
                : <span className="muted tiny">{r.editable ? "Read only" : "Locked"}</span>,
            },
          ]}
        />
      </Card>

      <Modal open={inviteOpen} onClose={() => setInviteOpen(false)} title="Invite a member" description="Email delivery is not simulated: the accept link is returned once so you can share it securely." footer={<><Button onClick={() => setInviteOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void sendInvite()} disabled={!invite.email.trim()}>Create invite</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Invite failed</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Email"><input className="input" type="email" value={invite.email} onChange={(e) => setInvite({ ...invite, email: e.target.value })} /></Field>
          <Field label="Role">
            <select className="select" value={invite.role} onChange={(e) => setInvite({ ...invite, role: e.target.value })}>
              {["admin", "manager", "analyst", "viewer"].map((r) => <option key={r} value={r}>{r}</option>)}
            </select>
          </Field>
          <p className="muted tiny">Admin: full workspace access except ownership transfer. Manager: catalog and commerce. Analyst: read plus extraction. Viewer: read only.</p>
        </div>
      </Modal>

      <Modal open={!!editRole} onClose={() => setEditRole(null)} wide title={`Permissions for ${editRole?.name ?? ""}`} description="Changes apply to every member with this role. Sessions pick up the new set within 30 seconds." footer={<><Button onClick={() => setEditRole(null)}>Cancel</Button><Button variant="primary" loading={roleBusy} onClick={() => void saveRole()} disabled={rolePerms.length === 0}>Save permissions</Button></>}>
        <div className="stack" style={{ maxHeight: "60vh", overflowY: "auto" }}>
          {Object.entries(permissionGroups).map(([group, items]) => (
            <div key={group}>
              <p className="muted tiny" style={{ textTransform: "uppercase", letterSpacing: "0.08em", marginBottom: 6 }}>{group}</p>
              <div className="grid grid-2">
                {items.map((p) => (
                  <label className="checkline" key={p.key} title={p.description}>
                    <input type="checkbox" checked={rolePerms.includes(p.key)} onChange={() => togglePerm(p.key)} />
                    <span>
                      {p.label}
                      <span className="muted tiny" style={{ display: "block" }}>{p.key}</span>
                    </span>
                  </label>
                ))}
              </div>
            </div>
          ))}
        </div>
      </Modal>

      <Modal open={!!inviteResult} onClose={() => setInviteResult(null)} title="Invitation created" footer={<Button onClick={() => setInviteResult(null)}>Close</Button>}>
        {inviteResult && (
          <div className="stack">
            <p className="small">Share this single-use link with the invited member. It expires in 7 days.</p>
            <pre className="json-block">{inviteResult.accept_url}</pre>
            <CopyButton value={inviteResult.accept_url} label="Copy accept link" />
          </div>
        )}
      </Modal>

      <Modal open={createOpen} onClose={() => setCreateOpen(false)} title="Create user directly" description="The user receives the password you set and should change it after signing in." footer={<><Button onClick={() => setCreateOpen(false)}>Cancel</Button><Button variant="primary" loading={busy} onClick={() => void createUser()}>Create user</Button></>}>
        {error && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Could not create</strong><p>{error}</p></div></div>}
        <div className="stack">
          <Field label="Name"><input className="input" value={create.name} onChange={(e) => setCreate({ ...create, name: e.target.value })} /></Field>
          <Field label="Email"><input className="input" type="email" value={create.email} onChange={(e) => setCreate({ ...create, email: e.target.value })} /></Field>
          <Field label="Temporary password" hint="Minimum 10 characters with mixed case and a digit."><input className="input" type="password" value={create.password} onChange={(e) => setCreate({ ...create, password: e.target.value })} /></Field>
          <Field label="Role">
            <select className="select" value={create.role} onChange={(e) => setCreate({ ...create, role: e.target.value })}>
              {["admin", "manager", "analyst", "viewer"].map((r) => <option key={r} value={r}>{r}</option>)}
            </select>
          </Field>
        </div>
      </Modal>
    </>
  );
}

export function SettingsPage() {
  const { push } = useToast();
  const { reload, can, entitlements } = useAuth();
  const canManageSettings = can("settings:manage");
  const organization = useQuery<{ organization: Tenant; entitlements: Entitlements }>("/organization");
  const settings = useQuery<{ settings: Record<string, unknown>; defaults: Record<string, unknown> }>("/settings");
  const audit = useQuery<AuditEntry[]>("/audit-logs?per_page=20");
  const tfa = useQuery<{ enabled: boolean; recovery_codes_remaining: number }>("/auth/2fa");
  const [orgForm, setOrgForm] = useState<Partial<Tenant>>({});
  const [extractForm, setExtractForm] = useState<Record<string, unknown>>({});
  const [busy, setBusy] = useState(false);
  const [tfaSetup, setTfaSetup] = useState<{ secret: string; otpauth_url: string } | null>(null);
  const [tfaCode, setTfaCode] = useState("");
  const [tfaPassword, setTfaPassword] = useState("");
  const [recoveryCodes, setRecoveryCodes] = useState<string[] | null>(null);
  const [tfaError, setTfaError] = useState<string | null>(null);

  const org = { ...organization.data?.organization, ...orgForm };
  const values = { ...(settings.data?.settings ?? {}), ...extractForm };

  const setOrg = (key: keyof Tenant, value: string) => setOrgForm((current) => ({ ...current, [key]: value }));
  const setSetting = (key: string, value: unknown) => setExtractForm((current) => ({ ...current, [key]: value }));

  const saveOrg = async () => {
    setBusy(true);
    try {
      await api.patch("/organization", {
        name: org.name ?? "",
        legal_name: org.legal_name ?? "",
        tax_id: org.tax_id ?? "",
        phone: org.phone ?? "",
        address: org.address ?? "",
        currency: org.currency ?? "IDR",
        timezone: org.timezone ?? "Asia/Jakarta",
      });
      push("Organization profile saved", "success");
      organization.reload();
      await reload();
      setOrgForm({});
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Save failed", "error");
    } finally {
      setBusy(false);
    }
  };

  const saveSettings = async () => {
    setBusy(true);
    try {
      const payload: Record<string, unknown> = {};
      for (const key of ["image_mirroring", "auto_archive_days", "sync_interval_hours", "extraction_min_quality", "low_stock_threshold", "notify_extraction_fail", "notify_import_complete", "notify_low_stock", "require_review_below"]) {
        if (key in values) payload[key] = values[key];
      }
      await api.put("/settings", payload);
      push("Extraction settings saved", "success");
      settings.reload();
      setExtractForm({});
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Save failed", "error");
    } finally {
      setBusy(false);
    }
  };

  const completeOnboarding = async () => {
    try {
      await api.post("/organization/onboarding/complete");
      push("Onboarding marked complete", "success");
      await reload();
    } catch (err) {
      push(err instanceof ApiError ? err.message : "Could not complete onboarding", "error");
    }
  };

  const start2FA = async () => {
    setTfaError(null);
    try {
      const res = await api.post<{ secret: string; otpauth_url: string }>("/auth/2fa/setup");
      setTfaSetup(res.data);
      setTfaCode("");
    } catch (err) {
      setTfaError(err instanceof ApiError ? err.message : "Could not start 2FA setup");
    }
  };

  const enable2FA = async () => {
    setTfaError(null);
    setBusy(true);
    try {
      const res = await api.post<{ recovery_codes: string[] }>("/auth/2fa/enable", { code: tfaCode.trim() });
      setRecoveryCodes(res.data.recovery_codes);
      setTfaSetup(null);
      setTfaCode("");
      tfa.reload();
      push("Two-factor authentication enabled", "success");
    } catch (err) {
      setTfaError(err instanceof ApiError ? err.message : "Could not enable 2FA");
    } finally {
      setBusy(false);
    }
  };

  const disable2FA = async () => {
    setTfaError(null);
    setBusy(true);
    try {
      await api.post("/auth/2fa/disable", { password: tfaPassword, code: tfaCode.trim() });
      setTfaPassword("");
      setTfaCode("");
      tfa.reload();
      push("Two-factor authentication disabled", "success");
    } catch (err) {
      setTfaError(err instanceof ApiError ? err.message : "Could not disable 2FA");
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title="Settings"
        description="Organization profile, extraction defaults and the immutable audit trail."
        actions={org.onboarding_completed_at ? undefined : <Button variant="primary" onClick={() => void completeOnboarding()}>Mark onboarding complete</Button>}
      />

      <div className="grid grid-2">
        <Card title="Organization profile">
          <div className="form-grid">
            <Field label="Workspace name"><input className="input" value={org.name ?? ""} onChange={(e) => setOrg("name", e.target.value)} disabled={!canManageSettings} /></Field>
            <Field label="Legal name"><input className="input" value={org.legal_name ?? ""} onChange={(e) => setOrg("legal_name", e.target.value)} disabled={!canManageSettings} /></Field>
            <Field label="Tax ID"><input className="input" value={org.tax_id ?? ""} onChange={(e) => setOrg("tax_id", e.target.value)} disabled={!canManageSettings} /></Field>
            <Field label="Phone"><input className="input" value={org.phone ?? ""} onChange={(e) => setOrg("phone", e.target.value)} disabled={!canManageSettings} /></Field>
            <Field label="Currency"><input className="input" maxLength={3} value={org.currency ?? "IDR"} onChange={(e) => setOrg("currency", e.target.value.toUpperCase())} disabled={!canManageSettings} /></Field>
            <Field label="Timezone"><input className="input" value={org.timezone ?? "Asia/Jakarta"} onChange={(e) => setOrg("timezone", e.target.value)} disabled={!canManageSettings} /></Field>
            <Field label="Address" className="span-2"><input className="input" value={org.address ?? ""} onChange={(e) => setOrg("address", e.target.value)} disabled={!canManageSettings} /></Field>
          </div>
          <div className="row" style={{ marginTop: 14 }}>
            <Button variant="primary" loading={busy} disabled={!canManageSettings} onClick={() => void saveOrg()}>Save profile</Button>
            <span className="muted tiny">Workspace ID: <span className="mono">{org.id}</span></span>
          </div>
        </Card>

        <Card title="Extraction defaults">
          <div className="stack">
            <label className="checkline">
              <input
                type="checkbox"
                checked={Boolean(values.image_mirroring)}
                disabled={!(entitlements?.features?.includes("image_mirroring") ?? true)}
                onChange={(e) => setSetting("image_mirroring", e.target.checked)}
              />
              <span>
                Mirror product images to workspace storage
                {!(entitlements?.features?.includes("image_mirroring") ?? true) && (
                  <span className="muted tiny"> — Business plan required</span>
                )}
              </span>
            </label>
            <Field label="Minimum accepted quality (0–100)">
              <input className="input" type="number" min="0" max="100" value={Number(values.extraction_min_quality ?? 0)} onChange={(e) => setSetting("extraction_min_quality", Number(e.target.value))} />
            </Field>
            <Field label="Review threshold" hint="Products below this score are flagged for review.">
              <input className="input" type="number" min="0" max="100" value={Number(values.require_review_below ?? 50)} onChange={(e) => setSetting("require_review_below", Number(e.target.value))} />
            </Field>
            <Field label="Low stock threshold">
              <input className="input" type="number" min="0" value={Number(values.low_stock_threshold ?? 5)} onChange={(e) => setSetting("low_stock_threshold", Number(e.target.value))} />
            </Field>
            <Field label="Sync interval (hours)">
              <input className="input" type="number" min="1" value={Number(values.sync_interval_hours ?? 24)} onChange={(e) => setSetting("sync_interval_hours", Number(e.target.value))} />
            </Field>
            <Button variant="primary" loading={busy} onClick={() => void saveSettings()}>Save extraction settings</Button>
          </div>
        </Card>
      </div>

      <Card title="Two-factor authentication" subtitle="TOTP (Google Authenticator, 1Password, Authy) with single-use recovery codes" style={{ marginTop: 16 }}>
        {tfaError && <div className="error-state" style={{ marginBottom: 12 }}><div><strong>Two-factor error</strong><p>{tfaError}</p></div></div>}
        {tfa.data?.enabled ? (
          <div className="grid grid-2">
            <div>
              <div className="row" style={{ marginBottom: 10 }}>
                <Badge tone="success" dot>Enabled</Badge>
                <span className="muted small">{tfa.data.recovery_codes_remaining} recovery codes remaining</span>
              </div>
              <p className="muted small">
                Sign-in requires a 6-digit code. Store recovery codes offline; each can be used once.
              </p>
            </div>
            <div className="stack-sm">
              <Field label="Confirm password">
                <input className="input" type="password" value={tfaPassword} onChange={(e) => setTfaPassword(e.target.value)} />
              </Field>
              <Field label="Current 2FA code">
                <input className="input" inputMode="numeric" value={tfaCode} onChange={(e) => setTfaCode(e.target.value)} placeholder="123456 or recovery code" />
              </Field>
              <Button variant="danger" loading={busy} onClick={() => void disable2FA()}>Disable two-factor</Button>
            </div>
          </div>
        ) : tfaSetup ? (
          <div className="grid grid-2">
            <div className="stack-sm">
              <p className="muted small">Add this secret to your authenticator app, then confirm with a generated code.</p>
              <pre className="json-block">{tfaSetup.secret}</pre>
              <div className="row">
                <CopyButton value={tfaSetup.secret} label="Copy secret" />
                <a className="btn btn-ghost btn-sm" href={tfaSetup.otpauth_url}>Open otpauth link</a>
              </div>
            </div>
            <div className="stack-sm">
              <Field label="6-digit code">
                <input className="input" inputMode="numeric" autoFocus value={tfaCode} onChange={(e) => setTfaCode(e.target.value)} placeholder="123456" />
              </Field>
              <Button variant="primary" loading={busy} onClick={() => void enable2FA()}>Enable two-factor</Button>
              <Button variant="ghost" onClick={() => setTfaSetup(null)}>Cancel</Button>
            </div>
          </div>
        ) : (
          <div className="row-between">
            <div>
              <Badge tone="neutral">Not enabled</Badge>
              <p className="muted small" style={{ marginTop: 6 }}>
                Protect the workspace with a second factor. Recommended for owners and admins.
              </p>
            </div>
            <Button variant="primary" onClick={() => void start2FA()}>Set up 2FA</Button>
          </div>
        )}
      </Card>

      <Modal open={!!recoveryCodes} onClose={() => setRecoveryCodes(null)} title="Recovery codes" description="Store these offline. Each code works once and will not be shown again.">
        {recoveryCodes && (
          <div className="stack">
            <pre className="json-block">{recoveryCodes.join("\n")}</pre>
            <CopyButton value={recoveryCodes.join("\n")} label="Copy all codes" />
            <p className="muted tiny">If you lose your authenticator and recovery codes, an owner must disable 2FA from the account settings.</p>
          </div>
        )}
      </Modal>

      <Card title="Audit trail" subtitle="Most recent 20 events for this workspace" style={{ marginTop: 16 }} padded={false}>
        <DataTable
          rows={audit.data ?? []}
          loading={audit.loading}
          rowKey={(a) => a.id}
          empty={<p className="muted small" style={{ padding: 14 }}>No audit entries yet.</p>}
          columns={[
            { key: "action", header: "Action", render: (a) => <span className="mono small">{a.action}</span> },
            { key: "entity", header: "Entity", render: (a) => <span className="small">{a.entity_type} {a.entity_id ? `· ${a.entity_id.slice(0, 10)}…` : ""}</span> },
            { key: "actor", header: "Actor", render: (a) => <Badge tone="neutral">{a.actor_type}</Badge> },
            { key: "ip", header: "IP", render: (a) => <span className="mono tiny">{a.ip || "—"}</span> },
            { key: "at", header: "When", align: "right", render: (a) => <span className="muted small">{fmtDateTime(a.created_at)}</span> },
          ]}
        />
      </Card>
    </>
  );
}
