import { Link, useNavigate } from "react-router-dom";
import { AreaChart, Sparkline } from "../components/charts";
import { Badge, Button, Card, EmptyState, Icon, ProgressBar, Skeleton } from "../components/ui";
import { fmtCompact, fmtNumber, statusTone, timeAgo } from "../lib/format";
import type { Job, NotificationItem, Overview as OverviewData, UsageSummary, WooStats, WooStore } from "../lib/types";
import { useQuery } from "../lib/useQuery";
import { useAuth } from "../context/AuthContext";

const JOB_LABELS: Record<string, string> = {
  extract: "Scraping produk",
  "woo.publish": "Publish ke WooCommerce",
  "woo.sync": "Sinkronisasi WooCommerce",
  "woo.diff": "Pemeriksaan diff toko",
  "watch.refresh": "Pemeriksaan watchlist",
  "analytics.rollup": "Rollup analitik",
  "retention.purge": "Pembersihan retensi",
};

function jobLabel(type: string) {
  if (JOB_LABELS[type]) return JOB_LABELS[type];
  return type.replace(/[._]/g, " ").replace(/^\w/, (c) => c.toUpperCase());
}

export function OverviewPage() {
  const { user, tenant, entitlements } = useAuth();
  const navigate = useNavigate();
  const overview = useQuery<OverviewData>("/analytics/overview");
  const jobs = useQuery<Job[]>("/extraction-jobs?per_page=6");
  const usage = useQuery<{ usage: UsageSummary; credit_history: unknown[] }>("/usage");
  const woo = useQuery<WooStats>("/woocommerce/stats");
  const stores = useQuery<WooStore[]>("/woocommerce/stores");
  const inbox = useQuery<{ notifications: NotificationItem[]; unread_count: number }>("/notifications?per_page=5");
  const review = useQuery<{ total: number }>("/products/review-queue?limit=1");

  const data = overview.data;
  const firstName = (user?.name ?? "there").split(" ")[0];

  const counts = new Map((data?.daily_added ?? []).map((point) => [point.date, point.count]));
  const today = new Date();
  const daily = Array.from({ length: 30 }, (_, index) => {
    const day = new Date(Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate() - (29 - index)));
    const key = day.toISOString().slice(0, 10);
    return { label: key.slice(5), value: counts.get(key) ?? 0 };
  });
  const hasDaily = daily.some((point) => point.value > 0);

  const extracted = data?.extractions_30d ?? 0;
  const succeeded = data?.extraction_succeeded_30d ?? 0;
  const failed = data?.extraction_failed_30d ?? 0;
  const successRate = extracted > 0 ? Math.round((succeeded / extracted) * 100) : 0;

  const creditsUsed = usage.data?.usage.credits_used_period ?? 0;
  const creditsLeft = usage.data?.usage.credits_balance ?? 0;
  const creditTotal = creditsUsed + creditsLeft;
  const creditPercent = creditTotal > 0 ? Math.round((creditsUsed / creditTotal) * 100) : 0;

  const storeCount = woo.data?.stores ?? data?.stores ?? 0;
  const published = woo.data?.published ?? 0;
  const storeRows = (stores.data ?? []).slice(0, 4);

  const notifications = inbox.data?.notifications ?? [];
  const recentJobs = (jobs.data ?? []).slice(0, 4);
  const feed = notifications.length
    ? notifications.map((n) => ({
        id: n.id,
        title: n.title,
        body: n.body || (n.kind === "watch" ? "Watchlist diperbarui" : "Notifikasi workspace"),
        at: n.created_at,
        kind: n.kind,
        tone: n.level === "error" ? "danger" : n.kind === "watch" ? "warning" : "accent",
      }))
    : recentJobs.map((job) => ({
        id: job.id,
        title: jobLabel(job.type),
        body: `${job.queue} · ${job.status}`,
        at: job.created_at,
        kind: job.type,
        tone: job.status === "failed" || job.status === "dead" ? "danger" : job.status === "succeeded" ? "success" : "accent",
      }));

  return (
    <>
      <div className="dash-top">
        <section className="dash-banner">
          <div className="dash-banner-copy">
            <span className="dash-welcome">
              <Icon name="overview" size={13} /> Welcome back!
            </span>
            <h1>Selamat Datang, {firstName}!</h1>
            <p>Kelola scraping, katalog produk, dan publikasi ke WooCommerce dengan mudah dan efisien.</p>
            <div className="dash-banner-actions">
              <Button variant="primary" icon="play" onClick={() => navigate("/sources")}>
                Mulai Scraping Sekarang
              </Button>
              <button type="button" className="dash-banner-link" onClick={() => navigate("/jobs")}>
                Lihat antrean <Icon name="arrow" size={13} />
              </button>
            </div>
            <div className="dash-banner-meta">
              <Badge tone={statusTone(entitlements?.status)} dot>
                {entitlements?.plan_name ?? "—"} · {entitlements?.status ?? "loading"}
              </Badge>
              <span>{tenant?.name ?? "Workspace"}</span>
            </div>
          </div>
          <div className="dash-banner-art" aria-hidden="true">
            <div className="dash-art-chip c1"><span className="dash-art-mark" style={{ background: "#fff1ee", color: "#ee4d2d" }}>S</span>Shopee</div>
            <div className="dash-art-chip c2"><span className="dash-art-mark" style={{ background: "#eafaf0", color: "#03ac0e" }}>T</span>Tokopedia</div>
            <div className="dash-art-chip c3"><span className="dash-art-mark" style={{ background: "#f4eefa", color: "#7f54b3" }}>Woo</span>WooCommerce</div>
            <div className="dash-laptop">
              <span className="dash-laptop-screen">
                <span className="dash-laptop-logo">K</span>
                <span className="dash-laptop-line l1" />
                <span className="dash-laptop-line l2" />
                <span className="dash-laptop-line l3" />
              </span>
              <span className="dash-laptop-base" />
            </div>
          </div>
        </section>

        <div className="dash-kpis">
          <article className="dash-kpi">
            <div className="dash-kpi-head">
              <span className="dash-kpi-icon blue"><Icon name="products" size={15} /></span>
              <span>Total Produk</span>
            </div>
            {overview.loading ? (
              <Skeleton width={92} height={26} />
            ) : (
              <strong>{fmtNumber(data?.products ?? 0)}</strong>
            )}
            <div className="dash-kpi-foot">
              <em className="up">+{fmtCompact(data?.products_last_7d ?? 0)} 7 hari</em>
              <Sparkline values={daily.map((point) => point.value)} color="#2563eb" width={72} height={26} />
            </div>
          </article>

          <article className="dash-kpi">
            <div className="dash-kpi-head">
              <span className="dash-kpi-icon green"><Icon name="check" size={15} /></span>
              <span>Job Berhasil</span>
            </div>
            {overview.loading ? <Skeleton width={70} height={26} /> : <strong>{successRate}%</strong>}
            <div className="dash-kpi-foot">
              <em className="up">{fmtCompact(succeeded)} ekstraksi</em>
              <span className="dash-kpi-note">{fmtCompact(failed)} gagal</span>
            </div>
          </article>

          <article className="dash-kpi">
            <div className="dash-kpi-head">
              <span className="dash-kpi-icon purple"><Icon name="stores" size={15} /></span>
              <span>Toko WooCommerce</span>
            </div>
            {woo.loading ? <Skeleton width={40} height={26} /> : <strong>{storeCount}</strong>}
            <div className="dash-kpi-foot">
              <em className="up">{fmtCompact(published)} terbit</em>
              <span className="dash-kpi-note">{fmtCompact(woo.data?.pending ?? 0)} antre</span>
            </div>
          </article>

          <article className="dash-kpi">
            <div className="dash-kpi-head">
              <span className="dash-kpi-icon orange"><Icon name="billing" size={15} /></span>
              <span>Penggunaan Kredit</span>
            </div>
            {usage.loading ? (
              <Skeleton width={64} height={26} />
            ) : (
              <div className="dash-kpi-split">
                <strong>{creditPercent}%</strong>
                <span
                  className="dash-ring-sm"
                  style={{ background: `conic-gradient(#f97316 ${creditPercent * 3.6}deg, #eef1f8 0deg)` }}
                />
              </div>
            )}
            <div className="dash-kpi-foot">
              <em>Sisa {fmtCompact(creditsLeft)}</em>
              <span className="dash-kpi-note">dari {fmtCompact(creditTotal)}</span>
            </div>
          </article>
        </div>
      </div>

      <div className="dash-mid">
        <Card
          className="dash-card dash-chart-card"
          title={<span className="dash-card-title"><span className="dash-card-icon blue"><Icon name="analytics" size={15} /></span>Statistik 30 Hari Terakhir</span>}
          actions={<span className="dash-range">30 Hari</span>}
        >
          {overview.loading ? (
            <Skeleton height={210} />
          ) : hasDaily ? (
            <>
              <div className="dash-legend"><span className="produk">Produk baru / hari</span></div>
              <AreaChart data={daily} height={210} color="#2563eb" />
              <div className="dash-chart-foot">
                <span><strong>{fmtCompact(data?.products_last_7d ?? 0)}</strong> produk baru minggu ini</span>
                <span><strong>{fmtCompact(extracted)}</strong> ekstraksi 30 hari</span>
                <span><strong>{fmtCompact(data?.avg_quality ?? 0)}</strong> rata-rata kualitas</span>
              </div>
            </>
          ) : (
            <div className="chart-empty">
              <span><Icon name="analytics" size={20} /></span>
              <strong>Belum ada aktivitas katalog</strong>
              <p>Tambahkan source atau ekstrak produk pertama untuk melihat pertumbuhan di sini.</p>
              <Button size="sm" onClick={() => navigate("/sources")}>Tambah source</Button>
            </div>
          )}
        </Card>

        <Card
          className="dash-card"
          title={<span className="dash-card-title"><span className="dash-card-icon teal"><Icon name="refresh" size={15} /></span>Progress Scraping</span>}
          actions={<Link className="dash-link" to="/jobs">Lihat Detail</Link>}
        >
          <div className="dash-progress">
            <span
              className="dash-ring"
              style={{ background: `conic-gradient(#0d9488 ${successRate * 3.6}deg, #e8eef7 0deg)` }}
            >
              <span><strong>{successRate}%</strong><small>selesai</small></span>
            </span>
            <div className="dash-progress-copy">
              <span className="dash-progress-label">Ekstraksi Produk</span>
              <strong>{fmtNumber(succeeded)} / {fmtNumber(extracted)}</strong>
              <ProgressBar value={successRate} tone="accent" />
              <div className="dash-progress-meta">
                <span><i className="dot green" /> {fmtCompact(succeeded)} berhasil</span>
                <span><i className="dot red" /> {fmtCompact(failed)} gagal</span>
              </div>
              <span className="dash-progress-note">{fmtCompact(data?.open_jobs ?? 0)} job menunggu di antrean</span>
            </div>
          </div>
        </Card>

        <Card
          className="dash-card"
          title={<span className="dash-card-title"><span className="dash-card-icon purple"><Icon name="stores" size={15} /></span>WooCommerce Stores</span>}
          actions={<Link className="dash-link" to="/woocommerce?tab=stores">Lihat Semua</Link>}
        >
          {stores.loading ? (
            <Skeleton height={150} />
          ) : storeRows.length === 0 ? (
            <EmptyState
              icon="stores"
              title="Belum ada toko"
              description="Hubungkan toko WooCommerce untuk mulai mempublikasikan produk."
              action={<Button size="sm" variant="primary" onClick={() => navigate("/woocommerce?tab=stores")}>Hubungkan toko</Button>}
            />
          ) : (
            <div className="dash-stores">
              {storeRows.map((store) => (
                <button
                  key={store.id}
                  type="button"
                  className="dash-store"
                  onClick={() => navigate("/woocommerce?tab=stores")}
                >
                  <span className="dash-store-mark">Woo</span>
                  <span className="dash-store-text">
                    <strong>{store.name}</strong>
                    <span>{store.base_url.replace(/^https?:\/\//, "")}</span>
                  </span>
                  <Badge tone={statusTone(store.status)}>{store.status}</Badge>
                </button>
              ))}
            </div>
          )}
        </Card>
      </div>

      <div className="dash-bottom">
        <Card
          className="dash-card"
          title={<span className="dash-card-title"><span className="dash-card-icon blue"><Icon name="jobs" size={15} /></span>Aktivitas Terbaru</span>}
          actions={<Link className="dash-link" to="/history">Lihat Semua</Link>}
        >
          {(inbox.loading && jobs.loading) ? (
            <Skeleton height={180} />
          ) : feed.length === 0 ? (
            <EmptyState icon="jobs" title="Belum ada aktivitas" description="Hasil scraping dan sinkronisasi akan muncul di sini." />
          ) : (
            <div className="dash-feed">
              {feed.map((item) => (
                <div key={item.id} className="dash-feed-row">
                  <span className={`dash-feed-icon ${item.tone}`}><Icon name={item.kind === "watch" ? "bell" : "check"} size={12} /></span>
                  <span className="dash-feed-text">
                    <strong>{item.title}</strong>
                    <span>{item.body}</span>
                  </span>
                  <span className="dash-feed-time">{timeAgo(item.at)}</span>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card
          className="dash-card dash-queue-card"
          padded={false}
          title={
            <span className="dash-card-title">
              <span className="dash-card-icon indigo"><Icon name="analytics" size={15} /></span>Job Queue
              {(jobs.data ?? []).some((job) => job.status === "queued") && (
                <Badge tone="warning">{(jobs.data ?? []).filter((job) => job.status === "queued").length} pending</Badge>
              )}
            </span>
          }
          actions={<Link className="dash-link" to="/jobs">Lihat Semua</Link>}
        >
          {(jobs.data ?? []).length === 0 && !jobs.loading ? (
            <div className="dash-queue-empty">
              <EmptyState icon="jobs" title="Antrean kosong" description="Job scraping dan publish akan tampil di sini." action={<Button size="sm" onClick={() => navigate("/sources")}>Mulai scraping</Button>} />
            </div>
          ) : (
            <table className="dash-table">
              <thead>
                <tr>
                  <th>Tipe</th>
                  <th>Antrean</th>
                  <th>Status</th>
                  <th>Percobaan</th>
                  <th>Dibuat</th>
                </tr>
              </thead>
              <tbody>
                {jobs.loading && (
                  <tr><td colSpan={5}><Skeleton height={40} /></td></tr>
                )}
                {(jobs.data ?? []).slice(0, 5).map((job) => (
                  <tr key={job.id} onClick={() => navigate("/jobs")}>
                    <td><span className="dash-job-type"><Icon name="jobs" size={12} /> {jobLabel(job.type)}</span></td>
                    <td className="muted">{job.queue}</td>
                    <td><Badge tone={statusTone(job.status)}>{job.status}</Badge></td>
                    <td className="num">{job.attempts}/{job.max_attempts}</td>
                    <td className="muted">{timeAgo(job.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </Card>

        <section className="dash-upgrade">
          <span className="dash-upgrade-glow" aria-hidden="true" />
          <span className="dash-upgrade-eyebrow">Tingkatkan Bisnis Anda</span>
          <h2>Paket {entitlements?.plan_name ?? "Free"}</h2>
          <p>
            {review.data?.total
              ? `${review.data.total} produk menunggu review sebelum bisa dipublikasikan.`
              : "Kelola kredit, batas produk dan akses tim dari satu halaman langganan."}
          </p>
          <div className="dash-upgrade-stats">
            <div><span>Kredit tersisa</span><strong>{fmtCompact(creditsLeft)}</strong></div>
            <div><span>Produk</span><strong>{fmtCompact(usage.data?.usage.products.used ?? data?.products ?? 0)}</strong></div>
          </div>
          <Button variant="primary" onClick={() => navigate("/billing")}>Kelola Langganan</Button>
          <ul>
            <li><Icon name="check" size={12} /> Multi-store publishing</li>
            <li><Icon name="check" size={12} /> Riwayat harga &amp; stok</li>
            <li><Icon name="check" size={12} /> Auto-sync harga &amp; stok</li>
          </ul>
        </section>
      </div>

      <section className="dash-security">
        <span className="dash-security-icon"><Icon name="platform" size={20} /></span>
        <div>
          <strong>Keamanan Data Terjamin</strong>
          <p>Kredensial toko dienkripsi (AES-256-GCM), data terisolasi per workspace, dan akses diatur per peran.</p>
        </div>
        <Link className="btn btn-ghost btn-sm" to="/settings">Buka pengaturan <Icon name="arrow" size={13} /></Link>
      </section>
    </>
  );
}
