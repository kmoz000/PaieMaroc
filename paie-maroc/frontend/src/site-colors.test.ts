import { afterEach, describe, expect, it } from "vitest";
import { SITE_COLORS, applySiteTheme, chromeColors, siteColorOf } from "./site-colors";

const root = document.documentElement;
const vars = ["--primary", "--primary-hover", "--accent", "--brand", "--brand-blue", "--brand-blue-dark"];

afterEach(() => applySiteTheme(null));

describe("applySiteTheme", () => {
  it("paints the accent vars from a site colour", () => {
    applySiteTheme("#1E5AA8");
    expect(root.style.getPropertyValue("--primary")).toBe("#1E5AA8");
    expect(root.style.getPropertyValue("--accent")).toBe("#1E5AA8");
    // hover is a darker shade, not identical to the base
    const hover = root.style.getPropertyValue("--primary-hover");
    expect(hover).not.toBe("");
    expect(hover).not.toBe("#1E5AA8");
  });

  it("clears the overrides on reset (ALL view / no colour)", () => {
    applySiteTheme("#B54708");
    applySiteTheme(null);
    for (const v of vars) expect(root.style.getPropertyValue(v)).toBe("");
  });

  it("ignores a non-palette colour (keeps default)", () => {
    applySiteTheme("#123456");
    expect(root.style.getPropertyValue("--primary")).toBe("");
  });

  it("maps a site id to its colour", () => {
    const sites = [{ id: "SITE-02", color: "#1E5AA8" }];
    expect(siteColorOf(sites, "SITE-02")).toBe("#1E5AA8");
  });
});


function luminance(hex: string): number {
  const n = hex.replace("#", "");
  const [r, g, b] = [0, 2, 4].map((i) => {
    const c = parseInt(n.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
const contrast = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

describe("sidebar colours per site", () => {
  it.each(SITE_COLORS.map((c) => c.hex))("%s keeps the sidebar dark and its text readable", (hex) => {
    const { chrome, active } = chromeColors(hex);
    // Sidebar body text (#c9d8cf) and muted text (#93a89b) on the tinted chrome.
    expect(contrast("#c9d8cf", chrome)).toBeGreaterThanOrEqual(7);
    expect(contrast("#93a89b", chrome)).toBeGreaterThanOrEqual(4.5);
    // Selected item: white label on the darkened site colour.
    expect(contrast("#ffffff", active)).toBeGreaterThanOrEqual(4.5);
    // Never light: the chrome stays near-black.
    expect(luminance(chrome)).toBeLessThan(0.03);
  });
});
