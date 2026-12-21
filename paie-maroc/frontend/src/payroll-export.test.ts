import { describe, expect, it } from "vitest";
import { exportCompanyFor, exportSavedMessage, exportScope, exportTotalLabel, isCancelledExport, scopeTotals } from "./payroll-export";

const sites = [
  { id: "SITE-01", name: "Siège Casablanca", rib: "", cnssAffiliate: "" },
  { id: "AGADIR", name: "Agadir", rib: "230 780 1234567890123456 49".replace(/\s/g, ""), cnssAffiliate: "7123456" },
];
const employees = [{ id: "E1", siteId: "" }, { id: "E2", siteId: "SITE-01" }, { id: "E3", siteId: "AGADIR" }];
const settings = { name: "Atlas Conseil", affiliateCnss: "6389408", rib: "007780000123456789012345", participant: "007" };

describe("Contrôler et exporter: scope and issuing account", () => {
  it("follows the site selector (blank site = main site)", () => {
    expect(exportScope(employees, sites, "ALL").employees).toHaveLength(3);
    expect(exportScope(employees, sites, "ALL").label).toBe("Tous les sites (2)");
    expect(exportScope(employees, sites, "SITE-01").employees.map((e) => e.id)).toEqual(["E1", "E2"]);
    const agadir = exportScope(employees, sites, "AGADIR");
    expect(agadir.employees.map((e) => e.id)).toEqual(["E3"]);
    expect(agadir.label).toBe("Agadir");
  });

  it("uses the site's own RIB and CNSS affiliation when it has them", () => {
    expect(exportCompanyFor(settings)).toEqual({ name: "Atlas Conseil", affiliateCnss: "6389408", rib: settings.rib, participant: "007" });
    const site = exportCompanyFor(settings, sites[1]);
    expect(site.rib).toBe(sites[1].rib);
    expect(site.affiliateCnss).toBe("7123456");
    expect(site.participant).toBe("230");
    expect(exportCompanyFor(settings, sites[0]).rib).toBe(settings.rib);
  });

  it("accepts a RIB typed with spaces and refuses a missing one", () => {
    expect(exportCompanyFor({ ...settings, rib: "007 780 0001234567890123 45" }).rib).toBe(settings.rib);
    expect(() => exportCompanyFor({ ...settings, rib: "" })).toThrow(/RIB \(24 chiffres\)/);
    // Sage, livre, CNSS and CSV do not need the RIB: never blocked by it.
    expect(exportCompanyFor({ ...settings, name: "", rib: "" }, undefined, false)).toMatchObject({ name: "", rib: "" });
  });

  it("names the total each format controls and reports where the file went", () => {
    expect(exportTotalLabel("simt500")).toBe("net à payer");
    expect(exportTotalLabel("livre")).toBe("brut");
    expect(exportTotalLabel("sage100")).toBe("total débit");
    const message = exportSavedMessage("simt500", "Agadir", { name: "SIMT500_202611.txt", path: "/tmp/SIMT500_202611.txt", recordCount: 12, totalCentimes: 1234500 });
    expect(message).toContain("SIMT500_202611.txt contrôlé et enregistré (Agadir)");
    expect(message).toContain("12 ligne(s)");
    expect(message).toContain("/tmp/SIMT500_202611.txt");
    expect(isCancelledExport(new Error("enregistrement annulé"))).toBe(true);
    expect(isCancelledExport(new Error("RIB invalide"))).toBe(false);
  });
});

describe("Exports bancaires: tiles follow the site", () => {
  it("adds up one site's rows (blank site = main site)", () => {
    const rows = [
      { employee: { id: "E1", siteId: "", grossCentimes: 500000 }, netPay: 400000, employerCost: 600000 },
      { employee: { id: "E2", siteId: "AGADIR", grossCentimes: 300000 }, netPay: 250000, employerCost: 360000 },
      { employee: { id: "E3", siteId: "SITE-01", grossCentimes: 200000 }, netPay: 180000, employerCost: 240000 },
    ];
    expect(scopeTotals(rows, "SITE-01")).toEqual({ count: 2, netCentimes: 580000, grossCentimes: 700000, employerChargesCentimes: 140000 });
    expect(scopeTotals(rows, "AGADIR").count).toBe(1);
  });
});
