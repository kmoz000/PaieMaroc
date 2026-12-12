// QA red-team tests: each it("F<n> …") proves finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until fixed.
import { describe, expect, it } from "vitest";
import { toCentimes } from "./pay-items-editor";
import { formatMAD } from "./format";

describe("red team", () => {
  it("F30 toCentimes accepts the amounts the app itself displays (thousand dots)", () => {
    // App.tsx money() = Intl fr-MA currency → "8.589,02 MAD" in the payroll table.
    const shown = new Intl.NumberFormat("fr-MA", { style: "currency", currency: "MAD", minimumFractionDigits: 2 }).format(8589.02);
    const typed = shown.replace(/[^\d.,]/g, "");
    expect(typed).toContain("."); // sanity: fr-MA uses "." as thousand separator
    expect(formatMAD(858_902)).toBeTruthy();
    expect(toCentimes(typed)).toBe(858_902);
  });
  it("F30 toCentimes never silently turns an unreadable amount into 0", () => {
    expect(toCentimes("1.234,56")).not.toBe(0);
    expect(toCentimes("12a")).not.toBe(0);
  });
});

import { payslipLines, type PayslipRow } from "./payslip";

describe("red team payslip", () => {
  it("F37 payslip gain lines add up to Total Brut for a gross-entry employee with a non-taxable item", () => {
    // Shape returned by the Go engine (payroll.Calculate) for gross 5 000 + panier 300 non imposable.
    const row = {
      employee: {
        id: "E1", firstName: "Amine", lastName: "Alaoui", cin: "AB123456", cnss: "168764720", rib: "011780000012345678901296",
        daysWorked: 26, dependants: 0, grossCentimes: 530_000, exemptCentimes: 30_000, advanceCentimes: 0,
        items: [{ code: "5020", label: "Prime de panier", kind: "gain", amountCentimes: 30_000, taxable: false }],
      },
      taxableGross: 500_000, employeeCnss: 22_400, employeeAmo: 11_300, incomeTax: 0, netPay: 496_300, employerCost: 605_450,
      baseProrated: 0, taxableGains: 0, exemptGains: 30_000,
    } as unknown as PayslipRow;
    const lines = payslipLines(row);
    const total = lines.find((l) => l.label === "Total Brut")!.gain!;
    const idx = lines.findIndex((l) => l.label === "Total Brut");
    const parts = lines.slice(0, idx).reduce((s, l) => s + (l.gain ?? 0), 0);
    expect(parts).toBe(total);
  });
});
