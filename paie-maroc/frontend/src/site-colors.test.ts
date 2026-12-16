import { afterEach, describe, expect, it } from "vitest";
import { applySiteTheme, siteColorOf } from "./site-colors";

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
