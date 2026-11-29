import { chromium } from "playwright-core";
const BASE = process.argv[2] || process.env.BASE_URL || "http://localhost:8090";
const EMAIL = process.env.CHECK_EMAIL || "";
const PASSWORD = process.env.CHECK_PASSWORD || "";
const b = await chromium.launch({ executablePath: "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe", headless: true });
const ctx = await b.newContext({ viewport: { width: 1440, height: 900 } });
const p = await ctx.newPage();
const errs = [];
p.on("pageerror", (e) => errs.push(e.message));
await p.goto(`${BASE}/`, { waitUntil: "networkidle" });
const landing = await p.locator("body").innerText();
if (!landing.includes("Scrape Produk dari")) throw new Error("landing page missing");
await p.screenshot({ path: "shell2-landing.png" });
await p.goto(`${BASE}/login`, { waitUntil: "networkidle" });
if (EMAIL && PASSWORD) {
  await p.fill('input[type="email"]', EMAIL);
  await p.fill('input[type="password"]', PASSWORD);
} else {
  await p.getByRole("button", { name: "Use these credentials" }).click();
}
await p.locator('button[type="submit"]').click();
await p.waitForURL("**/overview", { timeout: 15000 });
await p.waitForTimeout(900);
const burger = await p.getByRole("button", { name: "Toggle navigation" }).isHidden();
if (!burger) throw new Error("desktop burger should be hidden");
await p.screenshot({ path: "shell2-overview.png" });
await p.getByRole("button", { name: "Commerce" }).hover();
await p.waitForTimeout(300);
await p.screenshot({ path: "shell2-mega.png" });
await p.goto(`${BASE}/products`, { waitUntil: "networkidle" });
await p.waitForTimeout(700);
await p.screenshot({ path: "shell2-products.png" });
const manifest = await p.evaluate(async () => {
  const res = await fetch("/manifest.webmanifest");
  return { status: res.status, json: await res.json() };
});
if (manifest.status !== 200 || manifest.json.icons?.length < 2) throw new Error("manifest invalid");
const sw = await p.evaluate(async () => {
  if (!("serviceWorker" in navigator)) return "unsupported";
  const reg = await navigator.serviceWorker.getRegistration();
  return reg ? "registered" : "none";
});
if (sw !== "registered") throw new Error("service worker not registered: " + sw);
await p.setViewportSize({ width: 390, height: 844 });
await p.waitForTimeout(400);
if (!(await p.getByRole("button", { name: "Toggle navigation" }).isVisible())) throw new Error("mobile burger missing");
await p.screenshot({ path: "shell2-mobile.png" });
await p.getByRole("button", { name: "Toggle navigation" }).click();
await p.waitForTimeout(300);
await p.screenshot({ path: "shell2-mobile-nav.png" });
await b.close();
if (errs.length) throw new Error(errs.join(" | "));
console.log("shell + pwa checks done");
