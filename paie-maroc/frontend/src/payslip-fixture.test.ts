import { describe, expect, it } from "vitest";
import fixture from "../../internal/hrdocs/testdata/payslip-lines.json";
import { payslipLines } from "./payslip";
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
  });
});
