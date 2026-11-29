/**
 * Produces Chrome Web Store draft assets from the real dashboard.
 * Usage: node scripts/store-assets.mjs [apiBase]
 *
 * Output: deploy/chrome-store/screenshots/*.png (1280x800, store-compliant).
 */
import { chromium } from "playwright-core";
import fs from "node:fs";
import path from "node:path";

const API = process.argv[2] || "http://localhost:8090";
const CHROME = process.env.CHROME_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const OUT = path.resolve("..", "deploy", "chrome-store");
fs.mkdirSync(OUT, { recursive: true });

const stamp = Date.now();
const email = `demo+${stamp}@test.local`;
const password = "DemoWorkspace123!";

async function api(pathname, { method = "GET", body, token } = {}) {
  const res = await fetch(`${API}/api/v1${pathname}`, {
    method,
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(`${method} ${pathname} -> ${res.status}: ${JSON.stringify(json)}`);
  return json.data;
}

const catalogue = [
  ["Kemeja Linen Premium", 249000, "Fashion > Atasan", 42],
  ["Sepatu Canvas Classic", 389000, "Fashion > Sepatu", 18],
  ["Tas Kanvas Daily", 179000, "Fashion > Tas", 27],
  ["Topi Baseball Katun", 89000, "Fashion > Aksesoris", 64],
  ["Jaket Bomber Olive", 459000, "Fashion > Outerwear", 11],
  ["Kaos Oversize Basic", 129000, "Fashion > Atasan", 95],
  ["Sabuk Kulit Sintetis", 149000, "Fashion > Aksesoris", 33],
  ["Celana Chino Slim", 299000, "Fashion > Bawahan", 24],
];

async function seed() {
  const session = await api("/auth/register", {
    method: "POST",
    body: {
      organization_name: "Nusantara Commerce",
      name: "Ayu Pratama",
      email,
      password,
      timezone: "Asia/Jakarta",
    },
  });
  const token = session.access_token;

  // Marketing shots should show a finished workspace, not setup banners.
  await api("/organization/onboarding/complete", { method: "POST", token }).catch(() => undefined);
  const resent = await api("/auth/verification/resend", { method: "POST", token });
  const verifyToken = resent.verify_url?.split("token=")[1];
  if (verifyToken) await api("/auth/verify-email", { method: "POST", body: { token: verifyToken } });

  const source = await api("/sources", {
    method: "POST",
    token,
    body: { name: "Demo Storefront", connector: "generic", base_url: "https://demo.example.com" },
  });

  for (let i = 0; i < catalogue.length; i++) {
    const [title, price, category, stock] = catalogue[i];
    const sku = `NUS-${1000 + i}`;
    await api("/products", {
      method: "POST",
      token,
      body: {
        title,
        url: `https://demo.example.com/p/${stamp}-${i}`,
        price,
        currency: "IDR",
        sku,
        brand: "Nusantara",
        category,
        seller_name: "Nusantara Official",
        stock,
        connector: "generic",
        extraction_method: "jsonld",
        source_id: source.id,
        description: `${title} — produk demo untuk tangkapan layar.`,
      },
    });
  }

  await api("/woocommerce/stores", {
    method: "POST",
    token,
    body: {
      name: "Nusantara WooCommerce",
      base_url: "https://demo.example.com",
      consumer_key: "ck_demo_store",
      consumer_secret: "cs_demo_store",
      default_status: "draft",
      price_markup_pct: 15,
      price_rounding: 1000,
    },
  }).catch(() => undefined);
  return { token };
}

await seed();

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const page = await browser.newPage({ viewport: { width: 1280, height: 800 }, deviceScaleFactor: 1 });
const errors = [];
page.on("pageerror", (err) => errors.push(err.message));

await page.goto(`${API}/login`, { waitUntil: "networkidle" });
await page.fill('input[type="email"]', email);
await page.fill('input[type="password"]', password);
await page.click('button[type="submit"]');
await page.waitForURL("**/overview", { timeout: 20000 });

const shots = [
  ["/overview", "01-dashboard-overview.png"],
  ["/products", "02-product-catalogue.png"],
  ["/woocommerce", "03-woocommerce-stores.png"],
  ["/review", "04-review-queue.png"],
  ["/billing", "05-billing.png"],
];
for (const [route, file] of shots) {
  await page.goto(`${API}${route}`, { waitUntil: "networkidle" });
  await page.waitForTimeout(900);
  await page.screenshot({ path: path.join(OUT, file), fullPage: false });
  console.log(`captured ${file}`);
}

await browser.close();
if (errors.length) throw new Error(errors.join(" | "));
console.log(`store screenshots written to ${OUT}`);
