import { Link, Navigate } from "react-router-dom";
import { Icon } from "../components/ui";
import { useAuth } from "../context/AuthContext";
import "../landing.css";

const FEATURES = [
  { icon: "extension", title: "Extract from any store", text: "Chrome extension plus seven connectors read JSON-LD, Open Graph, microdata and embedded state." },
  { icon: "products", title: "One product schema", text: "Canonical URLs, money parsing, variants, attributes and a quality score on every row." },
  { icon: "jobs", title: "Durable extraction jobs", text: "A MySQL queue with backoff, dead letters, tenant concurrency and pause/resume." },
  { icon: "stores", title: "Publish to WooCommerce", text: "Official wc/v3 REST API. Create once, update in place, verify every response before marking success." },
  { icon: "connectors", title: "Many stores, one catalog", text: "Queue products to one or every store, with per-store category mapping and sync field toggles." },
  { icon: "api", title: "Scoped API access", text: "Hashed, expiring keys with method-aware scopes and per-plan rate limits." },
];

const STEPS = [
  { n: "01", title: "Extract", text: "Open a product page with the extension, queue a batch, or point a connector at a marketplace." },
  { n: "02", title: "Normalize", text: "Deduplicate by URL, SKU and external ID; keep change history and quality flags." },
  { n: "03", title: "Publish", text: "Map categories, queue a bulk publish and retry failures. Every remote ID is recorded per store." },
];

const SECURITY = [
  { icon: "platform", title: "Tenant isolation", text: "Every query is scoped to the tenant from the authenticated principal." },
  { icon: "users", title: "Roles and scopes", text: "Owner, admin, manager, analyst and viewer; API keys never outrank their user." },
  { icon: "settings", title: "2FA and recovery", text: "TOTP, single-use recovery codes and hashed reset tokens." },
  { icon: "history", title: "Audit trail", text: "Logins, billing, catalog and admin actions are written to an audit log." },
];

const PLANS = [
  { name: "Free", price: "Rp 0", note: "forever", features: ["100 products", "500 credits / month", "1 source", "1 WooCommerce store", "CSV export"] },
  { name: "Pro", price: "Rp 199.000", note: "per month", featured: true, features: ["5,000 products", "10,000 credits / month", "5 sources", "3 WooCommerce stores", "All connectors", "API access"] },
  { name: "Business", price: "Rp 799.000", note: "per month", features: ["50,000 products", "100,000 credits / month", "20 sources", "10 WooCommerce stores", "Image mirroring", "Category mapping"] },
  { name: "Enterprise", price: "Rp 4.999.000", note: "per month", features: ["1,000,000 products", "2,000,000 credits / month", "200 sources", "100 WooCommerce stores", "Custom connectors", "Dedicated support"] },
];

const FAQ = [
  { q: "Does it scrape private data?", a: "No. It reads public product pages you choose to open. It does not bypass logins, paywalls, CAPTCHAs or anti-bot systems." },
  { q: "How does WooCommerce publishing work?", a: "You connect a store with its REST API key. Kromeku creates simple products through wc/v3, updates mapped products in place, and records failures for retry. Success is only shown after WooCommerce returns a product ID." },
  { q: "Can I publish to more than one store?", a: "Yes. Each tenant can connect multiple WooCommerce stores (plan limits apply), map categories per store and queue the same product to several stores." },
  { q: "Do I need the Chrome extension?", a: "Only for stores that render products in the browser. Server-rendered stores work through backend connectors." },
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
          <Link to="/" className="lp-brand">
            <span className="lp-brand-mark">KM</span>
            <span>
              <strong>Kromeku</strong>
              <small>Marketplace → WooCommerce</small>
            </span>
          </Link>
          <nav className="lp-nav" aria-label="Main">
            <a href="#pipeline">Product</a>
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

        <section className="lp-strip">
          <div className="lp-wrap lp-strip-grid">
            {[
              ["Go API", "single binary"],
              ["MySQL 8", "durable queue"],
              ["Manifest V3", "browser extension"],
              ["WooCommerce", "wc/v3 REST"],
            ].map(([title, sub]) => (
              <div key={title}><strong>{title}</strong><span>{sub}</span></div>
            ))}
          </div>
        </section>

        <section className="lp-section" id="pipeline">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">One pipeline</span>
              <h2>From a product URL to a WooCommerce store.</h2>
              <p>Each step is a real record in MySQL, not a demo animation.</p>
            </div>
            <div className="lp-steps">
              {STEPS.map((step) => (
                <article key={step.n} className="lp-step">
                  <span className="lp-step-n">{step.n}</span>
                  <h3>{step.title}</h3>
                  <p>{step.text}</p>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-section lp-section-tint" id="features">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Features</span>
              <h2>Built for catalog operators, not for demos.</h2>
              <p>Everything below runs against the same tenant-scoped database.</p>
            </div>
            <div className="lp-features">
              {FEATURES.map((feature) => (
                <article key={feature.title} className="lp-feature">
                  <span className="lp-feature-icon"><Icon name={feature.icon} size={19} /></span>
                  <h3>{feature.title}</h3>
                  <p>{feature.text}</p>
                </article>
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
            <Link to="/" className="lp-brand">
              <span className="lp-brand-mark">KM</span>
              <span><strong>Kromeku</strong><small>Marketplace → WooCommerce</small></span>
            </Link>
            <p>Public product data into an auditable WooCommerce catalog.</p>
          </div>
          <div>
            <h4>Product</h4>
            <a href="#pipeline">Pipeline</a>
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
