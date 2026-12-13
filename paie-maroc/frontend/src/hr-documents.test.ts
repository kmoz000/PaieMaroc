import { describe, expect, it } from "vitest";
import { blankSTC, filterEmployees, toHRDocumentInput, toSTCInput, validateHRForm } from "./hr-documents";
import type { HRForm } from "./hr-documents";
import { blankCompany, validateCompanySettings } from "./company-settings";
import { formatMAD, parseDirhamsToCentimes } from "./format";

const form: HRForm = {
  kind: "attestation_travail",
  employeeId: "EMP-0001",
  issueDate: "2026-12-11",
  exitDate: "",
  signatoryName: "Samira Alaoui",
  signatoryTitle: "DRH",
  stc: blankSTC,
};

describe("HR document form", () => {
  it("accepts a complete attestation and omits STC", () => {
    expect(validateHRForm(form)).toEqual({});
    expect(toHRDocumentInput(form).stc).toBeUndefined();
  });

  it("requires an exit date for certificat and solde de tout compte", () => {
    expect(validateHRForm({ ...form, kind: "certificat_travail" }).exitDate).toBeTruthy();
    expect(validateHRForm({ ...form, kind: "solde_tout_compte", exitDate: "2026-12-31" })).toEqual({});
  });

  it("flags invalid STC amounts and day counts", () => {
    const errors = validateHRForm({
      ...form,
      kind: "solde_tout_compte",
      exitDate: "2026-12-31",
      stc: { ...blankSTC, monthlyGross: "abc", daysWorkedLastMonth: "40" },
    });
    expect(errors.monthlyGross).toBeTruthy();
    expect(errors.daysWorkedLastMonth).toBeTruthy();
  });

  it("converts dirhams to centimes and keeps blanks as auto (0)", () => {
    const input = toSTCInput({ ...blankSTC, monthlyGross: "8 500,50", advances: "1000", noticeDaysPaid: "8" }, "2020-01-01", "2026-12-31");
    expect(input).toMatchObject({ monthlyGrossCentimes: 850_050, advancesCentimes: 100_000, remainingLeaveDays: 0, noticeDaysPaid: 8, hireDate: "2020-01-01" });
  });

  it("filters employees by name, id or CIN", () => {
    const people = [
      { id: "EMP-1", firstName: "Nadia", lastName: "Idrissi", cin: "AB1", cnss: "" },
      { id: "EMP-2", firstName: "Omar", lastName: "Benali", cin: "CD2", cnss: "" },
    ] as never[];
    expect(filterEmployees(people, "beN")).toHaveLength(1);
    expect(filterEmployees(people, "")).toHaveLength(2);
  });
});

describe("company settings validation", () => {
  it("checks ICE, RIB and account lengths", () => {
    const errors = validateCompanySettings({
      ...blankCompany,
      ice: "123",
      rib: "0117 8000 0000 0000 0000 0150",
      sage: { ...blankCompany.sage, accountLength: 6, gross: { account: "61710000", tiers: "" } },
    });
    expect(errors.ice).toBeTruthy();
    expect(errors.rib).toBeUndefined();
    expect(errors["acc-gross"]).toBeTruthy();
    // Keys: ICE and RIB are refused when their 2-digit key is wrong.
    const keys = validateCompanySettings({ ...blankCompany, ice: "001561191000065", rib: "011780000000000000000151", rc: "Casablanca" });
    expect(keys.ice).toMatch(/clé de l'ICE/);
    expect(keys.rib).toMatch(/clé du RIB/);
    expect(keys.rc).toBeTruthy();
  });

  it("accepts account length 0 (accounts as typed, the Go default and demo data)", () => {
    const errors = validateCompanySettings({
      ...blankCompany,
      sage: { ...blankCompany.sage, accountLength: 0, gross: { account: "61710000", tiers: "" } },
    });
    expect(errors.accountLength).toBeUndefined();
    expect(errors["acc-gross"]).toBeUndefined();
    expect(validateCompanySettings({ ...blankCompany, sage: { ...blankCompany.sage, accountLength: 3 } }).accountLength).toBeTruthy();
    expect(validateCompanySettings({ ...blankCompany, sage: { ...blankCompany.sage, accountLength: 14 } }).accountLength).toBeTruthy();
  });
});

describe("format", () => {
  it("formats MAD with spaces and comma decimals", () => {
    expect(formatMAD(1_234_567).replace(/\s/g, " ")).toBe("12 345,67 MAD");
    expect(parseDirhamsToCentimes("12 345,6")).toBe(1_234_560);
    expect(Number.isNaN(parseDirhamsToCentimes("1,2,3"))).toBe(true);
  });
});
