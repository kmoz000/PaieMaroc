import { fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { resetLocaleForTests, setLocale } from "./i18n";
import { OPEN_HOURLY_GATE, refreshHourlyGate, setDemoHourlyGate } from "./hourly-gate";
import {
  NavetteGrid,
  type NavetteGridRow,
  keyToNavetteCode,
  navetteCellText,
  navetteCodeClass,
  normalizeNavetteCode,
  summarizeNavetteDays,
} from "./navette-grid";

describe("navette half days", () => {
  it("counts half a day in each code of a half-day cell (store.SummarizeNavetteDays)", () => {
    const counts = summarizeNavetteDays({ 1: "P", 2: "P/ABS", 3: "P/CGE", 4: "P/CGS", 5: "P/MAL", 6: "REPO" });
    expect(counts.present).toBe(3);
    expect(counts.abs).toBe(0.5);
    expect(counts.cge).toBe(0.5);
    expect(counts.cgs).toBe(0.5);
    expect(counts.mal).toBe(0.5);
    expect(counts.paidDays).toBe(3.5);
    expect(counts.paidHalves).toBe(7);
    expect(counts.total).toBe(6);
  });

  it("caps paid days at 26 to the half day", () => {
    const days: Record<number, string> = {};
    for (let d = 1; d <= 31; d++) days[d] = "P/ABS";
    expect(summarizeNavetteDays(days).paidDays).toBe(15.5);
    for (let d = 1; d <= 31; d++) days[d] = "P/CGE";
    expect(summarizeNavetteDays(days).paidDays).toBe(26);
  });

  it("reads half-day spellings and keys 1 to 4", () => {
    expect(normalizeNavetteCode("p/abs")).toBe("P/ABS");
    expect(normalizeNavetteCode("P/C")).toBe("P/CGE");
    expect(normalizeNavetteCode("1/2 CGS")).toBe("P/CGS");
    expect(normalizeNavetteCode("½MAL")).toBe("P/MAL");
    expect(keyToNavetteCode("1")).toBe("P/ABS");
    expect(keyToNavetteCode("4")).toBe("P/MAL");
  });

  it("shows a short code and a valid class name", () => {
    expect(navetteCellText("P/ABS")).toBe("P/A");
    expect(navetteCellText("P/CGE")).toBe("P/C");
    expect(navetteCellText("P/CGS")).toBe("P/S");
    expect(navetteCellText("P/MAL")).toBe("P/M");
    expect(navetteCellText("REPO")).toBe("REPO");
    expect(navetteCodeClass("P/MAL")).toBe("ng-code-P-MAL");
  });

  it("renders a half-day cell and the exact paid days, and types a half day with a digit", () => {
    const days: Record<number, string> = {};
    for (let d = 1; d <= 25; d++) days[d] = "P";
    days[26] = "P/ABS";
    const row: NavetteGridRow = { employeeId: "E1", employeeName: "Salma Bennani", siteId: "SITE-01", restDay: "DIM", days, ...summarizeNavetteDays(days) };
    const onRowsChange = vi.fn();
    const view = render(<NavetteGrid rows={[row]} onRowsChange={onRowsChange} month="2026-10" siteId="SITE-01" siteLabel="Siège" notify={vi.fn()} />);
    const cell = view.container.querySelector('td[data-r="0"][data-c="26"]');
    expect(cell?.textContent).toBe("P/A");
    expect(cell?.className).toContain("ng-code-P-ABS");
    const strong = [...view.container.querySelectorAll("tbody .ng-sum-strong")].map((td) => td.textContent);
    expect(strong).toEqual(["25,5", "25,5"]);
    // Day 27 selected, key 2 = ½ présent · ½ congé.
    fireEvent.mouseDown(view.container.querySelector('td[data-r="0"][data-c="27"]')!);
    fireEvent.mouseUp(window);
    fireEvent.keyDown(view.container.querySelector(".ng-scroll")!, { key: "2" });
    const next: NavetteGridRow[] = onRowsChange.mock.calls.at(-1)?.[0];
    expect(next[0].days[27]).toBe("P/CGE");
    expect(next[0].paidDays).toBe(26);
  });

  describe("while an older poste is in the sync group", () => {
    afterEach(async () => {
      setDemoHourlyGate(OPEN_HOURLY_GATE);
      await refreshHourlyGate();
    });
    it("disables the half-day codes, names the postes and keeps the cells already set", async () => {
      setDemoHourlyGate({ blocked: true, postes: ["Fès"] });
      await refreshHourlyGate();
      const days: Record<number, string> = { 1: "P", 2: "P/ABS" };
      const row: NavetteGridRow = { employeeId: "E1", employeeName: "Salma Bennani", siteId: "SITE-01", restDay: "DIM", days, ...summarizeNavetteDays(days) };
      const onRowsChange = vi.fn();
      const notify = vi.fn();
      const view = render(<NavetteGrid rows={[row]} onRowsChange={onRowsChange} month="2026-10" siteId="SITE-01" siteLabel="Siège" notify={notify} />);
      const chips = [...view.container.querySelectorAll<HTMLButtonElement>(".ng-legend .ng-chip")];
      const half = chips.filter((chip) => /P\/[ACSM]\b/.test(chip.querySelector("strong")?.textContent ?? ""));
      expect(half).toHaveLength(4);
      expect(half.every((chip) => chip.disabled)).toBe(true);
      expect(chips.find((chip) => chip.querySelector("strong")?.textContent === "P")?.disabled).toBe(false);
      const note = view.container.querySelector(".ng-gate-note")?.textContent ?? "";
      expect(note).toContain("Fès");
      expect(note).toContain("conservées");
      expect(view.container.querySelector('td[data-r="0"][data-c="2"]')?.textContent).toBe("P/A");
      // Key 1 on day 3: refused with the message, the cell stays empty.
      fireEvent.mouseDown(view.container.querySelector('td[data-r="0"][data-c="3"]')!);
      fireEvent.mouseUp(window);
      fireEvent.keyDown(view.container.querySelector(".ng-scroll")!, { key: "1" });
      expect(onRowsChange).not.toHaveBeenCalled();
      expect(notify).toHaveBeenCalledWith(expect.stringContaining("Fès"));
      // A whole-day code still saves (the cursor moved on to day 4).
      fireEvent.keyDown(view.container.querySelector(".ng-scroll")!, { key: "P" });
      expect(onRowsChange.mock.calls.at(-1)?.[0][0].days[4]).toBe("P");
    });
  });

  describe("in Arabic", () => {
    afterEach(() => resetLocaleForTests("fr"));
    it("shows no French text in the grid chrome", () => {
      setLocale("ar");
      const days: Record<number, string> = { 1: "P", 2: "P/ABS" };
      const row: NavetteGridRow = { employeeId: "E1", employeeName: "Salma Bennani", siteId: "SITE-01", restDay: "DIM", days, ...summarizeNavetteDays(days) };
      const view = render(<NavetteGrid rows={[row]} onRowsChange={vi.fn()} month="2026-10" siteId="SITE-01" siteLabel="Siège" notify={vi.fn()} />);
      const text = view.container.textContent ?? "";
      for (const french of ["État Navette", "Cliquez-glissez", "Remplir présence", "Présent", "Repos hebdo", "Maladie", "Effacer", "NOM & PRÉNOM", "TOTAL", "Annuler", "½ présent"])
        expect(text, french).not.toContain(french);
      expect(text).toContain("كشف الحضور الشهري");
      expect(text).toContain("راحة أسبوعية");
      expect(view.container.querySelector("td.ng-restday")?.textContent).toBe("أحد");
    });
  });
});
