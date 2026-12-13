#!/usr/bin/env node
// Builds the static site into dist/: copies src/static, fingerprints CSS/JS
// (with generated hotspot positions), renders the pages (JS templates,
// Markdown legal pages and articles), per-page OpenGraph images, sitemaps,
// feeds, product feed, robots.txt / bots.txt / llms.txt and site.webmanifest.

import { createHash } from "node:crypto";
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, renameSync, rmSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { marked } from "marked";
import { LEGAL, SITE, isSet } from "../config/site.mjs";
import { LATEST_VERSION } from "../src/content/fr/changelog.mjs";
import download from "../src/content/fr/pages/download.mjs";
import features from "../src/content/fr/pages/features.mjs";
import home from "../src/content/fr/pages/home.mjs";
import { articlePage, articlesIndex, loadArticles } from "../src/content/fr/pages/articles.mjs";
import sage from "../src/content/fr/pages/sage.mjs";
import { ensureOgImages, ogSlug } from "./lib/og.mjs";
import { botsTxt, feeds, llmsFullTxt, llmsTxt, productFeed, robotsTxt, sitemaps } from "./lib/seo-files.mjs";
import { changelog, contact, contactResult, faq, notFound, security } from "../src/content/fr/pages/misc.mjs";
import support from "../src/content/fr/pages/support.mjs";
import strings from "../src/content/fr/strings.mjs";
import { breadcrumb, h, hotspotCss } from "../src/templates/helpers.mjs";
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

// 2. Fingerprint CSS/JS (immutable caching). Hotspot positions from
// config/screens.mjs are appended to the stylesheet (CSP: no inline styles).
writeFileSync(path.join(dist, "assets/site.css"), readFileSync(path.join(dist, "assets/site.css"), "utf8") + "\n/* Generated: hotspot positions (config/screens.mjs) */\n" + hotspotCss() + "\n");
const assets = {};
for (const [key, rel] of Object.entries({ css: "assets/site.css", theme: "assets/theme.js", site: "assets/site.js", contact: "assets/contact.js" })) {
  const file = path.join(dist, rel);
  const hash = createHash("sha256").update(readFileSync(file)).digest("hex").slice(0, 10);
  const hashed = rel.replace(/\.(css|js)$/, `.${hash}.$1`);
  renameSync(file, path.join(dist, hashed));
  assets[key] = "/" + hashed;
}

// 3. Markdown legal pages.
// Legal Markdown templating:
//   {{key}}                    value of LEGAL[key]; the build fails if it is unset
//   {{key|fallback}}           value, or the fallback text when unset
//   {{#if key}}…{{else}}…{{/if}}  keep the first part only when LEGAL[key] is set
// Unset fields are null, so clauses that depend on them simply disappear.
function legalField(key) {
  if (!(key in LEGAL)) throw new Error(`Unknown legal field {{${key}}}`);
  return LEGAL[key];
}
function conditionals(text) {
  const re = /\{\{#if (\w+)\}\}((?:(?!\{\{#if )[\s\S])*?)(?:\{\{else\}\}((?:(?!\{\{#if )[\s\S])*?))?\{\{\/if\}\}/g;
  let prev;
  do {
    prev = text;
    text = text.replace(re, (match, key, yes, no = "", offset, all) => {
      const out = isSet(legalField(key)) ? yes : no;
      const wholeLine = (offset === 0 || all[offset - 1] === "\n") && all[offset + match.length] === "\n";
      return out === "" && wholeLine ? "\u0000" : out;
    });
    // A whole-line block that rendered empty leaves no blank line behind.
    text = text.replace(/^\u0000\n/gm, "");
  } while (text !== prev);
  if (/\{\{[#/]|\{\{else\}\}/.test(text)) throw new Error("Unbalanced {{#if}} block");
  return text;
}
function placeholders(text, file) {
  return conditionals(text).replace(/\{\{(\w+)(?:\|([^}]*))?\}\}/g, (_, key, fallback) => {
    const value = legalField(key);
    if (isSet(value)) return h(value);
    if (fallback !== undefined) return h(fallback);
    throw new Error(`${file}: {{${key}}} is unset — wrap it in {{#if ${key}}}…{{/if}} or give a fallback`);
  });
}

function markdownPage(file) {
  const raw = readFileSync(file, "utf8");
  const m = raw.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/);
  if (!m) throw new Error(`Missing front matter: ${file}`);
  const meta = Object.fromEntries(m[1].split("\n").map((l) => [l.slice(0, l.indexOf(":")).trim(), l.slice(l.indexOf(":") + 1).trim()]));
  const md = placeholders(m[2], path.basename(file)).replace(/^(#{2,6}) (.+?) \{#([\w-]+)\}$/gm, (_, hashes, text, id) => {
    const n = hashes.length;
    return `<h${n} id="${id}">${marked.parseInline(text)}</h${n}>`;
  });
  let html = marked.parse(md, { gfm: true });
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
const articles = loadArticles(path.join(src, "content/fr/articles"), marked);
for (const a of articles) a.ogSlug = ogSlug(a.path);
const ctx = { strings, assets, locale: "fr", year: new Date().getFullYear(), latestVersion: LATEST_VERSION, articles };
const legalDir = path.join(src, "content/fr/legal");
const pages = [
  home(ctx),
  features(ctx),
  sage(ctx),
  articlesIndex(articles),
  ...articles.map((a) => articlePage(a, articles)),
  download(ctx),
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

// Per-page OpenGraph image and an automatic BreadcrumbList where a page has none.
const EYEBROWS = { "/": "Logiciel de paie gratuit · Maroc", "/articles/": "Articles paie & RH" };
for (const page of pages) {
  page.og = `/assets/og/${ogSlug(page.path)}.jpg`;
  page.ogEyebrow ??= EYEBROWS[page.path] ?? (page.path.startsWith("/articles/") ? "Article" : "Radex Paie & RH");
  page.jsonLd ??= [];
  if (page.path !== "/" && !page.noindex && !page.jsonLd.some((o) => o["@type"] === "BreadcrumbList")) {
    page.jsonLd.push(breadcrumb([[page.path, page.title]]).ld);
  }
}
await ensureOgImages(
  pages.map((p) => ({ slug: ogSlug(p.path), title: p.ogTitle ?? p.title, eyebrow: p.ogEyebrow, url: "paie.radex.ma" + (p.path === "/" || p.file ? "" : p.path) })),
  { root, dist },
);

const problems = [];
const seen = { title: new Map(), description: new Map(), canonical: new Map() };
for (const page of pages) {
  if (!page.noindex) {
    for (const [k, v] of [["title", page.title], ["description", page.description], ["canonical", page.path]]) {
      if (seen[k].has(v)) problems.push(`${page.path}: duplicate ${k} (also ${seen[k].get(v)})`);
      seen[k].set(v, page.path);
    }
  }
  const html = layout(page, ctx);
  // No placeholder text may ever be published.
  if (/\[À COMPLÉTER|class="placeholder"|\{\{/.test(html)) problems.push(`${page.path}: placeholder text`);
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

// 5. SEO and machine-readable files.
const today = new Date().toISOString().slice(0, 10);
const articleMarkdown = (a) =>
  readFileSync(path.join(src, "content/fr/articles", `${a.slug}.md`), "utf8").replace(/^---[\s\S]*?---\n/, "").replace(/ \{#[\w-]+\}$/gm, "").trim();
const files = {
  ...sitemaps({ pages, articles, today }),
  ...feeds(articles),
  "products.xml": productFeed(LATEST_VERSION),
  "robots.txt": robotsTxt(),
  "bots.txt": botsTxt(),
  "llms.txt": llmsTxt({ pages, articles, version: LATEST_VERSION }),
  "llms-full.txt": llmsFullTxt({ pages, articles, version: LATEST_VERSION, articleMarkdown }),
};
for (const [name, content] of Object.entries(files)) {
  if (/\[À COMPLÉTER|\{\{/.test(content)) problems.push(`${name}: placeholder text`);
  mkdirSync(path.dirname(path.join(dist, name)), { recursive: true });
  writeFileSync(path.join(dist, name), content);
}
if (problems.length) {
  console.error(problems.join("\n"));
  process.exit(1);
}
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
