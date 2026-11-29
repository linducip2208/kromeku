import { Link, Navigate } from "react-router-dom";
import { Icon } from "../components/ui";
import { LogoMark } from "../components/Logo";
import { useAuth } from "../context/AuthContext";
import "../landing.css";

const SOURCES = [
  "Shopee",
  "Tokopedia",
  "Shopify",
  "WooCommerce",
  "WordPress",
  "Generic product pages",
  "Custom selectors",
];

const FLOW = [
  {
    n: "01",
    title: "Connect a source",
    actor: "Operator",
    text: "Register a marketplace, a storefront or custom CSS selectors — or simply open a product page with the extension.",
    tags: ["7 adapters", "custom rules"],
  },
  {
    n: "02",
    title: "Capture product data",
    actor: "Extension + API",
    text: "Read rendered DOM, JSON-LD, Open Graph, microdata and embedded product JSON from public pages.",
    tags: ["detail + listing", "batch + multi-select"],
  },
  {
    n: "03",
    title: "Normalize & dedupe",
    actor: "Kromeku",
    text: "Canonical URL, money and currency parsing, SKU and variant cleanup. Duplicates are caught by URL, external ID or SKU.",
    tags: ["quality score", "change history"],
  },
  {
    n: "04",
    title: "Review & map",
    actor: "Operator",
    text: "Edit price, stock, images and description, then map each source category to a WooCommerce category per store.",
    tags: ["bulk edit", "per-store mapping"],
  },
  {
    n: "05",
    title: "Publish",
    actor: "Queue + wc/v3",
    text: "One job per product and store creates a simple product through the official REST API, as draft, pending or published.",
    tags: ["draft / publish", "create once"],
  },
  {
    n: "06",
    title: "Sync & retry",
    actor: "Kromeku",
    text: "Remote product IDs are stored per store. Later runs update in place; failures keep the API message and can be retried.",
    tags: ["update in place", "retry with backoff"],
  },
];

const FEATURE_GROUPS = [
  {
    key: "extract",
    icon: "extension",
    title: "Extraction",
    lead: "Get public product data out of the page without brittle copy-paste.",
    items: [
      {
        title: "Chrome MV3 extension",
        text: "Detects product and listing pages, multi-selects items, auto-scrolls with a limit, and keeps its queue across service-worker restarts.",
      },
      {
        title: "7 bundled adapters + custom rules",
        text: "Shopee, Tokopedia, Shopify, WooCommerce, WordPress, generic pages, and tenant-defined CSS selectors.",
      },
      {
        title: "Multiple extraction methods",
        text: "JSON-LD, Open Graph, microdata, embedded product state and DOM heuristics, with a quality score on every result.",
      },
    ],
  },
  {
    key: "catalog",
    icon: "products",
    title: "Catalog",
    lead: "One schema, so the same product can go to several stores later.",
    items: [
      {
        title: "Normalized product schema",
        text: "Title, description, price, currency, discount, stock, SKU, variants, attributes, images, seller and shipping fields.",
      },
      {
        title: "Duplicate control",
        text: "URL hash, source external ID and SKU checks, scoped per tenant. The same source product can still exist in another tenant.",
      },
      {
        title: "Editable catalog",
        text: "Search, filter, bulk edit, archive and history. Missing fields stay empty — the platform never invents product data.",
      },
    ],
  },
  {
    key: "woocommerce",
    icon: "stores",
    title: "WooCommerce",
    lead: "Publishing is verified against the store, not assumed from a green button.",
    items: [
      {
        title: "Multiple stores per tenant",
        text: "Each store has its own encrypted REST credentials, default status and sync toggles for price, stock, description and images.",
      },
      {
        title: "Verified create and update",
        text: "First publish creates the product; later publishes update it in place. A mapping is written only after WooCommerce returns a product ID.",
      },
      {
        title: "Category mapping and sync",
        text: "Map source categories per store, sync mapped products only, and keep every failed publish with its provider error for retry.",
      },
    ],
  },
  {
    key: "operations",
    icon: "jobs",
    title: "Operations",
    lead: "The boring parts that decide whether a catalog operation survives a bad day.",
    items: [
      {
        title: "Durable queue",
        text: "MySQL-backed jobs with bounded workers, backoff, dead letters, cancellation and recovery after a restart.",
      },
      {
        title: "Tenant isolation and secrets",
        text: "Every query is scoped to the authenticated tenant. Store credentials and tokens are encrypted at rest.",
      },
      {
        title: "Plans, quotas and API access",
        text: "Server-enforced product, job, source, seat and store limits, scoped API keys and an audit trail.",
      },
    ],
  },
];

const SECURITY = [
  { icon: "platform", title: "Tenant isolation", text: "Every query is scoped to the tenant from the authenticated principal." },
  { icon: "users", title: "Roles and scopes", text: "Owner, admin, manager, analyst and viewer; API keys never outrank their user." },
  { icon: "settings", title: "2FA and recovery", text: "TOTP, single-use recovery codes and hashed reset tokens." },
  { icon: "history", title: "Audit trail", text: "Logins, billing, catalog and publishing actions are written to an audit log." },
];

const PLANS = [
  { name: "Free", price: "Rp 0", note: "forever", features: ["100 products", "500 credits / month", "1 source", "1 WooCommerce store", "CSV export"] },
  { name: "Pro", price: "Rp 199.000", note: "per month", featured: true, features: ["5,000 products", "10,000 credits / month", "5 sources", "3 WooCommerce stores", "All connectors", "API access"] },
  { name: "Business", price: "Rp 799.000", note: "per month", features: ["50,000 products", "100,000 credits / month", "20 sources", "10 WooCommerce stores", "Image mirroring", "Category mapping"] },
  { name: "Enterprise", price: "Rp 4.999.000", note: "per month", features: ["1,000,000 products", "2,000,000 credits / month", "200 sources", "100 WooCommerce stores", "Custom connectors", "Dedicated support"] },
];

const FAQ = [
  { q: "Which sources can be scraped?", a: "Bundled adapters cover Shopee, Tokopedia, Shopify, WooCommerce and WordPress stores, plus generic public product pages and tenant-defined CSS selectors. JavaScript-heavy pages should be captured with the Chrome extension, which reads the rendered page." },
  { q: "Does it scrape private data?", a: "No. It reads public product pages you choose to open. It does not bypass logins, paywalls, CAPTCHAs or anti-bot systems." },
  { q: "How does WooCommerce publishing work?", a: "You connect a store with its REST API key. Kromeku creates simple products through wc/v3, updates mapped products in place, and records failures for retry. Success is only shown after WooCommerce returns a product ID." },
  { q: "Can I publish to more than one store?", a: "Yes. Each tenant can connect multiple WooCommerce stores (plan limits apply), map categories per store and queue the same product to several stores." },
  { q: "Can I self-host?", a: "Yes. The backend is Go with MySQL, shipped as a single binary plus a static dashboard." },
  { q: "What happens when the trial ends?", a: "The workspace moves to the Free plan unless you choose a paid plan. Data is not deleted." },
];

export function LandingPage() {
  const { user, loading } = useAuth();

  if (!loading && user) return <Navigate to="/overview" replace />;

  return (
    <div className="lp">
      <header className="lp-header">
        <div className="lp-wrap lp-header-inner">
          <Link to="/" className="lp-brand" aria-label="Kromeku home">
            <LogoMark size={40} />
            <span>
              <strong>Kromeku</strong>
              <small>Marketplace → WooCommerce</small>
            </span>
          </Link>
          <nav className="lp-nav" aria-label="Main">
            <a href="#pipeline">Workflow</a>
            <a href="#features">Features</a>
            <a href="#security">Security</a>
            <a href="#pricing">Pricing</a>
            <a href="#faq">FAQ</a>
          </nav>
          <div className="lp-header-actions">
            <Link to="/login" className="lp-btn lp-btn-ghost">Sign in</Link>
            <Link to="/register" className="lp-btn lp-btn-primary">Start free trial</Link>
          </div>
        </div>
      </header>

      <main>
        <section className="lp-hero">
          <div className="lp-hero-glow" aria-hidden="true" />
          <div className="lp-wrap lp-hero-grid">
            <div className="lp-hero-copy">
              <span className="lp-eyebrow">Marketplace → WooCommerce</span>
              <h1>
                Scrape product pages. <span>Publish to WooCommerce.</span>
              </h1>
              <p className="lp-lead">
                Extract from marketplaces and public product pages, normalize into one catalog, then publish to one or
                many WooCommerce stores through the official REST API. Every remote product ID is recorded.
              </p>
              <div className="lp-hero-actions">
                <Link to="/register" className="lp-btn lp-btn-primary lp-btn-lg">
                  Start 14-day trial <Icon name="arrow" size={16} />
                </Link>
                <Link to="/login" className="lp-btn lp-btn-ghost lp-btn-lg">Sign in</Link>
              </div>
              <ul className="lp-hero-points">
                <li><Icon name="check" size={14} /> 2,000 trial credits</li>
                <li><Icon name="check" size={14} /> No card required</li>
                <li><Icon name="check" size={14} /> Free plan includes 1 store</li>
              </ul>
            </div>

            <div className="lp-mock" aria-hidden="true">
              <div className="lp-mock-top">
                <span className="lp-mock-dot" />
                <span className="lp-mock-dot" />
                <span className="lp-mock-dot" />
                <span className="lp-mock-url">kromeku / woocommerce</span>
              </div>
              <div className="lp-mock-body">
                <div className="lp-mock-kpis">
                  <div><span>Products</span><strong>8,420</strong><em>+312 this week</em></div>
                  <div><span>Published</span><strong>7,986</strong><em>2 stores</em></div>
                  <div><span>Failed jobs</span><strong>3</strong><em>ready to retry</em></div>
                </div>
                <div className="lp-mock-chart">
                  {[32, 48, 38, 56, 44, 68, 61, 78, 70, 88, 76, 96].map((h, i) => (
                    <span key={i} style={{ height: `${h}%` }} />
                  ))}
                </div>
                <div className="lp-mock-rows">
                  {[
                    ["Kemeja Linen Premium", "Rp 249.000", "42"],
                    ["Sepatu Canvas Classic", "Rp 389.000", "18"],
                    ["Tas Kanvas Daily", "Rp 179.000", "27"],
                  ].map(([name, price, stock]) => (
                    <div key={name} className="lp-mock-row">
                      <span className="lp-mock-thumb" />
                      <span className="lp-mock-name">{name}</span>
                      <span>{price}</span>
                      <span className="lp-mock-stock">{stock} pcs</span>
                    </div>
                  ))}
                </div>
              </div>
            </div>
          </div>
        </section>

        <section className="lp-sources" aria-label="Supported sources">
          <div className="lp-wrap lp-sources-inner">
            <span className="lp-sources-label">Reads public pages from</span>
            <div className="lp-source-chips">
              {SOURCES.map((source) => <span key={source}>{source}</span>)}
            </div>
            <span className="lp-sources-publish">
              <Icon name="arrow" size={14} /> publishes through <strong>wc/v3</strong>
            </span>
          </div>
        </section>

        <section className="lp-section" id="pipeline">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Business workflow</span>
              <h2>From a product URL to a verified WooCommerce product.</h2>
              <p>
                Six stages, one tenant-scoped record. Extraction, review and publishing are separate on purpose, so a bad
                page never reaches a live store unchecked.
              </p>
            </div>
            <div className="lp-flow">
              {FLOW.map((step) => (
                <article key={step.n} className="lp-flow-card">
                  <div className="lp-flow-top">
                    <span className="lp-flow-n">{step.n}</span>
                    <span className="lp-flow-actor">{step.actor}</span>
                  </div>
                  <h3>{step.title}</h3>
                  <p>{step.text}</p>
                  <div className="lp-flow-tags">
                    {step.tags.map((tag) => <span key={tag}>{tag}</span>)}
                  </div>
                </article>
              ))}
            </div>
            <div className="lp-flow-note">
              <Icon name="check" size={15} />
              <span>
                A publish is marked successful only after WooCommerce returns a product ID. Failures stay visible with the
                provider message and can be retried from the activity view.
              </span>
            </div>
          </div>
        </section>

        <section className="lp-section lp-section-tint" id="features">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Capabilities</span>
              <h2>The whole path, not just a scraper.</h2>
              <p>
                Four layers: capture, catalog, WooCommerce publishing and the operations that keep jobs, secrets and
                quotas under control.
              </p>
            </div>
            <div className="lp-feature-bands">
              {FEATURE_GROUPS.map((group) => (
                <div key={group.key} className="lp-feature-band">
                  <div className="lp-feature-band-head">
                    <span className="lp-feature-band-icon"><Icon name={group.icon} size={18} /></span>
                    <h3>{group.title}</h3>
                    <p>{group.lead}</p>
                  </div>
                  <div className="lp-feature-list">
                    {group.items.map((item) => (
                      <article key={item.title} className="lp-feature">
                        <h4>{item.title}</h4>
                        <p>{item.text}</p>
                      </article>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-security" id="security">
          <div className="lp-wrap lp-security-grid">
            <div>
              <span className="lp-eyebrow">Security</span>
              <h2>Tenant isolation is enforced in the API.</h2>
              <p>
                Roles, scopes, hashed credentials and per-tenant checks are part of every request. The dashboard never
                decides access on its own.
              </p>
              <Link to="/register" className="lp-btn lp-btn-primary">Create a workspace</Link>
            </div>
            <div className="lp-security-grid-cards">
              {SECURITY.map((item) => (
                <article key={item.title}>
                  <span><Icon name={item.icon} size={17} /></span>
                  <h3>{item.title}</h3>
                  <p>{item.text}</p>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-section" id="pricing">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Pricing</span>
              <h2>Start free, upgrade when the catalog grows.</h2>
              <p>Prices in IDR. The 14-day trial uses Pro limits with 2,000 credits.</p>
            </div>
            <div className="lp-plans">
              {PLANS.map((plan) => (
                <article key={plan.name} className={`lp-plan ${plan.featured ? "featured" : ""}`}>
                  {plan.featured && <span className="lp-plan-badge">Most popular</span>}
                  <h3>{plan.name}</h3>
                  <p className="lp-plan-price">{plan.price}<span>{plan.note}</span></p>
                  <ul>
                    {plan.features.map((feature) => (
                      <li key={feature}><Icon name="check" size={13} /> {feature}</li>
                    ))}
                  </ul>
                  <Link to="/register" className={`lp-btn ${plan.featured ? "lp-btn-primary" : "lp-btn-ghost"}`}>
                    {plan.name === "Free" ? "Start free" : "Start trial"}
                  </Link>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-section lp-section-tint" id="faq">
          <div className="lp-wrap lp-faq">
            <div className="lp-section-head">
              <span className="lp-eyebrow">FAQ</span>
              <h2>Straight answers.</h2>
            </div>
            {FAQ.map((item) => (
              <details key={item.q} className="lp-faq-item">
                <summary>{item.q}</summary>
                <p>{item.a}</p>
              </details>
            ))}
          </div>
        </section>

        <section className="lp-cta">
          <div className="lp-wrap lp-cta-inner">
            <div>
              <h2>Bring your first store in today.</h2>
              <p>Connect WooCommerce, import a catalog and publish a draft in minutes. 14 days, 2,000 credits, no card.</p>
            </div>
            <div className="lp-cta-actions">
              <Link to="/register" className="lp-btn lp-btn-primary lp-btn-lg">Create workspace</Link>
              <Link to="/login" className="lp-btn lp-btn-ghost lp-btn-lg">Sign in</Link>
            </div>
          </div>
        </section>
      </main>

      <footer className="lp-footer">
        <div className="lp-wrap lp-footer-grid">
          <div>
            <Link to="/" className="lp-brand" aria-label="Kromeku home">
              <LogoMark size={40} />
              <span><strong>Kromeku</strong><small>Marketplace → WooCommerce</small></span>
            </Link>
            <p>Public product data into an auditable WooCommerce catalog.</p>
          </div>
          <div>
            <h4>Product</h4>
            <a href="#pipeline">Workflow</a>
            <a href="#features">Features</a>
            <a href="#pricing">Pricing</a>
          </div>
          <div>
            <h4>Company</h4>
            <a href="#security">Security</a>
            <a href="#faq">FAQ</a>
            <Link to="/login">Sign in</Link>
          </div>
          <div>
            <h4>Legal</h4>
            <Link to="/terms">Terms of Service</Link>
            <Link to="/privacy">Privacy Policy</Link>
          </div>
        </div>
        <div className="lp-wrap lp-footer-bottom">
          <span>© {new Date().getFullYear()} Kromeku</span>
          <span>Reads public pages only. No CAPTCHA or login bypass.</span>
        </div>
      </footer>
    </div>
  );
}
