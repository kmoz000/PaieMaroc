import { act, fireEvent, render } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({
  GetEmployeeNavette: vi.fn(),
  SaveNavetteBulk: vi.fn(),
  ListAttendanceHolidays: vi.fn(),
  HourlyPayStatus: vi.fn(),
}));
vi.mock("../wailsjs/go/main/App", async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }));

import { EmployeeJournal, type EmployeeNavette, calendarSlots, hourlyHours, shiftMonth } from "./employee-journal";
import type { Employee } from "./employee-validation";
import { refreshHourlyGate } from "./hourly-gate";
import { resetLocaleForTests, setLocale } from "./i18n";
import { summarizeNavetteDays } from "./navette-grid";

const employee = { id: "E1", firstName: "Salma", lastName: "Bennani", siteId: "SITE-01", restDay: "DIM", daysWorked: 26 } as Employee;

function journal(days: Record<number, string>, extra: Partial<EmployeeNavette> = {}): EmployeeNavette {
  return {
    row: { employeeId: "E1", employeeName: "Salma Bennani", siteId: "SITE-01", restDay: "DIM", days, ...summarizeNavetteDays(days) },
    periodStatus: "draft",
    payrollRead: true,
    inPeriod: true,
    payrollHalves: 52,
    hourlyPaid: false,
    hoursHundredths: 0,
    hoursTyped: false,
    ...extra,
  } as EmployeeNavette;
}

const flushPromises = () => act(async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
});

async function mount(data: EmployeeNavette) {
  api.GetEmployeeNavette.mockResolvedValue(data);
  const view = render(<EmployeeJournal employee={employee} />);
  await flushPromises();
  return view;
}

const cell = (view: ReturnType<typeof render>, day: number) => view.container.querySelector<HTMLElement>(`[data-day="${day}"]`)!;
const stateValue = (view: ReturnType<typeof render>, key: string) => view.container.querySelector(`.ej-kv[data-key="${key}"] dd`)?.textContent;
const calendar = (view: ReturnType<typeof render>) => view.container.querySelector<HTMLElement>(".ej-cal")!;

function typeOn(view: ReturnType<typeof render>, day: number, key: string) {
  fireEvent.mouseDown(cell(view, day));
  fireEvent.mouseUp(window);
  fireEvent.keyDown(calendar(view), { key });
}

describe("EmployeeJournal", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout", "setInterval", "clearInterval", "Date"] });
    vi.setSystemTime(new Date(2026, 9, 15, 10, 0, 0));
    (window as unknown as { go?: unknown }).go = {};
    api.SaveNavetteBulk.mockResolvedValue(1);
    api.ListAttendanceHolidays.mockResolvedValue([{ date: "2026-10-06", name: "Fête test" }]);
    api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [] });
  });
  afterEach(async () => {
    vi.useRealTimers();
    delete (window as unknown as { go?: unknown }).go;
    vi.clearAllMocks();
    resetLocaleForTests("fr");
  });

  it("lays the month out as 6 Monday-first weeks", () => {
    const oct = calendarSlots("2026-10"); // 1 October 2026 is a Thursday.
    expect(oct).toHaveLength(42);
    expect(oct.slice(0, 4)).toEqual([0, 0, 0, 1]);
    expect(oct.filter(Boolean)).toHaveLength(31);
    expect(calendarSlots("2026-02").indexOf(1)).toBe(6); // a Sunday
    expect(shiftMonth("2026-01", -1)).toBe("2025-12");
    expect(shiftMonth("2026-12", 1)).toBe("2027-01");
  });

  it("pays hours like payroll.Employee.HoursHundredths", () => {
    expect(hourlyHours(52)).toBe(191);
    expect(hourlyHours(60)).toBe(191);
    expect(hourlyHours(7)).toBe(25.71);
    expect(hourlyHours(52, 15_000)).toBe(150);
  });

  it("renders the month's codes, today, the holiday and the État navette", async () => {
    const view = await mount(journal({ 1: "P", 2: "P/ABS", 4: "REPO" }));
    expect(api.GetEmployeeNavette).toHaveBeenCalledWith("E1", "2026-10");
    expect(view.container.querySelectorAll(".ej-day")).toHaveLength(42);
    expect(cell(view, 2).textContent).toContain("P/A");
    expect(cell(view, 2).className).toContain("ng-code-P-ABS");
    expect(cell(view, 15).className).toContain("ej-today");
    expect(cell(view, 6).className).toContain("ej-holiday");
    expect(cell(view, 4).className).toContain("ej-rest"); // Sunday, his rest day
    expect(stateValue(view, "present")).toBe("1,5");
    expect(stateValue(view, "half")).toBe("1");
    expect(stateValue(view, "paid")).toBe("1,5");
    expect(view.container.querySelector(".ej-status")?.textContent).toBe("Mois de paie ouvert");
    expect(view.getByTestId("ej-payroll").textContent).toContain("26");
  });

  it("puts a failed save back in the queue and keeps the error until it is saved", async () => {
    const view = await mount(journal({ 1: "P" }));
    api.SaveNavetteBulk.mockRejectedValueOnce(new Error("réseau"));
    typeOn(view, 5, "a");
    typeOn(view, 8, "a");
    await act(async () => {
      vi.advanceTimersByTime(500);
    });
    await flushPromises();
    const line = () => view.container.querySelector(".ej-line")!;
    expect(api.SaveNavetteBulk).toHaveBeenCalledTimes(1);
    expect(line().className).toContain("ej-line-error");
    // A newer edit of a failed day wins; the error stays shown meanwhile.
    typeOn(view, 5, "p");
    typeOn(view, 7, "p");
    expect(line().className).toContain("ej-line-error");
    expect(cell(view, 8).textContent).toContain("ABS");
    await act(async () => {
      vi.advanceTimersByTime(500);
    });
    await flushPromises();
    expect(api.SaveNavetteBulk).toHaveBeenCalledTimes(2);
    const sent = (api.SaveNavetteBulk.mock.calls[1][2] as { day: number; code: string }[]).map((c) => `${c.day}:${c.code}`).sort();
    expect(sent).toEqual(["5:P", "7:P", "8:ABS"]);
    expect(api.SaveNavetteBulk.mock.calls[1][2]).toContainEqual({ siteId: "SITE-01", month: "2026-10", employeeId: "E1", day: 8, code: "ABS" });
    expect(line().className).not.toContain("ej-line-error");
  });

  it("types a day and saves it with the navette grid's call", async () => {
    const view = await mount(journal({ 1: "P" }));
    typeOn(view, 5, "a");
    expect(cell(view, 5).textContent).toContain("ABS");
    expect(stateValue(view, "abs")).toBe("1");
    // The cursor moved on: P on day 6.
    fireEvent.keyDown(calendar(view), { key: "p" });
    expect(cell(view, 6).textContent).toContain("P");
    expect(stateValue(view, "present")).toBe("2");
    expect(api.SaveNavetteBulk).not.toHaveBeenCalled();
    await act(async () => {
      vi.advanceTimersByTime(500);
    });
    await flushPromises();
    expect(api.SaveNavetteBulk).toHaveBeenCalledTimes(1);
    expect(api.SaveNavetteBulk).toHaveBeenCalledWith("SITE-01", "2026-10", [
      { siteId: "SITE-01", month: "2026-10", employeeId: "E1", day: 5, code: "ABS" },
      { siteId: "SITE-01", month: "2026-10", employeeId: "E1", day: 6, code: "P" },
    ]);
    // Delete clears, Ctrl+Z restores it.
    typeOn(view, 1, "Delete");
    expect(cell(view, 1).textContent).not.toContain("P");
    fireEvent.keyDown(calendar(view), { key: "z", ctrlKey: true });
    expect(cell(view, 1).textContent).toContain("P");
    // The payroll line now shows the difference with the month.
    expect(view.getByTestId("ej-payroll").className).toContain("ej-payroll-warn");
  });

  it("pastes from the system clipboard in the desktop app when WKWebView sends no paste event", async () => {
    const ClipboardGetText = vi.fn(async () => "ABS\tP");
    (window as unknown as { runtime?: unknown }).runtime = { ClipboardGetText };
    try {
      const view = await mount(journal({}));
      fireEvent.mouseDown(cell(view, 5));
      fireEvent.mouseUp(window);
      fireEvent.keyDown(calendar(view), { key: "v", metaKey: true });
      await act(async () => {
        vi.advanceTimersByTime(100);
      });
      await flushPromises();
      expect(ClipboardGetText).toHaveBeenCalledTimes(1);
      expect(cell(view, 5).textContent).toContain("ABS");
      expect(cell(view, 6).textContent).toContain("P");
    } finally {
      delete (window as unknown as { runtime?: unknown }).runtime;
    }
  });

  it("shows a refused save on its reserved line", async () => {
    api.SaveNavetteBulk.mockRejectedValue(new Error("accès refusé"));
    const view = await mount(journal({}));
    typeOn(view, 3, "c");
    await act(async () => {
      vi.advanceTimersByTime(500);
    });
    await flushPromises();
    expect(view.container.querySelector(".ej-line-error")?.textContent).toContain("Non enregistré");
  });

  it("keeps a closed month read-only", async () => {
    const view = await mount(journal({ 1: "P" }, { periodStatus: "closed" }));
    expect(view.container.querySelector(".ej-status")?.textContent).toContain("lecture seule");
    expect(calendar(view).getAttribute("aria-readonly")).toBe("true");
    typeOn(view, 2, "a");
    fireEvent.keyDown(calendar(view), { key: "Delete" });
    expect(cell(view, 2).textContent).not.toContain("ABS");
    const chips = [...view.container.querySelectorAll<HTMLButtonElement>(".ej-chip")];
    expect(chips.every((chip) => chip.disabled)).toBe(true);
    await act(async () => {
      vi.advanceTimersByTime(1000);
    });
    expect(api.SaveNavetteBulk).not.toHaveBeenCalled();
  });

  it("refuses a new half day while an older poste is in the group, like the grid", async () => {
    api.HourlyPayStatus.mockResolvedValue({ blocked: true, postes: ["Fès"] });
    await refreshHourlyGate();
    try {
      const view = await mount(journal({ 1: "P/CGE" }));
      const half = [...view.container.querySelectorAll<HTMLButtonElement>(".ej-chip")].filter((chip) => /^P\/[ACSM]/.test(chip.textContent ?? ""));
      expect(half).toHaveLength(4);
      expect(half.every((chip) => chip.disabled)).toBe(true);
      expect(cell(view, 1).textContent).toContain("P/C"); // kept
      typeOn(view, 2, "1");
      expect(cell(view, 2).textContent).not.toContain("P/A");
      expect(view.container.querySelector(".ej-cal-col")?.textContent).toContain("Fès");
      // A whole day still saves (the cursor moved on to day 3, like the grid).
      fireEvent.keyDown(calendar(view), { key: "a" });
      expect(cell(view, 3).textContent).toContain("ABS");
    } finally {
      api.HourlyPayStatus.mockResolvedValue({ blocked: false, postes: [] });
      await refreshHourlyGate();
    }
  });

  it("switches months and shows hours for an hourly employee", async () => {
    const view = await mount(journal({ 1: "P", 2: "P" }, { hourlyPaid: true, payrollHalves: 4 }));
    expect(stateValue(view, "hours")).toBe("14,69");
    expect(view.getByTestId("ej-payroll").className).toContain("ej-payroll-ok");
    api.GetEmployeeNavette.mockResolvedValue(journal({}, { periodStatus: "" , payrollRead: false, inPeriod: false }));
    fireEvent.click(view.getByText("Mois précédent"));
    await flushPromises();
    expect(api.GetEmployeeNavette).toHaveBeenLastCalledWith("E1", "2026-09");
    expect(view.container.querySelector(".ej-status")?.textContent).toBe("Pas de mois de paie");
    expect(view.container.querySelectorAll(".ej-day")).toHaveLength(42);
  });

  it("mirrors the arrows in Arabic", async () => {
    setLocale("ar");
    const view = await mount(journal({}));
    fireEvent.mouseDown(cell(view, 5));
    fireEvent.mouseUp(window);
    fireEvent.keyDown(calendar(view), { key: "ArrowLeft" });
    expect(cell(view, 6).className).toContain("ej-active");
    expect(view.container.textContent).not.toContain("Mois précédent");
  });
});
