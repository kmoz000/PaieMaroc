#!/usr/bin/env node
// Builds the static site into dist/: copies src/static, fingerprints CSS/JS,
// renders the pages (JS templates + Markdown legal pages), and writes
// sitemap.xml, robots.txt and site.webmanifest. No framework, one dependency (marked).

import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { marked } from "marked";
import { LEGAL, SITE } from "../config/site.mjs";
import { LATEST_VERSION } from "../src/content/fr/changelog.mjs";
import download from "../src/content/fr/pages/download.mjs";
import features from "../src/content/fr/pages/features.mjs";
import home from "../src/content/fr/pages/home.mjs";
import { changelog, contact, contactResult, faq, notFound, security } from "../src/content/fr/pages/misc.mjs";
import pricing from "../src/content/fr/pages/pricing.mjs";
import support from "../src/content/fr/pages/support.mjs";
import strings from "../src/content/fr/strings.mjs";
import { h } from "../src/templates/helpers.mjs";
import { layout } from "../src/templates/layout.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const dist = path.join(root, "dist");
const src = path.join(root, "src");

// 1. Static files.
rmSync(dist, { recursive: true, force: true });
cpSync(path.join(src, "static"), dist, { recursive: true, filter: (p) => !p.endsWith(".DS_Store") });
if (!existsSync(path.join(dist, "assets/img/shots"))) {
  console.warn("warning: no screenshots in src/static/assets/img/shots — run `npm run images` first.");
}

// 2. Fingerprint CSS/JS (immutable caching).
const assets = {};
for (const [key, rel] of Object.entries({ css: "assets/site.css", theme: "assets/theme.js", site: "assets/site.js", contact: "assets/contact.js" })) {
  const file = path.join(dist, rel);
  const hash = createHash("sha256").update(readFileSync(file)).digest("hex").slice(0, 10);
  const hashed = rel.replace(/\.(css|js)$/, `.${hash}.$1`);
  renameSync(file, path.join(dist, hashed));
  assets[key] = "/" + hashed;
}

// 3. Markdown legal pages.
function placeholders(text) {
  return text.replace(/\{\{(\w+)\}\}/g, (_, key) => {
    if (!(key in LEGAL)) throw new Error(`Unknown placeholder {{${key}}}`);
    const value = LEGAL[key];
    return value.startsWith("[À COMPLÉTER") ? `<span class="placeholder">${h(value)}</span>` : h(value);
  });
}

function markdownPage(file) {
  const raw = readFileSync(file, "utf8");
  const m = raw.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/);
  if (!m) throw new Error(`Missing front matter: ${file}`);
  const meta = Object.fromEntries(m[1].split("\n").map((l) => [l.slice(0, l.indexOf(":")).trim(), l.slice(l.indexOf(":") + 1).trim()]));
  const md = m[2].replace(/^(#{2,6}) (.+?) \{#([\w-]+)\}$/gm, (_, hashes, text, id) => {
    const n = hashes.length;
    return `<h${n} id="${id}">${marked.parseInline(text)}</h${n}>`;
  });
  let html = placeholders(marked.parse(md, { gfm: true }));
  html = html.replace(/<table>/g, '<div class="table-scroll"><table>').replace(/<\/table>/g, "</table></div>");
  const toc = [...html.matchAll(/<h2 id="([\w-]+)">(.*?)<\/h2>/g)];
  const tocHtml = toc.length > 3 ? `<nav class="toc" aria-label="Sommaire"><ul>${toc.map(([, id, t]) => `<li><a href="#${id}">${t}</a></li>`).join("")}</ul></nav>` : "";
  const body = `
<header class="page-head"><div class="wrap">
  <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › ${h(meta.title)}</nav>
  <h1>${h(meta.title)}</h1>
</div></header>
<div class="prose"><div class="narrow">${tocHtml}${html}</div></div>`;
  return { path: meta.path, title: meta.title, description: meta.description, body, priority: "0.3" };
}

// Third-party licences: rendered from the app's THIRD_PARTY_NOTICES.md (single
// source of truth, shipped with the app). Not run through placeholders().
function thirdPartyPage() {
  const file = path.resolve(root, "../paie-maroc/THIRD_PARTY_NOTICES.md");
  if (!existsSync(file)) throw new Error(`Missing ${file}: /licences-tiers/ cannot be built.`);
  const md = readFileSync(file, "utf8").replace(/^# .*\n/, "");
  let html = marked.parse(md, { gfm: true });
  html = html.replace(/<table>/g, '<div class="table-scroll"><table>').replace(/<\/table>/g, "</table></div>");
  const title = "Licences des composants tiers";
  const body = `
<header class="page-head"><div class="wrap">
  <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › ${h(title)}</nav>
  <h1>${h(title)}</h1>
</div></header>
<div class="prose"><div class="narrow">
<p>${h(SITE.name)} est un logiciel propriétaire de ${h(SITE.publisher)}, utilisé dans le cadre du <a href="/conditions/#licence">contrat de licence</a>. Il intègre les composants open source ci-dessous, qui restent soumis à leur propre licence ; le contrat de licence de ${h(SITE.publisher)} ne restreint pas les droits que ces licences accordent sur ces composants. La liste ci-dessous (en anglais) est celle fournie avec l’application.</p>
${html}</div></div>`;
  return {
    path: "/licences-tiers/",
    title,
    description: `Composants open source intégrés à ${SITE.name} (PostgreSQL, Wails, React, TipTap, pdf.js…) et leurs licences.`,
    body,
    priority: "0.2",
  };
}

// 4. Pages.
const ctx = { strings, assets, locale: "fr", year: new Date().getFullYear(), latestVersion: LATEST_VERSION };
const legalDir = path.join(src, "content/fr/legal");
const pages = [
  home(ctx),
  features(ctx),
  download(ctx),
  pricing(ctx),
  support(ctx),
  faq(ctx),
  contact(ctx),
  contactResult(true),
  contactResult(false),
  security(ctx),
  changelog(ctx),
  ...readdirSync(legalDir).filter((f) => f.endsWith(".md")).sort().map((f) => markdownPage(path.join(legalDir, f))),
  thirdPartyPage(),
  notFound(ctx),
];

const problems = [];
for (const page of pages) {
  const html = layout(page, ctx);
  // CSP guard: no inline style attributes or inline scripts (JSON-LD excepted).
  if (/\sstyle\s*=/.test(html)) problems.push(`${page.path}: inline style attribute`);
  for (const [tag] of html.matchAll(/<script(?![^>]*\bsrc=)(?![^>]*application\/ld\+json)[^>]*>/g)) problems.push(`${page.path}: inline script ${tag}`);
  const out = page.file ? path.join(dist, page.file) : path.join(dist, page.path, "index.html");
  mkdirSync(path.dirname(out), { recursive: true });
  writeFileSync(out, html);
}
if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}

// 5. SEO files.
const today = new Date().toISOString().slice(0, 10);
const indexed = pages.filter((p) => p.sitemap !== false && !p.noindex);
writeFileSync(
  path.join(dist, "sitemap.xml"),
  `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${indexed.map((p) => `  <url><loc>${SITE.origin}${p.path}</loc><lastmod>${today}</lastmod><priority>${p.priority ?? "0.5"}</priority></url>`).join("\n")}
</urlset>
`,
);
writeFileSync(path.join(dist, "robots.txt"), `User-agent: *\nAllow: /\nDisallow: /api/\n\nSitemap: ${SITE.origin}/sitemap.xml\n`);
writeFileSync(
  path.join(dist, "site.webmanifest"),
  JSON.stringify(
    {
      name: SITE.name,
      short_name: "Radex Paie",
      lang: "fr",
      start_url: "/",
      display: "browser",
      background_color: "#ffffff",
      theme_color: SITE.themeColor,
      icons: [
        { src: "/assets/brand/icon-192.png", sizes: "192x192", type: "image/png" },
        { src: "/assets/brand/icon-512.png", sizes: "512x512", type: "image/png" },
        { src: "/assets/brand/icon.svg", sizes: "any", type: "image/svg+xml" },
      ],
    },
    null,
    2,
  ),
);

const size = (dir) => readdirSync(dir).reduce((n, f) => { const p = path.join(dir, f); const s = statSync(p); return n + (s.isDirectory() ? size(p) : s.size); }, 0);
console.log(`Built ${pages.length} pages into dist/ (${(size(dist) / 1024 / 1024).toFixed(1)} MB). Assets: ${Object.values(assets).join(", ")}`);
