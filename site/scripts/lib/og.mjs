// Per-page OpenGraph images (1200×630 JPEG) rendered from one template with the
// Radex palette. Images are cached in src/static/assets/og/ (committed) with a
// manifest of content hashes, so a build only renders new or changed pages —
// and needs no browser when nothing changed (e.g. in CI).

import { createHash } from "node:crypto";
import { copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";

export const ogSlug = (p) => (p === "/" ? "home" : p.replace(/\.html$/, "").replace(/^\/|\/$/g, "").replace(/\//g, "-"));

const TEMPLATE_VERSION = "4";
const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const FONT = "-apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, 'Helvetica Neue', Arial, sans-serif";
const SERIF = "'Iowan Old Style', 'Palatino Linotype', Palatino, Georgia, serif";

function html({ title, eyebrow, url }, icon, zellige) {
  const size = title.length > 70 ? 50 : title.length > 46 ? 58 : 66;
  return `<!doctype html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:1200px;height:630px;overflow:hidden}
body{font-family:${FONT};color:#fff;background:radial-gradient(90% 120% at 100% 0%,#0b6a39 0%,#02522A 45%,#013a1e 100%);position:relative}
.pat{position:absolute;right:-40px;top:-40px;width:560px;height:720px;opacity:.16;background:#76F982;-webkit-mask:url(${zellige}) 0 0/56px 56px repeat;mask:url(${zellige}) 0 0/56px 56px repeat;-webkit-mask-image:url(${zellige}),linear-gradient(90deg,transparent,#000 60%);mask-composite:intersect}
.arch{position:absolute;right:70px;top:70px;width:330px;height:490px;border:2px solid rgba(118,249,130,.55);border-radius:165px 165px 18px 18px;box-shadow:0 0 0 10px rgba(1,58,30,.6),0 0 0 12px rgba(118,249,130,.25)}
.arch img{position:absolute;left:65px;top:120px;width:200px;height:200px}
.copy{position:absolute;left:72px;top:72px;width:700px;height:486px;display:flex;flex-direction:column}
.brand{display:flex;align-items:center;gap:14px;font-size:26px;font-weight:700}
.brand b{color:#76F982}
.eyebrow{margin-top:54px;font-size:20px;letter-spacing:.14em;text-transform:uppercase;color:#cfe9d6;font-weight:650}
h1{margin:18px 0 0;font-family:${SERIF};font-size:${size}px;line-height:1.07;font-weight:700;letter-spacing:-.015em}
.url{margin-top:auto;font-size:22px;color:#76F982;font-weight:650;display:flex;align-items:center;gap:14px}
.url:before{content:"";width:40px;height:2px;background:#76F982}
</style></head><body><div class="pat"></div>
<div class="arch"><img src="${icon}" alt=""></div>
<div class="copy"><div class="brand"><img src="${icon}" width="46" height="46" alt="">Radex <b>Paie &amp; RH</b></div>
<div class="eyebrow">${esc(eyebrow)}</div><h1>${esc(title)}</h1><div class="url">${esc(url)}</div></div></body></html>`;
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
  const zelligeSvg = readFileSync(path.join(root, "src/static/assets/ornaments/zellige-8.svg"));
  const assetHash = createHash("sha256").update(iconSvg).update(zelligeSvg).update(TEMPLATE_VERSION).digest("hex").slice(0, 8);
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
    const zellige = `data:image/svg+xml;base64,${zelligeSvg.toString("base64")}`;
    const browser = await chromium.launch({ headless: true });
    try {
      const page = await browser.newPage({ viewport: { width: 1200, height: 630 }, deviceScaleFactor: 1 });
      for (const p of todo) {
        await page.setContent(html(p, icon, zellige), { waitUntil: "load" });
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
