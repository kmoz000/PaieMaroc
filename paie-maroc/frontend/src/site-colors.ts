// Per-site frame colours. Mirrors internal/store/site_colors.go (same order:
// the server assigns the first colour no other site uses).
import type { CSSProperties } from "react";

export const SITE_COLORS = [
  { hex: "#02522A", name: "Vert Radex" },
  { hex: "#1E5AA8", name: "Bleu" },
  { hex: "#B54708", name: "Orange" },
  { hex: "#5B3FA6", name: "Violet" },
  { hex: "#0E7490", name: "Cyan" },
  { hex: "#A21C6B", name: "Magenta" },
  { hex: "#4D7C0F", name: "Olive" },
  { hex: "#B42318", name: "Rouge" },
  { hex: "#8A6100", name: "Ocre" },
  { hex: "#0F766E", name: "Sarcelle" },
  { hex: "#7A4E2D", name: "Brun" },
  { hex: "#475467", name: "Ardoise" },
] as const;

const PALETTE = SITE_COLORS.map((color) => color.hex as string);

export function isSiteColor(value: string | undefined | null): boolean {
  return !!value && PALETTE.includes(value.trim().toUpperCase());
}

/** First palette colour not used by `used` (same rule as the server). */
export function defaultSiteColor(used: Array<string | undefined>): string {
  const taken = new Set(used.filter(isSiteColor).map((c) => (c as string).toUpperCase()));
  return PALETTE.find((hex) => !taken.has(hex)) ?? PALETTE[used.length % PALETTE.length];
}

export function siteColorName(hex: string | undefined): string {
  return SITE_COLORS.find((c) => c.hex === hex?.toUpperCase())?.name ?? "Couleur";
}

type SiteLike = { id: string; color?: string };

/** Colour of a site id ("" = SITE-01); falls back to the brand green. */
export function siteColorOf(sites: SiteLike[] | undefined, siteId: string | undefined): string {
  const id = (siteId || "SITE-01").trim().toUpperCase();
  const site = sites?.find((s) => s.id.toUpperCase() === id);
  return site && isSiteColor(site.color) ? (site.color as string).toUpperCase() : PALETTE[0];
}

/** Inline style exposing the colour as --site-color to the CSS (frames, chips, dots). */
export function siteStyle(color: string | undefined): CSSProperties {
  return { ["--site-color" as string]: isSiteColor(color) ? color : PALETTE[0] } as CSSProperties;
}

/** Darken a #rrggbb hex toward black by factor (0..1). */
function darken(hex: string, factor: number): string {
  const n = hex.replace("#", "");
  const channel = (i: number) => {
    const v = Math.round(parseInt(n.slice(i, i + 2), 16) * (1 - factor));
    return Math.max(0, Math.min(255, v)).toString(16).padStart(2, "0");
  };
  return `#${channel(0)}${channel(2)}${channel(4)}`;
}

/** The accent custom properties the app theme keys off (see App.css :root). */
const THEME_VARS = [
  "--primary",
  "--primary-hover",
  "--accent",
  "--brand",
  "--brand-blue",
  "--brand-blue-dark",
  "--chrome",
  "--chrome-line",
  "--sidebar-active",
];

/** Mix a #rrggbb colour into a near-black base: `amount` of the colour (0..1). */
function tintDark(hex: string, amount: number, base = [6, 10, 8]): string {
  const n = hex.replace("#", "");
  const channel = (i: number, b: number) => {
    const v = Math.round(parseInt(n.slice(i * 2, i * 2 + 2), 16) * amount + b * (1 - amount));
    return Math.max(0, Math.min(255, v)).toString(16).padStart(2, "0");
  };
  return `#${channel(0, base[0])}${channel(1, base[1])}${channel(2, base[2])}`;
}

/**
 * Sidebar / title-bar colours for a site colour: the chrome is near-black
 * with 18 % of the site colour (dark enough for the light sidebar text in
 * both themes, never white); the selected menu item is the site colour 20 %
 * darker, so its light label keeps a strong contrast.
 */
export function chromeColors(color: string): { chrome: string; line: string; active: string } {
  const c = color.toUpperCase();
  return { chrome: tintDark(c, 0.18), line: tintDark(c, 0.32), active: darken(c, 0.2) };
}

/**
 * Repaint the whole app accent palette to a site colour, or reset to the brand
 * default (remove the overrides) when color is null/unknown. Setting the vars on
 * documentElement overrides the stylesheet :root in both light and dark themes,
 * so the active site's colour follows the user as they switch sites.
 */
export function applySiteTheme(color: string | null | undefined): void {
  const root = typeof document !== "undefined" ? document.documentElement : null;
  if (!root) return;
  if (!color || !isSiteColor(color)) {
    THEME_VARS.forEach((v) => root.style.removeProperty(v));
    return;
  }
  const c = color.toUpperCase();
  const hover = darken(c, 0.12);
  root.style.setProperty("--primary", c);
  root.style.setProperty("--primary-hover", hover);
  root.style.setProperty("--accent", c);
  root.style.setProperty("--brand", c);
  root.style.setProperty("--brand-blue", c);
  root.style.setProperty("--brand-blue-dark", hover);
  const chrome = chromeColors(c);
  root.style.setProperty("--chrome", chrome.chrome);
  root.style.setProperty("--chrome-line", chrome.line);
  root.style.setProperty("--sidebar-active", chrome.active);
}
