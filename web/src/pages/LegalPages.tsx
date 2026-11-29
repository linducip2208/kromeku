import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { LogoMark } from "../components/Logo";

const UPDATED = "29 November 2026";

interface LegalConfig {
  product_name: string;
  entity_name: string;
  address: string;
  contact_email: string;
  jurisdiction: string;
  retention_days: number;
}

const LEGAL_FALLBACK: LegalConfig = {
  product_name: "Kromeku",
  entity_name: "",
  address: "",
  contact_email: "",
  jurisdiction: "Indonesia",
  retention_days: 30,
};

let legalPromise: Promise<Partial<LegalConfig>> | null = null;

function loadLegal(): Promise<Partial<LegalConfig>> {
  if (!legalPromise) {
    legalPromise = fetch("/api/v1/legal", { headers: { Accept: "application/json" } })
      .then(async (res) => {
        if (!res.ok) return {};
        const payload = (await res.json()) as { data?: Partial<LegalConfig> };
        return payload.data ?? {};
      })
      .catch(() => ({}));
  }
  return legalPromise;
}

function useLegal(): LegalConfig {
  const [config, setConfig] = useState<LegalConfig>(LEGAL_FALLBACK);
  useEffect(() => {
    let active = true;
    void loadLegal().then((data) => {
      if (active) setConfig({ ...LEGAL_FALLBACK, ...data });
    });
    return () => {
      active = false;
    };
  }, []);
  return config;
}

function orPlaceholder(value: string, placeholder: string): string {
  return value.trim() ? value : placeholder;
}

function LegalShell({ title, subtitle, children }: { title: string; subtitle: string; children: React.ReactNode }) {
  const legal = useLegal();
  return (
    <div className="legal-shell">
      <header className="legal-head">
        <Link to="/login" className="legal-brand">
          <span className="brand-mark"><LogoMark size={38} /></span>
          <strong>{legal.product_name}</strong>
        </Link>
        <nav className="legal-nav">
          <Link to="/terms">Terms</Link>
          <Link to="/privacy">Privacy</Link>
          <Link to="/login">Sign in</Link>
        </nav>
      </header>
      <main className="legal-body">
        <h1>{title}</h1>
        <p className="legal-meta">Last updated: {UPDATED}</p>
        <div className="legal-warning">
          {legal.entity_name && legal.contact_email
            ? "Operator review required: have a qualified lawyer confirm the entity, jurisdiction, refund and retention terms before publishing a paid offer."
            : "Template document. Set LEGAL_ENTITY_NAME and LEGAL_CONTACT_EMAIL (plus address, jurisdiction and retention) in the API environment, then have a qualified lawyer review the result."}
        </div>
        <p className="legal-sub">{subtitle}</p>
        {children}
      </main>
      <footer className="legal-foot">
        <span>© {new Date().getFullYear()} {orPlaceholder(legal.entity_name, "[Legal entity name]")}</span>
        <span>
          <Link to="/terms">Terms</Link> · <Link to="/privacy">Privacy</Link>
        </span>
      </footer>
    </div>
  );
}

export function TermsPage() {
  const legal = useLegal();
  const entity = orPlaceholder(legal.entity_name, "[Legal entity name]");
  const address = orPlaceholder(legal.address, "[address]");
  const contact = orPlaceholder(legal.contact_email, "[support email]");
  const jurisdiction = orPlaceholder(legal.jurisdiction, "[jurisdiction]");
  return (
    <LegalShell
      title="Terms of Service"
      subtitle="These terms govern use of the Kromeku workspace, API and browser extension."
    >
      <h2>1. The service</h2>
      <p>
        Kromeku is software for extracting publicly available product information from web pages that you choose,
        normalizing it into a catalog, and publishing that catalog to WooCommerce stores through the official REST API.
        The service is provided by <strong>{entity}</strong>, registered at <strong>{address}</strong>.
      </p>

      <h2>2. Accounts and acceptable use</h2>
      <ul>
        <li>You are responsible for the accuracy of the data you extract and for the credentials of your team members.</li>
        <li>
          You may only extract content you are entitled to access. You must comply with the terms of service, robots
          directives and applicable law of every site you target.
        </li>
        <li>
          The service must not be used to bypass authentication, paywalls, CAPTCHAs, rate limits or technical protection
          measures, or to collect personal data without a lawful basis.
        </li>
        <li>Abuse, unauthorized access attempts and resale of access without a written agreement are prohibited.</li>
      </ul>

      <h2>3. Plans, credits and payment</h2>
      <p>
        Paid plans are billed per the interval shown at checkout. Extraction credits are consumed per processed item as
        described in the plan. Invoices are due on the stated date. We may suspend write access for accounts that remain
        unpaid after the grace period.
      </p>

      <h2>4. Availability and support</h2>
      <p>
        We aim to keep the service available but do not guarantee uninterrupted operation. Maintenance, third-party outages
        and changes to target websites may affect extraction. Support is provided through <strong>{contact}</strong>.
      </p>

      <h2>5. Data and intellectual property</h2>
      <p>
        You retain ownership of the data you import or extract. We process it only to provide the service. The software,
        branding and documentation remain the property of <strong>{entity}</strong>. You are responsible for
        having the rights required to use any content you process.
      </p>

      <h2>6. Liability</h2>
      <p>
        To the maximum extent permitted by law, our aggregate liability is limited to the fees paid in the twelve months
        before the event giving rise to the claim. We are not liable for indirect or consequential loss, including lost
        profit or lost data, where you have not maintained your own backups.
      </p>

      <h2>7. Termination</h2>
      <p>
        You may stop using the service at any time and request export of your data. We may suspend or terminate accounts
        that breach these terms or applicable law. On termination, data is deleted according to the retention period in the
        Privacy Policy.
      </p>

      <h2>8. Governing law</h2>
      <p>
        These terms are governed by the laws of the Republic of {jurisdiction === "Indonesia" ? "Indonesia" : jurisdiction}, with disputes resolved in the courts of
        <strong> {jurisdiction}</strong>, unless mandatory consumer law provides otherwise.
      </p>
    </LegalShell>
  );
}

export function PrivacyPage() {
  const legal = useLegal();
  const entity = orPlaceholder(legal.entity_name, "[Legal entity name]");
  const contact = orPlaceholder(legal.contact_email, "[privacy email]");
  return (
    <LegalShell
      title="Privacy Policy"
      subtitle="What the Kromeku workspace collects, why it is collected, and how long it is kept."
    >
      <h2>1. Who is responsible</h2>
      <p>
        <strong>{entity}</strong> ("we") operates Kromeku. Privacy questions and data subject requests
        can be sent to <strong>{contact}</strong>.
      </p>

      <h2>2. Data we process</h2>
      <ul>
        <li>
          <strong>Account data:</strong> name, email address, organization name, role, hashed password, optional two-factor
          secret and recovery codes.
        </li>
        <li>
          <strong>Workspace data:</strong> sources you configure, products, images, orders, inventory, sales, expenses,
          invoices and audit records.
        </li>
        <li>
          <strong>Technical data:</strong> IP address, user agent, request identifiers, login timestamps and session
          metadata, used for security and troubleshooting.
        </li>
        <li>
          <strong>Billing data:</strong> plan, invoices, payment reference and status. Card data is handled by the payment
          provider, not stored by us.
        </li>
      </ul>

      <h2>3. Why we process it</h2>
      <p>
        To create and secure accounts, provide the extraction and commerce features, enforce plan limits, issue invoices,
        prevent abuse and comply with legal obligations.
      </p>

      <h2>4. Cookies and local storage</h2>
      <p>
        The dashboard stores access and refresh tokens in browser local storage to keep you signed in. The browser extension
        stores its connection settings and queue in Chrome storage. No advertising or cross-site tracking cookies are used.
      </p>

      <h2>5. Sharing</h2>
      <p>
        Data is shared only with processors needed to run the service: hosting, database, email delivery and payment
        providers, under written data processing terms. We do not sell personal data.
      </p>

      <h2>6. Retention</h2>
      <p>
        Account and workspace data is kept while the account is active. After closure it is deleted or anonymized within
        <strong> {legal.retention_days} days</strong>, except records we must keep for tax and accounting purposes (invoices) and security
        logs, which are retained for a limited period.
      </p>

      <h2>7. Security</h2>
      <p>
        Passwords are hashed with bcrypt. Session tokens are stored as digests, not plaintext. Two-factor authentication is
        available. Tenant data is isolated per workspace and access is checked on the server for every request.
      </p>

      <h2>8. Your rights</h2>
      <p>
        You may request access, correction, export or deletion of your personal data, and object to processing, by writing
        to <strong>{contact}</strong>. We respond within the period required by applicable law, including Indonesia’s
        Personal Data Protection Law (UU PDP).
      </p>

      <h2>9. International transfers</h2>
      <p>
        If infrastructure or processors are located outside Indonesia, transfers rely on appropriate safeguards as required
        by applicable law.
      </p>

      <h2>10. Changes</h2>
      <p>
        Material changes to this policy are announced in the workspace or by email before they take effect.
      </p>
    </LegalShell>
  );
}
