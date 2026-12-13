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
