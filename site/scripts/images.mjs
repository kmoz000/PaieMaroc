#!/usr/bin/env node
// Generates every raster asset of the site and of the Microsoft Store kit:
//   - screenshots (config/screens.mjs) -> src/static/assets/img/shots/*.{avif,webp,png}
//   - Store screenshots              -> store/screenshots/NN-<id>.png (16:9 PNG)
//   - brand icon (config BRAND.iconSvg) -> favicon.ico, apple-touch-icon, PWA icons,
//     OpenGraph image, Store logos (store/logos/)
//
// Usage: node scripts/images.mjs [--shots <dir>] [--only shots|brand|store]
//   <dir> holds the captures (default $TMPDIR/design-review); each shot is read
//   from <dir>/<shot.dir ?? "after">/<source>--<W>x<H>-<theme>.png.
// Needs ImageMagick (`magick`), `cwebp`, `avifenc` and playwright-core's
// headless Chromium (brand/OG/Store logos rendering).

import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { BRAND } from "../config/site.mjs";
import { SCREENS as SHOTS, STORE_ORDER, screenThemes as shotThemes, screenWidths as shotWidths } from "../config/screens.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const opt = (name, fallback) => {
  const i = args.indexOf(name);
  return i >= 0 ? args[i + 1] : fallback;
};
const shotsDir = path.resolve(opt("--shots", path.join(process.env.TMPDIR ?? tmpdir(), "design-review")));
const only = opt("--only", "all");
const outShots = path.join(root, "src/static/assets/img/shots");
const outImg = path.join(root, "src/static/assets/img");
const outBrand = path.join(root, "src/static/assets/brand");
const outStoreShots = path.join(root, "store/screenshots");
const outStoreLogos = path.join(root, "store/logos");
const work = path.join(process.env.TMPDIR ?? tmpdir(), "radex-site-images");
mkdirSync(work, { recursive: true });

const run = (cmd, argv) => execFileSync(cmd, argv, { stdio: ["ignore", "ignore", "inherit"] });
const kb = (f) => `${(statSync(f).size / 1024).toFixed(0)} KB`;
const HEIGHT = { 800: 450, 1366: 768, 1920: 1080 };

function source(shot, theme, width) {
  const w = width === 800 ? 1366 : width;
  const file = path.join(shotsDir, shot.dir ?? "after", `${shot.source}--${w}x${HEIGHT[w]}-${theme}.png`);
  if (!existsSync(file)) throw new Error(`Missing capture: ${file}`);
  return file;
}

function encode(src, base, width) {
  // Exact 16:9 crop at the target width (captures are already 16:9).
  const png = `${base}.png`;
  run("magick", [src, "-resize", `${width}x${HEIGHT[width]}^`, "-gravity", "north", "-extent", `${width}x${HEIGHT[width]}`, "-strip", "-define", "png:compression-level=9", png]);
  run("cwebp", ["-quiet", "-q", "80", "-m", "6", "-sharp_yuv", png, "-o", `${base}.webp`]);
  run("avifenc", ["-q", "60", "-s", "4", "-y", "444", png, `${base}.avif`]);
  return png;
}

function buildShots() {
  rmSync(outShots, { recursive: true, force: true });
  mkdirSync(outShots, { recursive: true });
  for (const [id, shot] of Object.entries(SHOTS)) {
    for (const theme of shotThemes(shot)) {
      for (const width of shotWidths(shot)) {
        const base = path.join(outShots, `${id}-${theme}-${width}`);
        const png = encode(source(shot, theme, width), base, width);
        // PNG fallbacks are only referenced at 1366 and 1920 (the "crops").
        if (width === 800) rmSync(png);
        console.log(`shot ${id}-${theme}-${width}: avif ${kb(`${base}.avif`)}, webp ${kb(`${base}.webp`)}`);
      }
    }
  }
}

function buildStoreShots() {
  rmSync(outStoreShots, { recursive: true, force: true });
  mkdirSync(outStoreShots, { recursive: true });
  STORE_ORDER.forEach((id, i) => {
    const shot = SHOTS[id];
    const width = Math.max(...(shot.sizes ?? [1366, 1920]));
    const out = path.join(outStoreShots, `${String(i + 1).padStart(2, "0")}-${id}-${width}x${HEIGHT[width]}.png`);
    run("magick", [source(shot, "light", width), "-strip", "-define", "png:compression-level=9", out]);
    console.log(`store ${path.basename(out)}: ${kb(out)}`);
  });
}

async function withBrowser(fn) {
  const { chromium } = await import("playwright-core");
  const browser = await chromium.launch({ headless: true });
  try {
    return await fn(browser);
  } finally {
    await browser.close();
  }
}

async function renderHtml(browser, html, width, height, out) {
  const page = await browser.newPage({ viewport: { width, height }, deviceScaleFactor: 1 });
  await page.setContent(html, { waitUntil: "load" });
  await page.screenshot({ path: out, omitBackground: true });
  await page.close();
}

const svgDataUri = (svg) => `data:image/svg+xml;base64,${Buffer.from(svg).toString("base64")}`;
const FONT = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif";

async function buildBrand() {
  const svg = readFileSync(path.join(root, BRAND.iconSvg), "utf8");
  const icon = svgDataUri(svg);
  const shotFile = path.join(outShots, "overview-light-1366.png");
  const shot = existsSync(shotFile) ? `data:image/png;base64,${readFileSync(shotFile).toString("base64")}` : "";
  mkdirSync(outStoreLogos, { recursive: true });
  const iconPage = (size, pad = 0, bg = "transparent") =>
    `<html><body style="margin:0;background:${bg}"><img src="${icon}" style="display:block;width:${size - 2 * pad}px;height:${size - 2 * pad}px;margin:${pad}px"></body></html>`;
  const brandPage = (w, h, iconSize, title, sub) => `<html><body style="margin:0;width:${w}px;height:${h}px;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:${Math.round(iconSize * 0.18)}px;background:radial-gradient(120% 90% at 50% 20%,#0a6b39 0%,#02522A 55%,#013a1e 100%);font-family:${FONT};color:#fff;text-align:center">
<img src="${icon}" style="width:${iconSize}px;height:${iconSize}px;filter:drop-shadow(0 ${iconSize / 20}px ${iconSize / 8}px rgba(0,0,0,.35))">
${title ? `<div style="font-size:${Math.round(iconSize * 0.22)}px;font-weight:750;letter-spacing:-.02em;white-space:nowrap">Radex <span style="color:#76F982">Paie &amp; RH</span></div>` : ""}
${sub ? `<div style="font-size:${Math.round(iconSize * 0.13)}px;opacity:.85">${sub}</div>` : ""}
</body></html>`;

  await withBrowser(async (browser) => {
    for (const size of [16, 32, 48]) await renderHtml(browser, iconPage(size), size, size, path.join(work, `fav-${size}.png`));
    run("magick", [16, 32, 48].map((s) => path.join(work, `fav-${s}.png`)).concat(path.join(root, "src/static/favicon.ico")));
    await renderHtml(browser, iconPage(180, 0, "#02522A"), 180, 180, path.join(outBrand, "apple-touch-icon.png"));
    await renderHtml(browser, iconPage(192), 192, 192, path.join(outBrand, "icon-192.png"));
    await renderHtml(browser, iconPage(512), 512, 512, path.join(outBrand, "icon-512.png"));

    // OpenGraph 1200x630: brand panel + product screenshot.
    const og = `<html><body style="margin:0;width:1200px;height:630px;overflow:hidden;background:linear-gradient(135deg,#013a1e,#02522A 60%,#0a6b39);font-family:${FONT};color:#fff;position:relative">
<div style="position:absolute;left:64px;top:70px;width:520px">
<div style="display:flex;align-items:center;gap:18px"><img src="${icon}" style="width:84px;height:84px"><div style="font-size:30px;font-weight:700">Radex <span style="color:#76F982">Paie &amp; RH</span></div></div>
<div style="margin-top:44px;font-size:52px;line-height:1.08;font-weight:800;letter-spacing:-.025em">La paie marocaine, calculée et déclarée.</div>
<div style="margin-top:26px;font-size:24px;line-height:1.4;color:#d6f5df">CNSS · AMO · IR 2026 · e-BDS · virements SIMT &amp; ISO 20022 · Sage 100 i7</div>
<div style="margin-top:34px;font-size:22px;color:#76F982;font-weight:600">paie.radex.ma</div></div>
${shot ? `<img src="${shot}" style="position:absolute;left:640px;top:96px;width:820px;border-radius:14px;box-shadow:0 30px 80px rgba(0,0,0,.45);border:1px solid rgba(255,255,255,.18)">` : ""}
</body></html>`;
    await renderHtml(browser, og, 1200, 630, path.join(work, "og.png"));
    run("magick", [path.join(work, "og.png"), "-background", "#02522A", "-flatten", "-strip", "-quality", "92", path.join(outImg, "og-image.png")]);

    // Microsoft Store logos (Partner Center > Store listing > Store logos).
    await renderHtml(browser, iconPage(300), 300, 300, path.join(outStoreLogos, "app-tile-icon-300x300.png"));
    await renderHtml(browser, brandPage(1080, 1080, 520, false), 1080, 1080, path.join(outStoreLogos, "box-art-1080x1080.png"));
    await renderHtml(browser, brandPage(2160, 2160, 1040, false), 2160, 2160, path.join(outStoreLogos, "box-art-2160x2160.png"));
    await renderHtml(browser, brandPage(720, 1080, 360, true, "Paie · CNSS · RH"), 720, 1080, path.join(outStoreLogos, "poster-art-720x1080.png"));
    await renderHtml(browser, brandPage(1440, 2160, 720, true, "Paie · CNSS · RH"), 1440, 2160, path.join(outStoreLogos, "poster-art-1440x2160.png"));
  });
  for (const f of ["src/static/favicon.ico", "src/static/assets/img/og-image.png"]) console.log(`${f}: ${kb(path.join(root, f))}`);
}

if (only === "all" || only === "shots") buildShots();
if (only === "all" || only === "store") buildStoreShots();
if (only === "all" || only === "brand") await buildBrand();
writeFileSync(path.join(work, ".done"), new Date().toISOString());
