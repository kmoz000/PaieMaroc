// Per-page OpenGraph images (1200×630 JPEG) rendered from one template with the
// Radex palette. Images are cached in src/static/assets/og/ (committed) with a
// manifest of content hashes, so a build only renders new or changed pages —
// and needs no browser when nothing changed (e.g. in CI).

import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

export const ogSlug = (p) => (p === "/" ? "home" : p.replace(/\.html$/, "").replace(/^\/|\/$/g, "").replace(/\//g, "-"));

const TEMPLATE_VERSION = "6";
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

// « Deux par page »: paper ground, Instrument Sans, the real A4 sheet cut in two on the right.
function html({ title, eyebrow, url }, icon, sheet, font) {
  const size = title.length > 70 ? 58 : title.length > 46 ? 68 : 80;
  return `<!doctype html><html><head><meta charset="utf-8"><style>
@font-face{font-family:IS;src:url(${font}) format("woff2");font-weight:400 700;font-stretch:75% 100%}
html,body{margin:0;width:1200px;height:630px;overflow:hidden}
body{font-family:IS,Arial,sans-serif;color:#0f1a14;background:#fff;position:relative}
.copy{position:absolute;left:72px;top:64px;width:660px;height:502px;display:flex;flex-direction:column}
.brand{display:flex;align-items:center;gap:14px;font-size:26px;letter-spacing:-.01em}
.brand img{border-radius:10px}.brand b{font-weight:680}
.eyebrow{margin-top:56px;font-size:22px;color:#4b5952;font-weight:600}
h1{margin:16px 0 0;font-size:${size}px;line-height:.98;font-weight:640;font-stretch:80%;letter-spacing:-.035em}
.url{margin-top:auto;font-size:22px;color:#02522a;font-weight:650}
.sheet{position:absolute;right:64px;top:-30px;width:400px}
.half{height:283px;overflow:hidden;background:#fff;box-shadow:0 1px 1px rgba(15,26,20,.08),0 24px 50px -20px rgba(15,26,20,.4)}
.half img{display:block;width:400px}
.t{transform:translateY(-10px) rotate(-.8deg)}.b{transform:translateY(14px) rotate(.7deg)}.b img{margin-top:-283px}
.cut{height:1px;margin:0 -16px;background:repeating-linear-gradient(90deg,#8f9692 0 7px,transparent 7px 12px)}
.band{position:absolute;left:0;right:0;bottom:0;height:10px;background:#02522a}
</style></head><body>
<div class="sheet"><div class="half t"><img src="${sheet}" alt=""></div><div class="cut"></div><div class="half b"><img src="${sheet}" alt=""></div></div>
<div class="copy"><div class="brand"><img src="${icon}" width="46" height="46" alt=""><span>Radex <b>Paie &amp; RH</b></span></div>
<div class="eyebrow">${esc(eyebrow)}</div><h1>${esc(title)}</h1><div class="url">${esc(url)}</div></div><div class="band"></div></body></html>`;
}

/**
 * Ensure every page has /assets/og/<slug>.png. pages: [{ slug, title, eyebrow, url }].
 * Renders missing/changed images with playwright-core if available.
 */
export async function ensureOgImages(pages, { root, dist }) {
  const dir = path.join(root, "src/static/assets/og");
  mkdirSync(dir, { recursive: true });
  const manifestFile = path.join(dir, "manifest.json");
  const manifest = existsSync(manifestFile) ? JSON.parse(readFileSync(manifestFile, "utf8")) : {};
  const iconSvg = readFileSync(path.join(root, "src/static/assets/brand/icon.svg"));
  const sheetPng = readFileSync(path.join(root, "src/static/assets/img/sheet/payslips-a4-840.png"));
  const fontFile = readFileSync(path.join(root, "src/static/assets/fonts/instrument-sans-400_700-normal.woff2"));
  const assetHash = createHash("sha256").update(iconSvg).update(sheetPng).update(fontFile).update(TEMPLATE_VERSION).digest("hex").slice(0, 8);
  const want = pages.map((p) => ({ ...p, hash: createHash("sha256").update(JSON.stringify([p.title, p.eyebrow, p.url, assetHash])).digest("hex").slice(0, 16) }));
  const todo = want.filter((p) => manifest[p.slug] !== p.hash || !existsSync(path.join(dir, `${p.slug}.jpg`)));
  if (todo.length) {
    let chromium;
    try {
      ({ chromium } = await import("playwright-core"));
    } catch {
      throw new Error(`${todo.length} OpenGraph image(s) to render (${todo.map((p) => p.slug).join(", ")}) but playwright-core is not available.`);
    }
    const icon = `data:image/svg+xml;base64,${iconSvg.toString("base64")}`;
    const sheet = `data:image/png;base64,${sheetPng.toString("base64")}`;
    const font = `data:font/woff2;base64,${fontFile.toString("base64")}`;
    // OG_CHROME: path to a Chromium when playwright-core has no browser of its own.
    const browser = await chromium.launch({ headless: true, ...(process.env.OG_CHROME ? { executablePath: process.env.OG_CHROME } : {}) });
    try {
      const page = await browser.newPage({ viewport: { width: 1200, height: 630 }, deviceScaleFactor: 1 });
      for (const p of todo) {
        await page.setContent(html(p, icon, sheet, font), { waitUntil: "load" });
        await page.evaluate(() => document.fonts.ready);
        await page.screenshot({ path: path.join(dir, `${p.slug}.jpg`), type: "jpeg", quality: 86 });
        manifest[p.slug] = p.hash;
      }
    } finally {
      await browser.close();
    }
    console.log(`OpenGraph: rendered ${todo.length} image(s).`);
  }
  // Drop images of pages that no longer exist.
  for (const slug of Object.keys(manifest)) {
    if (!want.some((p) => p.slug === slug)) {
      delete manifest[slug];
      rmSync(path.join(dir, `${slug}.jpg`), { force: true });
    }
  }
  writeFileSync(manifestFile, JSON.stringify(manifest, null, 2) + "\n");
  mkdirSync(path.join(dist, "assets/og"), { recursive: true });
  for (const p of want) copyFileSync(path.join(dir, `${p.slug}.jpg`), path.join(dist, "assets/og", `${p.slug}.jpg`));
  rmSync(path.join(dist, "assets/og/manifest.json"), { force: true });
}
