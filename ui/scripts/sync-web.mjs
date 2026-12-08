import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const uiRoot = path.resolve(__dirname, "..");
const distDir = path.join(uiRoot, "dist");
const targetDir = path.resolve(uiRoot, "..", "internal", "console", "web");

function fail(msg) {
  console.error(`[sync-web] ERROR: ${msg}`);
  process.exit(1);
}

const indexHtmlPath = path.join(distDir, "index.html");
const faviconPath = path.join(distDir, "favicon.png");

if (!fs.existsSync(indexHtmlPath)) {
  fail(`Missing build output: ${indexHtmlPath}`);
}
if (!fs.existsSync(faviconPath)) {
  fail(`Missing favicon in build output: ${faviconPath}`);
}

const html = fs.readFileSync(indexHtmlPath, "utf8");
if (!html.includes("<!-- app-version -->")) {
  fail("dist/index.html is missing <!-- app-version --> marker required by hub.go");
}

// Validate every referenced /assets/* file exists in dist
const assetRefs = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]);
if (assetRefs.length === 0) {
  fail("dist/index.html references no /assets/* bundles");
}
for (const ref of assetRefs) {
  const full = path.join(distDir, ref.replace(/^\//, ""));
  if (!fs.existsSync(full)) {
    fail(`Referenced asset missing in dist: ${ref}`);
  }
}

// Verify no inline event handlers in built index.html
if (/\son[a-z]+\s*=/i.test(html)) {
  fail("Built index.html contains inline event handler attribute (CSP violation)");
}

// Stage into a sibling temp directory first, then swap into targetDir
const parentDir = path.dirname(targetDir);
const stageDir = path.join(parentDir, `.web-stage-${process.pid}-${Date.now()}`);
const backupDir = path.join(parentDir, `.web-backup-${process.pid}-${Date.now()}`);

try {
  fs.cpSync(distDir, stageDir, { recursive: true });
  if (fs.existsSync(targetDir)) {
    fs.renameSync(targetDir, backupDir);
  }
  fs.renameSync(stageDir, targetDir);
  if (fs.existsSync(backupDir)) {
    fs.rmSync(backupDir, { recursive: true, force: true });
  }
  console.log(`[sync-web] Synced ${assetRefs.length} asset(s) + index.html + favicon.png -> internal/console/web`);
} catch (err) {
  // Rollback if targetDir was moved
  if (!fs.existsSync(targetDir) && fs.existsSync(backupDir)) {
    try {
      fs.renameSync(backupDir, targetDir);
    } catch {}
  }
  if (fs.existsSync(stageDir)) {
    try {
      fs.rmSync(stageDir, { recursive: true, force: true });
    } catch {}
  }
  fail(err instanceof Error ? err.message : String(err));
}
