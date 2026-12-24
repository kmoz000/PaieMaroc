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
  const legend = (s.hotspots ?? []).map((p) => `<li><strong>${h(p.title)}</strong> : ${h(p.text)}</li>`).join("");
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
  return `<h2 class="visually-hidden">Visite guidée de l’application</h2>
<div class="riad" data-tabs>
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

// --- the A4 sheet --------------------------------------------------------------
// Page 1 of a real PDF from the app's payslip engine (internal/hrdocs RenderPayslipsPDF,
// two bulletins per A4 sheet, demo data), rasterised to /assets/img/sheet/.
const SHEET_DIR = fileURLToPath(new URL("../static/assets/img/sheet/", import.meta.url));
const SHEET_WIDTHS = [560, 840, 1120];
let sheetV;
const sheetVersion = () => {
  if (!sheetV) {
    const hash = createHash("sha256");
    for (const f of existsSync(SHEET_DIR) ? readdirSync(SHEET_DIR).sort() : []) hash.update(f).update(readFileSync(SHEET_DIR + f));
    sheetV = hash.digest("hex").slice(0, 10);
  }
  return sheetV;
};
export const SHEET_ALT =
  "Feuille A4 imprimée par Radex Paie & RH avec deux bulletins de paie de novembre 2026 (données de démonstration) : salaire de base, prime d’ancienneté, cotisations CNSS et AMO, cumuls et net à payer, séparés par un pointillé de découpe.";

/** <picture> of the A4 sheet. alt = "" for the decorative duplicate. */
export function sheetPicture({ alt = SHEET_ALT, eager = false, sizes = "(min-width: 1100px) 440px, (min-width: 860px) 38vw, min(92vw, 460px)" } = {}) {
  const v = `?v=${sheetVersion()}`;
  const set = (ext) => SHEET_WIDTHS.map((w) => `/assets/img/sheet/payslips-a4-${w}.${ext}${v} ${w}w`).join(", ");
  const load = eager ? 'loading="eager" fetchpriority="high"' : 'loading="lazy"';
  return `<picture class="sheet__pic">
  <source type="image/avif" srcset="${set("avif")}" sizes="${sizes}">
  <source type="image/webp" srcset="${set("webp")}" sizes="${sizes}">
  <img src="/assets/img/sheet/payslips-a4-840.png${v}" width="840" height="1188" alt="${h(alt)}" ${load} decoding="async">
</picture>`;
}

/** The hero sheet: one picture cut in two halves along the printed cut line. */
export function sheet({ caption }) {
  return `<figure class="sheet hero__sheet">
  <div class="sheet__paper">
    <div class="sheet__half sheet__half--top">${sheetPicture({ eager: true })}</div>
    <div class="sheet__cut" aria-hidden="true"><span class="sheet__cutter"></span></div>
    <div class="sheet__half sheet__half--bottom" aria-hidden="true">${sheetPicture({ alt: "", eager: true })}</div>
  </div>
  <figcaption>${caption}</figcaption>
</figure>`;
}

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
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5Z"/>',
  zoom: '<circle cx="11" cy="11" r="6.5"/><path d="m16 16 4.5 4.5M11 8v6M8 11h6"/>',
  close: '<path d="M6 6l12 12M18 6 6 18"/>',
};
export const icon = (name, cls = "icon") =>
  `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${ICONS[name] ?? ""}</svg>`;
