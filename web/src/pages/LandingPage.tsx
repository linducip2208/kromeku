import { useState } from "react";
import { Link, Navigate } from "react-router-dom";
import { Icon } from "../components/ui";
import { LogoMark } from "../components/Logo";
import { useAuth } from "../context/AuthContext";
import "../landing.css";

const FEATURES = [
  {
    icon: "extension",
    title: "Universal Scraper",
    text: "Ambil produk dari marketplace dan website manapun yang halamannya publik.",
  },
  {
    icon: "products",
    title: "Product Catalog",
    text: "Kelola ribuan produk dengan normalisasi, dedupe dan quality score.",
  },
  {
    icon: "stores",
    title: "WooCommerce Integration",
    text: "Sinkronisasi otomatis ke banyak toko WooCommerce melalui REST API resmi.",
  },
  {
    icon: "platform",
    title: "SaaS Multi-Tenant",
    text: "Satu workspace dengan data terisolasi penuh — tenant, kredensial dan katalog tidak pernah bercampur.",
  },
  {
    icon: "refresh",
    title: "Auto Sync & Monitoring",
    text: "Harga dan stok produk yang sudah terpetakan diteruskan otomatis; watchlist memeriksa perubahan secara berkala.",
  },
  {
    icon: "analytics",
    title: "Analitik Lengkap",
    text: "Pantau performa katalog, publikasi dan penggunaan kredit.",
  },
  {
    icon: "jobs",
    title: "Performa Tinggi",
    text: "Queue durable, retry dengan backoff dan worker pool untuk beban katalog harian.",
  },
  {
    icon: "users",
    title: "Dukungan & Audit",
    text: "Audit trail, role akses dan bantuan onboarding untuk tim Anda.",
  },
];

const STEPS = [
  { n: "1", title: "Pasang Extension", text: "Ekstrak produk langsung dari browser saat Anda membuka halaman produk." },
  { n: "2", title: "Kelola di Dashboard", text: "Atur, edit dan optimalkan produk sebelum dipublikasikan." },
  { n: "3", title: "Publish ke WooCommerce", text: "Sinkronkan ke satu atau banyak toko dengan kategori yang dipetakan." },
  { n: "4", title: "Mulai Jualan", text: "Produk siap dipasarkan, stok dan harga tetap terpantau." },
];

const BENEFITS = [
  "Ekstraksi produk dari berbagai sumber",
  "Kelola katalog produk secara terpusat",
  "Publish ke WooCommerce tanpa copy-paste",
  "Monitor perubahan harga dan stok",
  "Preflight sebelum produk masuk ke toko",
];

const PLANS = [
  { name: "Free", price: "Rp 0", note: "selamanya", features: ["100 produk", "500 kredit / bulan", "1 source", "1 toko WooCommerce"] },
  { name: "Pro", price: "Rp 199.000", note: "per bulan", featured: true, features: ["5.000 produk", "10.000 kredit / bulan", "5 source", "3 toko WooCommerce", "API access"] },
  { name: "Business", price: "Rp 799.000", note: "per bulan", features: ["50.000 produk", "100.000 kredit / bulan", "20 source", "10 toko WooCommerce", "Image mirroring"] },
  { name: "Enterprise", price: "Rp 4.999.000", note: "per bulan", features: ["1.000.000 produk", "2.000.000 kredit / bulan", "200 source", "100 toko WooCommerce", "Dedicated support"] },
];

const FAQ = [
  { q: "Sumber mana yang didukung?", a: "Shopee, Tokopedia, Shopify, WooCommerce, WordPress, halaman produk publik generik dan selector custom per domain. Halaman yang dirender JavaScript sebaiknya diambil lewat Chrome extension." },
  { q: "Apakah mengambil data privat?", a: "Tidak. Kromeku hanya membaca halaman produk publik yang Anda pilih. Tidak ada bypass login, paywall, CAPTCHA atau anti-bot." },
  { q: "Bagaimana cara publish ke WooCommerce?", a: "Hubungkan toko dengan consumer key/secret REST API. Kromeku membuat produk simple atau variable, memperbarui produk yang sudah terpetakan, dan mencatat error untuk di-retry." },
  { q: "Apakah produk baru otomatis terbit?", a: "Tidak. Auto-sync hanya memperbarui harga dan stok produk yang sudah dipetakan. Produk baru tetap melewati review dan publish yang Anda picu sendiri." },
  { q: "Bisa untuk beberapa toko?", a: "Ya. Setiap tenant bisa menghubungkan beberapa toko WooCommerce sesuai plan, dengan kategori dan aturan harga per toko." },
  { q: "Apakah bisa di-self-host?", a: "Ya. Backend Go + MySQL, dashboard statis yang disajikan API, plus Dockerfile dan Docker Compose. Anda tetap perlu menyiapkan MySQL dan secret produksi sendiri." },
  { q: "Apa yang terjadi setelah trial?", a: "Workspace turun ke plan Free. Data tidak dihapus dan bisa di-upgrade kapan saja." },
];

const SOURCE_BRANDS = [
  { name: "Shopee", mark: "S", color: "#ee4d2d", soft: "#fff1ee" },
  { name: "Tokopedia", mark: "T", color: "#03ac0e", soft: "#eafaf0" },
  { name: "Shopify", mark: "Sh", color: "#5e8e3e", soft: "#f0f7e8" },
  { name: "WordPress", mark: "W", color: "#21759b", soft: "#eaf4fb" },
  { name: "WooCommerce", mark: "Woo", color: "#7f54b3", soft: "#f4eefa" },
  { name: "Website Lain", mark: "W", color: "#64748b", soft: "#f1f5f9" },
];

const DASH_MENU: [string, string][] = [
  ["overview", "Dashboard"],
  ["sources", "Sources"],
  ["products", "Products"],
  ["stores", "WooCommerce"],
  ["jobs", "Automation"],
  ["analytics", "Analytics"],
  ["billing", "Subscription"],
  ["settings", "Settings"],
];

function DashboardMock({ recent = false }: { recent?: boolean }) {
  return (
    <div className={`lp-dash ${recent ? "has-recent" : ""}`}>
      <aside className="lp-dash-side">
        <div className="lp-dash-brand">
          <LogoMark size={22} />
          <span>Kromeku</span>
        </div>
        <nav className="lp-dash-menu" aria-hidden="true">
          {DASH_MENU.map(([icon, label], index) => (
            <span key={label} className={index === 0 ? "active" : ""}>
              <Icon name={icon} size={11} /> {label}
            </span>
          ))}
        </nav>
      </aside>
      <div className="lp-dash-main">
        <div className="lp-dash-top">
          <strong>Dashboard</strong>
          <span>1 Nov – 30 Nov 2026</span>
        </div>
        <div className="lp-dash-kpis">
          <div><span>Total Produk</span><strong>125.430</strong><em>+12,5%</em></div>
          <div><span>Sync Berhasil</span><strong>98,5%</strong><em>+1,2%</em></div>
          <div><span>Active Stores</span><strong>5</strong><em>+0</em></div>
        </div>
        <div className="lp-chart-card">
          <div className="lp-chart-head"><span>Aktivitas 30 Hari Terakhir</span><span>Produk</span></div>
          <svg className="lp-chart" viewBox="0 0 360 110" preserveAspectRatio="none" aria-hidden="true">
            <path d="M0 92 C30 86 42 64 70 70 C98 76 105 48 136 54 C166 60 178 38 208 44 C238 50 245 22 276 30 C306 38 324 16 360 20 L360 110 L0 110 Z" fill="#e9f1ff" />
            <path d="M0 92 C30 86 42 64 70 70 C98 76 105 48 136 54 C166 60 178 38 208 44 C238 50 245 22 276 30 C306 38 324 16 360 20" fill="none" stroke="#2563eb" strokeWidth="2.5" strokeLinecap="round" />
            <path d="M0 100 C40 94 55 84 88 88 C120 92 130 74 162 78 C194 82 210 64 242 68 C274 72 292 56 322 60 C338 62 348 52 360 50" fill="none" stroke="#22d3ee" strokeWidth="1.5" strokeDasharray="5 5" opacity=".8" />
          </svg>
          <div className="lp-chart-legend"><span>Scraping</span><span>Publishing</span></div>
        </div>
        {recent && (
          <div className="lp-dash-recent">
            {[
              ["Shopee Scraping", "Berhasil · 12.450 produk", "success"],
              ["Tokopedia Scraping", "Berhasil · 8.120 produk", "success"],
              ["Sync ke WooCommerce", "Berhasil · 12.450 produk", "success"],
            ].map(([title, sub, tone]) => (
              <div key={title} className="lp-recent-row">
                <span className={`lp-recent-dot ${tone}`} />
                <div><strong>{title}</strong><span>{sub}</span></div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

function ProductShot({ name, src }: { name: string; src: string }) {
  return (
    <div className="lp-product-shot" title={name}>
      <span className="lp-shot-fallback" aria-hidden="true"><Icon name="products" size={22} /></span>
      <img
        src={src}
        alt={name}
        onError={(event) => { event.currentTarget.style.display = "none"; }}
      />
    </div>
  );
}

export function LandingPage() {
  const { user, loading } = useAuth();
  const [menuOpen, setMenuOpen] = useState(false);

  if (!loading && user) return <Navigate to="/overview" replace />;

  return (
    <div className="lp" id="top">
      <header className="lp-header">
        <div className="lp-wrap lp-header-inner">
          <Link to="/" className="lp-brand" aria-label="Kromeku home">
            <LogoMark size={38} />
            <span>
              <strong>Kromeku</strong>
              <small>Scraper → WooCommerce</small>
            </span>
          </Link>
          <nav className="lp-nav" aria-label="Main">
            <a href="#top" className="active">Beranda</a>
            <a href="#features">Fitur</a>
            <a href="#pricing">Harga</a>
            <a href="#workflow">Cara Kerja</a>
            <a href="#faq">FAQ</a>
          </nav>
          <div className="lp-header-actions">
            <span className="lp-locale" aria-label="Bahasa Indonesia">ID</span>
            <Link to="/login" className="lp-btn lp-btn-ghost">Login</Link>
            <Link to="/register" className="lp-btn lp-btn-primary">Daftar Gratis</Link>
          </div>
          <button
            type="button"
            className="lp-menu-btn"
            aria-label={menuOpen ? "Tutup menu" : "Buka menu"}
            aria-expanded={menuOpen}
            onClick={() => setMenuOpen((open) => !open)}
          >
            <Icon name={menuOpen ? "close" : "menu"} size={20} />
          </button>
        </div>
        {menuOpen && (
          <div className="lp-mobile-menu">
            {[
              ["#top", "Beranda"],
              ["#features", "Fitur"],
              ["#pricing", "Harga"],
              ["#workflow", "Cara Kerja"],
              ["#faq", "FAQ"],
            ].map(([href, label]) => (
              <a key={label} href={href} onClick={() => setMenuOpen(false)}>{label}</a>
            ))}
            <Link to="/login" onClick={() => setMenuOpen(false)}>Login</Link>
          </div>
        )}
      </header>

      <main>
        <section className="lp-hero">
          <div className="lp-hero-blob one" aria-hidden="true" />
          <div className="lp-hero-blob two" aria-hidden="true" />
          <div className="lp-wrap lp-hero-grid">
            <div className="lp-hero-copy">
              <span className="lp-eyebrow">Marketplace → WooCommerce</span>
              <h1>
                Scrape Produk dari <span>Marketplace &amp; Website</span> dan Publish ke <span>WooCommerce</span> Tanpa Copy-Paste
              </h1>
              <p className="lp-lead">
                Kromeku adalah solusi lengkap untuk mengambil produk dari Shopee, Tokopedia, Shopify, WordPress dan
                website lainnya, kemudian mengirimkannya ke toko WooCommerce Anda.
              </p>
              <div className="lp-hero-actions">
                <Link to="/register" className="lp-btn lp-btn-primary lp-btn-lg">
                  Mulai Gratis 14 Hari <Icon name="arrow" size={16} />
                </Link>
                <a href="#workflow" className="lp-btn lp-btn-ghost lp-btn-lg">
                  <Icon name="play" size={15} /> Lihat Cara Kerja
                </a>
              </div>
              <ul className="lp-hero-points">
                <li><Icon name="check" size={14} /> Multi-Source</li>
                <li><Icon name="check" size={14} /> Multi-Store</li>
                <li><Icon name="check" size={14} /> SaaS Ready</li>
                <li><Icon name="check" size={14} /> Data terisolasi</li>
              </ul>
            </div>

            <div className="lp-hero-visual">
              <div className="lp-source-stack" aria-hidden="true">
                {SOURCE_BRANDS.map((brand) => (
                  <div key={brand.name} className="lp-source-chip">
                    <span className="lp-source-mark" style={{ background: brand.soft, color: brand.color }}>{brand.mark}</span>
                    <span>{brand.name}</span>
                  </div>
                ))}
              </div>
              <DashboardMock />
              <div className="lp-ext-badge">
                <span className="lp-ext-icon"><Icon name="extension" size={18} /></span>
                <div><strong>Chrome Extension</strong><span>Ekstrak produk dengan mudah</span></div>
              </div>
              <div className="lp-publish-badge">
                <span className="lp-woo-mark">Woo</span>
                <div><strong>Publish ke</strong><span>WooCommerce</span></div>
              </div>
            </div>
          </div>
        </section>

        <section className="lp-source-strip">
          <div className="lp-wrap">
            <p>Didukung oleh Marketplace &amp; Platform Terbaik</p>
            <div className="lp-source-row">
              {SOURCE_BRANDS.slice(0, 5).map((brand) => (
                <span key={brand.name} className="lp-source-logo">
                  <span style={{ background: brand.soft, color: brand.color }}>{brand.mark}</span>
                  {brand.name}
                </span>
              ))}
              <span className="lp-source-more">dan lainnya…</span>
            </div>
          </div>
        </section>

        <section className="lp-section" id="features">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Fitur Unggulan</span>
              <h2>Solusi Lengkap untuk Bisnis Online Anda</h2>
              <p>Dari ekstraksi hingga publikasi, semua dalam satu platform yang powerful.</p>
            </div>
            <div className="lp-features-grid">
              {FEATURES.map((feature) => (
                <article key={feature.title} className="lp-feature-card">
                  <span className="lp-feature-icon"><Icon name={feature.icon} size={19} /></span>
                  <h3>{feature.title}</h3>
                  <p>{feature.text}</p>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-why">
          <div className="lp-wrap lp-why-grid">
            <div className="lp-why-copy">
              <span className="lp-eyebrow">Kenapa Kromeku?</span>
              <h2>Tingkatkan Produktivitas Bisnis E-Commerce Anda</h2>
              <p>
                Hemat waktu, tingkatkan penjualan, dan kelola semua produk dengan mudah dari satu dashboard modern.
              </p>
              <ul className="lp-checklist">
                {BENEFITS.map((benefit) => (
                  <li key={benefit}><Icon name="check" size={14} /> {benefit}</li>
                ))}
              </ul>
              <a href="#features" className="lp-btn lp-btn-primary">Pelajari Lebih Lanjut <Icon name="arrow" size={15} /></a>
            </div>
            <div className="lp-why-visual">
              <div className="lp-why-products" aria-hidden="true">
                <div className="lp-product-card one"><ProductShot name="Sneaker" src="/landing/product-sneaker.png" /></div>
                <div className="lp-product-card two"><ProductShot name="Headphones" src="/landing/product-headphones.png" /></div>
                <div className="lp-product-card three"><ProductShot name="Bag" src="/landing/product-bag.png" /></div>
              </div>
              <div className="lp-why-dash">
                <DashboardMock recent />
              </div>
              <span className="lp-export-fab" aria-hidden="true"><Icon name="exports" size={18} /></span>
            </div>
          </div>
        </section>

        <section className="lp-section lp-how" id="workflow">
          <div className="lp-wrap">
            <div className="lp-section-head">
              <span className="lp-eyebrow">Cara Kerja</span>
              <h2>Hanya 4 Langkah Mudah</h2>
            </div>
            <div className="lp-steps">
              {STEPS.map((step, index) => (
                <article key={step.n} className="lp-step-card">
                  <span className="lp-step-number">{step.n}</span>
                  <h3>{step.title}</h3>
                  <p>{step.text}</p>
                  {index < STEPS.length - 1 && <span className="lp-step-arrow" aria-hidden="true"><Icon name="arrow" size={15} /></span>}
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-section lp-pricing" id="pricing">
          <div className="lp-wrap">
            <div className="lp-proof-grid">
              <article className="lp-quote-card">
                <span className="lp-eyebrow">Dibangun untuk operator katalog</span>
                <h2>Satu alur dari halaman produk sampai draft WooCommerce.</h2>
                <p className="lp-quote">
                  “Kromeku menggabungkan scraping, review dan publishing dalam satu tempat. Setiap perubahan harga
                  dan stok bisa dipantau sebelum masuk ke toko.”
                </p>
                <div className="lp-quote-person">
                  <LogoMark size={38} />
                  <div><strong>Tim Produk Kromeku</strong><span>Marketplace → WooCommerce</span></div>
                </div>
                <div className="lp-quote-tags">
                  <span>Multi-store</span><span>Preflight</span><span>Audit trail</span>
                </div>
              </article>

              <article className="lp-price-banner">
                <span className="lp-price-eyebrow">Paket Harga</span>
                <h2>Mulai dari <strong>Rp199.000</strong> <small>/ bulan</small></h2>
                <p>Paket fleksibel untuk kebutuhan bisnis Anda. Mulai gratis, upgrade saat katalog tumbuh.</p>
                <a href="#plans" className="lp-btn lp-btn-white">Lihat Semua Paket <Icon name="arrow" size={15} /></a>
                <span className="lp-free-badge">14 Hari<br />Gratis</span>
                <div className="lp-price-art" aria-hidden="true">
                  <span className="lp-price-bar b1" /><span className="lp-price-bar b2" /><span className="lp-price-bar b3" />
                  <span className="lp-price-laptop" />
                </div>
              </article>
            </div>

            <div className="lp-plans" id="plans">
              {PLANS.map((plan) => (
                <article key={plan.name} className={`lp-plan ${plan.featured ? "featured" : ""}`}>
                  {plan.featured && <span className="lp-plan-badge">Paling populer</span>}
                  <h3>{plan.name}</h3>
                  <p className="lp-plan-price">{plan.price}<span>{plan.note}</span></p>
                  <ul>
                    {plan.features.map((feature) => (
                      <li key={feature}><Icon name="check" size={13} /> {feature}</li>
                    ))}
                  </ul>
                  <Link to="/register" className={`lp-btn ${plan.featured ? "lp-btn-primary" : "lp-btn-ghost"}`}>
                    {plan.name === "Free" ? "Mulai gratis" : "Mulai trial"}
                  </Link>
                </article>
              ))}
            </div>
          </div>
        </section>

        <section className="lp-section lp-faq-section" id="faq">
          <div className="lp-wrap lp-faq">
            <div className="lp-section-head">
              <span className="lp-eyebrow">FAQ</span>
              <h2>Pertanyaan yang sering diajukan.</h2>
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
            <span className="lp-cta-icon"><Icon name="arrow" size={22} /></span>
            <div className="lp-cta-copy">
              <h2>Siap Mengembangkan Bisnis Online Anda?</h2>
              <p>Bergabunglah sekarang dan rasakan kemudahannya bersama Kromeku.</p>
            </div>
            <Link to="/register" className="lp-btn lp-btn-white lp-btn-lg">Mulai Sekarang <Icon name="arrow" size={15} /></Link>
          </div>
        </section>
      </main>

      <footer className="lp-footer">
        <div className="lp-wrap lp-footer-grid">
          <div>
            <Link to="/" className="lp-brand" aria-label="Kromeku home">
              <LogoMark size={38} />
              <span><strong>Kromeku</strong><small>Scraper → WooCommerce</small></span>
            </Link>
            <p>Data produk publik menjadi katalog WooCommerce yang bisa diaudit.</p>
          </div>
          <div>
            <h4>Produk</h4>
            <a href="#features">Fitur</a>
            <a href="#pricing">Harga</a>
            <a href="#workflow">Cara Kerja</a>
            <a href="#faq">FAQ</a>
          </div>
          <div>
            <h4>Akun</h4>
            <Link to="/login">Login</Link>
            <Link to="/register">Daftar gratis</Link>
            <Link to="/terms">Syarat &amp; Ketentuan</Link>
            <Link to="/privacy">Kebijakan Privasi</Link>
          </div>
          <div>
            <h4>Ikuti</h4>
            <div className="lp-socials">
              <a href="#top" aria-label="Instagram">ig</a>
              <a href="#top" aria-label="GitHub">gh</a>
              <a href="#top" aria-label="WhatsApp">wa</a>
            </div>
            <p className="lp-footer-note">Public pages only. No CAPTCHA or login bypass.</p>
          </div>
        </div>
        <div className="lp-wrap lp-footer-bottom">
          <span>© 2026 Kromeku. All rights reserved.</span>
          <span>Marketplace scraper for WooCommerce.</span>
        </div>
      </footer>
    </div>
  );
}
