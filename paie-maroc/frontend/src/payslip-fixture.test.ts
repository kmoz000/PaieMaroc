import { describe, expect, it } from "vitest";
import fixture from "../../internal/hrdocs/testdata/payslip-lines.json";
import hourlyFixture from "../../internal/hrdocs/testdata/payslip-lines-hourly.json";
import dailyFixture from "../../internal/hrdocs/testdata/payslip-lines-daily.json";
import { payslipIdentity, payslipLines, payslipName } from "./payslip";
import type { PayslipRow } from "./payslip";

// Digit grouping depends on the runtime's ICU data (fr-MA), so it is ignored.
// The same fixture pins the Go PDF payslip (internal/hrdocs PayslipLines).
const normalize = (line: Record<string, unknown>) =>
  Object.fromEntries(
    Object.entries(line)
      .filter(([, value]) => value !== undefined && value !== 0 && value !== "" && value !== false)
      .map(([key, value]) => [key, typeof value === "string" ? value.replace(/(\d)[\s.\u00a0\u202f](?=\d{3})/g, "$1") : value]),
  );

describe("payslip lines shared with the Go PDF", () => {
  it("matches internal/hrdocs/testdata/payslip-lines.json", () => {
    const lines = payslipLines(fixture.row as unknown as PayslipRow).map((line) => normalize(line));
    expect(lines).toEqual(fixture.lines.map((line) => normalize(line)));
    expect(payslipName(fixture.row.employee as unknown as PayslipRow["employee"])).toBe(fixture.name);
    expect(payslipIdentity(fixture.row.employee as unknown as PayslipRow["employee"])).toEqual(fixture.identity);
  });

  it("matches internal/hrdocs/testdata/payslip-lines-hourly.json (hours × rate)", () => {
    const lines = payslipLines(hourlyFixture.row as unknown as PayslipRow).map((line) => normalize(line));
    expect(lines).toEqual(hourlyFixture.lines.map((line) => normalize(line)));
    expect(payslipName(hourlyFixture.row.employee as unknown as PayslipRow["employee"])).toBe(hourlyFixture.name);
    expect(payslipIdentity(hourlyFixture.row.employee as unknown as PayslipRow["employee"])).toEqual(hourlyFixture.identity);
  });

  it("matches internal/hrdocs/testdata/payslip-lines-daily.json (days × daily rate)", () => {
    const lines = payslipLines(dailyFixture.row as unknown as PayslipRow).map((line) => normalize(line));
    expect(lines).toEqual(dailyFixture.lines.map((line) => normalize(line)));
    expect(lines[0]).toMatchObject({ label: "Salaire journalier", number: "21,50" });
  });
});
