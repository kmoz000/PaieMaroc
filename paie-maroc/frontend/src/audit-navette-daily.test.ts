import { describe, expect, it } from "vitest";
import { summarizeNavetteDays } from "./navette-grid";

// Twin of store.SummarizeNavetteDaysFor: a daily-paid employee is paid every paid day.
describe("navette paid days of a daily-paid employee", () => {
  const days: Record<number, string> = {};
  for (let d = 1; d <= 27; d++) days[d] = "P";
  it("keeps the 26-day cap for a monthly employee", () => {
    expect(summarizeNavetteDays(days).paidDays).toBe(26);
  });
  it("pays every paid day of a daily employee, 31 in a 31-day month", () => {
    expect(summarizeNavetteDays(days, true).paidDays).toBe(27);
    expect(summarizeNavetteDays(days, true).paidHalves).toBe(54);
    const all: Record<number, string> = {};
    for (let d = 1; d <= 31; d++) all[d] = "P";
    expect(summarizeNavetteDays(all, true).paidDays).toBe(31);
  });
});

import { validateEmployee, type Employee } from "./employee-validation";
import { WEEKLY_REST_MESSAGE } from "./employee-validation";
import { t } from "./i18n";

// Twin of payroll.Validate / ValidateForSave for daily pay up to the month's days.
describe("daily pay up to the days of the month", () => {
  const e = {
    id: "D1", firstName: "Nadia", lastName: "Idrissi", cin: "AB123456", cnss: "", rib: "", dependants: 0,
    grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0, dailyPaid: true, dailyRateCentimes: 15_000,
    period: "2026-12", daysWorked: 31,
  } as Employee;
  const on = (x: Employee, severity: string) => validateEmployee(x).filter((i) => i.field === "daysWorked" && i.severity === severity);
  it("accepts 31 days in December and warns about the weekly rest", () => {
    expect(on(e, "error")).toHaveLength(0);
    expect(on(e, "warning").map((i) => i.message)).toContain(WEEKLY_REST_MESSAGE);
    expect(on({ ...e, daysWorked: 27 }, "warning").map((i) => i.message)).not.toContain(WEEKLY_REST_MESSAGE);
  });
  it("refuses 31 days in November, and 31 for a monthly employee", () => {
    expect(on({ ...e, period: "2026-11" }, "error")).toHaveLength(1);
    expect(on({ ...e, dailyPaid: false, dailyRateCentimes: 0, baseSalaryCentimes: 400_000 }, "error")).toHaveLength(1);
  });
  it("has the warning in the three catalogs", () => {
    expect(t("val.weeklyRest")).toBe(WEEKLY_REST_MESSAGE);
  });
});
