import { describe, expect, it } from "vitest";
import { baseSalaryCentimes, payslipLines, type PayslipRow } from "./payslip";

// Twin of hrdocs.baseSalary: an itemized employee with 0 base shows 0, never the overtime again.
describe("payslip base of an itemized employee with no base this month", () => {
  const row = {
    employee: {
      id: "Z1", firstName: "A", lastName: "B", cin: "", cnss: "", rib: "", dependants: 0, exemptCentimes: 0, advanceCentimes: 0,
      daysWorked: 0, dailyPaid: true, dailyRateCentimes: 15_000, overtimeHours25: 4, grossCentimes: 10_209,
    },
    baseProrated: 0, overtimePay: 10_209, taxableGross: 10_209, netPay: 9_000, employeeCnss: 0, employeeAmo: 0, incomeTax: 0, employerCost: 0,
  } as unknown as PayslipRow;
  it("base is 0 and overtime is printed once", () => {
    expect(baseSalaryCentimes(row)).toBe(0);
    const gains = payslipLines(row).filter((line) => line.code && line.gain === 10_209);
    expect(gains.map((line) => line.code)).toEqual(["110"]);
  });
  it("keeps the typed-gross fallback", () => {
    const typed = { ...row, employee: { ...row.employee, dailyPaid: false, dailyRateCentimes: 0, grossCentimes: 400_000 } } as unknown as PayslipRow;
    expect(baseSalaryCentimes(typed)).toBe(400_000);
  });
});
