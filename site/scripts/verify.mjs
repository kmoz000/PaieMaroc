#!/usr/bin/env node
// Static checks over dist/: XML well-formedness, JSON-LD validity, unique
// SEO fields, per-page OpenGraph images, hreflang, no placeholder text, no
// former product name outside an allowlist, and
// the home page weight budget (< 500 KB, light theme, everything that loads
// while scrolling, largest image candidates).

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { XMLValidator } from "fast-xml-parser";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const dist = path.join(root, "dist");
const walk = (dir) => readdirSync(dir).flatMap((f) => { const p = path.join(dir, f); return statSync(p).isDirectory() ? walk(p) : [p]; });
const files = walk(dist);
const errors = [];
const rel = (f) => "/" + path.relative(dist, f).split(path.sep).join("/");

// 1. XML
for (const f of files.filter((f) => f.endsWith(".xml"))) {
  const res = XMLValidator.validate(readFileSync(f, "utf8"));
  if (res !== true) errors.push(`${rel(f)}: invalid XML (${res.err.msg} line ${res.err.line})`);
}
for (const req of ["sitemap.xml", "sitemap-pages.xml", "sitemap-articles.xml", "sitemap-images.xml", "products.xml", "articles/feed.xml", "articles/atom.xml", "robots.txt", "bots.txt", "llms.txt", "llms-full.txt"]) {
  if (!existsSync(path.join(dist, req))) errors.push(`missing /${req}`);
}

// 2. HTML pages
const jpegSize = (buf) => {
  for (let i = 2; i < buf.length; ) {
    if (buf[i] !== 0xff) return null;
    const marker = buf[i + 1], len = buf.readUInt16BE(i + 2);
    if (marker >= 0xc0 && marker <= 0xc3) return [buf.readUInt16BE(i + 7), buf.readUInt16BE(i + 5)];
    i += 2 + len;
  }
  return null;
};
const seen = { title: new Map(), description: new Map(), canonical: new Map(), og: new Map() };
const html = files.filter((f) => f.endsWith(".html"));
for (const f of html) {
  const page = rel(f);
  const s = readFileSync(f, "utf8");
  if (/\[À COMPLÉTER|class="placeholder"|\{\{/.test(s)) errors.push(`${page}: placeholder text`);
  if (/\sstyle\s*=/.test(s)) errors.push(`${page}: inline style attribute`);
  for (const [, json] of s.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)) {
    try {
      const o = JSON.parse(json);
      if (o["@context"] !== "https://schema.org" || !o["@type"]) errors.push(`${page}: JSON-LD without @context/@type`);
    } catch (e) {
      errors.push(`${page}: invalid JSON-LD (${e.message})`);
    }
  }
  if (/<meta name="robots" content="noindex">/.test(s)) continue;
  const get = (re) => s.match(re)?.[1];
  const fields = {
    title: get(/<title>([^<]+)<\/title>/),
    description: get(/<meta name="description" content="([^"]+)">/),
    canonical: get(/<link rel="canonical" href="([^"]+)">/),
    og: get(/<meta property="og:image" content="([^"]+)">/),
  };
  for (const [k, v] of Object.entries(fields)) {
    if (!v) { errors.push(`${page}: missing ${k}`); continue; }
    if (seen[k].has(v)) errors.push(`${page}: duplicate ${k} (also ${seen[k].get(v)})`);
    seen[k].set(v, page);
  }
  if (fields.description && (fields.description.length < 70 || fields.description.length > 175)) errors.push(`${page}: description length ${fields.description.length}`);
  if (!s.includes('hreflang="fr-MA"') || !s.includes('hreflang="x-default"')) errors.push(`${page}: hreflang missing`);
  if (!s.includes('name="twitter:card" content="summary_large_image"')) errors.push(`${page}: twitter card missing`);
  if (fields.og) {
    const file = path.join(dist, new URL(fields.og).pathname);
    if (!existsSync(file)) errors.push(`${page}: OG image missing ${fields.og}`);
    else {
      const dim = jpegSize(readFileSync(file));
      if (!dim || dim[0] !== 1200 || dim[1] !== 630) errors.push(`${page}: OG image is not 1200×630 (${dim})`);
    }
  }
  if (page !== "/index.html" && !s.includes('"@type":"BreadcrumbList"')) errors.push(`${page}: BreadcrumbList missing`);
}
const homeHtml = readFileSync(path.join(dist, "index.html"), "utf8");
if (!/"@type":"SoftwareApplication"[\s\S]*"price":"0","priceCurrency":"MAD"/.test(homeHtml)) errors.push("/: SoftwareApplication offer (0 MAD) missing");
if (!homeHtml.includes('"@type":"Organization"')) errors.push("/: Organization missing");
if (!readFileSync(path.join(dist, "faq/index.html"), "utf8").includes('"@type":"FAQPage"')) errors.push("/faq/: FAQPage missing");
for (const f of html.filter((f) => rel(f).startsWith("/articles/") && rel(f) !== "/articles/index.html")) {
  if (!readFileSync(f, "utf8").includes('"@type":"Article"')) errors.push(`${rel(f)}: Article JSON-LD missing`);
}

// 3. Home page budget (light theme; hidden tab panels and dark variants excluded).
const size = (p) => statSync(path.join(dist, p.split("?")[0])).size;
let budget = Buffer.byteLength(homeHtml);
const refs = new Set();
for (const [, href] of homeHtml.matchAll(/<(?:link rel="stylesheet"|script) (?:href|src)="(\/assets\/[^"]+)"/g)) refs.add(href);
const css = readFileSync(path.join(dist, homeHtml.match(/href="(\/assets\/site\.[0-9a-f]+\.css)"/)[1]), "utf8");
// Fonts (the latin-ext file only loads for characters French pages do not use).
for (const [, u] of css.matchAll(/url\((fonts\/[^)]+\.woff2)\)/g)) if (!u.includes("-ext")) refs.add("/assets/" + u);
// Hero A4 sheet (same file for both halves): largest AVIF candidate.
for (const [, set] of homeHtml.matchAll(/<picture class="sheet__pic">\s*<source type="image\/avif" srcset="([^"]+)"/g)) refs.add(set.split(",").map((x) => x.trim().split(" ")[0]).pop());
refs.add("/assets/brand/icon.svg");
refs.add("/favicon.ico");
const visible = homeHtml.replace(/<div role="tabpanel" class="riad__panel"[\s\S]*?(?=<div role="tabpanel"|<\/div>\n<\/div>)/g, "");
for (const [, pic] of visible.matchAll(/<picture class="shot(?: shot--light)?">([\s\S]*?)<\/picture>/g)) {
  const set = pic.match(/type="image\/avif" srcset="([^"]+)"/)[1].split(",").map((x) => x.trim().split(" ")[0]);
  refs.add(set[set.length - 1]);
}
for (const r of refs) budget += size(r);
const kb = Math.round(budget / 1024);
console.log(`Home page budget (worst case, light): ${kb} KB over ${refs.size + 1} files.`);
if (kb >= 500) errors.push(`home page weighs ${kb} KB (budget 500 KB)`);

// Former product name: gone from every page except the rename entry of the
// changelog and the functional uninstall identifiers of the download page
// (old MSIX identity and old Debian package), mirrored in llms-full.txt.
const FORMER_NAME = /paie[ _.-]?maroc(?!ain)/gi;
const FORMER_NAME_ALLOWED = { "/changelog/index.html": 1, "/telecharger/index.html": 2, "/llms-full.txt": 2 };
for (const f of files.filter((f) => /\.(html|xml|txt|json|webmanifest|js|css|md)$/.test(f))) {
  const count = (readFileSync(f, "utf8").match(FORMER_NAME) ?? []).length;
  const allowed = FORMER_NAME_ALLOWED[rel(f)] ?? 0;
  if (count > allowed) errors.push(`${rel(f)}: former product name « PaieMaroc » appears ${count} time(s) (allowed ${allowed})`);
}

if (errors.length) {
  console.error(`${errors.length} problem(s):\n` + errors.join("\n"));
  process.exit(1);
}
console.log(`Verified ${html.length} HTML pages and ${files.filter((f) => f.endsWith(".xml")).length} XML files.`);
