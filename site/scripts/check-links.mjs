#!/usr/bin/env node
// Link checker over dist/: every internal href/src/srcset (and #fragment) in
// HTML, and every URL in the XML files (sitemaps, feeds, product feed) and
// TXT files (robots, bots, llms), must resolve to a built file or element id. External URLs are listed, not
// fetched (download URLs only exist once a release is published).

import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const dist = path.join(root, "dist");
if (!existsSync(dist)) {
  console.error("dist/ is missing: run `npm run build` first.");
  process.exit(1);
}

const walk = (dir) => readdirSync(dir).flatMap((f) => {
  const p = path.join(dir, f);
  return statSync(p).isDirectory() ? walk(p) : [p];
});
const htmlFiles = walk(dist).filter((f) => f.endsWith(".html"));
const pageUrl = (file) => {
  const rel = "/" + path.relative(dist, file).split(path.sep).join("/");
  return rel.endsWith("/index.html") ? rel.slice(0, -"index.html".length) : rel;
};
const ids = new Map(htmlFiles.map((f) => [pageUrl(f), new Set([...readFileSync(f, "utf8").matchAll(/\sid="([^"]+)"/g)].map((m) => m[1]))]));

// Resolve like the Worker's assets (html_handling: auto-trailing-slash).
function resolveFile(urlPath) {
  const p = decodeURIComponent(urlPath);
  if (p === "/.well-known/security.txt" || p === "/security.txt" || p === "/api/contact") return "worker";
  const direct = path.join(dist, p);
  if (p.endsWith("/")) return existsSync(path.join(direct, "index.html")) ? p : null;
  if (existsSync(direct) && statSync(direct).isFile()) return p;
  if (existsSync(path.join(direct, "index.html"))) return p + "/";
  if (existsSync(direct + ".html")) return p;
  return null;
}

const errors = [];
const external = new Map();
for (const file of htmlFiles) {
  const from = pageUrl(file);
  const html = readFileSync(file, "utf8");
  const refs = [];
  for (const m of html.matchAll(/\s(?:href|src|action)="([^"]+)"/g)) refs.push(m[1]);
  for (const m of html.matchAll(/\ssrcset="([^"]+)"/g)) for (const part of m[1].split(",")) refs.push(part.trim().split(/\s+/)[0]);
  // Lightbox targets built by site.js: <data-base>-<theme>-<data-max>.{avif,webp,png}.
  for (const m of html.matchAll(/\sdata-base="([^"]+)"[^>]*?\sdata-max="(\d+)" data-themes="([^"]+)"/g))
    for (const theme of m[3].split(",")) for (const ext of ["avif", "webp", "png"]) refs.push(`${m[1]}-${theme}-${m[2]}.${ext}`);
  for (const raw of refs) {
    const ref = raw.replace(/&amp;/g, "&");
    if (/^(mailto:|tel:|data:)/.test(ref)) continue;
    if (/^https?:\/\//.test(ref)) {
      const u = new URL(ref);
      if (u.origin === "https://paie.radex.ma") {
        if (!resolveFile(u.pathname)) errors.push(`${from}: canonical/absolute link to missing ${u.pathname}`);
      } else {
        if (!external.has(ref)) external.set(ref, new Set());
        external.get(ref).add(from);
      }
      continue;
    }
    const url = new URL(ref, "https://paie.radex.ma" + from);
    const target = resolveFile(url.pathname);
    if (!target) {
      errors.push(`${from}: broken link ${ref}`);
      continue;
    }
    if (url.hash && target !== "worker") {
      const page = target.endsWith("/") ? target : target;
      const set = ids.get(page);
      if (set && !set.has(decodeURIComponent(url.hash.slice(1)))) errors.push(`${from}: missing anchor ${ref}`);
    }
  }
}

// XML and TXT files: every https://paie.radex.ma/… URL must resolve.
const otherFiles = walk(dist).filter((f) => /\.(xml|txt)$/.test(f));
for (const file of otherFiles) {
  const from = "/" + path.relative(dist, file).split(path.sep).join("/");
  const text = readFileSync(file, "utf8");
  for (const [, raw] of text.matchAll(/(https?:\/\/[^\s<>"')\]]+)/g)) {
    const u = new URL(raw.replace(/&amp;/g, "&"));
    if (u.origin === "https://paie.radex.ma") {
      if (!resolveFile(u.pathname)) errors.push(`${from}: broken URL ${u.pathname}`);
    } else if (!/sitemaps\.org|google\.com\/schemas|base\.google\.com|w3\.org/.test(u.href)) {
      if (!external.has(u.href)) external.set(u.href, new Set());
      external.get(u.href).add(from);
    }
  }
}

console.log(`Checked ${htmlFiles.length} HTML files and ${otherFiles.length} XML/TXT files.`);
console.log(`External URLs (not fetched): ${external.size}`);
for (const [url, pages] of [...external].sort()) console.log(`  ${url}  <- ${[...pages].slice(0, 3).join(", ")}${pages.size > 3 ? ", …" : ""}`);
if (errors.length) {
  console.error(`\n${errors.length} broken internal link(s):\n` + errors.join("\n"));
  process.exit(1);
}
console.log("All internal links resolve.");
