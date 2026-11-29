import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { Icon } from "../components/ui";

interface ReleaseInfo {
  version: string;
  available: boolean;
  size?: number;
  sha256?: string;
  download_url: string;
  store_url?: string;
  repo_url?: string;
}

const FALLBACK: ReleaseInfo = {
  version: "",
  available: false,
  download_url: "/api/v1/release/extension.zip",
  repo_url: "https://github.com/linducip2208/kromeku",
};

function formatBytes(value?: number): string {
  if (!value) return "";
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} kB`;
  return `${(value / (1024 * 1024)).toFixed(1)} MB`;
}

const STEPS = [
  "Download the ZIP below (or install from the Chrome Web Store once the listing is live).",
  "Extract the ZIP to a folder you will keep; Chrome loads the folder, not the archive.",
  "Open chrome://extensions and enable Developer mode.",
  "Choose “Load unpacked” and select the extracted folder.",
  "Open the extension Options, set the API URL to this workspace, then sign in.",
  "Open a product page and use the popup to extract it.",
];

export function InstallPage() {
  const [release, setRelease] = useState<ReleaseInfo>(FALLBACK);
  const [loaded, setLoaded] = useState(false);

  useEffect(() => {
    let active = true;
    fetch("/api/v1/release/extension", { headers: { Accept: "application/json" } })
      .then(async (res) => (res.ok ? ((await res.json()) as { data?: ReleaseInfo }) : null))
      .then((payload) => {
        if (active && payload?.data) setRelease({ ...FALLBACK, ...payload.data });
      })
      .catch(() => undefined)
      .finally(() => {
        if (active) setLoaded(true);
      });
    return () => {
      active = false;
    };
  }, []);

  const storeURL = release.store_url?.trim();
  const repoBase = release.repo_url?.replace(/\/+$/, "");

  return (
    <div className="install-shell">
      <header className="legal-head">
        <Link to="/login" className="legal-brand">
          <span className="brand-mark">US</span>
          <strong>Universal Scraper</strong>
        </Link>
        <nav className="legal-nav">
          <Link to="/terms">Terms</Link>
          <Link to="/privacy">Privacy</Link>
          <Link to="/login">Sign in</Link>
        </nav>
      </header>

      <main className="install-main">
        <p className="install-eyebrow">Browser extension · Manifest V3 · Chrome 116+</p>
        <h1 className="install-title">Install the Universal Scraper extension</h1>
        <p className="install-lead">
          Extract public product data from the page you are viewing straight into this workspace. The extension needs an
          account here; it never runs in the background or crawls pages you did not open.
        </p>

        <div className="install-actions">
          {storeURL ? (
            <a className="btn btn-primary" href={storeURL} target="_blank" rel="noreferrer">
              <Icon name="external" size={15} /> Add to Chrome
            </a>
          ) : (
            <span className="btn install-disabled" aria-disabled="true" title="The Chrome Web Store listing is not published yet">
              <Icon name="external" size={15} /> Chrome Web Store — coming soon
            </span>
          )}
          {release.available ? (
            <a className="btn" href={release.download_url} download>
              <Icon name="imports" size={15} /> Download ZIP{release.version ? ` v${release.version}` : ""}
            </a>
          ) : (
            <span className="btn install-disabled" aria-disabled="true">
              <Icon name="imports" size={15} /> {loaded ? "ZIP not published on this server" : "Checking package…"}
            </span>
          )}
          {repoBase && (
            <a className="btn" href={`${repoBase}/releases`} target="_blank" rel="noreferrer">
              <Icon name="sources" size={15} /> Source &amp; releases
            </a>
          )}
        </div>

        {(release.available || release.version) && (
          <div className="install-meta">
            {release.version && <span>Version {release.version}</span>}
            {release.size ? <span>{formatBytes(release.size)}</span> : null}
            {release.version && <span>ZIP includes manifest, scripts and icons</span>}
          </div>
        )}

        <div className="install-grid">
          <section className="install-card">
            <h2>Install from the ZIP</h2>
            <ol className="install-steps">
              {STEPS.map((step) => (
                <li key={step}>{step}</li>
              ))}
            </ol>
            <div className="install-callout">
              <Icon name="alert" size={15} />
              <span>
                Chrome marks side-loaded extensions as unpacked and may show a warning at startup. For customers, publish
                the extension to the Chrome Web Store and use the “Add to Chrome” button instead.
              </span>
            </div>
          </section>

          <aside className="install-card">
            <h2>Verify the download</h2>
            <p className="small muted">
              Compare the SHA-256 of the ZIP with this value if you mirror the file elsewhere.
            </p>
            <code className="install-sha">{release.sha256 || "—"}</code>
            <h2 style={{ marginTop: 18 }}>Workspace URL</h2>
            <p className="small muted">Use this exact origin in the extension Options page:</p>
            <code className="install-sha">{window.location.origin}</code>
            <p className="small muted" style={{ marginTop: 14 }}>
              Need an account? <Link to="/register">Create a workspace</Link>.
            </p>
          </aside>
        </div>
      </main>

      <footer className="legal-foot">
        <span>Universal Scraper</span>
        <span>
          <Link to="/terms">Terms</Link> · <Link to="/privacy">Privacy</Link>
        </span>
      </footer>
    </div>
  );
}
