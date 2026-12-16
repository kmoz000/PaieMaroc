import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import {
  checkCIMR,
  checkCIN,
  checkCNSSAffiliate,
  checkCNSSNumber,
  checkEmail,
  checkICE,
  checkIF,
  checkMutuelle,
  checkPassport,
  checkPhone,
  checkPostalCode,
  checkResidenceCard,
  checkRC,
  checkRIB,
  checkTaxePro,
  checkText,
  cnssCheckDigit,
  maMessages,
  ribKey,
  type Checked,
} from "./ma-validation";
import { validateEmployee, type Employee } from "./employee-validation";

// Same vectors as the Go package (internal/mavalid/testdata/vectors.json).
type VectorSet = { valid: [string, string][]; invalid: string[] };
const vectors = JSON.parse(
  readFileSync(resolve(process.cwd(), "../internal/mavalid/testdata/vectors.json"), "utf8"),
) as Record<string, VectorSet>;

const validators: Record<string, (value: string) => Checked> = {
  ice: checkICE,
  if: checkIF,
  rc: checkRC,
  taxePro: checkTaxePro,
  cnssAffiliate: checkCNSSAffiliate,
  cnssNumber: checkCNSSNumber,
  cin: checkCIN,
  rib: checkRIB,
  phone: checkPhone,
  email: checkEmail,
  postalCode: checkPostalCode,
  cimr: checkCIMR,
  mutuelle: checkMutuelle,
  passport: checkPassport,
  residenceCard: checkResidenceCard,
};

describe("shared Moroccan format vectors", () => {
  it("covers every validator", () => {
    expect(Object.keys(vectors).filter((key) => !key.startsWith("_")).sort()).toEqual(Object.keys(validators).sort());
  });
  for (const [name, check] of Object.entries(validators)) {
    it(`${name}: empty, valid and invalid inputs`, () => {
      expect(check("")).toEqual({ value: "", error: "" });
      for (const [input, normalized] of vectors[name].valid)
        expect(check(input), `${name}(${JSON.stringify(input)})`).toEqual({ value: normalized, error: "" });
      for (const input of vectors[name].invalid)
        expect(check(input).error, `${name}(${JSON.stringify(input)})`).not.toBe("");
    });
  }
});

describe("keys and messages", () => {
  it("reports key errors distinctly from length errors", () => {
    expect(checkICE("001561191000065").error).toBe(maMessages.iceKey);
    expect(checkICE("0015611910000").error).toBe(maMessages.iceLength);
    expect(checkRIB("007780000012345678901208").error).toBe(maMessages.ribKey);
    expect(checkRIB("0077800000123456789012").error).toBe(maMessages.ribLength);
    expect(checkCNSSNumber("123456789").error).toBe("");
    expect(checkCNSSNumber("12345678").error).toBe(maMessages.cnssLength);
  });
  it("computes RIB and CNSS keys like the Go side", () => {
    expect(ribKey("0077800000123456789012")).toBe("09");
    expect(cnssCheckDigit("6389408")).toBe(true);
    expect(cnssCheckDigit("6389401")).toBe(false);
  });
  it("limits free text", () => {
    expect(checkText("  Atlas ", 10)).toEqual({ value: "Atlas", error: "" });
    expect(checkText("é".repeat(81), 80).error).toBe("80 caractères maximum.");
    expect(checkText("a\u0000b", 10).error).toBe(maMessages.controlChars);
  });
});

describe("validateEmployee uses the Moroccan formats", () => {
  const base = {
    id: "EMP-0001", firstName: "Amine", lastName: "Alaoui", cin: "AB123456", cnss: "168764720",
    rib: "011780000012345678901296", daysWorked: 26, dependants: 0, grossCentimes: 500_000,
    exemptCentimes: 0, advanceCentimes: 0,
  };
  const fields = (employee: Partial<Employee>) => validateEmployee({ ...base, ...employee }).map((issue) => issue.field);
  it("accepts optional fields left empty or well formed", () => {
    expect(fields({})).toEqual([]);
    expect(fields({ phone: "06 12 34 56 78", email: "a.b@atlas.ma", cimrNumber: "0123456", mutuelleNumber: "MUT-1" })).toEqual([]);
  });
  it("refuses a wrong RIB key, phone, e-mail, CIMR number, child count and an under-15 hire", () => {
    expect(fields({ rib: "011780000012345678901297" })).toEqual(["rib"]);
    expect(fields({ phone: "0412345678", email: "rh@atlas", cimrNumber: "12/3", childrenCount: 21 })).toEqual([
      "phone", "email", "cimrNumber", "childrenCount",
    ]);
    expect(fields({ birthDate: "2012-05-01", hireDate: "2026-04-30" })).toEqual(["birthDate"]);
    expect(fields({ birthDate: "2011-05-01", hireDate: "2026-05-01" })).toEqual([]);
  });
  it("requires the CIN of Moroccans only; a foreign worker needs a valid passport or carte de séjour", () => {
    expect(fields({ cin: "" })).toEqual(["cin"]);
    expect(fields({ cin: "", nationality: "Française" })).toEqual(["idDocType"]);
    expect(fields({ cin: "", nationality: "Française", idDocType: "passport" })).toEqual(["idDocNumber"]);
    expect(fields({ cin: "", nationality: "Française", idDocType: "passport", idDocNumber: "18AB12345" })).toEqual([]);
    expect(fields({ cin: "", nationality: "Sénégalaise", idDocType: "residence", idDocNumber: "ABC" })).toEqual(["idDocNumber"]);
    expect(fields({ cin: "", nationality: "Marocaine" })).toEqual(["cin"]);
  });
  it("checks the exit against the hire date and asks for the reason", () => {
    expect(fields({ hireDate: "2024-05-01", exitDate: "2024-04-30", exitReason: "demission" })).toEqual(["exitDate"]);
    expect(fields({ hireDate: "2024-05-01", exitDate: "2024-05-01" })).toEqual(["exitReason"]);
    expect(fields({ hireDate: "2024-05-01", exitDate: "2025-01-31", exitReason: "fin_cdd" })).toEqual([]);
    expect(fields({ exitReason: "retraite" })).toEqual(["exitDate"]);
  });
  it("classifies issues: calculation errors block, plausibility issues only warn", () => {
    const severity = (employee: Partial<Employee>, field: string) =>
      validateEmployee({ ...base, ...employee }).find((issue) => issue.field === field)?.severity;
    // Calculation-time checks (mirror of payroll.Validate) stay blocking.
    expect(severity({ cnss: "1234" }, "cnss")).toBe("error");
    expect(severity({ grossCentimes: 0 }, "grossCentimes")).toBe("error");
    expect(severity({ firstName: "" }, "firstName")).toBe("error");
    // Odd-but-reasonable data only warns and never blocks the save.
    expect(severity({ rib: "011780000012345678901297" }, "rib")).toBe("warning");
    expect(severity({ phone: "0412345678" }, "phone")).toBe("warning");
    expect(severity({ daysWorked: 28 }, "daysWorked")).toBe("warning");
    expect(severity({ grossCentimes: 300_000 }, "grossCentimes")).toBe("warning");
    // Below SMIG / more than 26 days / missing CNSS never block.
    const blocked = (employee: Partial<Employee>) =>
      validateEmployee({ ...base, ...employee }).some((issue) => issue.severity === "error");
    expect(blocked({ grossCentimes: 300_000 })).toBe(false);
    expect(blocked({ daysWorked: 28 })).toBe(false);
    expect(blocked({ cnss: "" })).toBe(false);
  });
});
