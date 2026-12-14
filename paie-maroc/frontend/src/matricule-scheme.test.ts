import { describe, expect, it } from "vitest";
import { defaultMatriculeScheme, renderMatricule, validateMatriculeScheme } from "./matricule-scheme";

describe("matricule scheme (mirror of internal/store/matricule.go)", () => {
  it("renders the default scheme like the former numbering", () => {
    expect(renderMatricule(defaultMatriculeScheme, "SITE-01", 2026, 1)).toBe("EMP-0001");
  });

  it("adds site code (override), installation code and year, zero-padded", () => {
    const scheme = {
      ...defaultMatriculeScheme,
      prefix: "M",
      siteSegment: true,
      siteCodes: { "SITE-02": "TNG" },
      installationCode: "HQ",
      yearSegment: true,
      width: 6,
    };
    expect(renderMatricule(scheme, "SITE-01", 2026, 41)).toBe("M-SITE-01-HQ-2026-000041");
    expect(renderMatricule(scheme, "SITE-02", 2026, 41)).toBe("M-TNG-HQ-2026-000041");
    expect(renderMatricule({ ...scheme, separator: "" , siteSegment: false, installationCode: "", yearSegment: false }, "", 2026, 1234567)).toBe("M1234567");
  });

  it("refuses bad fields and matricules longer than 32 characters", () => {
    expect(validateMatriculeScheme({ ...defaultMatriculeScheme, prefix: "-X" }).prefix).toBeTruthy();
    expect(validateMatriculeScheme({ ...defaultMatriculeScheme, width: 0 }).width).toBeTruthy();
    expect(validateMatriculeScheme({ ...defaultMatriculeScheme, start: 0 }).start).toBeTruthy();
    const long = { ...defaultMatriculeScheme, prefix: "ABCDEFGHIJKL", siteSegment: true, yearSegment: true, width: 9 };
    expect(validateMatriculeScheme(long, ["SITE-CASABLANCA"]).preview).toMatch(/32 caractères/);
    expect(validateMatriculeScheme(defaultMatriculeScheme, ["SITE-01"])).toEqual({});
  });
});
