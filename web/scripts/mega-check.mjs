import { chromium } from "playwright-core";
const b = await chromium.launch({ executablePath: "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe", headless: true });
const p = await b.newPage({ viewport: { width: 1440, height: 900 } });
await p.goto("http://localhost:8090/login", { waitUntil: "networkidle" });
await p.getByRole("button", { name: "Use these credentials" }).click();
await p.locator('button[type="submit"]').click();
await p.waitForURL("**/overview", { timeout: 15000 });
const catalog = p.getByRole("button", { name: "Catalog" });
await catalog.hover();
await p.waitForTimeout(300);
const menu = p.locator(".mega-menu.show");
if (!(await menu.isVisible())) throw new Error("menu did not open on hover");
const box = await menu.boundingBox();
if (!box) throw new Error("no menu box");
// move into the panel through the gap
await p.mouse.move(box.x + box.width / 2, box.y + 40, { steps: 12 });
await p.waitForTimeout(450);
if (!(await menu.isVisible())) throw new Error("menu closed when moving into panel");
// wheel scroll while pointer is over the panel
await p.mouse.wheel(0, 320);
await p.waitForTimeout(450);
if (!(await menu.isVisible())) throw new Error("menu closed on wheel scroll");
await p.screenshot({ path: "mega-sticky.png" });
// leave and confirm it closes
await p.mouse.move(20, 700);
await p.waitForTimeout(500);
if (await menu.isVisible()) throw new Error("menu stayed open after leaving");
await b.close();
console.log("mega menu survives gap + wheel scroll, closes after leaving");
