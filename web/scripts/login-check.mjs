import { chromium } from "playwright-core";

const BASE = process.argv[2] || "http://localhost:8090";
const CHROME = "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
const errors = [];
page.on("pageerror", (e) => errors.push(e.message));
await page.goto(`${BASE}/login`, { waitUntil: "networkidle" });
const body = await page.locator("body").innerText();
if (!body.includes("Development admin")) throw new Error("dev credentials card missing");
if (!body.includes("admin@platform.local")) throw new Error("admin email missing");
await page.screenshot({ path: "ui-login.png" });

await page.getByRole("button", { name: "Use these credentials" }).click();
await page.locator('button[type="submit"]').click();
await page.waitForURL("**/overview", { timeout: 15000 });
await page.goto(`${BASE}/settings`, { waitUntil: "networkidle" });
const settingsText = await page.locator("body").innerText();
if (!settingsText.includes("Two-factor authentication")) throw new Error("2FA settings card missing");
await page.screenshot({ path: "ui-settings.png", fullPage: true });
await browser.close();
if (errors.length) throw new Error(errors.join(" | "));
console.log("login page + dev credentials + 2FA settings verified");
