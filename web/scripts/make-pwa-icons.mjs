import { chromium } from "playwright-core";
import fs from "node:fs";
import path from "node:path";
const CHROME = "C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe";
const svg = fs.readFileSync("public/favicon.svg", "utf8");
const out = "public/icons";
fs.mkdirSync(out, { recursive: true });
const b = await chromium.launch({ executablePath: CHROME, headless: true });
for (const size of [192, 512]) {
  const p = await b.newPage({ viewport: { width: size, height: size }, deviceScaleFactor: 1 });
  await p.setContent(`<body style="margin:0;background:transparent">${svg.replace("<svg ", `<svg width="${size}" height="${size}" `)}</body>`);
  await p.screenshot({ path: path.join(out, `icon-${size}.png`), omitBackground: true });
  await p.close();
  console.log("wrote", `icon-${size}.png`);
}
await b.close();
