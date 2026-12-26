// Fiche collaborateur « Journal »: one employee's Journal de pointage (the
// navette), one month at a time as a Monday-first calendar, editable in place
// with the navette grid's codes, keys, half-day gate and save call
// (SaveNavetteBulk), plus his « État navette » for the month.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ClipboardEvent as ReactClipboardEvent, KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent } from "react";
import { GetEmployeeNavette, ListAttendanceHolidays, SaveNavetteBulk } from "../wailsjs/go/main/App";
import type { Employee } from "./employee-validation";
import { useHourlyGate } from "./hourly-gate";
import { copyText, readClipboardText } from "./system-bridge";
import { formatMonth, intlLocale, isRTL, t, type MessageKey } from "./i18n";
import { translateError } from "./i18n/errors";
import {
  NAVETTE_CODES,
  NAVETTE_HALF_DAYS,
  formatNavetteDays,
  halfDayLabel,
  keyToNavetteCode,
  navetteCellText,
  navetteCodeClass,
  navetteWeekday,
  parseNavettePaste,
  summarizeNavetteDays,
  type NavetteCounts,
} from "./navette-grid";
import { ENGINE_RULES } from "./rules/engine-values.generated";
import "./employee-journal.css";

/** GetEmployeeNavette (store.EmployeeNavette). */
export type EmployeeNavette = {
  row: { employeeId: string; employeeName: string; siteId: string; restDay: string; dailyPaid?: boolean; days: Record<number, string> } & NavetteCounts;
  /** "" (no pay month), "draft" or "closed". */
  periodStatus: string;
  payrollRead: boolean;
  inPeriod: boolean;
  payrollHalves: number;
  hourlyPaid: boolean;
  hoursHundredths: number;
  hoursTyped: boolean;
};

type SaveState = "idle" | "pending" | "saving" | "saved" | "error";
type DayChange = { month: string; day: number; code: string };
/** A queued day, with the employee and site it belongs to (saved there even after the fiche changes). */
type Change = DayChange & { employeeId: string; siteId: string };
type UndoEntry = { month: string; changes: DayChange[] };
const pendingKey = (c: Change) => `${c.employeeId}|${c.month}|${c.day}`;

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

/** Monday-first week, as the stored weekday values (navette-grid WEEKDAYS). */
const WEEK = ["LUN", "MAR", "MER", "JEU", "VEN", "SAM", "DIM"] as const;

export const monthOf = (date: Date) => `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, "0")}`;

export function shiftMonth(month: string, delta: number): string {
  const [year, mon] = month.split("-").map(Number);
  return monthOf(new Date(year, mon - 1 + delta, 1));
}

export const daysInMonth = (month: string) => new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)), 0).getDate();

/**
 * The calendar's 42 slots (6 weeks × 7, Monday first): the day number, or 0
 * outside the month. Always 6 weeks, so switching months never moves the page.
 */
export function calendarSlots(month: string): number[] {
  const first = new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)) - 1, 1).getDay();
  const lead = (first + 6) % 7;
  const last = daysInMonth(month);
  return Array.from({ length: 42 }, (_, i) => (i - lead + 1 >= 1 && i - lead + 1 <= last ? i - lead + 1 : 0));
}

/**
 * Normal hours paid to an hourly employee: the hours typed on the month,
 * otherwise the paid days on the 191-hour month (payroll.Employee.HoursHundredths:
 * 26 days = 191 h, a half day = 191/52 h).
 */
export function hourlyHours(paidHalves: number, typedHundredths?: number): number {
  if (typedHundredths && typedHundredths > 0) return typedHundredths / 100;
  const { standardMonthlyHours: hours, standardMonthlyDays: days } = ENGINE_RULES.workTime;
  const halves = Math.min(Math.max(paidHalves, 0), 2 * days);
  return Math.round((hours * 100 * halves) / (2 * days)) / 100;
}

const halfDayCount = (days: Record<number, string>) => Object.values(days).filter((code) => Boolean(NAVETTE_HALF_DAYS[code])).length;

const codeLabel = (code: string) => (NAVETTE_HALF_DAYS[code] ? halfDayLabel(code) : t(`ng.code.${code}` as MessageKey));

/** Browser demo (no backend): a plausible month for a screenshot. */
function demoJournal(employee: Employee, month: string): EmployeeNavette {
  const restDay = (employee.restDay || "DIM").toUpperCase().slice(0, 3);
  const days: Record<number, string> = {};
  const today = new Date();
  const current = monthOf(today);
  const last = month === current ? today.getDate() : month < current ? daysInMonth(month) : 0;
  for (let d = 1; d <= last; d++) days[d] = navetteWeekday(month, d) === restDay ? "REPO" : d % 11 === 0 ? "P/CGE" : d % 13 === 0 ? "ABS" : "P";
  const dailyPaid = Boolean(employee.dailyPaid);
  const counts = summarizeNavetteDays(days, dailyPaid);
  return {
    row: { employeeId: employee.id, employeeName: `${employee.firstName} ${employee.lastName}`.trim(), siteId: employee.siteId || "SITE-01", restDay, dailyPaid, days, ...counts },
    periodStatus: month < current ? "closed" : month === current ? "draft" : "",
    payrollRead: month <= current,
    inPeriod: month <= current,
    payrollHalves: month < current ? (counts.paidHalves ?? 0) : Math.max((counts.paidHalves ?? 0) - 2, 0),
    hourlyPaid: Boolean(employee.hourlyPaid),
    hoursHundredths: 0,
    hoursTyped: false,
  };
}

export function EmployeeJournal({ employee }: { employee: Employee }) {
  const [month, setMonth] = useState(() => monthOf(new Date()));
  // The month the journal was read for: a month still loading is read-only.
  const [journal, setJournal] = useState<(EmployeeNavette & { month: string }) | null>(null);
  const [loadError, setLoadError] = useState("");
  const [holidays, setHolidays] = useState<Map<number, string>>(new Map());
  const [active, setActive] = useState(1);
  const [anchor, setAnchor] = useState(1);
  const [saveState, setSaveState] = useState<SaveState>("idle");
  const [saveError, setSaveError] = useState("");
  const [notice, setNotice] = useState("");
  const [undoStack, setUndoStack] = useState<UndoEntry[]>([]);
  const gate = useHourlyGate();
  const gridRef = useRef<HTMLDivElement>(null);
  const journalRef = useRef(journal);
  journalRef.current = journal;
  const pending = useRef(new Map<string, Change>());
  const flushTimer = useRef<number | undefined>(undefined);
  const flushing = useRef<Promise<void>>(Promise.resolve());
  /** A save failed: its days are queued again and the error stays shown. */
  const unsaved = useRef(false);
  const dragging = useRef(false);
  const pasteHandled = useRef(false);
  const loadSeq = useRef(0);
  const rtl = isRTL();
  const employeeRef = useRef(employee);
  employeeRef.current = employee;

  const lastDay = daysInMonth(month);
  const slots = useMemo(() => calendarSlots(month), [month]);
  const loaded = journal?.month === month ? journal : null;
  const closed = loaded?.periodStatus === "closed";
  const readOnly = !loaded || closed;
  const siteId = journal?.row.siteId || employee.siteId || "";

  /**
   * Saves the queued days, one call per employee and month, in order
   * (SaveNavetteBulk, like the grid). A failed call puts its days back in the
   * queue (unless edited again meanwhile: the newer value is queued) and the
   * error stays shown until a save including them succeeds.
   */
  const flush = useCallback((): Promise<void> => {
    window.clearTimeout(flushTimer.current);
    flushing.current = flushing.current.then(async () => {
      if (!pending.current.size) return;
      const batch = [...pending.current.values()];
      pending.current.clear();
      if (!isNative()) {
        setSaveState("saved");
        return;
      }
      if (!unsaved.current) setSaveState("saving");
      const groups = new Map<string, Change[]>();
      for (const change of batch) {
        const group = `${change.employeeId}|${change.siteId}|${change.month}`;
        groups.set(group, [...(groups.get(group) ?? []), change]);
      }
      let failure: unknown = null;
      for (const changes of groups.values()) {
        const { employeeId, siteId: changeSite, month: changeMonth } = changes[0];
        try {
          await SaveNavetteBulk(
            changeSite,
            changeMonth,
            changes.map((c) => ({ siteId: changeSite, month: changeMonth, employeeId, day: c.day, code: c.code })) as never,
          );
        } catch (error) {
          failure = error;
          for (const change of changes) {
            const key = pendingKey(change);
            if (!pending.current.has(key)) pending.current.set(key, change);
          }
        }
      }
      if (failure !== null) {
        unsaved.current = true;
        setSaveState("error");
        setSaveError(translateError(failure));
        return;
      }
      unsaved.current = false;
      setSaveError("");
      setSaveState(pending.current.size ? "pending" : "saved");
    });
    return flushing.current;
  }, []);

  // Pending days are saved before the month changes and when the tab closes.
  useEffect(() => () => void flush(), [flush, employee.id]);

  useEffect(() => {
    const seq = ++loadSeq.current;
    setLoadError("");
    setUndoStack([]);
    if (!isNative()) {
      setJournal({ ...demoJournal(employeeRef.current, month), month });
      setHolidays(new Map());
      return;
    }
    void (async () => {
      await flushing.current;
      try {
        const fresh = (await GetEmployeeNavette(employee.id, month)) as unknown as EmployeeNavette;
        if (seq !== loadSeq.current) return;
        // Days still queued (a failed save) are shown as queued, not as read.
        const days = { ...(fresh.row.days ?? {}) };
        let overlaid = false;
        for (const change of pending.current.values()) {
          if (change.employeeId !== employee.id || change.month !== month) continue;
          overlaid = true;
          if (change.code) days[change.day] = change.code;
          else delete days[change.day];
        }
        const row = overlaid ? { ...fresh.row, days, ...summarizeNavetteDays(days, fresh.row.dailyPaid) } : { ...fresh.row, days };
        setJournal({ ...fresh, month, row });
      } catch (error) {
        if (seq !== loadSeq.current) return;
        setJournal(null);
        setLoadError(translateError(error));
      }
    })();
    ListAttendanceHolidays(month)
      .then((list) => {
        if (seq !== loadSeq.current) return;
        setHolidays(new Map((list || []).filter((h) => h.date.startsWith(month)).map((h) => [Number(h.date.slice(8, 10)), h.name])));
      })
      .catch(() => seq === loadSeq.current && setHolidays(new Map()));
  }, [employee.id, month]);

  useEffect(() => {
    const stop = () => {
      dragging.current = false;
    };
    window.addEventListener("mouseup", stop);
    return () => window.removeEventListener("mouseup", stop);
  }, []);

  const days = useMemo(() => loaded?.row.days ?? {}, [loaded]);
  const dailyPaid = Boolean(loaded?.row.dailyPaid);
  const counts = useMemo(() => summarizeNavetteDays(days, dailyPaid), [days, dailyPaid]);
  const selFrom = Math.min(anchor, active);
  const selTo = Math.max(anchor, active);

  /** Applies day changes optimistically and queues them (the grid's applyChanges). */
  const applyChanges = useCallback(
    (cells: { day: number; code: string }[], record: boolean) => {
      const current = journalRef.current;
      if (!current || current.month !== month || current.periodStatus === "closed") return;
      const next = { ...current.row.days };
      const undo: DayChange[] = [];
      const changeSite = current.row.siteId || employeeRef.current.siteId || "";
      let halfRefused = 0;
      for (const { day, code } of cells) {
        if (day < 1 || day > lastDay) continue;
        const prev = next[day] || "";
        if (prev === code) continue;
        if (gate.blocked && NAVETTE_HALF_DAYS[code]) {
          halfRefused++;
          continue;
        }
        if (code) next[day] = code;
        else delete next[day];
        undo.push({ month, day, code: prev });
        const change = { month, day, code, employeeId: current.row.employeeId || employeeRef.current.id, siteId: changeSite };
        pending.current.set(pendingKey(change), change);
      }
      setNotice(halfRefused ? t("ng.halfBlocked", { postes: gate.postes.join(", ") }) : "");
      if (!undo.length) return;
      const updated = { ...current, row: { ...current.row, days: next, ...summarizeNavetteDays(next, current.row.dailyPaid) } };
      journalRef.current = updated;
      setJournal(updated);
      if (record) setUndoStack((stack) => [...stack.slice(-19), { month, changes: undo }]);
      setSaveState(unsaved.current ? "error" : "pending");
      window.clearTimeout(flushTimer.current);
      flushTimer.current = window.setTimeout(() => void flush(), 500);
    },
    [flush, gate.blocked, gate.postes, lastDay, month],
  );

  function fillSelection(code: string) {
    const cells = [];
    for (let day = selFrom; day <= selTo; day++) cells.push({ day, code });
    applyChanges(cells, true);
  }

  function undoLast() {
    const entry = undoStack[undoStack.length - 1];
    if (!entry || entry.month !== month) return;
    setUndoStack((stack) => stack.slice(0, -1));
    applyChanges(entry.changes, false);
  }

  function move(delta: number, extend = false) {
    const next = Math.min(Math.max(active + delta, 1), lastDay);
    setActive(next);
    if (!extend) setAnchor(next);
  }

  function selectionText() {
    const codes = [];
    for (let day = selFrom; day <= selTo; day++) codes.push(days[day] || "");
    return codes.join("\t");
  }

  function pasteText(text: string) {
    if (readOnly) return;
    const { codes, invalid } = parseNavettePaste(text);
    if (invalid.length) {
      setNotice(t("ng.codesInconnusIgnores", { slice: [...new Set(invalid)].slice(0, 5).join(", ") }));
      return;
    }
    const flat = codes.flat();
    if (!flat.length) return;
    if (flat.length === 1) fillSelection(flat[0]);
    else applyChanges(flat.map((code, i) => ({ day: selFrom + i, code })), true);
  }

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    const key = event.key ?? "";
    if (event.metaKey || event.ctrlKey) {
      const lower = key.toLowerCase();
      if (lower === "z" && !readOnly) {
        event.preventDefault();
        undoLast();
      } else if (lower === "c") {
        void copyText(selectionText());
      } else if (lower === "v" && !readOnly) {
        // WKWebView refuses « paste » on a non-editable calendar: read the
        // system clipboard when no paste event arrived.
        pasteHandled.current = false;
        window.setTimeout(() => {
          if (pasteHandled.current) return;
          readClipboardText().then(pasteText).catch(() => undefined);
        }, 80);
      }
      return;
    }
    // The calendar mirrors in Arabic: the left arrow goes to the next day there.
    const side = rtl ? -1 : 1;
    const arrows: Record<string, number> = { ArrowLeft: -side, ArrowRight: side, ArrowUp: -7, ArrowDown: 7 };
    if (arrows[key]) {
      event.preventDefault();
      move(arrows[key], event.shiftKey);
      return;
    }
    if (key === "Enter" || key === "Tab") {
      event.preventDefault();
      move(event.shiftKey ? -1 : 1);
      return;
    }
    if (key === "Home" || key === "End") {
      event.preventDefault();
      move(key === "Home" ? -lastDay : lastDay, event.shiftKey);
      return;
    }
    if (key === "Escape") {
      setAnchor(active);
      return;
    }
    if (readOnly) return;
    if (key === "Delete" || key === "Backspace") {
      event.preventDefault();
      fillSelection("");
      return;
    }
    const code = keyToNavetteCode(key);
    if (!code || event.altKey) return;
    event.preventDefault();
    if (selFrom !== selTo) fillSelection(code);
    else {
      applyChanges([{ day: active, code }], true);
      move(1);
    }
  }

  function dayFromEvent(event: ReactMouseEvent): number {
    const cell = (event.target as HTMLElement).closest<HTMLElement>("[data-day]");
    return cell ? Number(cell.dataset.day) : 0;
  }

  function onMouseDown(event: ReactMouseEvent) {
    const day = dayFromEvent(event);
    if (!day) return;
    event.preventDefault();
    gridRef.current?.focus();
    setActive(day);
    if (!event.shiftKey) setAnchor(day);
    dragging.current = true;
  }

  function onMouseOver(event: ReactMouseEvent) {
    if (!dragging.current) return;
    const day = dayFromEvent(event);
    if (day && day !== active) setActive(day);
  }

  function onCopy(event: ReactClipboardEvent) {
    event.preventDefault();
    event.clipboardData.setData("text/plain", selectionText());
  }

  function onPaste(event: ReactClipboardEvent) {
    event.preventDefault();
    pasteHandled.current = true;
    pasteText(event.clipboardData.getData("text/plain"));
  }

  function goMonth(next: string) {
    void flush();
    setMonth(next);
    setActive(1);
    setAnchor(1);
    setNotice("");
  }

  const today = new Date();
  const todayDay = monthOf(today) === month ? today.getDate() : 0;
  const restDay = loaded?.row.restDay || "DIM";
  const dateFormat = useMemo(() => new Intl.DateTimeFormat(intlLocale(), { weekday: "long", day: "numeric", month: "long" }), [rtl]);
  const hasHalfDays = gate.blocked && halfDayCount(days) > 0;
  const lastUndo = undoStack[undoStack.length - 1];

  const saveText: Record<SaveState, string> = {
    idle: "",
    pending: t("ef.journal.save.pending"),
    saving: t("ef.journal.save.saving"),
    saved: t("ef.journal.save.saved"),
    error: t("ef.journal.save.error", { error: saveError }),
  };
  const statusText = closed
    ? t("ef.journal.closed")
    : loaded?.periodStatus === "draft"
      ? t("ef.journal.draft")
      : loaded
        ? t("ef.journal.noPeriod")
        : "";

  // État navette: the grid's « État synthèse » for this employee, live.
  const summary: { key: string; label: string; value: string; strong?: boolean }[] = [
    { key: "present", label: t("ng.code.P"), value: formatNavetteDays(counts.present), strong: true },
    { key: "half", label: t("ef.journal.halfDays"), value: String(halfDayCount(days)) },
    { key: "abs", label: t("ng.code.ABS"), value: formatNavetteDays(counts.abs) },
    { key: "cge", label: t("ng.code.CGE"), value: formatNavetteDays(counts.cge) },
    { key: "cgs", label: t("ng.code.CGS"), value: formatNavetteDays(counts.cgs) },
    { key: "mal", label: t("ng.code.MAL"), value: formatNavetteDays(counts.mal) },
    { key: "rcp", label: t("ng.code.RCP"), value: formatNavetteDays(counts.rcp) },
    { key: "jf", label: t("ng.code.JF"), value: formatNavetteDays(counts.jf) },
    { key: "repos", label: t("ng.code.REPO"), value: formatNavetteDays(counts.repos) },
    { key: "mat", label: t("ng.code.MAT"), value: formatNavetteDays(counts.mat ?? 0) },
    { key: "cn", label: t("ng.code.CN"), value: formatNavetteDays(counts.cn ?? 0) },
    { key: "total", label: t("ef.journal.entered", { days: lastDay }), value: `${counts.total} / ${lastDay}` },
    { key: "paid", label: t("ef.journal.paid"), value: formatNavetteDays(counts.paidDays), strong: true },
  ];
  const hourly = loaded ? (loaded.inPeriod ? loaded.hourlyPaid : Boolean(employee.hourlyPaid)) : false;
  const hoursTyped = Boolean(loaded?.inPeriod && loaded.hoursTyped);
  if (hourly) {
    summary.push({
      key: "hours",
      label: t(hoursTyped ? "ef.journal.hoursTyped" : "ef.journal.hoursFromDays"),
      value: formatNavetteDays(hourlyHours(counts.paidHalves ?? Math.round(counts.paidDays * 2), hoursTyped ? loaded?.hoursHundredths : 0)),
      strong: true,
    });
  }

  let payrollLine = "";
  let payrollState = "none";
  if (loaded?.payrollRead) {
    if (!loaded.inPeriod) payrollLine = t("ef.journal.notInPeriod");
    else if (counts.total === 0) payrollLine = t("ef.journal.nothingToApply", { days: formatNavetteDays(loaded.payrollHalves / 2) });
    else if (loaded.payrollHalves === (counts.paidHalves ?? counts.paidDays * 2)) {
      payrollLine = t("ef.journal.applied", { days: formatNavetteDays(loaded.payrollHalves / 2) });
      payrollState = "ok";
    } else {
      payrollLine = t(closed ? "ef.journal.closedDiffers" : "ef.journal.notApplied", {
        payroll: formatNavetteDays(loaded.payrollHalves / 2),
        navette: formatNavetteDays(counts.paidDays),
      });
      payrollState = "warn";
    }
  } else if (loaded && !loaded.periodStatus) payrollLine = t("ef.journal.noPeriod");

  return (
    <section className="navette-grid ej-journal" aria-label={t("ef.journal.title")}>
      <header className="ej-head">
        <div className="ej-switch">
          <button type="button" className="button secondary ej-btn" onClick={() => goMonth(shiftMonth(month, -1))}>
            {t("ef.journal.prev")}
          </button>
          <h3 className="ej-month" aria-live="polite">{formatMonth(month)}</h3>
          <button type="button" className="button secondary ej-btn" onClick={() => goMonth(shiftMonth(month, 1))}>
            {t("ef.journal.next")}
          </button>
          <button type="button" className="button secondary ej-btn" disabled={month === monthOf(new Date())} onClick={() => goMonth(monthOf(new Date()))}>
            {t("ef.journal.current")}
          </button>
        </div>
        <span className={`ej-status ej-status-${closed ? "closed" : loaded?.periodStatus || "none"}`}>{statusText}</span>
      </header>

      <div className="ej-body">
        <div className="ej-cal-col">
          <div className="ng-legend ej-legend" aria-label={t("ng.legendeDesCodes")}>
            {NAVETTE_CODES.map(({ code, key }) => (
              <button
                key={code}
                type="button"
                className={`ng-chip ej-chip ${navetteCodeClass(code)}`}
                title={`${codeLabel(code)} · ${t("ng.keyHint", { key })}`}
                disabled={readOnly || (gate.blocked && Boolean(NAVETTE_HALF_DAYS[code]))}
                onClick={() => fillSelection(code)}
              >
                {navetteCellText(code)} <kbd>{key}</kbd>
              </button>
            ))}
            <button type="button" className="ng-chip ej-chip" disabled={readOnly} onClick={() => fillSelection("")}>
              {t("ng.clear")} <kbd>{t("ng.suppr")}</kbd>
            </button>
            <button type="button" className="ng-chip ej-chip" disabled={readOnly || !lastUndo} onClick={undoLast} title={t("ng.ctrlZ")}>
              {t("ef.journal.undo")}
            </button>
          </div>

          <div
            ref={gridRef}
            className={`ej-cal${readOnly ? " ej-readonly" : ""}`}
            role="grid"
            aria-readonly={readOnly}
            aria-label={t("ef.journal.calendar", { month: formatMonth(month) })}
            tabIndex={0}
            onKeyDown={onKeyDown}
            onMouseDown={onMouseDown}
            onMouseOver={onMouseOver}
            onCopy={onCopy}
            onPaste={onPaste}
          >
            <div className="ej-row" role="row">
              {WEEK.map((wd) => (
                <div key={wd} role="columnheader" className={`ej-wd${wd === "SAM" || wd === "DIM" ? " ej-weekend" : ""}${wd === restDay ? " ej-rest" : ""}`}>
                  {t(`ng.wd.${wd}` as MessageKey)}
                </div>
              ))}
            </div>
            {[0, 1, 2, 3, 4, 5].map((week) => (
              <div key={week} className="ej-row" role="row">
                {slots.slice(week * 7, week * 7 + 7).map((day, i) => {
                  if (!day) return <div key={`x${i}`} role="gridcell" aria-disabled="true" className="ej-day ej-out" />;
                  const code = days[day] || "";
                  const wd = WEEK[i];
                  const holiday = holidays.get(day);
                  const classes = ["ej-day"];
                  if (code) classes.push(navetteCodeClass(code));
                  if (wd === restDay) classes.push("ej-rest");
                  else if (wd === "SAM" || wd === "DIM") classes.push("ej-weekend");
                  if (holiday) classes.push("ej-holiday");
                  if (day === todayDay) classes.push("ej-today");
                  if (day >= selFrom && day <= selTo) classes.push("ej-selected");
                  if (day === active) classes.push("ej-active");
                  const date = dateFormat.format(new Date(Number(month.slice(0, 4)), Number(month.slice(5, 7)) - 1, day));
                  const parts = [date, code ? codeLabel(code) : t("ef.journal.empty")];
                  if (holiday) parts.push(t("ef.journal.holiday", { name: holiday }));
                  if (wd === restDay) parts.push(t("ef.journal.restDay"));
                  if (day === todayDay) parts.push(t("ef.journal.today"));
                  return (
                    <div key={day} role="gridcell" data-day={day} className={classes.join(" ")} aria-selected={day >= selFrom && day <= selTo} aria-label={parts.join(" · ")} title={parts.slice(1).join(" · ")}>
                      <span className="ej-num">{day}</span>
                      <span className="ej-code">{navetteCellText(code)}</span>
                    </div>
                  );
                })}
              </div>
            ))}
          </div>

          <p className={`ej-line${saveState === "error" || loadError ? " ej-line-error" : ""}`} role="status">
            {loadError ? t("ef.journal.loadError", { error: loadError }) : notice || saveText[saveState] || (closed ? t("ef.journal.closedHint") : t("ef.journal.keysHint"))}
          </p>
          {gate.blocked && <p className="ej-line ej-gate">{t(hasHalfDays ? "ng.halfKept" : "ng.halfBlocked", { postes: gate.postes.join(", ") })}</p>}
        </div>

        <aside className="ej-state" aria-label={t("ef.journal.state")}>
          <h4>{t("ef.journal.state")}</h4>
          <dl>
            {summary.map((item) => (
              <div key={item.key} className={`ej-kv${item.strong ? " ej-strong" : ""}`} data-key={item.key}>
                <dt>{item.label}</dt>
                <dd>{item.value}</dd>
              </div>
            ))}
          </dl>
          <h4>{t("ef.journal.payroll")}</h4>
          <p className={`ej-payroll ej-payroll-${payrollState}`} data-testid="ej-payroll">{payrollLine || "—"}</p>
        </aside>
      </div>
    </section>
  );
}
