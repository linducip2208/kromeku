import { useEffect, useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { ApiError, api } from "../lib/api";
import { useAuth } from "../context/AuthContext";
import { Button, Field, Icon } from "../components/ui";

export function AuthShell({ children }: { children: React.ReactNode }) {
  return (
    <div className="auth-shell">
      <aside className="auth-brand">
        <div className="auth-brand-top">
          <span className="brand-mark">US</span>
          <div className="brand-copy">
            <strong style={{ color: "#f8fafc" }}>Universal Scraper</strong>
            <span style={{ color: "#7c8aa3" }}>Universal Commerce Management</span>
          </div>
        </div>
        <div>
          <h1>Turn public product data into a commerce operation.</h1>
          <p className="lead">
            One workspace for extraction, catalog normalization, multi-store inventory, orders and profit reporting.
            Bring your own sources — the platform is not tied to a single marketplace.
          </p>
          <ul className="auth-points">
            <li>
              <Icon name="check" size={15} />
              <span>Chrome extension and backend connectors share one universal product schema.</span>
            </li>
            <li>
              <Icon name="check" size={15} />
              <span>Tenant-isolated data, scoped API keys and revocable extension credentials.</span>
            </li>
            <li>
              <Icon name="check" size={15} />
              <span>Plan quotas and credits are enforced on the server, never in the browser.</span>
            </li>
            <li>
              <Icon name="check" size={15} />
              <span>Products, inventory, orders and P&amp;L stay in a single auditable system.</span>
            </li>
          </ul>
        </div>
        <div className="auth-brand-foot">Self-hosted Go API · MySQL · Manifest V3 extension</div>
        <div className="auth-legal">
          <Link to="/terms">Terms of Service</Link>
          <span aria-hidden="true">·</span>
          <Link to="/privacy">Privacy Policy</Link>
        </div>
      </aside>
      <section className="auth-form-side">{children}</section>
    </div>
  );
}

export function LoginPage() {
  const { login } = useAuth();
  const navigate = useNavigate();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [devCreds, setDevCreds] = useState<{ email: string; password: string } | null>(null);
  const [needs2fa, setNeeds2fa] = useState(false);
  const [totpCode, setTotpCode] = useState("");

  useEffect(() => {
    let active = true;
    fetch("/api/v1/auth/dev-credentials", { headers: { Accept: "application/json" } })
      .then(async (res) => {
        if (!res.ok) return null;
        return (await res.json()) as { data?: { email?: string; password?: string } };
      })
      .then((payload) => {
        if (active && payload?.data?.email && payload.data.password) {
          setDevCreds({ email: payload.data.email, password: payload.data.password });
        }
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await login(email.trim(), password, needs2fa ? totpCode.trim() : undefined);
      navigate("/overview");
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.code === "totp_required") {
          setNeeds2fa(true);
          setError("Enter the 6-digit code from your authenticator app.");
        } else if (err.code === "invalid_totp") {
          setNeeds2fa(true);
          setError("That two-factor code is not valid.");
        } else {
          setError(err.message);
        }
      } else {
        setError("Sign-in failed");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <form className="auth-form" onSubmit={submit}>
        <div>
          <h2>Sign in to your workspace</h2>
          <p className="sub">Use the owner or team credentials created for your organization.</p>
        </div>
        {error && <div className="error-box">{error}</div>}
        {new URLSearchParams(window.location.search).get("reset") === "1" && (
          <div className="notice-box">
            <Icon name="check" size={16} />
            <span>Password updated. Sign in with your new password.</span>
          </div>
        )}
        {devCreds && (
          <div className="dev-creds">
            <div className="dev-creds-head">
              <Icon name="platform" size={14} />
              <strong>Development admin</strong>
              <span className="badge badge-warning">DEV ONLY</span>
            </div>
            <div className="dev-creds-row">
              <span>Email</span>
              <code>{devCreds.email}</code>
            </div>
            <div className="dev-creds-row">
              <span>Password</span>
              <code>{devCreds.password}</code>
            </div>
            <div className="dev-creds-actions">
              <Button
                type="button"
                size="sm"
                variant="primary"
                onClick={() => {
                  setEmail(devCreds.email);
                  setPassword(devCreds.password);
                }}
              >
                Use these credentials
              </Button>
              <span className="tiny muted">Served by the API only in development; disabled automatically in production.</span>
            </div>
          </div>
        )}
        <Field label="Email">
          <input
            className="input"
            type="email"
            autoComplete="username"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="you@company.com"
          />
        </Field>
        <Field label="Password">
          <input
            className="input"
            type="password"
            autoComplete="current-password"
            required
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="••••••••••"
          />
        </Field>
        {needs2fa && (
          <Field label="Two-factor code" hint="6-digit TOTP code or a recovery code.">
            <input
              className="input"
              inputMode="numeric"
              autoComplete="one-time-code"
              value={totpCode}
              onChange={(e) => setTotpCode(e.target.value)}
              placeholder="123 456"
              autoFocus
            />
          </Field>
        )}
        <Button type="submit" variant="primary" loading={busy} className="btn-block">
          Sign in
        </Button>
        <p className="auth-alt">
          <Link to="/forgot-password">Forgot your password?</Link>
        </p>
        <p className="auth-alt">
          New here? <Link to="/register">Create a workspace</Link>
        </p>
        <p className="auth-alt">
          Using the browser extension? <Link to="/install">Install it</Link>
        </p>
      </form>
    </AuthShell>
  );
}

export function RegisterPage() {
  const { register } = useAuth();
  const navigate = useNavigate();
  const [form, setForm] = useState({ organization_name: "", name: "", email: "", password: "", confirm: "" });
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const update = (key: keyof typeof form) => (event: React.ChangeEvent<HTMLInputElement>) =>
    setForm((current) => ({ ...current, [key]: event.target.value }));

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    if (form.password !== form.confirm) {
      setError("Passwords do not match");
      return;
    }
    setBusy(true);
    try {
      await register({
        organization_name: form.organization_name.trim(),
        name: form.name.trim(),
        email: form.email.trim(),
        password: form.password,
        timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
      });
      navigate("/onboarding");
    } catch (err) {
      if (err instanceof ApiError && err.details && typeof err.details === "object") {
        const details = Object.values(err.details as Record<string, string>).join(" · ");
        setError(details || err.message);
      } else {
        setError(err instanceof ApiError ? err.message : "Registration failed");
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <form className="auth-form" onSubmit={submit}>
        <div>
          <h2>Create your workspace</h2>
          <p className="sub">Starts on a 14-day Pro trial with 2,000 extraction credits. No card required.</p>
        </div>
        {error && <div className="error-box">{error}</div>}
        <Field label="Organization">
          <input className="input" required minLength={2} value={form.organization_name} onChange={update("organization_name")} placeholder="Acme Commerce" />
        </Field>
        <Field label="Your name">
          <input className="input" required minLength={2} value={form.name} onChange={update("name")} placeholder="Ayu Pratama" />
        </Field>
        <Field label="Work email">
          <input className="input" type="email" required value={form.email} onChange={update("email")} placeholder="ayu@acme.co" />
        </Field>
        <Field label="Password" hint="At least 10 characters with upper case, lower case and a number.">
          <input className="input" type="password" required minLength={10} value={form.password} onChange={update("password")} />
        </Field>
        <Field label="Confirm password">
          <input className="input" type="password" required minLength={10} value={form.confirm} onChange={update("confirm")} />
        </Field>
        <Button type="submit" variant="primary" loading={busy} className="btn-block">
          Create workspace
        </Button>
        <p className="auth-alt">
          Already have an account? <Link to="/login">Sign in</Link>
        </p>
      </form>
    </AuthShell>
  );
}

export function AcceptInvitePage() {
  const { acceptInvite } = useAuth();
  const navigate = useNavigate();
  const params = new URLSearchParams(window.location.search);
  const token = params.get("token") ?? "";
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await acceptInvite({ token, name: name.trim(), password });
      navigate("/overview");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not accept the invitation");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <form className="auth-form" onSubmit={submit}>
        <div>
          <h2>Join your workspace</h2>
          <p className="sub">Set your name and password to activate the invitation.</p>
        </div>
        {!token && <div className="error-box">This link is missing its invitation token. Ask an administrator for a new invite.</div>}
        {error && <div className="error-box">{error}</div>}
        <Field label="Your name">
          <input className="input" required value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Password" hint="At least 10 characters with mixed case and a number.">
          <input className="input" type="password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        </Field>
        <Button type="submit" variant="primary" loading={busy} disabled={!token} className="btn-block">
          Accept invitation
        </Button>
        <p className="auth-alt">
          <Link to="/login">Back to sign in</Link>
        </p>
      </form>
    </AuthShell>
  );
}

export function ForgotPasswordPage() {
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState<{ email_sent: boolean; reset_url?: string } | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const res = await api.forgotPassword(email.trim());
      setSent({ email_sent: res.data.email_sent, reset_url: res.data.reset_url });
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not request a reset link");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <form className="auth-form" onSubmit={submit}>
        <div>
          <h2>Reset your password</h2>
          <p className="sub">Enter the email used for your workspace and we will send a single-use reset link.</p>
        </div>
        {error && <div className="error-box">{error}</div>}
        {sent ? (
          <>
            <div className="notice-box">
              <Icon name="check" size={16} />
              <span>
                If an account exists for that address, a reset link has been sent. The link expires in 30 minutes and can be
                used once.
              </span>
            </div>
            {sent.reset_url && (
              <div className="dev-creds">
                <div className="dev-creds-head">
                  <Icon name="platform" size={14} />
                  <strong>Reset link</strong>
                  <span className="badge badge-warning">DEV ONLY</span>
                </div>
                <div className="dev-creds-actions">
                  <a className="btn btn-sm btn-primary" href={sent.reset_url}>
                    Open reset link
                  </a>
                  <span className="tiny muted">
                    Shown only because this instance is not running in production and no mail was delivered.
                  </span>
                </div>
              </div>
            )}
            <p className="auth-alt">
              <Link to="/login">Back to sign in</Link>
            </p>
          </>
        ) : (
          <>
            <Field label="Email">
              <input
                className="input"
                type="email"
                autoComplete="username"
                required
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@company.com"
              />
            </Field>
            <Button type="submit" variant="primary" loading={busy} className="btn-block">
              Send reset link
            </Button>
            <p className="auth-alt">
              Remembered it? <Link to="/login">Sign in</Link>
            </p>
          </>
        )}
      </form>
    </AuthShell>
  );
}

export function ResetPasswordPage() {
  const navigate = useNavigate();
  const token = new URLSearchParams(window.location.search).get("token") ?? "";
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError(null);
    if (password !== confirm) {
      setError("Passwords do not match");
      return;
    }
    setBusy(true);
    try {
      await api.resetPassword(token, password);
      navigate("/login?reset=1");
    } catch (err) {
      setError(err instanceof ApiError ? err.message : "Could not reset the password");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <form className="auth-form" onSubmit={submit}>
        <div>
          <h2>Choose a new password</h2>
          <p className="sub">All active sessions are signed out once the password changes.</p>
        </div>
        {!token && <div className="error-box">This link is missing its reset token. Request a new link.</div>}
        {error && <div className="error-box">{error}</div>}
        <Field label="New password" hint="At least 10 characters with upper case, lower case and a number.">
          <input
            className="input"
            type="password"
            autoComplete="new-password"
            required
            minLength={10}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </Field>
        <Field label="Confirm new password">
          <input
            className="input"
            type="password"
            autoComplete="new-password"
            required
            minLength={10}
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </Field>
        <Button type="submit" variant="primary" loading={busy} disabled={!token} className="btn-block">
          Update password
        </Button>
        <p className="auth-alt">
          <Link to="/login">Back to sign in</Link>
        </p>
      </form>
    </AuthShell>
  );
}

export function VerifyEmailPage() {
  const token = new URLSearchParams(window.location.search).get("token") ?? "";
  const [state, setState] = useState<"idle" | "working" | "done" | "error">(token ? "working" : "error");
  const [message, setMessage] = useState(token ? "" : "This link is missing its verification token.");
  const [email, setEmail] = useState("");

  useEffect(() => {
    if (!token) return;
    let active = true;
    api
      .verifyEmail(token)
      .then((res) => {
        if (!active) return;
        setEmail(res.data.email);
        setState("done");
      })
      .catch((err) => {
        if (!active) return;
        setMessage(err instanceof ApiError ? err.message : "Could not verify this email address");
        setState("error");
      });
    return () => {
      active = false;
    };
  }, [token]);

  return (
    <AuthShell>
      <div className="auth-form">
        <div>
          <h2>Email verification</h2>
          <p className="sub">Confirming that your account email belongs to you.</p>
        </div>
        {state === "working" && <div className="notice-box">Verifying your email…</div>}
        {state === "done" && (
          <div className="notice-box">
            <Icon name="check" size={16} />
            <span>{email ? `${email} is verified.` : "Your email is verified."}</span>
          </div>
        )}
        {state === "error" && <div className="error-box">{message}</div>}
        <Link className="btn btn-primary btn-block" to="/login">
          Continue to sign in
        </Link>
      </div>
    </AuthShell>
  );
}
