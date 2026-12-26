import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { isItemized, smigDailyFor, validateEmployee, type Employee } from "./employee-validation";
import { PayItemsEditor, payModeOf, seniorityWaived, withPayMode } from "./pay-items-editor";
import { payslipLines, type PayslipRow } from "./payslip";
import { t } from "./i18n";

const base: Employee = {
  id: "E1", firstName: "Nadia", lastName: "Idrissi", cin: "AB123456", cnss: "", rib: "",
  daysWorked: 26, dependants: 0, grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0,
  period: "2026-06", baseSalaryCentimes: 390_000,
};

const input = (label: string) =>
  screen.queryAllByLabelText(new RegExp(label.replace(/[()]/g, "\\$&"))).find((el) => el.tagName === "INPUT") as HTMLInputElement | undefined;

describe("payé à la journée on the fiche", () => {
  it("switches to daily pay with a rate seeded on the 26-day month, exclusive with hourly", () => {
    const daily = withPayMode(base, "daily");
    expect(payModeOf(daily)).toBe("daily");
    expect(daily.dailyPaid).toBe(true);
    expect(daily.dailyRateCentimes).toBe(15_000);
    expect(daily.baseSalaryCentimes).toBe(0);
    expect(isItemized(daily)).toBe(true);
    const hourly = withPayMode(daily, "hourly");
    expect(hourly.hourlyPaid).toBe(true);
    expect(hourly.dailyPaid).toBeFalsy();
    expect(hourly.dailyRateCentimes).toBe(0);
    const back = withPayMode(withPayMode(hourly, "daily"), "base");
    expect(back.dailyPaid).toBeFalsy();
    expect(back.hourlyPaid).toBeFalsy();
  });

  it("edits the daily rate on the fiche", () => {
    const onChange = vi.fn();
    render(<PayItemsEditor employee={{ ...base, dailyPaid: true, dailyRateCentimes: 15_000, baseSalaryCentimes: 0 }} onChange={onChange} />);
    expect(screen.getByRole("radio", { name: t("pie.mode.daily") }).getAttribute("aria-checked")).toBe("true");
    const rate = input(t("pie.tauxJournalierMad"))!;
    expect(rate.value).toBe("150");
    fireEvent.change(rate, { target: { value: "160" } });
    expect(onChange.mock.calls.at(-1)?.[0].dailyRateCentimes).toBe(16_000);
  });

  it("validates like payroll.Validate: rate required, under the daily SMIG warns, not with hourly or net", () => {
    const daily = { ...base, dailyPaid: true, dailyRateCentimes: 0, baseSalaryCentimes: 0 };
    const on = (e: Employee, severity: string) => validateEmployee(e).filter((i) => i.field === "dailyRateCentimes" && i.severity === severity);
    expect(on(daily, "error")).toHaveLength(1);
    expect(smigDailyFor("2026-06")).toBe(Math.floor(342_272 / 26));
    const low = { ...daily, dailyRateCentimes: smigDailyFor("2026-06") - 1 };
    expect(on(low, "warning")).toHaveLength(1);
    expect(on(low, "error")).toHaveLength(0);
    expect(on({ ...daily, dailyRateCentimes: 15_000, hourlyPaid: true, hourlyRateCentimes: 2_000 }, "error")).toHaveLength(1);
    expect(on({ ...daily, dailyRateCentimes: 15_000, targetNetCentimes: 300_000 }, "error")).toHaveLength(1);
  });

  it("prints « Salaire journalier »: days × rate", () => {
    const row = {
      employee: { ...base, dailyPaid: true, dailyRateCentimes: 15_000, daysWorked: 20, halfDay: true, grossCentimes: 307_500 },
      baseProrated: 307_500, netPay: 280_000, employeeCnss: 0, employeeAmo: 0, incomeTax: 0, employerCost: 0,
    } as unknown as PayslipRow;
    expect(payslipLines(row)[0]).toMatchObject({ label: "Salaire journalier", number: "20,50", gain: 307_500 });
  });

  it("disables « Payé à la journée » while a version-3 poste blocks it, keeps a daily fiche", () => {
    const gate = { blocked: false, postes: [], dailyBlocked: true, dailyPostes: ["Agadir"] };
    const onChange = vi.fn();
    const view = render(<PayItemsEditor employee={base} onChange={onChange} hourlyGate={gate} />);
    const daily = screen.getByRole("radio", { name: t("pie.mode.daily") }) as HTMLButtonElement;
    expect(daily.disabled).toBe(true);
    expect((screen.getByRole("radio", { name: t("pie.mode.hourly") }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByRole("note").textContent).toBe(t("pie.dailyBlocked", { postes: "Agadir" }));
    view.unmount();
    render(<PayItemsEditor employee={{ ...base, dailyPaid: true, dailyRateCentimes: 15_000, baseSalaryCentimes: 0 }} onChange={onChange} hourlyGate={gate} />);
    expect((screen.getByRole("radio", { name: t("pie.mode.daily") }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByRole("note").textContent).toBe(t("pie.dailyKept", { postes: "Agadir" }));
  });
});

describe("prime d'ancienneté on the fiche", () => {
  const select = () =>
    screen.getAllByLabelText(new RegExp(t("pie.seniorityMode").replace(/[()]/g, "\\$&"))).find((el) => el.tagName === "SELECT") as HTMLSelectElement;

  it("follows the settings by default; « Non appliquée » warns", () => {
    const onChange = vi.fn();
    const view = render(<PayItemsEditor employee={base} onChange={onChange} />);
    expect(select().value).toBe("");
    expect(screen.queryByTestId("seniority-waived")).toBeNull();
    fireEvent.change(select(), { target: { value: "off" } });
    expect(onChange.mock.calls.at(-1)?.[0].seniorityMode).toBe("off");
    view.unmount();
    render(<PayItemsEditor employee={{ ...base, hireDate: "2015-01-01", seniorityMode: "off" }} onChange={onChange} />);
    expect(screen.getByTestId("seniority-waived").textContent).toBe(t("pie.seniorityWaived"));
  });

  it("names the company default when it is off, and « Appliquée » overrides it", () => {
    expect(seniorityWaived({ ...base, seniorityOff: true })).toBe(true);
    expect(seniorityWaived({ ...base, seniorityOff: true, seniorityMode: "on" })).toBe(false);
    render(<PayItemsEditor employee={{ ...base, hireDate: "2015-01-01", seniorityOff: true }} onChange={vi.fn()} />);
    expect(screen.getByRole("option", { name: t("pie.seniorityInheritOff"), hidden: true })).toBeTruthy();
    expect(screen.getByTestId("seniority-waived")).toBeTruthy();
  });

  it("is not offered on a month row, nor for a typed gross", () => {
    const view = render(<PayItemsEditor employee={base} onChange={vi.fn()} monthly />);
    expect(screen.queryAllByLabelText(new RegExp(t("pie.seniorityMode").replace(/[()]/g, "\\$&")))).toHaveLength(0);
    view.unmount();
    render(<PayItemsEditor employee={{ ...base, baseSalaryCentimes: 0, grossCentimes: 400_000 }} onChange={vi.fn()} />);
    expect(screen.queryAllByLabelText(new RegExp(t("pie.seniorityMode").replace(/[()]/g, "\\$&")))).toHaveLength(0);
  });

  it("no choice (on or off) can be made while a version-3 poste blocks it", () => {
    render(<PayItemsEditor employee={base} onChange={vi.fn()} hourlyGate={{ blocked: false, postes: [], dailyBlocked: true, dailyPostes: ["Agadir"] }} />);
    const off = screen.getByRole("option", { name: t("pie.seniorityOff"), hidden: true }) as HTMLOptionElement;
    expect(off.disabled).toBe(true);
    expect((screen.getByRole("option", { name: t("pie.seniorityOn"), hidden: true }) as HTMLOptionElement).disabled).toBe(true);
  });
});
