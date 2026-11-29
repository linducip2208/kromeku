import { chromium } from "playwright-core";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

const BASE = "http://localhost:8090";
const browser = await chromium.launch({
  executablePath: "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe",
  headless: true,
});
const page = await browser.newPage({ viewport: { width: 1280, height: 900 }, acceptDownloads: true });

await page.goto(`${BASE}/login`, { waitUntil: "networkidle" });
await page.getByRole("button", { name: "Use these credentials" }).click();
await page.locator('button[type="submit"]').click();
await page.waitForURL("**/overview", { timeout: 15000 });

await page.goto(`${BASE}/extension`, { waitUntil: "networkidle" });
const [download] = await Promise.all([
  page.waitForEvent("download", { timeout: 15000 }),
  page.getByRole("button", { name: "Download extension" }).click(),
]);
const filename = download.suggestedFilename();
if (!filename.endsWith(".zip")) throw new Error(`unexpected filename: ${filename}`);
const target = path.join(os.tmpdir(), `usc-download-${Date.now()}.zip`);
await download.saveAs(target);
const size = fs.statSync(target).size;
fs.unlinkSync(target);
if (size < 10_000) throw new Error(`zip too small: ${size}`);
await browser.close();
console.log(`download ok: ${filename} (${(size / 1024).toFixed(1)} kB)`);
