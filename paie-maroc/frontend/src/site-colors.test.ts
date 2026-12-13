import { describe, expect, it } from "vitest";
import { SITE_COLORS, defaultSiteColor, isSiteColor, siteColorOf, siteStyle } from "./site-colors";

function luminance(hex: string) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

describe("site colour palette", () => {
  it("has 12 distinct colours, each AA (≥ 4.5:1) with white", () => {
    const hexes = SITE_COLORS.map((c) => c.hex);
    expect(new Set(hexes).size).toBe(12);
    for (const hex of hexes) {
      expect((1.05 / (luminance(hex) + 0.05))).toBeGreaterThanOrEqual(4.5);
    }
    expect(hexes[0]).toBe("#02522A");
  });

  it("assigns the first free colour, like the server", () => {
    expect(defaultSiteColor([])).toBe("#02522A");
    expect(defaultSiteColor(["#02522a", undefined, "#B54708"])).toBe("#1E5AA8");
  });

  it("resolves a site's colour, falling back to the brand green", () => {
    const sites = [{ id: "SITE-01", color: "#02522A" }, { id: "AGADIR", color: "#A21C6B" }, { id: "X", color: "#123456" }];
    expect(siteColorOf(sites, "agadir")).toBe("#A21C6B");
    expect(siteColorOf(sites, "")).toBe("#02522A");
    expect(siteColorOf(sites, "X")).toBe("#02522A");
    expect(isSiteColor("#123456")).toBe(false);
    expect(siteStyle("#A21C6B")).toEqual({ "--site-color": "#A21C6B" });
    expect(siteStyle("url(x)")).toEqual({ "--site-color": "#02522A" });
  });
});
