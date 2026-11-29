/**
 * End-to-end UI smoke check using the locally installed Chrome.
 * Usage: node scripts/ui-check.mjs [apiBase]
 */
import { chromium } from "playwright-core";

const API = process.argv[2] || process.env.API_URL || "http://localhost:8090";
const CHROME = process.env.CHROME_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const stamp = Date.now();
const email = `qa+${stamp}@test.local`;
const password = "QaPassword123!";

async function api(path, { method = "GET", body, token } = {}) {
  const res = await fetch(`${API}/api/v1${path}`, {
    method,
    headers: {
      "Content-Type": "application/json",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: body ? JSON.stringify(body) : undefined,
  });
  const json = await res.json();
  if (!res.ok) throw new Error(`${method} ${path} -> ${res.status}: ${JSON.stringify(json)}`);
  return json.data;
}

async function seed() {
  const session = await api("/auth/register", {
    method: "POST",
    body: {
      organization_name: `QA Workspace ${stamp}`,
      name: "QA Owner",
      email,
      password,
      timezone: "Asia/Jakarta",
    },
  });
  const token = session.access_token;
  const source = await api("/sources", {
    method: "POST",
    token,
    body: { name: "QA Fixture Store", connector: "generic", base_url: "https://fixture.example.com" },
  });
  const productIds = [];
  for (let i = 1; i <= 3; i++) {
    const res = await api("/products", {
      method: "POST",
      token,
      body: {
        title: `QA Product ${i}`,
        url: `https://fixture.example.com/product/${stamp}-${i}`,
        price: 50000 * i,
        currency: "IDR",
        sku: `QA-${stamp}-${i}`,
        brand: "QA Brand",
        category: "QA > Catalog",
        seller_name: "QA Seller",
        stock: 10 - i,
        connector: "generic",
        extraction_method: "jsonld",
        source_id: source.id,
        images: [{ url: `https://fixture.example.com/${i}.jpg`, position: 0 }],
      },
    });
    productIds.push(res.product.id);
  }
  const store = await api("/stores", {
    method: "POST",
    token,
    body: { name: "QA Store", platform: "offline", currency: "IDR" },
  });
  await api("/inventory", {
    method: "POST",
    token,
    body: { store_id: store.id, sku: `QA-${stamp}-1`, name: "QA Product 1", on_hand: 20, unit_cost: 30000, reorder_point: 3 },
  });
  await api("/orders", {
    method: "POST",
    token,
    body: {
      store_id: store.id,
      order_no: `QA-SO-${stamp}`,
      status: "paid",
      items: [{ sku: `QA-${stamp}-1`, title: "QA Product 1", qty: 2, unit_price: 50000 }],
    },
  });
  await api("/sales", {
    method: "POST",
    token,
    body: {
      store_id: store.id,
      channel: "pos",
      items: [{ sku: `QA-${stamp}-1`, title: "QA Product 1", qty: 1, unit_price: 50000 }],
    },
  });
  return { token, productId: productIds[0], tenantId: session.tenant.id };
}

const ROUTES = [
  "/overview",
  "/products",
  "/review",
  "/watchlist",
  "/sources",
  "/connectors",
  "/jobs",
  "/history",
  "/stores",
  "/woocommerce",
  "/orders",
  "/purchases",
  "/sales",
  "/inventory",
  "/imports",
  "/exports",
  "/analytics",
  "/pnl",
  "/integrations",
  "/api-keys",
  "/billing",
  "/users",
  "/settings",
  "/extension",
  "/onboarding",
];

async function main() {
  const seedData = await seed();
  console.log(`seeded tenant ${seedData.tenantId} as ${email}`);

  const browser = await chromium.launch({ executablePath: CHROME, headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 960 } });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (err) => errors.push(`pageerror: ${err.message}`));
  page.on("console", (msg) => {
    if (msg.type() !== "error") return;
    const text = msg.text();
    // Synthetic fixture image hosts intentionally do not resolve.
    if (text.includes("Failed to load resource") && text.includes("ERR_NAME_NOT_RESOLVED")) return;
    errors.push(`console: ${text}`);
  });

  await page.goto(`${API}/login`, { waitUntil: "networkidle" });
  await page.fill('input[type="email"]', email);
  await page.fill('input[type="password"]', password);
  await page.click('button[type="submit"]');
  await page.waitForURL("**/overview", { timeout: 15000 });
  await page.waitForTimeout(1200);

  const failures = [];
  for (const route of ROUTES) {
    const before = errors.length;
    await page.goto(`${API}${route}`, { waitUntil: "networkidle" });
    await page.waitForTimeout(700);
    const body = await page.locator("body").innerText();
    if (body.includes("Something went wrong") || body.includes("Cannot read properties") || body.includes("Unexpected Application Error")) {
      failures.push(`${route}: rendered an error state`);
    }
    if (route === "/products" && !body.includes("QA Product 1")) {
      failures.push(`${route}: seeded product not visible`);
    }
    if (route === "/overview" && !body.includes("Total Produk")) {
      failures.push(`${route}: overview did not render`);
    }
    if (errors.length > before) {
      failures.push(`${route}: console errors -> ${errors.slice(before).join(" | ")}`);
    }
  }

  await page.goto(`${API}/products/${seedData.productId}`, { waitUntil: "networkidle" });
  await page.waitForTimeout(600);
  const detailText = await page.locator("body").innerText();
  if (!detailText.includes("QA Product 1")) failures.push("/products/:id: product detail missing");
  await page.screenshot({ path: "ui-product-detail.png", fullPage: true });
  await page.goto(`${API}/overview`, { waitUntil: "networkidle" });
  await page.screenshot({ path: "ui-overview.png", fullPage: true });

  await browser.close();

  if (failures.length > 0) {
    console.error("UI CHECK FAILED");
    failures.forEach((f) => console.error(` - ${f}`));
    process.exit(1);
  }
  console.log(`UI check passed for ${ROUTES.length + 1} routes with real data.`);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
