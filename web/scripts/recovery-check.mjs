import { chromium } from "playwright-core";

const BASE = process.argv[2] || "http://localhost:8090";
const CHROME = "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const email = `recovery+${Date.now()}@test.local`;
const password = "InitialPassword123!";
const nextPassword = "UpdatedPassword456!";

const api = async (path, body) => {
  const res = await fetch(`${BASE}/api/v1${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(`${path} ${res.status}: ${JSON.stringify(json)}`);
  return json.data;
};

await api("/auth/register", {
  organization_name: `Recovery Test ${Date.now()}`,
  name: "Recovery Tester",
  email,
  password,
});

const browser = await chromium.launch({ executablePath: CHROME, headless: true });
const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
const consoleErrors = [];
page.on("pageerror", (err) => consoleErrors.push(err.message));
page.on("console", (msg) => {
  if (msg.type() !== "error") return;
  const text = msg.text();
  const url = msg.location()?.url ?? "";
  // Ignore local antivirus script injection and the favicon probe.
  if (text.includes("kaspersky") || url.includes("kaspersky")) return;
  if (url.includes("favicon")) return;
  consoleErrors.push(text + " @ " + url);
});

const expectText = async (needle, where) => {
  const text = await page.locator("body").innerText();
  if (!text.includes(needle)) {
    throw new Error(`missing "${needle}" on ${where} at ${page.url()}\n---\n${text.slice(0, 600)}`);
  }
};

// Legal pages must be reachable without a session.
for (const [path, heading] of [
  ["/terms", "Terms of Service"],
  ["/privacy", "Privacy Policy"],
]) {
  const res = await page.goto(`${BASE}${path}`, { waitUntil: "networkidle" });
  if (res.status() !== 200) throw new Error(`${path} status ${res.status()}`);
  await expectText(heading, path);
}
await page.goto(`${BASE}/privacy`, { waitUntil: "networkidle" });
await page.screenshot({ path: "ui-privacy.png", fullPage: true });

// Forgot password -> dev link -> reset.
await page.goto(`${BASE}/forgot-password`, { waitUntil: "networkidle" });
await page.locator('input[type="email"]').fill(email);
await page.getByRole("button", { name: "Send reset link" }).click();
await page.getByText("If an account exists for that address").waitFor({ timeout: 15000 });
const resetHrefRaw = await page.getByRole("link", { name: "Open reset link" }).getAttribute("href");
if (!resetHrefRaw || !resetHrefRaw.includes("token=")) throw new Error("reset link missing");
// PUBLIC_URL may point at a different host in development; keep the test on BASE.
const resetHref = new URL(resetHrefRaw, BASE).pathname + new URL(resetHrefRaw, BASE).search;

await page.goto(`${BASE}${resetHref}`, { waitUntil: "networkidle" });
const pwFields = page.locator('input[type="password"]');
await pwFields.nth(0).fill(nextPassword);
await pwFields.nth(1).fill(nextPassword);
await page.getByRole("button", { name: "Update password" }).click();
await page.waitForURL("**/login?reset=1", { timeout: 15000 });
await expectText("Password updated", "login after reset");

// Sign in with the new password.
await page.locator('input[type="email"]').fill(email);
await page.locator('input[type="password"]').fill(nextPassword);
await page.getByRole("button", { name: "Sign in" }).click();
await page.waitForURL("**/overview", { timeout: 15000 });
await page.getByRole("button", { name: "Resend verification" }).waitFor({ timeout: 20000 });

// Resend verification and consume the dev link.
await page.getByRole("button", { name: "Resend verification" }).click();
await page.getByRole("link", { name: "Open verification link" }).waitFor({ timeout: 15000 });
const verifyHrefRaw = await page.getByRole("link", { name: "Open verification link" }).getAttribute("href");
if (!verifyHrefRaw || !verifyHrefRaw.includes("token=")) throw new Error("verify link missing");
const verifyHref = new URL(verifyHrefRaw, BASE).pathname + new URL(verifyHrefRaw, BASE).search;

await page.goto(`${BASE}${verifyHref}`, { waitUntil: "networkidle" });
await expectText("is verified", "verify-email page");

await page.goto(`${BASE}/overview`, { waitUntil: "networkidle" });
await page.waitForTimeout(600);
const after = await page.locator("body").innerText();
if (after.includes("Resend verification")) throw new Error("verification banner still visible after verifying");
await page.screenshot({ path: "ui-overview-verified.png" });

await browser.close();
if (consoleErrors.length) throw new Error(consoleErrors.join(" | "));
console.log(`recovery + legal pages verified for ${email}`);
