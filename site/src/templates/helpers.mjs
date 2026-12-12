// Small HTML helpers shared by the templates.

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
/** Escape text for HTML content and attribute values. */
export const h = (value) => String(value ?? "").replace(/[&<>"']/g, (c) => ESC[c]);

/** Join template fragments, dropping false/null/undefined. */
export const join = (parts) => parts.filter((p) => p !== false && p != null).join("\n");

import { shotThemes, shotWidths } from "../../config/shots.mjs";
// Files are produced by scripts/images.mjs under
// /assets/img/shots/<id>-<theme>-<width>.<ext> (manifest: config/shots.mjs).

/**
 * Responsive screenshot with AVIF/WebP sources and PNG fallback, in light and
 * dark variants (CSS shows the one matching the current theme; the hidden
 * one is lazy and is not downloaded).
 */
export function shot(shots, id, { eager = false, sizes = "(min-width: 1100px) 640px, 92vw", caption = true } = {}) {
  const s = shots[id];
  if (!s) throw new Error(`Unknown screenshot: ${id}`);
  const variant = (theme) => {
    const base = `/assets/img/shots/${id}-${theme}`;
    const set = (ext) => shotWidths(s).map((w) => `${base}-${w}.${ext} ${w}w`).join(", ");
    const load = eager && theme === "light" ? 'loading="eager" fetchpriority="high"' : 'loading="lazy"';
    return `<picture class="shot shot--${theme}">
  <source type="image/avif" srcset="${set("avif")}" sizes="${sizes}">
  <source type="image/webp" srcset="${set("webp")}" sizes="${sizes}">
  <img src="${base}-1366.png" width="1366" height="768" alt="${h(s.alt)}" ${load} decoding="async">
</picture>`;
  };
  return `<figure class="frame">
  <div class="frame__bar" aria-hidden="true"><span></span><span></span><span></span></div>
  ${shotThemes(s).length === 1 ? variant("light").replace("shot shot--light", "shot") : variant("light") + variant("dark")}
  ${caption ? `<figcaption>${h(s.caption)}</figcaption>` : ""}
</figure>`;
}

/** Inline SVG icons (stroke, currentColor). */
const ICONS = {
  calc: '<rect x="4" y="3" width="16" height="18" rx="2"/><path d="M8 7h8M8 11h2M12 11h2M16 11h0M8 15h2M12 15h2M8 19h0"/>',
  shield: '<path d="M12 3 4 6v6c0 4.5 3.4 8.3 8 9 4.6-.7 8-4.5 8-9V6l-8-3Z"/><path d="m9 12 2 2 4-4"/>',
  bank: '<path d="M3 10h18L12 4 3 10Z"/><path d="M5 10v8M9 10v8M15 10v8M19 10v8M3 20h18"/>',
  doc: '<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8l-5-5Z"/><path d="M14 3v5h5M9 13h6M9 17h6"/>',
  clock: '<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>',
  sync: '<path d="M20 12a8 8 0 0 1-14 5.3M4 12A8 8 0 0 1 18 6.7"/><path d="M18 3v4h-4M6 21v-4h4"/>',
  db: '<ellipse cx="12" cy="6" rx="8" ry="3"/><path d="M4 6v6c0 1.7 3.6 3 8 3s8-1.3 8-3V6M4 12v6c0 1.7 3.6 3 8 3s8-1.3 8-3v-6"/>',
  lock: '<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>',
  update: '<path d="M12 3v12M7 10l5 5 5-5"/><path d="M4 21h16"/>',
  users: '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c.8-3.4 3.4-5 6.5-5s5.7 1.6 6.5 5"/><path d="M16 4.5a3.5 3.5 0 0 1 0 7M18 15c2 .6 3.2 2.2 3.5 5"/>',
  device: '<rect x="6" y="2" width="12" height="20" rx="2"/><circle cx="12" cy="10" r="3"/><path d="M10 17h4"/>',
  chart: '<path d="M4 20V4M4 20h16"/><path d="M8 16v-5M12 16V8M16 16v-3"/>',
  check: '<path d="m5 12 5 5 9-10"/>',
  windows: '<path d="M3 5.5 10.5 4.5v7H3zM12 4.3 21 3v8.5h-9zM3 12.5h7.5v7L3 18.5zM12 12.5h9V21l-9-1.3z"/>',
  apple: '<path d="M16.5 12.6c0-2.4 2-3.5 2-3.6-1.1-1.6-2.8-1.8-3.4-1.8-1.4-.1-2.8.9-3.5.9s-1.8-.9-3-.8c-1.5 0-3 .9-3.8 2.3-1.6 2.8-.4 7 1.2 9.3.8 1.1 1.7 2.4 2.9 2.3 1.2 0 1.6-.7 3-.7s1.8.7 3 .7c1.3 0 2.1-1.1 2.8-2.3.9-1.3 1.3-2.6 1.3-2.6s-2.5-1-2.5-3.7ZM14.2 5.6c.6-.8 1.1-1.9 1-3-.9 0-2.1.6-2.7 1.4-.6.7-1.1 1.8-1 2.8 1 .1 2.1-.5 2.7-1.2Z"/>',
  linux: '<path d="M12 3c-2 0-3 1.8-3 4 0 1.5-.6 2.6-1.6 3.8C6.2 12.3 5 14.4 5 16.5 5 19 7 21 12 21s7-2 7-4.5c0-2.1-1.2-4.2-2.4-5.7C15.6 9.6 15 8.5 15 7c0-2.2-1-4-3-4Z"/><circle cx="10.5" cy="7.5" r=".6"/><circle cx="13.5" cy="7.5" r=".6"/>',
  mail: '<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3 7 9 6 9-6"/>',
  sun: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4"/>',
  moon: '<path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5Z"/>',
  key: '<circle cx="8" cy="15" r="4"/><path d="m11 12 9-9M17 6l3 3"/>',
  wifi: '<path d="M2 8.5a15 15 0 0 1 20 0M5 12a10 10 0 0 1 14 0M8.5 15.5a5 5 0 0 1 7 0"/><circle cx="12" cy="19" r="1"/>',
};
export const icon = (name, cls = "icon") =>
  `<svg class="${cls}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">${ICONS[name] ?? ""}</svg>`;
