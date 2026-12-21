import { describe, expect, it } from "vitest";
import type { Employee } from "./employee-validation";
import { buildCNSSReadiness, describeCNSSError } from "./cnss-guidance";

const employee = (overrides: Partial<Employee> = {}): Employee => ({
  id: "EMP-0001",
  firstName: "Nadia",
  lastName: "Idrissi",
  cin: "AB123456",
  cnss: "123456784",
  rib: "011780000012345678901234",
  daysWorked: 26,
  dependants: 1,
  grossCentimes: 800_000,
  exemptCentimes: 0,
  advanceCentimes: 0,
  ...overrides,
});

describe("CNSS readiness", () => {
  it("blocks an empty period with an actionable code", () => {
    const result = buildCNSSReadiness([], "open");

    expect(result.canGenerate).toBe(false);
    expect(result.errors[0].code).toBe("BDS-001");
  });

  it("warns about duplicate CNSS numbers but never blocks the declaration", () => {
    const result = buildCNSSReadiness(
      [employee(), employee({ id: "EMP-0002" })],
      "closed",
    );

    expect(result.canGenerate).toBe(true);
    expect(result.errors).toEqual([]);
    expect(result.warnings).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          code: "BDS-002",
          employeeIDs: ["EMP-0001", "EMP-0002"],
        }),
      ]),
    );
  });

  it("warns about invalid numbers, identities and monthly values without blocking", () => {
    const result = buildCNSSReadiness(
      [employee({ cnss: "12AB" }), employee({ id: "EMP-0002", cnss: "223456784", cin: "" }), employee({ id: "EMP-0003", cnss: "323456784", daysWorked: 0 })],
      "closed",
    );

    expect(result.canGenerate).toBe(true);
    expect(result.warnings.map((notice) => notice.code)).toEqual(expect.arrayContaining(["BDS-003", "BDS-004", "BDS-005"]));
  });

  it("warns that a missing CNSS number creates a B04 entrant", () => {
    const result = buildCNSSReadiness([employee({ cnss: "" })], "closed");

    expect(result.canGenerate).toBe(true);
    expect(result.entrantCount).toBe(1);
    expect(result.warnings[0]).toMatchObject({ code: "BDS-A01", title: "1 nouvel entrant détecté" });
  });

  it("uses the French plural for several entrants", () => {
    const result = buildCNSSReadiness(
      [employee({ cnss: "" }), employee({ id: "EMP-0002", cnss: "" })],
      "closed",
    );

    expect(result.warnings[0]).toMatchObject({ code: "BDS-A01", title: "2 nouveaux entrants détectés" });
  });

  it("keeps large periods bounded and announces the complete disk control", () => {
    const result = buildCNSSReadiness([employee()], "closed", 1_000_000);

    expect(result.canGenerate).toBe(true);
    expect(result.warnings).toEqual(
      expect.arrayContaining([expect.objectContaining({ code: "BDS-A00" })]),
    );
  });
});

describe("CNSS error guidance", () => {
  it("explains a pre-established period mismatch", () => {
    expect(
      describeCNSSError(
        new Error("la période du préétabli 202609 ne correspond pas à 202610"),
      ),
    ).toMatchObject({ code: "BDS-101", cancelled: false });
  });

  it("treats file picker cancellation as non-destructive information", () => {
    expect(describeCNSSError(new Error("génération CNSS annulée"))).toEqual({
      code: "BDS-000",
      title: "Génération annulée",
      detail: "Aucun fichier n’a été créé ou remplacé.",
      cancelled: true,
    });
  });
});
