import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { exactDaysWorked, isItemized, smigHourlyFor, validateEmployee, withExactDays, type Employee } from "./employee-validation";
import { PayItemsEditor, payModeOf, withPayMode } from "./pay-items-editor";
import { t } from "./i18n";

const base: Employee = {
  id: "E1", firstName: "Sara", lastName: "Amrani", cin: "AB123456", cnss: "", rib: "",
  daysWorked: 26, dependants: 0, grossCentimes: 0, exemptCentimes: 0, advanceCentimes: 0,
  period: "2026-06", baseSalaryCentimes: 382_000,
};

describe("payé à l'heure on the fiche", () => {
  it("switches to hourly pay with a rate seeded on the 191-hour month, and back", () => {
    const hourly = withPayMode(base, "hourly");
    expect(payModeOf(hourly)).toBe("hourly");
    expect(hourly.hourlyPaid).toBe(true);
    expect(hourly.hourlyRateCentimes).toBe(2_000);
    expect(hourly.baseSalaryCentimes).toBe(0);
    expect(isItemized(hourly)).toBe(true);
    const back = withPayMode(hourly, "base");
    expect(back.hourlyPaid).toBeFalsy();
    expect(back.hourlyRateCentimes).toBe(0);
  });

  it("shows the rate on the fiche, and the hours only for a month", () => {
    const onChange = vi.fn();
    const hourly = { ...base, hourlyPaid: true, hourlyRateCentimes: 2_050, baseSalaryCentimes: 0 };
    const fiche = render(<PayItemsEditor employee={hourly} onChange={onChange} />);
    const input = (label: string) =>
      screen.queryAllByLabelText(new RegExp(label.replace(/[()]/g, "\\$&"))).find((el) => el.tagName === "INPUT") as HTMLInputElement | undefined;
    const rate = input(t("pie.tauxHoraireMad"))!;
    expect(rate.value).toBe("20.5");
    expect(input(t("pie.heuresDuMois"))).toBeUndefined();
    fireEvent.change(rate, { target: { value: "21" } });
    expect(onChange.mock.calls.at(-1)?.[0].hourlyRateCentimes).toBe(2_100);
    fiche.unmount();
    render(<PayItemsEditor employee={hourly} onChange={onChange} monthly />);
    const hours = input(t("pie.heuresDuMois"))!;
    fireEvent.change(hours, { target: { value: "162.5" } });
    expect(onChange.mock.calls.at(-1)?.[0].hoursWorked).toBe(162.5);
    expect(screen.getByRole("radio", { name: t("pie.mode.hourly") }).getAttribute("aria-checked")).toBe("true");
  });

  it("validates like payroll.Validate: rate required, SMIG warns, never with a net cible", () => {
    const hourly = { ...base, hourlyPaid: true, hourlyRateCentimes: 0, baseSalaryCentimes: 0 };
    const errorOn = (e: Employee, severity: string) =>
      validateEmployee(e).filter((i) => i.field === "hourlyRateCentimes" && i.severity === severity);
    expect(errorOn(hourly, "error")).toHaveLength(1);
    const low = { ...hourly, hourlyRateCentimes: smigHourlyFor("2026-06") - 1 };
    expect(smigHourlyFor("2026-06")).toBe(1_792);
    expect(errorOn(low, "warning")).toHaveLength(1);
    expect(errorOn(low, "error")).toHaveLength(0);
    expect(errorOn({ ...hourly, hourlyRateCentimes: 2_000, targetNetCentimes: 300_000 }, "error")).toHaveLength(1);
    expect(validateEmployee({ ...hourly, hourlyRateCentimes: 2_000, hoursWorked: 301 }).some((i) => i.field === "hoursWorked")).toBe(true);
  });

  it("splits days typed to the half day", () => {
    const half = withExactDays(base, 25.5);
    expect(half.daysWorked).toBe(25);
    expect(half.halfDay).toBe(true);
    expect(exactDaysWorked(half)).toBe(25.5);
    expect(withExactDays(half, 26).halfDay).toBeFalsy();
    expect(validateEmployee({ ...base, daysWorked: 30, halfDay: true }).some((i) => i.field === "daysWorked" && i.severity === "error")).toBe(true);
  });

  it("disables « Payé à l'heure » while older postes of the group block it, and warns on an hourly fiche", () => {
    const gate = { blocked: true, postes: ["Marrakech", "Rabat"] };
    const onChange = vi.fn();
    const view = render(<PayItemsEditor employee={base} onChange={onChange} hourlyGate={gate} />);
    const hourly = screen.getByRole("radio", { name: t("pie.mode.hourly") }) as HTMLButtonElement;
    expect(hourly.disabled).toBe(true);
    expect(screen.getByRole("note").textContent).toBe(t("pie.unitPayBlocked", { postes: "Marrakech, Rabat" }));
    fireEvent.click(hourly);
    expect(onChange).not.toHaveBeenCalled();
    view.unmount();
    const kept = { ...base, hourlyPaid: true, hourlyRateCentimes: 2_000, baseSalaryCentimes: 0 };
    render(<PayItemsEditor employee={kept} onChange={onChange} hourlyGate={gate} />);
    expect((screen.getByRole("radio", { name: t("pie.mode.hourly") }) as HTMLButtonElement).disabled).toBe(false);
    expect(screen.getByRole("note").textContent).toBe(t("pie.hourlyKept", { postes: "Marrakech, Rabat" }));
  });

  it("names the unread member list in the interface language", () => {
    render(<PayItemsEditor employee={base} onChange={vi.fn()} hourlyGate={{ blocked: true, unread: true, postes: ["postes du groupe (liste non encore lue)"] }} />);
    expect(screen.getByRole("note").textContent).toBe(t("pie.unitPayBlocked", { postes: t("pie.hourlyPostesUnread") }));
  });
});
