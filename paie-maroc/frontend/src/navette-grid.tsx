import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { flushSync } from "react-dom";
import type { ClipboardEvent as ReactClipboardEvent, KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent } from "react";
import { NAVETTE_OVERSCAN, VIRTUAL_ROW_THRESHOLD, navetteWindow } from "./virtual-rows";
import { siteColorOf, siteStyle } from "./site-colors";
import {
  ApplyNavetteToPeriod,
  FillNavetteDefaults,
  ListAttendanceHolidays,
  ListNavette,
  OpenNavetteCSVFile,
  SaveNavetteBulk,
  SaveNavetteCSVFile,
} from "../wailsjs/go/main/App";
import { HelpTip } from "./guide/help-tip";
import { t, type MessageKey } from "./i18n";
import { showWarnings } from "./warnings-list";
import { useHourlyGate } from "./hourly-gate";
import { copyText, readClipboardText } from "./system-bridge";

/* ---------- Pure helpers (unit-tested in navette-grid.test.tsx) ---------- */

export const NAVETTE_CODES = [
  { code: "P", key: "P", label: "Présent" },
  { code: "REPO", key: "R", label: "Repos hebdo" },
  { code: "RCP", key: "K", label: "Récupération" },
  { code: "CGE", key: "C", label: "Congé" },
  { code: "JF", key: "J", label: "Jour férié" },
  { code: "CGS", key: "S", label: "Congé sans solde" },
  { code: "MAL", key: "M", label: "Maladie" },
  { code: "ABS", key: "A", label: "Absence" },
  { code: "MAT", key: "T", label: "Maternité" },
  { code: "CN", key: "N", label: "Congé naissance" },
  // Half days (store.NavetteHalfDayCodes): ½ présent + ½ of the second code.
  { code: "P/ABS", key: "1", label: "½ présent · ½ absence" },
  { code: "P/CGE", key: "2", label: "½ présent · ½ congé" },
  { code: "P/CGS", key: "3", label: "½ présent · ½ sans solde" },
  { code: "P/MAL", key: "4", label: "½ présent · ½ maladie" },
] as const;

/** The two halves of each half-day code (store.NavetteHalfDayCodes). */
export const NAVETTE_HALF_DAYS: Record<string, readonly [string, string]> = {
  "P/ABS": ["P", "ABS"],
  "P/CGE": ["P", "CGE"],
  "P/CGS": ["P", "CGS"],
  "P/MAL": ["P", "MAL"],
};

/** Short code shown in a grid cell (P/ABS → P/A): the cell keeps its width. */
const HALF_DAY_SHORT: Record<string, string> = { "P/ABS": "P/A", "P/CGE": "P/C", "P/CGS": "P/S", "P/MAL": "P/M" };
export const navetteCellText = (code: string) => HALF_DAY_SHORT[code] ?? code;

/** CSS class of a code ("/" is not valid in a class name). */
export const navetteCodeClass = (code: string) => `ng-code-${code.replace("/", "-")}`;

/** Legend label of a half-day code in the interface language. */
const HALF_DAY_KEYS: Record<string, MessageKey> = {
  "P/ABS": "ng.half.abs",
  "P/CGE": "ng.half.cge",
  "P/CGS": "ng.half.cgs",
  "P/MAL": "ng.half.mal",
};
export const halfDayLabel = (code: string) => (HALF_DAY_KEYS[code] ? t(HALF_DAY_KEYS[code]) : code);
/** Legend label of any code in the interface language. */
const codeLabel = (code: string) => t((HALF_DAY_KEYS[code] ?? `ng.code.${code}`) as MessageKey);
/** Weekday abbreviation (DIM…SAM, the stored rest-day values) in the interface language. */
/** « AUC »: no weekly rest day (store.RestDayNone), nothing pre-filled as REPO. */
const weekdayLabel = (day: string) => (WEEKDAYS.includes(day) ? t(`ng.wd.${day}` as MessageKey) : day === "AUC" ? t("ng.restNone") : day);

export type NavetteCode = (typeof NAVETTE_CODES)[number]["code"];

export type NavetteCounts = {
  present: number;
  rcp: number;
  cge: number;
  jf: number;
  repos: number;
  cgs: number;
  mal: number;
  abs: number;
  mat?: number;
  cn?: number;
  paidDays: number;
  /** Paid days in half-days (store.NavetteCounts.PaidHalves). */
  paidHalves?: number;
  total: number;
};

export type NavetteGridRow = NavetteCounts & {
  employeeId: string;
  employeeName: string;
  siteId: string;
  restDay: string;
  /** Paid by the day (store.NavetteRow.DailyPaid): paid days not capped at 26. */
  dailyPaid?: boolean;
  days: Record<number, string>;
};

const ALIASES: Record<string, NavetteCode | ""> = {
  "": "",
  P: "P",
  PRESENT: "P",
  REPO: "REPO",
  REPOS: "REPO",
  R: "REPO",
  RCP: "RCP",
  RECP: "RCP",
  RECUP: "RCP",
  RECUPERATION: "RCP",
  CGE: "CGE",
  CONGE: "CGE",
  CP: "CGE",
  JF: "JF",
  FERIE: "JF",
  "JOUR FERIE": "JF",
  CGS: "CGS",
  "CONGE SANS SOLDE": "CGS",
  "SANS SOLDE": "CGS",
  MAL: "MAL",
  MALADIE: "MAL",
  ABS: "ABS",
  ABSENCE: "ABS",
  ABSENT: "ABS",
  MAT: "MAT",
  MATERNITE: "MAT",
  "CONGE MATERNITE": "MAT",
  CN: "CN",
  "CONGE NAISSANCE": "CN",
  "CONGE DE NAISSANCE": "CN",
  NAISSANCE: "CN",
  "P/ABS": "P/ABS",
  "P/A": "P/ABS",
  "1/2 ABS": "P/ABS",
  "½ABS": "P/ABS",
  "½ ABS": "P/ABS",
  "P/CGE": "P/CGE",
  "P/C": "P/CGE",
  "P/CP": "P/CGE",
  "1/2 CGE": "P/CGE",
  "½CGE": "P/CGE",
  "½ CGE": "P/CGE",
  "P/CGS": "P/CGS",
  "P/S": "P/CGS",
  "1/2 CGS": "P/CGS",
  "½CGS": "P/CGS",
  "½ CGS": "P/CGS",
  "P/MAL": "P/MAL",
  "P/M": "P/MAL",
  "1/2 MAL": "P/MAL",
  "½MAL": "P/MAL",
  "½ MAL": "P/MAL",
};

/** Maps spreadsheet spellings to a canonical code; "" for blank, null if unknown. */
export function normalizeNavetteCode(value: string): NavetteCode | "" | null {
  const cleaned = value
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toUpperCase()
    .replace(/[._-]/g, " ")
    .replace(/\s+/g, " ")
    .trim();
  return cleaned in ALIASES ? ALIASES[cleaned] : null;
}

/** Keyboard letter → code (P, R=REPO, C=CGE, J=JF, S=CGS, M=MAL, A=ABS, K=RCP, T=MAT, N=CN; 1–4 = half days). */
export function keyToNavetteCode(key: string | undefined): NavetteCode | null {
  // WebView2 can deliver keydown events with no key (IME, autofill).
  if (!key || key.length !== 1) return null;
  const upper = key.toUpperCase();
  return NAVETTE_CODES.find((c) => c.key === upper)?.code ?? null;
}

/** Splits clipboard TSV (Excel) into a matrix; handles CRLF, quoted cells and the trailing newline. */
export function parseTsv(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') {
        cell += '"';
        i++;
      } else if (ch === '"') quoted = false;
      else cell += ch;
    } else if (ch === '"' && cell === "") quoted = true;
    else if (ch === "\t") {
      row.push(cell);
      cell = "";
    } else if (ch === "\n" || ch === "\r") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = "";
    } else cell += ch;
  }
  if (cell !== "" || row.length) {
    row.push(cell);
    rows.push(row);
  }
  return rows;
}

/** Parses pasted TSV into normalized codes; unknown values are reported in `invalid`. */
export function parseNavettePaste(text: string): { codes: (NavetteCode | "")[][]; invalid: string[] } {
  const invalid: string[] = [];
  const codes = parseTsv(text).map((r) =>
    r.map((value) => {
      const code = normalizeNavetteCode(value);
      if (code === null) {
        invalid.push(value.trim());
        return "";
      }
      return code;
    }),
  );
  return { codes, invalid };
}

/**
 * Mirrors store.SummarizeNavetteDaysFor: PaidDays = P + CGE + JF + RCP + CN, capped
 * at 26 (not capped for an employee paid by the day: every paid day of the
 * month is paid), to the half day (a half-day code counts ½ in each of its
 * two codes). Summed in integer half-days, exposed as days.
 */
export function summarizeNavetteDays(days: Record<number, string>, dailyPaid = false): NavetteCounts {
  const halves = { present: 0, rcp: 0, cge: 0, jf: 0, repos: 0, cgs: 0, mal: 0, abs: 0, mat: 0, cn: 0 };
  const field: Record<string, keyof typeof halves> = {
    P: "present", RCP: "rcp", CGE: "cge", JF: "jf", REPO: "repos", CGS: "cgs", MAL: "mal", ABS: "abs", MAT: "mat", CN: "cn",
  };
  let total = 0;
  for (const code of Object.values(days)) {
    const pair = NAVETTE_HALF_DAYS[code];
    if (pair) {
      halves[field[pair[0]]]++;
      halves[field[pair[1]]]++;
    } else if (field[code]) halves[field[code]] += 2;
    else continue;
    total++;
  }
  const paidHalves = Math.min(halves.present + halves.cge + halves.jf + halves.rcp + halves.cn, 2 * (dailyPaid ? 31 : 26));
  const c = Object.fromEntries(Object.entries(halves).map(([k, v]) => [k, v / 2])) as typeof halves;
  return { ...c, paidDays: paidHalves / 2, paidHalves, total };
}

/** A day count to the half day, with the interface's decimal separator (25,5). */
export const formatNavetteDays = (value: number) =>
  // Latin digits like the rest of the grid; the comma except in English.
  Number.isInteger(value) ? String(value) : String(value).replace(".", document.documentElement.lang.startsWith("en") ? "." : ",");

const WEEKDAYS = ["DIM", "LUN", "MAR", "MER", "JEU", "VEN", "SAM"];

export function navetteWeekday(month: string, day: number): string {
  return WEEKDAYS[new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)) - 1, day).getDay()];
}

/* ---------- Component ---------- */

type Cell = { r: number; c: number };
type Change = { employeeId: string; siteId: string; day: number; code: string };
type UndoEntry = { label: string; changes: Change[] };
type SaveState = "idle" | "pending" | "saving" | "saved" | "error";

const isNative = Boolean((window as unknown as { go?: unknown }).go);
export { NAVETTE_OVERSCAN, navetteWindow };

const friendly = (error: unknown) => String(error).replace(/^Error:\s*/, "");

function withDays(row: NavetteGridRow, days: Record<number, string>): NavetteGridRow {
  return { ...row, days, ...summarizeNavetteDays(days, row.dailyPaid) };
}

type RowProps = {
  row: NavetteGridRow;
  r: number;
  lastDay: number;
  weekdays: string[];
  holidays: Set<number>;
  selFrom: number;
  selTo: number;
  activeC: number;
  /** Frame colour of the row's site. */
  siteColor?: string;
  /** Employee ID hint on the name; off when virtualised (a row unmounted
   * under the pointer left its native tooltip floating, notably in WKWebView). */
  idHint: boolean;
};

const GridRow = memo(function GridRow({ row, r, lastDay, weekdays, holidays, selFrom, selTo, activeC, siteColor, idHint }: RowProps) {
  const cells = [];
  for (let d = 1; d <= lastDay; d++) {
    const code = row.days[d] || "";
    const classes = ["ng-cell"];
    if (code) classes.push(navetteCodeClass(code));
    if (weekdays[d] === row.restDay) classes.push("ng-rest");
    else if (weekdays[d] === "DIM") classes.push("ng-weekend");
    if (holidays.has(d)) classes.push("ng-holiday");
    if (d >= selFrom && d <= selTo) classes.push("ng-selected");
    if (d === activeC) classes.push("ng-active");
    cells.push(
      <td key={d} data-r={r} data-c={d} className={classes.join(" ")} title={NAVETTE_HALF_DAYS[code] ? halfDayLabel(code) : undefined}>
        {navetteCellText(code)}
      </td>,
    );
  }
  return (
    <tr data-row={r} aria-rowindex={r + 3}>
      <th scope="row" className="ng-sticky ng-name site-framed" title={idHint ? row.employeeId : undefined} style={siteColor ? siteStyle(siteColor) : undefined}>
        {row.employeeName}
        <small>{row.siteId}</small>
      </th>
      <td className="ng-sticky ng-restday">{weekdayLabel(row.restDay)}</td>
      {cells}
      <td className="ng-sum ng-sum-strong">{formatNavetteDays(row.present)}</td>
      <td className="ng-sum">{formatNavetteDays(row.rcp)}</td>
      <td className="ng-sum">{formatNavetteDays(row.cge)}</td>
      <td className="ng-sum">{formatNavetteDays(row.jf)}</td>
      <td className="ng-sum">{formatNavetteDays(row.repos)}</td>
      <td className="ng-sum">{formatNavetteDays(row.cgs)}</td>
      <td className="ng-sum">{formatNavetteDays(row.mal)}</td>
      <td className="ng-sum">{formatNavetteDays(row.abs)}</td>
      <td className="ng-sum">{formatNavetteDays(row.mat ?? 0)}</td>
      <td className="ng-sum">{formatNavetteDays(row.cn ?? 0)}</td>
      <td className="ng-sum ng-sum-strong">{formatNavetteDays(row.paidDays)}</td>
      <td className="ng-sum">{row.total}</td>
    </tr>
  );
});

export function NavetteGrid({
  rows,
  onRowsChange,
  month,
  siteId,
  siteLabel,
  notify,
  sites,
  onApplied,
}: {
  rows: NavetteGridRow[];
  onRowsChange: (rows: NavetteGridRow[]) => void;
  month: string;
  siteId: string;
  siteLabel: string;
  notify: (message: string) => void;
  /** Sites with their frame colours (optional: rows fall back to the brand green). */
  sites?: { id: string; color?: string }[];
  /** Called once the paid days were written to the month (payroll reload). */
  onApplied?: () => void;
}) {
  const lastDay = new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)), 0).getDate();
  const weekdays = useMemo(() => {
    const list = [""];
    for (let d = 1; d <= lastDay; d++) list.push(navetteWeekday(month, d));
    return list;
  }, [month, lastDay]);
  const [holidays, setHolidays] = useState<Set<number>>(new Set());
  const [active, setActive] = useState<Cell>({ r: 0, c: 1 });
  const [anchor, setAnchor] = useState<Cell>({ r: 0, c: 1 });
  const [saveState, setSaveState] = useState<SaveState>("idle");
  const [undoStack, setUndoStack] = useState<UndoEntry[]>([]);
  const [busy, setBusy] = useState(false);
  const gridRef = useRef<HTMLDivElement>(null);
  const theadRef = useRef<HTMLTableSectionElement>(null);
  // Half days are version-2 data: blocked (new cells) while an older poste is
  // in the sync group, like hourly pay (hourly-gate.ts); cells already set stay.
  const gate = useHourlyGate();
  const halfBlockedRef = useRef(gate.blocked);
  halfBlockedRef.current = gate.blocked;
  const gatePostes = gate.postes.join(", ");
  const gatePostesRef = useRef(gatePostes);
  const hasHalfDays = useMemo(() => gate.blocked && rows.some((row) => Object.values(row.days).some((code) => Boolean(NAVETTE_HALF_DAYS[code]))), [gate.blocked, rows]);
  gatePostesRef.current = gatePostes;
  const tfootRef = useRef<HTMLTableSectionElement>(null);
  // Virtualised rows above VIRTUAL_ROW_THRESHOLD only: the visible window
  // (+ overscan) is in the DOM, so a 1 500-employee site stays fast. Smaller
  // sites mount every row (nothing to measure, no window to go stale).
  const virtual = rows.length > VIRTUAL_ROW_THRESHOLD;
  const [viewport, setViewport] = useState({ top: 0, height: 600, lead: 0 });
  const [rowHeight, setRowHeight] = useState(27);
  const dragging = useRef(false);
  const pasteHandled = useRef(false);
  const rowsRef = useRef(rows);
  rowsRef.current = rows;
  const pending = useRef(new Map<string, Change>());
  const flushTimer = useRef<number | undefined>(undefined);
  const flushing = useRef<Promise<void>>(Promise.resolve());
  const notifyRef = useRef(notify);
  notifyRef.current = notify;

  const flush = useCallback((): Promise<void> => {
    window.clearTimeout(flushTimer.current);
    flushing.current = flushing.current.then(async () => {
      if (!pending.current.size) return;
      const batch = [...pending.current.values()];
      pending.current.clear();
      if (!isNative) {
        setSaveState("saved");
        return;
      }
      setSaveState("saving");
      try {
        await SaveNavetteBulk(siteId, month, batch.map((c) => ({ ...c, month })) as never);
        setSaveState(pending.current.size ? "pending" : "saved");
      } catch (error) {
        setSaveState("error");
        notifyRef.current(t("ng.navetteNonEnregistree", { error: friendly(error) }));
      }
    });
    return flushing.current;
  }, [month, siteId]);

  const reload = useCallback(async () => {
    if (!isNative) return;
    await flush();
    const fresh = (await ListNavette(siteId, month)) as unknown as NavetteGridRow[];
    onRowsChange(fresh);
    return fresh;
  }, [flush, month, siteId, onRowsChange]);

  // Flush pending edits when the site/month changes or the grid unmounts.
  useEffect(() => () => void flush(), [flush]);

  useEffect(() => {
    reload().catch((error) => notifyRef.current(friendly(error)));
  }, [reload]);

  useEffect(() => {
    if (!isNative) return;
    let cancelled = false;
    ListAttendanceHolidays(month)
      .then((list) => {
        if (cancelled) return;
        setHolidays(new Set((list || []).filter((h) => h.date.startsWith(month)).map((h) => Number(h.date.slice(8, 10)))));
      })
      .catch(() => setHolidays(new Set()));
    return () => {
      cancelled = true;
    };
  }, [month]);

  useEffect(() => {
    const stop = () => {
      dragging.current = false;
    };
    window.addEventListener("mouseup", stop);
    return () => window.removeEventListener("mouseup", stop);
  }, []);

  const headHeight = () => theadRef.current?.offsetHeight ?? 0;
  const readViewport = useCallback(() => {
    const el = gridRef.current;
    if (!el) return;
    const top = Math.max(el.scrollTop - (theadRef.current?.offsetHeight ?? 0), 0);
    setViewport((v) => (v.top === top && v.height === el.clientHeight ? v : { top, height: el.clientHeight, lead: top - v.top }));
  }, []);

  useEffect(() => {
    const el = gridRef.current;
    if (!el || !virtual) return;
    readViewport();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(readViewport);
    observer.observe(el);
    return () => observer.disconnect();
  }, [readViewport, virtual]);

  // Measured when the rows change, not after every scroll render (each read
  // forced a second layout per frame). The average pitch of the mounted rows,
  // not the first row's height: the first row depends on the window, which
  // depends on the row height, so a row that measured differently flipped
  // the height (and the window) on every render. Not a dependency on
  // rowHeight either, so a correction never re-triggers itself.
  useEffect(() => {
    if (!virtual) return;
    const mounted = gridRef.current?.querySelectorAll<HTMLTableRowElement>("tbody tr[data-row]");
    if (!mounted?.length) return;
    const top = mounted[0].getBoundingClientRect().top;
    const bottom = mounted[mounted.length - 1].getBoundingClientRect().bottom;
    const measured = (bottom - top) / mounted.length;
    if (measured > 0) setRowHeight((current) => (Math.abs(measured - current) > 0.5 ? measured : current));
  }, [rows, virtual]);
  const rowHeightRef = useRef(rowHeight);
  rowHeightRef.current = rowHeight;

  // The new row window is committed inside the scroll event, before the frame
  // is painted: deferring it to the next animation frame left blank rows under
  // the header while scrolling fast.
  function onScroll() {
    if (virtual) flushSync(readViewport);
  }

  // Keyboard moves keep the active cell visible (rows may not be rendered yet).
  // Only when the active cell moves: a row-height correction used to pin the
  // scroll back to the active cell (row 0 by default), a jump to the top.
  useEffect(() => {
    const el = gridRef.current;
    if (!el || !rowsRef.current.length) return;
    const head = headHeight();
    const foot = tfootRef.current?.offsetHeight ?? 0;
    // The mounted row's own box when it exists (always, below the threshold).
    const tr = el.querySelector<HTMLTableRowElement>(`tbody tr[data-row="${active.r}"]`);
    const laid = Boolean(tr && tr.offsetHeight > 0);
    const rowHeight = laid ? tr!.offsetHeight : rowHeightRef.current;
    const top = laid ? tr!.offsetTop : head + active.r * rowHeight;
    if (top - head < el.scrollTop) el.scrollTop = top - head;
    else if (top + rowHeight > el.scrollTop + el.clientHeight - foot) el.scrollTop = top + rowHeight - el.clientHeight + foot;
    const td = el.querySelector<HTMLElement>(`td[data-r="${active.r}"][data-c="${active.c}"]`);
    if (td) {
      const sticky = (el.querySelector<HTMLElement>("thead .ng-name")?.offsetWidth ?? 0) + (el.querySelector<HTMLElement>("thead .ng-restday")?.offsetWidth ?? 0);
      if (td.offsetLeft - sticky < el.scrollLeft) el.scrollLeft = td.offsetLeft - sticky;
      else if (td.offsetLeft + td.offsetWidth > el.scrollLeft + el.clientWidth) el.scrollLeft = td.offsetLeft + td.offsetWidth - el.clientWidth;
    }
  }, [active]);

  const rMax = Math.max(rows.length - 1, 0);
  const sel = {
    r1: Math.min(anchor.r, active.r),
    r2: Math.max(anchor.r, active.r),
    c1: Math.min(anchor.c, active.c),
    c2: Math.max(anchor.c, active.c),
  };

  /** Applies cell changes optimistically, queues them for saving and records undo. */
  const applyChanges = useCallback(
    (cells: { r: number; c: number; code: string }[], label: string | null) => {
      const current = rowsRef.current;
      const next = current.slice();
      const undo: Change[] = [];
      const touched = new Map<number, Record<number, string>>();
      let halfRefused = 0;
      for (const { r, c, code } of cells) {
        const row = current[r];
        if (!row || c < 1 || c > lastDay) continue;
        const days = touched.get(r) ?? { ...row.days };
        const prev = days[c] || "";
        if (prev === code) continue;
        if (halfBlockedRef.current && NAVETTE_HALF_DAYS[code]) {
          halfRefused++;
          continue;
        }
        if (code) days[c] = code;
        else delete days[c];
        touched.set(r, days);
        undo.push({ employeeId: row.employeeId, siteId: row.siteId, day: c, code: prev });
        const change = { employeeId: row.employeeId, siteId: row.siteId, day: c, code };
        pending.current.set(`${row.employeeId}|${c}`, change);
      }
      if (halfRefused) notify(t("ng.halfBlocked", { postes: gatePostesRef.current }));
      if (!undo.length) return;
      touched.forEach((days, r) => {
        next[r] = withDays(current[r], days);
      });
      rowsRef.current = next;
      onRowsChange(next);
      if (label) setUndoStack((stack) => [...stack.slice(-19), { label, changes: undo }]);
      setSaveState("pending");
      window.clearTimeout(flushTimer.current);
      flushTimer.current = window.setTimeout(() => void flush(), 500);
    },
    [flush, lastDay, onRowsChange, notify],
  );

  const rowIndex = useCallback((employeeId: string) => rowsRef.current.findIndex((r) => r.employeeId === employeeId), []);

  function undoLast() {
    const entry = undoStack[undoStack.length - 1];
    if (!entry) return;
    setUndoStack((stack) => stack.slice(0, -1));
    applyChanges(
      entry.changes.map((ch) => ({ r: rowIndex(ch.employeeId), c: ch.day, code: ch.code })).filter((x) => x.r >= 0),
      null,
    );
    notify(t("ng.annule", { entryLabel: entry.label }));
  }

  function fillSelection(code: string, label: string) {
    const cells = [];
    for (let r = sel.r1; r <= sel.r2; r++) for (let c = sel.c1; c <= sel.c2; c++) cells.push({ r, c, code });
    applyChanges(cells, label);
  }

  function move(dr: number, dc: number, extend = false) {
    const next = {
      r: Math.min(Math.max(active.r + dr, 0), rMax),
      c: Math.min(Math.max(active.c + dc, 1), lastDay),
    };
    setActive(next);
    if (!extend) setAnchor(next);
  }

  function selectionTsv() {
    const lines = [];
    for (let r = sel.r1; r <= sel.r2; r++) {
      const cells = [];
      for (let c = sel.c1; c <= sel.c2; c++) cells.push(rows[r]?.days[c] || "");
      lines.push(cells.join("\t"));
    }
    return lines.join("\n");
  }

  function pasteText(text: string) {
    const { codes, invalid } = parseNavettePaste(text);
    if (invalid.length) {
      notify(t("ng.codesInconnusIgnores", { slice: [...new Set(invalid)].slice(0, 5).join(", ") }));
      return;
    }
    if (!codes.length) return;
    const cells = [];
    const single = codes.length === 1 && codes[0].length === 1;
    if (single) {
      for (let r = sel.r1; r <= sel.r2; r++) for (let c = sel.c1; c <= sel.c2; c++) cells.push({ r, c, code: codes[0][0] });
    } else {
      codes.forEach((line, dr) => line.forEach((code, dc) => cells.push({ r: sel.r1 + dr, c: sel.c1 + dc, code })));
      const end = { r: Math.min(sel.r1 + codes.length - 1, rMax), c: Math.min(sel.c1 + Math.max(...codes.map((l) => l.length)) - 1, lastDay) };
      setAnchor({ r: sel.r1, c: sel.c1 });
      setActive(end);
    }
    applyChanges(cells, t("ng.undo.paste"));
  }

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (!rows.length) return;
    const mod = event.metaKey || event.ctrlKey;
    if (mod) {
      const key = (event.key ?? "").toLowerCase();
      if (key === "z") {
        event.preventDefault();
        undoLast();
      } else if (key === "c") {
        void copyText(selectionTsv());
      } else if (key === "v") {
        // A paste event fires in browsers; WKWebView refuses « paste » on a
        // non-editable grid, so read the system clipboard if it did not.
        pasteHandled.current = false;
        window.setTimeout(() => {
          if (pasteHandled.current) return;
          readClipboardText().then(pasteText).catch(() => undefined);
        }, 80);
      }
      return;
    }
    const arrows: Record<string, [number, number]> = { ArrowUp: [-1, 0], ArrowDown: [1, 0], ArrowLeft: [0, -1], ArrowRight: [0, 1] };
    if (arrows[event.key]) {
      event.preventDefault();
      move(...arrows[event.key], event.shiftKey);
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      move(event.shiftKey ? -1 : 1, 0);
      return;
    }
    if (event.key === "Tab") {
      event.preventDefault();
      move(0, event.shiftKey ? -1 : 1);
      return;
    }
    if (event.key === "Delete" || event.key === "Backspace") {
      event.preventDefault();
      fillSelection("", t("ng.undo.clear"));
      return;
    }
    if (event.key === "Escape") {
      setAnchor(active);
      return;
    }
    const code = keyToNavetteCode(event.key ?? "");
    if (!code || event.altKey) return;
    event.preventDefault();
    const multi = sel.r1 !== sel.r2 || sel.c1 !== sel.c2;
    if (multi) {
      fillSelection(code, t("ng.undo.fill", { code }));
    } else {
      applyChanges([{ r: active.r, c: active.c, code }], t("ng.undo.type", { code }));
      move(0, 1);
    }
  }

  function cellFromEvent(event: ReactMouseEvent): Cell | null {
    const td = (event.target as HTMLElement).closest("td[data-c]") as HTMLElement | null;
    if (!td) return null;
    return { r: Number(td.dataset.r), c: Number(td.dataset.c) };
  }

  function onMouseDown(event: ReactMouseEvent) {
    const cell = cellFromEvent(event);
    if (!cell) return;
    event.preventDefault();
    gridRef.current?.focus();
    setActive(cell);
    if (!event.shiftKey) setAnchor(cell);
    dragging.current = true;
  }

  function onMouseOver(event: ReactMouseEvent) {
    if (!dragging.current) return;
    const cell = cellFromEvent(event);
    if (cell && (cell.r !== active.r || cell.c !== active.c)) setActive(cell);
  }

  function onCopy(event: ReactClipboardEvent) {
    event.preventDefault();
    event.clipboardData.setData("text/plain", selectionTsv());
  }

  function onPaste(event: ReactClipboardEvent) {
    event.preventDefault();
    pasteHandled.current = true;
    pasteText(event.clipboardData.getData("text/plain"));
  }

  /** Runs a server-side bulk action, reloads and records the difference for undo. */
  async function serverAction(label: string, run: () => Promise<string>) {
    if (!isNative) {
      notify(t("relay.disponibleDansLApplicationDe"));
      return;
    }
    setBusy(true);
    try {
      await flush();
      const before = new Map(rowsRef.current.map((r) => [r.employeeId, r]));
      const message = await run();
      const fresh = (await reload()) || [];
      const changes: Change[] = [];
      for (const row of fresh) {
        const old = before.get(row.employeeId);
        for (let d = 1; d <= lastDay; d++) {
          const prev = old?.days[d] || "";
          if ((row.days[d] || "") !== prev) changes.push({ employeeId: row.employeeId, siteId: row.siteId, day: d, code: prev });
        }
      }
      if (changes.length) setUndoStack((stack) => [...stack.slice(-19), { label, changes }]);
      if (message) notify(message);
    } catch (error) {
      if (!/annul/i.test(String(error))) notify(friendly(error));
    } finally {
      setBusy(false);
    }
  }

  async function applyToPayroll() {
    if (!isNative) {
      notify(t("relay.disponibleDansLApplicationDe"));
      return;
    }
    setBusy(true);
    try {
      await flush();
      const updated = await ApplyNavetteToPeriod(siteId, month);
      notify(t("ng.joursPayesAppliquesALa", { month, updated }));
      onApplied?.();
    } catch (error) {
      notify(friendly(error));
    } finally {
      setBusy(false);
    }
  }

  async function exportCsv() {
    if (!isNative) {
      notify(t("relay.disponibleDansLApplicationDe"));
      return;
    }
    try {
      await flush();
      const path = await SaveNavetteCSVFile(siteId, month);
      notify(t("ng.etatNavetteExporte", { path }));
    } catch (error) {
      if (!/annul/i.test(String(error))) notify(friendly(error));
    }
  }

  const totals = useMemo(() => {
    const t = { present: 0, rcp: 0, cge: 0, jf: 0, repos: 0, cgs: 0, mal: 0, abs: 0, mat: 0, cn: 0, paidDays: 0, total: 0 };
    const perDay = new Array(lastDay + 1).fill(0);
    for (const row of rows) {
      (Object.keys(t) as (keyof typeof t)[]).forEach((k) => {
        t[k] += row[k] ?? 0;
      });
      for (let d = 1; d <= lastDay; d++) {
        if (row.days[d] === "P") perDay[d]++;
        else if (NAVETTE_HALF_DAYS[row.days[d]]) perDay[d] += 0.5;
      }
    }
    return { ...t, perDay };
  }, [rows, lastDay]);

  const saveLabel: Record<SaveState, string> = {
    idle: "",
    pending: t("ng.save.pending"),
    saving: t("ng.save.saving"),
    saved: t("ng.save.saved"),
    error: t("ng.save.error"),
  };
  const lastUndo = undoStack[undoStack.length - 1];
  const days = Array.from({ length: lastDay }, (_, i) => i + 1);
  const win = virtual ? navetteWindow(rows.length, rowHeight, viewport.top, viewport.height, NAVETTE_OVERSCAN, viewport.lead) : { start: 0, end: rows.length };

  return (
    <section className="panel table-panel navette-grid site-frame-top" style={siteId === "ALL" ? undefined : siteStyle(siteColorOf(sites, siteId))}>
      <div className="panel-head">
        <div>
          <h2>{t("ng.title", { month })}</h2>
          <p>
            {t("ng.lead", { site: siteLabel })}
          </p>
        </div>
        <div className="table-actions">
          <span className={`ng-save ng-save-${saveState}`} role="status">{saveLabel[saveState]}</span>
        </div>
      </div>
      <div className="ng-toolbar">
        <button type="button" className="button secondary" disabled={busy} onClick={() => serverAction(t("ng.undo.fillPresence"), async () => {
          const filled = await FillNavetteDefaults(siteId, month, "");
          return t("ng.filledDays", { count: filled });
        })}>
          {t("ng.fillPresence")}
        </button>
        <button type="button" className="button primary" disabled={busy} onClick={applyToPayroll}>
          {t("ng.appliquerALaPaie")}
        </button>
        <button type="button" className="button secondary" disabled={busy} onClick={exportCsv}>
          {t("ng.exporterCsv")}
        </button>
        <button type="button" className="button secondary" disabled={busy} onClick={async () => {
          // Unrecognised names: a count here, the list behind « Voir le détail ».
          let unmatched: string[] = [];
          let summary = "";
          await serverAction(t("ng.importerCsv"), async () => {
            const result = await OpenNavetteCSVFile(siteId, month);
            unmatched = result.unmatched ?? [];
            summary = t("ng.salarieSCaseSImportes", { rows: result.rows, cells: result.cells, unmatched: unmatched.length ? t("ng.nonReconnus", { slice: unmatched.length }) : "" });
            return summary;
          });
          if (unmatched.length) showWarnings({ text: summary, items: unmatched.map((name) => ({ employee: name, reason: t("ng.unmatchedReason") })) });
        }}>
          {t("ng.importerCsv")}
        </button>
        <button type="button" className="button secondary" disabled={busy || !lastUndo} onClick={undoLast} title={t("ng.ctrlZ")}>
          {lastUndo ? t("ng.undoLabel", { label: lastUndo.label }) : t("ng.undo")}
        </button>
      </div>
      <div className="ng-legend" aria-label={t("ng.legendeDesCodes")}>
        {NAVETTE_CODES.map(({ code, key }) => (
          <button key={code} type="button" className={`ng-chip ${navetteCodeClass(code)}`} title={t("ng.keyHint", { key })} disabled={gate.blocked && Boolean(NAVETTE_HALF_DAYS[code])} onClick={() => fillSelection(code, t("ng.undo.fill", { code }))}>
            <strong>{navetteCellText(code)}</strong> {codeLabel(code)} <kbd>{key}</kbd>
          </button>
        ))}
        <HelpTip topic="navette" />
        <button type="button" className="ng-chip" onClick={() => fillSelection("", t("ng.undo.clear"))}>
          {t("ng.clear")} <kbd>{t("ng.suppr")}</kbd>
        </button>
      </div>
      {gate.blocked && (
        <p className="form-warning ng-gate-note" role="note">
          {t(hasHalfDays ? "ng.halfKept" : "ng.halfBlocked", { postes: gatePostes })}
        </p>
      )}
      <div
        ref={gridRef}
        className="ng-scroll"
        tabIndex={0}
        role="grid"
        aria-label={t("ng.grilleNavette")}
        onKeyDown={onKeyDown}
        onMouseDown={onMouseDown}
        onMouseOver={onMouseOver}
        onCopy={onCopy}
        onPaste={onPaste}
        onScroll={onScroll}
        aria-rowcount={rows.length + 2}
      >
        <table className="ng-table">
          <thead ref={theadRef}>
            <tr className="ng-weekdays">
              <th className="ng-sticky ng-name" rowSpan={2}>{t("ng.nameHeader")}</th>
              <th className="ng-sticky ng-restday" rowSpan={2}>{t("ng.jrRepos")}</th>
              {days.map((d) => (
                <th key={d} className={weekdays[d] === "DIM" ? "ng-weekend" : holidays.has(d) ? "ng-holiday" : ""}>{weekdayLabel(weekdays[d])}</th>
              ))}
              <th colSpan={12} className="ng-sum-head">{t("ng.etatSynthese")}</th>
            </tr>
            <tr className="ng-days">
              {days.map((d) => (
                <th key={d} className={holidays.has(d) ? "ng-holiday" : weekdays[d] === "DIM" ? "ng-weekend" : ""}>{d}</th>
              ))}
              <th title={t("ng.nombreDeJoursPresentsP")}>{t("ng.nbJ")}</th>
              <th>RCP</th>
              <th>CGE</th>
              <th>JF</th>
              <th>{t("ng.repos")}</th>
              <th>CGS</th>
              <th>MAL</th>
              <th>ABS</th>
              <th>MAT</th>
              <th>CN</th>
              <th title={t("ng.pCgeJfRcpCn")}>{t("ng.payes")}</th>
              <th>{t("app.total")}</th>
            </tr>
          </thead>
          <tbody>
            {win.start > 0 && (
              <tr className="ng-spacer" aria-hidden="true">
                <td colSpan={lastDay + 14} style={{ height: win.start * rowHeight }} />
              </tr>
            )}
            {rows.slice(win.start, win.end).map((row, i) => {
              const r = win.start + i;
              const inRows = r >= sel.r1 && r <= sel.r2;
              return (
                <GridRow
                  key={row.employeeId}
                  row={row}
                  r={r}
                  lastDay={lastDay}
                  weekdays={weekdays}
                  holidays={holidays}
                  selFrom={inRows ? sel.c1 : -1}
                  selTo={inRows ? sel.c2 : -1}
                  activeC={r === active.r ? active.c : -1}
                  siteColor={sites ? siteColorOf(sites, row.siteId) : undefined}
                  idHint={!virtual}
                />
              );
            })}
            {win.end < rows.length && (
              <tr className="ng-spacer" aria-hidden="true">
                <td colSpan={lastDay + 14} style={{ height: (rows.length - win.end) * rowHeight }} />
              </tr>
            )}
            {!rows.length && (
              <tr>
                <td colSpan={lastDay + 14} className="ng-empty">{t("ng.aucunSalariePourCeSite")}</td>
              </tr>
            )}
          </tbody>
          {rows.length > 0 && (
            <tfoot ref={tfootRef}>
              <tr>
                <th className="ng-sticky ng-name">{t("ng.totalRow", { count: rows.length })}</th>
                <td className="ng-sticky ng-restday" />
                {days.map((d) => (
                  <td key={d} className="ng-total-day" title={t("ng.presentsP")}>{totals.perDay[d] ? formatNavetteDays(totals.perDay[d]) : ""}</td>
                ))}
                <td className="ng-sum ng-sum-strong">{formatNavetteDays(totals.present)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.rcp)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.cge)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.jf)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.repos)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.cgs)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.mal)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.abs)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.mat)}</td>
                <td className="ng-sum">{formatNavetteDays(totals.cn)}</td>
                <td className="ng-sum ng-sum-strong">{formatNavetteDays(totals.paidDays)}</td>
                <td className="ng-sum">{totals.total}</td>
              </tr>
            </tfoot>
          )}
        </table>
      </div>
    </section>
  );
}
