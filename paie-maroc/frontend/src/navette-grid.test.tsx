import { act, render } from "@testing-library/react";
import { Profiler } from "react";
import { describe, expect, it, vi } from "vitest";
import { VIRTUAL_ROW_THRESHOLD } from "./virtual-rows";
import { t } from "./i18n";
import {
  NavetteGrid,
  type NavetteGridRow,
  keyToNavetteCode,
  navetteWindow,
  navetteWeekday,
  normalizeNavetteCode,
  parseNavettePaste,
  parseTsv,
  summarizeNavetteDays,
} from "./navette-grid";

describe("normalizeNavetteCode", () => {
  it("maps spreadsheet spellings case-insensitively", () => {
    expect(normalizeNavetteCode("RECP")).toBe("RCP");
    expect(normalizeNavetteCode("abs")).toBe("ABS");
    expect(normalizeNavetteCode("MATERNITE")).toBe("MAT");
    expect(normalizeNavetteCode("Maternité")).toBe("MAT");
    expect(normalizeNavetteCode("CONGE NAISSANCE")).toBe("CN");
    expect(normalizeNavetteCode("congé  naissance")).toBe("CN");
    expect(normalizeNavetteCode(" p ")).toBe("P");
    expect(normalizeNavetteCode("Repos")).toBe("REPO");
    expect(normalizeNavetteCode("")).toBe("");
  });

  it("rejects unknown values", () => {
    expect(normalizeNavetteCode("XYZ")).toBeNull();
    expect(normalizeNavetteCode("12")).toBeNull();
  });
});

describe("keyToNavetteCode", () => {
  it("maps shortcut letters to codes", () => {
    expect(keyToNavetteCode("p")).toBe("P");
    expect(keyToNavetteCode("R")).toBe("REPO");
    expect(keyToNavetteCode("c")).toBe("CGE");
    expect(keyToNavetteCode("j")).toBe("JF");
    expect(keyToNavetteCode("s")).toBe("CGS");
    expect(keyToNavetteCode("m")).toBe("MAL");
    expect(keyToNavetteCode("a")).toBe("ABS");
    expect(keyToNavetteCode("k")).toBe("RCP");
    expect(keyToNavetteCode("t")).toBe("MAT");
    expect(keyToNavetteCode("n")).toBe("CN");
  });

  it("ignores other keys", () => {
    expect(keyToNavetteCode("x")).toBeNull();
    expect(keyToNavetteCode("ArrowUp")).toBeNull();
    expect(keyToNavetteCode("9")).toBeNull(); // 1–4 are the half-day codes
  });
});

describe("TSV paste", () => {
  it("parses Excel clipboard with CRLF and trailing newline", () => {
    expect(parseTsv("P\tREPO\r\nabs\t\r\n")).toEqual([
      ["P", "REPO"],
      ["abs", ""],
    ]);
  });

  it("handles quoted cells", () => {
    expect(parseTsv('"CONGE\tNAISSANCE"\tP')).toEqual([["CONGE\tNAISSANCE", "P"]]);
  });

  it("normalizes codes and reports unknown ones", () => {
    expect(parseNavettePaste("p\tRECP\tMATERNITE\nCONGE NAISSANCE\t\tabs\n")).toEqual({
      codes: [
        ["P", "RCP", "MAT"],
        ["CN", "", "ABS"],
      ],
      invalid: [],
    });
    expect(parseNavettePaste("P\tFOO").invalid).toEqual(["FOO"]);
  });
});

describe("summarizeNavetteDays", () => {
  it("counts paid days as P + CGE + JF + RCP + CN capped at 26", () => {
    const counts = summarizeNavetteDays({ 1: "P", 2: "CGE", 3: "JF", 4: "RCP", 5: "CN", 6: "MAT", 7: "MAL", 8: "REPO", 9: "ABS" });
    expect(counts.paidDays).toBe(5);
    expect(counts.total).toBe(9);
    const full: Record<number, string> = {};
    for (let d = 1; d <= 31; d++) full[d] = "P";
    expect(summarizeNavetteDays(full).paidDays).toBe(26);
  });

  it("computes French weekday abbreviations", () => {
    expect(navetteWeekday("2026-12", 1)).toBe("MAR");
    expect(navetteWeekday("2026-12", 6)).toBe("DIM");
  });
});

describe("navetteWindow (row virtualisation)", () => {
  it("renders only the visible rows plus overscan", () => {
    expect(navetteWindow(1500, 27, 0, 540, 10)).toEqual({ start: 0, end: 31 });
    const mid = navetteWindow(1500, 27, 27 * 700, 540, 10);
    expect(mid.start).toBe(690);
    expect(mid.end).toBe(731);
  });

  it("clamps at the end and handles tiny or empty grids", () => {
    expect(navetteWindow(1500, 27, 27 * 1499, 540, 10)).toEqual({ start: 1489, end: 1500 });
    expect(navetteWindow(3, 27, 0, 540)).toEqual({ start: 0, end: 3 });
    expect(navetteWindow(0, 27, 0, 540)).toEqual({ start: 0, end: 0 });
  });
});

describe("NavetteGrid scrolling", () => {
  function gridRows(count: number): NavetteGridRow[] {
    return Array.from({ length: count }, (_, i) => ({
      employeeId: `E${i}`,
      employeeName: `Salarié ${i}`,
      siteId: "SITE-01",
      restDay: "DIM",
      days: { 1: "P" },
      present: 1, rcp: 0, cge: 0, jf: 0, repos: 0, cgs: 0, mal: 0, abs: 0, mat: 0, cn: 0, paidDays: 1, total: 1,
    }));
  }

  it("mounts the rows of a new scroll position within the scroll event (no blank frame)", () => {
    const view = render(<NavetteGrid rows={gridRows(400)} onRowsChange={vi.fn()} month="2026-10" siteId="SITE-01" siteLabel="Siège" notify={vi.fn()} />);
    const grid = view.container.querySelector<HTMLElement>(".ng-scroll")!;
    Object.defineProperty(grid, "clientHeight", { configurable: true, value: 540 });
    const mounted = () => [...grid.querySelectorAll("tbody tr[data-row]")].map((row) => Number(row.getAttribute("data-row")));
    expect(mounted()).not.toContain(300);
    const env = globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean };
    const act = env.IS_REACT_ACT_ENVIRONMENT;
    env.IS_REACT_ACT_ENVIRONMENT = false;
    try {
      grid.scrollTop = 27 * 300;
      // Plain dispatch, outside act(): a window updated on the next animation
      // frame (the former behaviour) would still show the old rows here.
      grid.dispatchEvent(new Event("scroll", { bubbles: true }));
      const rows = mounted();
      expect(rows).toContain(300);
      expect(rows).toContain(300 + Math.ceil(540 / 27));
      // The step just scrolled is mounted ahead as well.
      expect(Math.max(...rows)).toBeGreaterThan(300 + Math.ceil(540 / 27) + 12);
    } finally {
      env.IS_REACT_ACT_ENVIRONMENT = act;
    }
  });

  const props = { onRowsChange: vi.fn(), month: "2026-10", siteId: "SITE-01", siteLabel: "Siège", notify: vi.fn() };
  const mountedIn = (grid: HTMLElement) => [...grid.querySelectorAll("tbody tr[data-row]")].map((row) => Number(row.getAttribute("data-row")));

  it("shows « Aucun » for no weekly rest day and marks no day as rest", () => {
    const rows = gridRows(1).map((row) => ({ ...row, restDay: "AUC" }));
    const view = render(<NavetteGrid rows={rows} {...props} />);
    const cell = view.container.querySelector("tbody td.ng-restday");
    expect(cell?.textContent).toBe(t("ng.restNone"));
    expect(view.container.querySelectorAll("tbody td.ng-rest")).toHaveLength(0);
  });

  it("renders every row of a 67-employee site at any scroll position (no window, no blank band)", () => {
    expect(67).toBeLessThanOrEqual(VIRTUAL_ROW_THRESHOLD);
    const view = render(<NavetteGrid rows={gridRows(67)} {...props} />);
    const grid = view.container.querySelector<HTMLElement>(".ng-scroll")!;
    Object.defineProperty(grid, "clientHeight", { configurable: true, value: 540 });
    expect(mountedIn(grid)).toEqual(Array.from({ length: 67 }, (_, i) => i));
    grid.scrollTop = 27 * 40;
    act(() => void grid.dispatchEvent(new Event("scroll", { bubbles: true })));
    expect(mountedIn(grid)).toHaveLength(67);
    expect(grid.querySelector(".ng-spacer")).toBeNull();
    // All rows stay mounted, so the employee ID hint can never outlive its row.
    expect(grid.querySelector("tbody th.ng-name")!.getAttribute("title")).toBe("E0");
  });

  it("settles after a scroll even when rows measure unevenly: no re-render loop, no jump", async () => {
    // Rows need not all measure the same (a taller name, device-pixel snapping
    // in WebKit). Measuring whichever row came first made the row height depend
    // on the window and the window on the row height: it flipped forever, and
    // each flip pinned the scroll back to the active cell.
    // After 300 reads every row measures the same, so a loop (if any) ends and
    // the counts below fail instead of hanging the run.
    let reads = 0;
    const rect = vi.spyOn(HTMLTableRowElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLTableRowElement) {
      const r = Number(this.getAttribute("data-row") ?? 0);
      const top = r * 27;
      const height = ++reads > 300 ? 27 : r >= 190 ? 27.8 : 26.2;
      return { top, bottom: top + height, height, left: 0, right: 0, width: 0, x: 0, y: top, toJSON() {} } as DOMRect;
    });
    try {
      let commits = 0;
      const view = render(
        <Profiler id="ng" onRender={() => void commits++}>
          <NavetteGrid rows={gridRows(400)} {...props} />
        </Profiler>,
      );
      const grid = view.container.querySelector<HTMLElement>(".ng-scroll")!;
      Object.defineProperty(grid, "clientHeight", { configurable: true, value: 540 });
      grid.scrollTop = 27 * 200;
      act(() => void grid.dispatchEvent(new Event("scroll", { bubbles: true })));
      const scrolled = commits;
      // An edit (or a reload) while scrolled deep hands the grid a new rows array.
      view.rerender(
        <Profiler id="ng" onRender={() => void commits++}>
          <NavetteGrid rows={gridRows(400)} {...props} />
        </Profiler>,
      );
      await act(() => new Promise((r) => setTimeout(r, 50)));
      // The new rows render, the row height may be corrected once, then nothing.
      expect(commits - scrolled).toBeLessThanOrEqual(3);
      const settled = commits;
      await act(() => new Promise((r) => setTimeout(r, 200)));
      expect(commits - settled).toBe(0);
      expect(grid.scrollTop).toBe(27 * 200);
      const rows = mountedIn(grid);
      expect(rows).toContain(200);
      expect(rows).toContain(200 + Math.ceil(540 / 27));
      // Virtualised rows can unmount under the pointer: no native tooltip there.
      expect(grid.querySelector("tbody th.ng-name")!.hasAttribute("title")).toBe(false);
    } finally {
      rect.mockRestore();
    }
  });
});
