import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { Employee } from "./employee-validation";
import { PayItemsEditor, seniorityWaivedWarns } from "./pay-items-editor";

const senior: Employee = {
  id: "E1", firstName: "Nadia", lastName: "Idrissi", cin: "AB123456", cnss: "", rib: "",
  daysWorked: 26, dependants: 0, grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0,
  period: "2026-06", baseSalaryCentimes: 390_000, hireDate: "2015-01-01", seniorityMode: "off",
};

// Same rule as payroll.SeniorityWaivedWarns: legal rate > 0 and a mode where the bonus is computed.
describe("seniority-waived warning", () => {
  it("warns a senior itemized employee only", () => {
    expect(seniorityWaivedWarns(senior)).toBe(true);
    expect(seniorityWaivedWarns({ ...senior, hireDate: "2025-01-01" })).toBe(false);
    expect(seniorityWaivedWarns({ ...senior, baseSalaryCentimes: 0, grossCentimes: 400_000 })).toBe(false);
    expect(seniorityWaivedWarns({ ...senior, seniorityMode: "on", seniorityOff: true })).toBe(false);
    // Two years of service at the end of 2026-06 for a hire on 2024-06-15 (rate 0 under 2 years).
    expect(seniorityWaivedWarns({ ...senior, hireDate: "2024-06-15" })).toBe(true);
    expect(seniorityWaivedWarns({ ...senior, hireDate: "2024-07-15" })).toBe(false);
  });

  it("hides the editor warning for a junior", () => {
    const view = render(<PayItemsEditor employee={{ ...senior, hireDate: "2025-01-01" }} onChange={vi.fn()} />);
    expect(screen.queryByTestId("seniority-waived")).toBeNull();
    view.unmount();
    render(<PayItemsEditor employee={senior} onChange={vi.fn()} />);
    expect(screen.getByTestId("seniority-waived")).toBeTruthy();
  });
});
