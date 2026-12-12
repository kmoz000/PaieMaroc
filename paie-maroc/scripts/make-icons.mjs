#!/usr/bin/env node
// Regenerates every app icon asset from one source image.
//
//   node scripts/make-icons.mjs [icon.svg|icon.png] [small.svg|small.png]
//
// Defaults: build/branding/appicon.svg, and build/branding/appicon-small.svg
// for sizes <= SMALL_MAX. When a custom icon is given without a small
// variant, the custom icon is used for every size.
//
// Renderer: headless Chromium through playwright-core (installed in e2e/).
// Packing and PNG normalisation: ImageMagick (`magick`).
import { execFileSync } from "node:child_process";
import { createRequire } from "node:module";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, extname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const SMALL_MAX = 48;
const ICO_SIZES = [16, 24, 32, 48, 64, 128, 256];
const TARGET_SIZES = [16, 24, 32, 44, 48, 256];

function fail(message) {
  throw new Error(message);
}

async function main() {

const args = process.argv.slice(2);
if (args.length > 2 || args.some((a) => a.startsWith("-"))) {
  fail("usage: node scripts/make-icons.mjs [icon.svg|png] [small.svg|png]");
}
const defaultIcon = join(root, "build/branding/appicon.svg");
const defaultSmall = join(root, "build/branding/appicon-small.svg");
const iconPath = args[0] ? resolve(args[0]) : defaultIcon;
const smallPath = args[1] ? resolve(args[1]) : args[0] ? iconPath : defaultSmall;
for (const p of [iconPath, smallPath]) {
  if (!existsSync(p)) fail(`source not found: ${p}`);
  if (![".svg", ".png"].includes(extname(p).toLowerCase())) fail(`unsupported source (svg or png only): ${p}`);
}

function dataUrl(path) {
  const mime = extname(path).toLowerCase() === ".svg" ? "image/svg+xml" : "image/png";
  return `data:${mime};base64,${readFileSync(path).toString("base64")}`;
}
const sources = { icon: dataUrl(iconPath), small: dataUrl(smallPath) };

function magick(...magickArgs) {
  try {
    execFileSync("magick", magickArgs, { stdio: ["ignore", "ignore", "pipe"] });
  } catch (err) {
    fail(`magick ${magickArgs.join(" ")} failed: ${err.stderr?.toString() || err.message}`);
  }
}

let chromium;
try {
  const requireFromE2E = createRequire(join(root, "e2e/package.json"));
  ({ chromium } = requireFromE2E("playwright-core"));
} catch {
  fail("playwright-core not found; run `npm ci` in paie-maroc/e2e first");
}

const work = mkdtempSync(join(tmpdir(), "make-icons-"));
const written = [];
let browser;
try {
  try {
    browser = await chromium.launch();
  } catch (err) {
    fail(`cannot launch headless Chromium (run \`npx playwright install chromium-headless-shell\` in e2e/): ${err.message}`);
  }
  const page = await browser.newPage({ deviceScaleFactor: 1 });

  // Renders the source at `iconSize` px inside a width x height transparent canvas, centred.
  async function render(name, { width, height = width, iconSize = Math.min(width, height), variant }) {
    const src = variant ?? (iconSize <= SMALL_MAX ? "small" : "icon");
    await page.setViewportSize({ width, height });
    await page.setContent(
      `<html><body style="margin:0;width:${width}px;height:${height}px;display:grid;place-items:center;background:transparent">` +
        `<img id="i" src="${sources[src]}" width="${iconSize}" height="${iconSize}" style="display:block"></body></html>`,
    );
    const ok = await page.$eval("#i", (img) => img.decode().then(() => img.naturalWidth > 0, () => false));
    if (!ok) fail(`could not decode ${src} source`);
    const raw = join(work, `raw-${name}.png`);
    await page.screenshot({ path: raw, omitBackground: true });
    const out = join(work, `${name}.png`);
    // Normalise: strip metadata/timestamps so re-runs are byte-stable.
    magick(raw, "-strip", "-define", "png:exclude-chunks=date,time,tIME", `PNG32:${out}`);
    return out;
  }

  function install(tmpFile, dest) {
    const abs = join(root, dest);
    mkdirSync(dirname(abs), { recursive: true });
    magick(tmpFile, "-strip", "-define", "png:exclude-chunks=date,time,tIME", `PNG32:${abs}`);
    written.push(dest);
  }

  // macOS / Linux: Wails encodes build/appicon.png into iconfile.icns at build
  // time. Use Apple's icon grid (824 px tile in a 1024 px canvas).
  install(await render("appicon", { width: 1024, iconSize: 824 }), "build/appicon.png");

  // Windows .ico
  const icoParts = [];
  for (const s of ICO_SIZES) icoParts.push(await render(`ico-${s}`, { width: s }));
  const ico = join(root, "build/windows/icon.ico");
  magick(...icoParts, ico);
  written.push("build/windows/icon.ico");

  // MSIX assets
  const A = "build/windows/msix/Assets";
  install(await render("sq150", { width: 150, iconSize: 102, variant: "icon" }), `${A}/Square150x150Logo.png`);
  install(await render("wide", { width: 310, height: 150, iconSize: 102, variant: "icon" }), `${A}/Wide310x150Logo.png`);
  install(await render("store", { width: 50, iconSize: 50 }), `${A}/StoreLogo.png`);
  install(await render("sq44", { width: 44 }), `${A}/Square44x44Logo.png`);
  for (const s of TARGET_SIZES) {
    const f = await render(`t${s}`, { width: s });
    install(f, `${A}/Square44x44Logo.targetsize-${s}.png`);
    install(f, `${A}/Square44x44Logo.targetsize-${s}_altform-unplated.png`);
  }

  // Frontend: favicon, boot screen, sidebar and auth-screen logos.
  const web = await render("web", { width: 512, variant: "icon" });
  install(web, "frontend/src/assets/paie-maroc-hr-logo.png");
  install(web, "frontend/src/assets/paie-maroc-hr-logo-white.png");
} finally {
  await browser?.close();
  rmSync(work, { recursive: true, force: true });
}

console.log(`make-icons: sources ${relative(root, iconPath)} (> ${SMALL_MAX}px), ${relative(root, smallPath)} (<= ${SMALL_MAX}px)`);
for (const f of written) console.log(`  wrote ${f}`);
}

main().catch((err) => {
  console.error(`make-icons: FAILED: ${err.message}`);
  process.exitCode = 1;
});
