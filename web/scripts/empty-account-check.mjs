/**
 * Empty-workspace UI check. A brand-new tenant has no products, jobs, orders or
 * invoices; every route must still render instead of crashing on null data.
 * Usage: node scripts/empty-account-check.mjs [apiBase]
 */
import { chromium } from "playwright-core";

const API = process.argv[2] || "http://localhost:8090";
const CHROME = process.env.CHROME_PATH || "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const stamp = Date.now();
const email = `empty+${stamp}@test.local`;
const password = "EmptyWorkspace123!";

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

const res = await fetch(`${API}/api/v1/auth/register`, {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({
    organization_name: `Empty Workspace ${stamp}`,
    name: "Empty Owner",
    email,
    password,
    timezone: "Asia/Jakarta",
  }),
});
if (!res.ok) throw new Error(`register failed: ${res.status} ${await res.text()}`);

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
const errors = [];
page.on("pageerror", (err) => errors.push(`pageerror: ${err.message}`));
page.on("console", (msg) => {
  if (msg.type() !== "error") return;
  const text = msg.text();
  if (text.includes("kaspersky") || text.includes("favicon")) return;
  errors.push(`console: ${text}`);
});

await page.goto(`${API}/login`, { waitUntil: "networkidle" });
await page.fill('input[type="email"]', email);
await page.fill('input[type="password"]', password);
await page.click('button[type="submit"]');
await page.waitForURL("**/overview", { timeout: 15000 });
await page.waitForTimeout(1000);

const failures = [];
for (const route of ROUTES) {
  const before = errors.length;
  const response = await page.goto(`${API}${route}`, { waitUntil: "networkidle" });
  await page.waitForTimeout(500);
  const body = await page.locator("body").innerText();
  if (response && response.status() >= 500) failures.push(`${route}: HTTP ${response.status()}`);
  if (body.trim().length < 40) failures.push(`${route}: blank page`);
  if (/Something went wrong|Cannot read properties|Unexpected Application Error/.test(body)) {
    failures.push(`${route}: rendered an error state`);
  }
  if (errors.length > before) failures.push(`${route}: ${errors.slice(before).join(" | ")}`);
}

await browser.close();
if (failures.length) {
  console.error("EMPTY ACCOUNT CHECK FAILED");
  for (const f of failures) console.error(` - ${f}`);
  process.exit(1);
}
console.log(`empty workspace rendered ${ROUTES.length} routes without errors (${email})`);
