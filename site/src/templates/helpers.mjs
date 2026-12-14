// HTML helpers shared by the templates. Everything returns trusted HTML
// strings; user-facing text from config is escaped with h().

import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { SITE } from "../../config/site.mjs";
import { SCREENS, TABS, largestWidth, screenThemes, screenWidths } from "../../config/screens.mjs";

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
/** Escape text for HTML content and attribute values. */
export const h = (value) => String(value ?? "").replace(/[&<>"']/g, (c) => ESC[c]);

/** Join template fragments, dropping false/null/undefined. */
export const join = (parts) => parts.filter((p) => p !== false && p != null).join("\n");

// --- screenshots ------------------------------------------------------------
// Files are produced by scripts/images.mjs under
// /assets/img/shots/<id>-<theme>-<width>.<ext> (manifest: config/screens.mjs).

export const screenBase = (id, theme) => `/assets/img/shots/${id}-${theme}`;

// Cache-busting token per screen: hash of its files. /assets/ is cached for a
// week under stable names, so new captures get new URLs (?v=…) and visitors
// never keep an old design in their browser or the edge cache.
const SHOTS_DIR = fileURLToPath(new URL("../static/assets/img/shots/", import.meta.url));
const shotFiles = existsSync(SHOTS_DIR) ? readdirSync(SHOTS_DIR).sort() : [];
const versions = new Map();
export function screenVersion(id) {
  if (!versions.has(id)) {
    const hash = createHash("sha256");
    for (const f of shotFiles) if (f.startsWith(`${id}-`)) hash.update(f).update(readFileSync(SHOTS_DIR + f));
    versions.set(id, hash.digest("hex").slice(0, 10));
  }
  return versions.get(id);
}

/** <picture> for one theme of a screen (AVIF/WebP sources, PNG fallback). */
export function picture(id, theme, { eager = false, sizes = "(min-width: 1100px) 760px, 94vw", cls = "" } = {}) {
  const s = SCREENS[id];
  if (!s) throw new Error(`Unknown screen: ${id}`);
  const base = screenBase(id, theme);
  const v = `?v=${screenVersion(id)}`;
  const set = (ext) => screenWidths(s).map((w) => `${base}-${w}.${ext}${v} ${w}w`).join(", ");
  const load = eager ? 'loading="eager" fetchpriority="high"' : 'loading="lazy"';
  return `<picture class="${cls}">
  <source type="image/avif" srcset="${set("avif")}" sizes="${sizes}">
  <source type="image/webp" srcset="${set("webp")}" sizes="${sizes}">
  <img src="${base}-1366.png${v}" width="1366" height="768" alt="${h(s.alt)}" ${load} decoding="async">
</picture>`;
}

/** Light and dark variants; CSS shows the one matching the theme (the hidden one is lazy). */
export function themedPicture(id, opts = {}) {
  const themes = screenThemes(SCREENS[id]);
  if (themes.length === 1) return picture(id, "light", { ...opts, cls: "shot" });
  return picture(id, "light", { ...opts, cls: "shot shot--light" }) + picture(id, "dark", { ...opts, eager: false, cls: "shot shot--dark" });
}

/** Hotspot positions as CSS (written into the stylesheet at build time: no inline styles). */
export function hotspotCss() {
  return Object.entries(SCREENS)
    .flatMap(([id, s]) =>
      (s.hotspots ?? []).map((p, i) => {
        if (!(p.x >= 0 && p.x <= 100 && p.y >= 0 && p.y <= 100)) throw new Error(`Hotspot ${id}#${i + 1} out of range`);
        const side = p.x > 62 ? " --tip-x: calc(-100% + 15px);" : p.x < 30 ? " --tip-x: -15px;" : "";
        const rule = `.hs-${id}-${i + 1} { left: ${p.x}%; top: ${p.y}%;${side} }`;
        // Markers near the top edge open their tooltip below.
        return p.y < 35 ? `${rule}\n.hs-${id}-${i + 1} .hotspot__tip { bottom: auto; top: calc(100% + 12px); }` : rule;
      }),
    )
    .join("\n");
}

/** Annotated, zoomable screen. prefix keeps ids unique when a screen appears twice. */
export function screenFigure(id, { prefix = "", eager = false, sizes } = {}) {
  const s = SCREENS[id];
  const key = `${prefix}${id}`;
  const spots = (s.hotspots ?? [])
    .map(
      (p, i) => `<li class="hotspot hs-${id}-${i + 1}">
        <button type="button" class="hotspot__btn" aria-expanded="false" aria-describedby="tip-${key}-${i + 1}"><span aria-hidden="true">${i + 1}</span><span class="visually-hidden">Repère ${i + 1} : ${h(p.title)}</span></button>
        <span role="tooltip" id="tip-${key}-${i + 1}" class="hotspot__tip"><strong>${h(p.title)}</strong> ${h(p.text)}</span>
      </li>`,
    )
    .join("");
  const legend = (s.hotspots ?? []).map((p) => `<li><strong>${h(p.title)}</strong> — ${h(p.text)}</li>`).join("");
  return `<figure class="screen" data-screen="${id}" data-base="/assets/img/shots/${id}" data-v="${screenVersion(id)}" data-max="${largestWidth(s)}" data-themes="${screenThemes(s).join(",")}">
  <div class="screen__frame">
    <div class="screen__stage">
      ${themedPicture(id, { eager, sizes })}
      ${spots ? `<ol class="screen__spots" aria-label="Repères sur la capture">${spots}</ol>` : ""}
      <button type="button" class="screen__zoom" data-zoom aria-haspopup="dialog">${icon("zoom")}<span class="visually-hidden">Agrandir la capture : ${h(s.caption)}</span></button>
    </div>
  </div>
  <figcaption>${h(s.caption)}</figcaption>
  ${legend ? `<ol class="screen__legend">${legend}</ol>` : ""}
</figure>`;
}

/** Riad: tabs as "doors" around the central courtyard (the annotated screens). */
export function riad({ prefix = "r-", firstEager = false } = {}) {
  const doors = TABS.map(
    (t, i) => `<button type="button" role="tab" class="riad__door" id="${prefix}tab-${t.id}" aria-controls="${prefix}panel-${t.id}" aria-selected="${i === 0}" tabindex="${i === 0 ? 0 : -1}"><span class="riad__num" aria-hidden="true">${String(i + 1).padStart(2, "0")}</span><span class="riad__label">${h(t.label)}</span></button>`,
  ).join("\n    ");
  const panels = TABS.map(
    (t, i) => `<div role="tabpanel" class="riad__panel${i === 0 ? " is-active" : ""}" id="${prefix}panel-${t.id}" aria-labelledby="${prefix}tab-${t.id}" tabindex="0">
    <div class="riad__head"><h3>${h(t.title)}</h3><p>${h(t.intro)}</p></div>
    ${t.screens.map((sid, j) => screenFigure(sid, { prefix, eager: firstEager && i === 0 && j === 0 })).join("\n")}
  </div>`,
  ).join("\n  ");
  return `<div class="riad" data-tabs>
  <div class="riad__doors" role="tablist" aria-label="Explorer les fonctionnalités" aria-orientation="vertical">
    ${doors}
  </div>
  <div class="riad__court">
  ${panels}
  </div>
</div>`;
}

/** Lightbox dialog shared by all zoomable screens (filled by site.js). */
export const lightbox = () => `<dialog class="lightbox" id="lightbox" aria-label="Capture agrandie">
  <form method="dialog" class="lightbox__bar"><p class="lightbox__title" id="lightbox-title"></p><button class="lightbox__close" value="close">${icon("close")}<span class="visually-hidden">Fermer</span></button></form>
  <picture class="lightbox__pic"><source type="image/avif"><source type="image/webp"><img alt="" width="1920" height="1080"></picture>
</dialog>`;

/** Khatam (8-point star) seal. */
export const seal = (k, v, s) =>
  `<div class="seal"><span class="seal__k">${k}</span><span class="seal__v">${v}</span>${s ? `<span class="seal__s">${s}</span>` : ""}</div>`;

/** Zellige mosaic: each tile is a disclosure (button) revealing its text on hover, focus or tap. */
export function mosaic(tiles, { id = "m" } = {}) {
  return `<ul class="mosaic" role="list">
${tiles
  .map(
    ([title, text], i) => `  <li class="mosaic__tile mosaic__tile--${((i + Math.floor(i / 4) * 2) % 4) + 1}">
    <button type="button" class="tile" aria-expanded="false" aria-controls="${id}-${i}"><span class="tile__title">${title}</span><span class="tile__hint" aria-hidden="true">+</span></button>
    <div class="tile__body" id="${id}-${i}"><p>${text}</p></div>
  </li>`,
  )
  .join("\n")}
</ul>`;
}

/** Souk path: horizontal, scroll-snapped timeline of steps. */
export function soukPath(steps, label) {
  return `<ol class="souk" tabindex="0" aria-label="${h(label)}">
${steps
  .map(
    ([title, text, href], i) => `  <li class="souk__stall"><span class="souk__step" aria-hidden="true">${i + 1}</span><h3>${title}</h3><p>${text}</p>${href ? `<a href="${href}">En savoir plus<span class="visually-hidden"> : ${title}</span></a>` : ""}</li>`,
  )
  .join("\n")}
</ol>`;
}

/** Decorative girih band divider. */
export const band = (cls = "") => `<div class="band ${cls}" aria-hidden="true"></div>`;

/** Visible breadcrumb + matching BreadcrumbList JSON-LD. items: [[href, label], …] (last = current). */
export function breadcrumb(items) {
  const all = [["/", "Accueil"], ...items];
  const html = `<nav class="breadcrumb" aria-label="Fil d’Ariane">${all
    .map(([href, label], i) => (i === all.length - 1 ? `<span aria-current="page">${h(label)}</span>` : `<a href="${href}">${h(label)}</a>`))
    .join(" › ")}</nav>`;
  const ld = {
    "@context": "https://schema.org",
    "@type": "BreadcrumbList",
    itemListElement: all.map(([href, label], i) => ({ "@type": "ListItem", position: i + 1, name: label, item: SITE.origin + href })),
  };
  return { html, ld };
}

/** Inline SVG icons (stroke, currentColor) — used for functional UI only. */
const ICONS = {
  update: '<path d="M12 3v12M7 10l5 5 5-5"/><path d="M4 21h16"/>',
  windows: '<path d="M3 5.5 10.5 4.5v7H3zM12 4.3 21 3v8.5h-9zM3 12.5h7.5v7L3 18.5zM12 12.5h9V21l-9-1.3z"/>',
  apple: '<path d="M16.5 12.6c0-2.4 2-3.5 2-3.6-1.1-1.6-2.8-1.8-3.4-1.8-1.4-.1-2.8.9-3.5.9s-1.8-.9-3-.8c-1.5 0-3 .9-3.8 2.3-1.6 2.8-.4 7 1.2 9.3.8 1.1 1.7 2.4 2.9 2.3 1.2 0 1.6-.7 3-.7s1.8.7 3 .7c1.3 0 2.1-1.1 2.8-2.3.9-1.3 1.3-2.6 1.3-2.6s-2.5-1-2.5-3.7ZM14.2 5.6c.6-.8 1.1-1.9 1-3-.9 0-2.1.6-2.7 1.4-.6.7-1.1 1.8-1 2.8 1 .1 2.1-.5 2.7-1.2Z"/>',
  linux: '<path d="M12 3c-2 0-3 1.8-3 4 0 1.5-.6 2.6-1.6 3.8C6.2 12.3 5 14.4 5 16.5 5 19 7 21 12 21s7-2 7-4.5c0-2.1-1.2-4.2-2.4-5.7C15.6 9.6 15 8.5 15 7c0-2.2-1-4-3-4Z"/><circle cx="10.5" cy="7.5" r=".6"/><circle cx="13.5" cy="7.5" r=".6"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5Z"/>',
  zoom: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5M11 8v6M8 11h6"/>',
  close: '<path d="M6 6l12 12M18 6 6 18"/>',
  arrow: '<path d="M5 12h14M13 6l6 6-6 6"/>',
};
export const icon = (name, cls = "icon") =>
  `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${ICONS[name] ?? ""}</svg>`;
