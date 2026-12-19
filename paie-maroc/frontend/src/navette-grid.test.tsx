import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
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
    expect(keyToNavetteCode("1")).toBeNull();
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
});
