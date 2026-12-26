import { describe, expect, it } from "vitest";
import type { Employee } from "./employee-validation";
import { withPayMode } from "./pay-items-editor";

const e: Employee = {
  id: "E1", firstName: "A", lastName: "B", cin: "", cnss: "", rib: "", daysWorked: 26, dependants: 0,
  exemptCentimes: 0, advanceCentimes: 0, period: "2026-06",
  // Gross of the month with seniority, a prime and overtime on top of the base.
  grossCentimes: 520_000, baseSalaryCentimes: 0,
};

describe("switching to « Salaire de base » seeds from the base component", () => {
  it("daily: rate × 26", () => {
    const next = withPayMode({ ...e, dailyPaid: true, dailyRateCentimes: 15_000 }, "base");
    expect(next.baseSalaryCentimes).toBe(390_000);
    expect(next.dailyPaid).toBeFalsy();
  });
  it("hourly: rate × 191 h", () => {
    const next = withPayMode({ ...e, hourlyPaid: true, hourlyRateCentimes: 2_000, hoursWorked: 100 }, "base");
    expect(next.baseSalaryCentimes).toBe(382_000);
  });
  it("a monthly base still round-trips through daily", () => {
    const daily = withPayMode({ ...e, baseSalaryCentimes: 390_000 }, "daily");
    expect(withPayMode(daily, "base").baseSalaryCentimes).toBe(390_000);
  });
});
