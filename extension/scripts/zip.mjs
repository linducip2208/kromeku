// Packages extension/dist into a Chrome Web Store upload ZIP.
// Uses platform archivers so no npm dependency is added.
import { execFileSync } from "node:child_process";
import { readFileSync, rmSync, existsSync, statSync } from "node:fs";
import path from "node:path";

const root = process.cwd();
const dist = path.join(root, "dist");
if (!existsSync(path.join(dist, "manifest.json"))) {
  throw new Error("dist/manifest.json missing — run `npm run build` first");
}

const manifest = JSON.parse(readFileSync(path.join(dist, "manifest.json"), "utf8"));
const out = path.join(root, `universal-scraper-${manifest.version}.zip`);
rmSync(out, { force: true });

if (process.platform === "win32") {
  execFileSync(
    "powershell",
    ["-NoProfile", "-Command", `Compress-Archive -Path '${dist}\\*' -DestinationPath '${out}' -Force`],
    { stdio: "inherit" },
  );
} else {
  execFileSync("zip", ["-r", "-q", out, "."], { cwd: dist, stdio: "inherit" });
}

const size = statSync(out).size;
console.log(`packaged ${path.basename(out)} (${(size / 1024).toFixed(1)} kB)`);
console.log("upload this file in the Chrome Web Store developer dashboard");
