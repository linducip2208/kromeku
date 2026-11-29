/**
 * Verifies that LEGAL_* environment variables replace the placeholders on the
 * public Terms/Privacy pages.
 *
 * Start an instance with, for example:
 *   LEGAL_ENTITY_NAME="PT Contoh Digital" LEGAL_CONTACT_EMAIL="legal@contoh.test" \
 *   LEGAL_RETENTION_DAYS=45 HTTP_ADDR=:8091 ...
 *
 * Then: node scripts/legal-config-check.mjs http://localhost:8091 "PT Contoh Digital" 45
 */
import { chromium } from "playwright-core";

const BASE = process.argv[2] || "http://localhost:8091";
const ENTITY = process.argv[3] || "PT Contoh Digital";
const RETENTION = process.argv[4] || "45";
const CONTACT = process.argv[5] || "legal@contoh.test";
const b = await chromium.launch({ executablePath: "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe", headless: true });
const p = await b.newPage({ viewport: { width: 1280, height: 900 } });
const errors = [];
p.on("pageerror", (e) => errors.push(e.message));
await p.goto(BASE + "/terms", { waitUntil: "networkidle" });
await p.waitForTimeout(600);
const text = await p.locator("body").innerText();
if (!text.includes(ENTITY)) throw new Error("configured entity missing");
if (text.includes("[Legal entity name]")) throw new Error("placeholder still rendered");
if (!text.includes(CONTACT)) throw new Error("contact missing");
await p.goto(BASE + "/privacy", { waitUntil: "networkidle" });
await p.waitForTimeout(600);
const priv = await p.locator("body").innerText();
if (!priv.includes(RETENTION + " days")) throw new Error("retention not applied");
await p.screenshot({ path: "ui-legal-configured.png", fullPage: false });
await b.close();
if (errors.length) throw new Error(errors.join(" | "));
console.log("legal configuration rendered from API env");
