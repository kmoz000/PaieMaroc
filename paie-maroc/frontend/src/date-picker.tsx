import {useEffect, useId, useMemo, useRef, useState} from "react";
import { intlLocale, t, useLocale } from "./i18n";
import type { RuleId } from "./rules/legal-catalog";
import { FieldLabel } from "./rules/rule-field";
import { useFloatingPlacement } from "./floating-place";

type PickerProps = {
  label: string;
  value: string;
  set: (value: string) => void;
  compact?: boolean;
  required?: boolean;
  min?: string;
  max?: string;
  /** Form field name (deep links from the notifications centre focus it). */
  name?: string;
};

// Month and weekday names in the interface language (Intl; French gives
// « janvier », « janv. », « L M M J V S D » as before). Weeks start on Monday.
function calendarNames() {
  const locale = intlLocale();
  const month = (style: "long" | "short") => {
    const format = new Intl.DateTimeFormat(locale, { month: style, timeZone: "UTC" });
    return Array.from({ length: 12 }, (_, index) => format.format(Date.UTC(2024, index, 1)));
  };
  const weekday = new Intl.DateTimeFormat(locale, { weekday: "narrow", timeZone: "UTC" });
  // 2024-01-01 is a Monday.
  const days = Array.from({ length: 7 }, (_, index) => weekday.format(Date.UTC(2024, 0, 1 + index)));
  return { monthNames: month("long"), monthShort: month("short"), weekDays: days };
}

function pad(value: number): string {
  return String(value).padStart(2, "0");
}

function localISO(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

function dateFromISO(value: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const date = new Date(year, month - 1, day, 12);
  return date.getFullYear() === year && date.getMonth() === month - 1 && date.getDate() === day
    ? date
    : null;
}

export function formatDateInput(value: string): string {
  const date = dateFromISO(value);
  return date ? `${pad(date.getDate())}/${pad(date.getMonth() + 1)}/${date.getFullYear()}` : "";
}

export function parseDateInput(value: string): string | null {
  const trimmed = value.trim();
  if (/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) {
    return dateFromISO(trimmed) ? trimmed : null;
  }
  const digits = trimmed.replace(/\D/g, "");
  if (digits.length !== 8) return null;
  const iso = `${digits.slice(4, 8)}-${digits.slice(2, 4)}-${digits.slice(0, 2)}`;
  return dateFromISO(iso) ? iso : null;
}

export function parseMonthInput(value: string): string | null {
  const trimmed = value.trim();
  const isoMatch = /^(\d{4})-(\d{2})$/.exec(trimmed);
  if (isoMatch) {
    const month = Number(isoMatch[2]);
    return month >= 1 && month <= 12 ? trimmed : null;
  }
  const digits = trimmed.replace(/\D/g, "");
  if (digits.length !== 6) return null;
  const month = Number(digits.slice(0, 2));
  return month >= 1 && month <= 12 ? `${digits.slice(2, 6)}-${digits.slice(0, 2)}` : null;
}

function dateDraft(value: string): string {
  const digits = value.replace(/\D/g, "").slice(0, 8);
  return [digits.slice(0, 2), digits.slice(2, 4), digits.slice(4, 8)]
    .filter(Boolean)
    .join("/");
}

function inRange(value: string, min?: string, max?: string): boolean {
  return (!min || value >= min) && (!max || value <= max);
}

function CalendarIcon() {
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true">
      <rect x="3" y="5" width="18" height="16" rx="2" />
      <path d="M8 3v4M16 3v4M3 10h18" />
    </svg>
  );
}

export function DateField({label, value, set, compact = false, required = true, min, max, name, rule, error}: PickerProps & { /** Legal tooltip (« ? ») of the rule behind this date. */ rule?: RuleId; /** Form-level message (form-validation.ts), under the control. */ error?: string }) {
  const id = useId();
  const locale = useLocale();
  const { monthNames, weekDays } = useMemo(calendarNames, [locale]);
  const root = useRef<HTMLDivElement>(null);
  const shell = useRef<HTMLSpanElement>(null);
  const calendar = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const selected = dateFromISO(value);
  const [draft, setDraft] = useState(formatDateInput(value));
  const [open, setOpen] = useState(false);
  // Inside the window whatever box scrolls around the field (dialog body, table).
  useFloatingPlacement(open, calendar, shell, { gap: 7 });
  const [invalid, setInvalid] = useState(false);
  const [view, setView] = useState(() => selected || new Date());

  useEffect(() => {
    setDraft(formatDateInput(value));
    const next = dateFromISO(value);
    if (next) setView(next);
  }, [value]);

  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);

  const days = useMemo(() => {
    const first = new Date(view.getFullYear(), view.getMonth(), 1, 12);
    const mondayOffset = (first.getDay() + 6) % 7;
    return Array.from({length: 42}, (_, index) =>
      new Date(view.getFullYear(), view.getMonth(), index - mondayOffset + 1, 12),
    );
  }, [view]);

  function commit(nextDraft: string): boolean {
    if (!nextDraft.trim() && !required) {
      input.current?.setCustomValidity("");
      setInvalid(false);
      set("");
      return true;
    }
    const parsed = parseDateInput(nextDraft);
    const valid = Boolean(parsed && inRange(parsed, min, max));
    input.current?.setCustomValidity(valid ? "" : t("dp.saisissezUneDateValide"));
    setInvalid(!valid);
    if (parsed && valid) set(parsed);
    return valid;
  }

  function choose(next: string) {
    set(next);
    setDraft(formatDateInput(next));
    setInvalid(false);
    input.current?.setCustomValidity("");
    setOpen(false);
    input.current?.focus();
  }

  return (
    <div ref={root} className={`field pm-control date-field ${compact ? "compact-control" : ""} ${invalid || error ? "invalid" : ""} ${open ? "is-open" : ""}`}>
      {rule ? (
        <span className="control-label">
          <FieldLabel id={id} label={label} rule={rule} />
          <small>{t("dp.jjMmAaaa")}</small>
        </span>
      ) : (
        <label className="control-label" htmlFor={id}>{label}<small>{t("dp.jjMmAaaa")}</small></label>
      )}
      <span ref={shell} className="control-shell date-control-shell">
        <input
          ref={input}
          id={id}
          name={name}
          value={draft}
          onChange={(event) => {
            const raw = event.target.value;
            const parsedISO = /^\d{4}-\d{2}-\d{2}$/.test(raw) ? parseDateInput(raw) : null;
            const next = parsedISO ? formatDateInput(parsedISO) : dateDraft(raw);
            setDraft(next);
            setInvalid(false);
            event.currentTarget.setCustomValidity("");
            if (next.length === 10) commit(next);
          }}
          onBlur={() => commit(draft)}
          onKeyDown={(event) => {
            if (event.key === "ArrowDown") {
              event.preventDefault();
              setOpen(true);
            } else if (event.key === "Escape") {
              setOpen(false);
            } else if (event.key === "Enter" && commit(draft)) {
              setOpen(false);
            }
          }}
          inputMode="numeric"
          autoComplete="off"
          maxLength={10}
          required={required}
          aria-invalid={invalid || Boolean(error)}
          aria-describedby={invalid || error ? `${id}-error` : undefined}
        />
        <button type="button" className="date-trigger" onClick={() => setOpen((current) => !current)} aria-label={t("dp.ouvrirLeCalendrier", { label })} aria-expanded={open}>
          <CalendarIcon />
        </button>
      </span>
      {(invalid || error) && <small className="field-error" id={`${id}-error`}>{invalid ? t("dp.dateInvalideOuHorsPeriode") : error}</small>}
      {open && (
        <div ref={calendar} className="pm-calendar" role="dialog" aria-label={`Calendrier — ${label}`}>
          <header>
            <button type="button" onClick={() => setView(new Date(view.getFullYear(), view.getMonth() - 1, 1, 12))} aria-label={t("dp.moisPrecedent")}>‹</button>
            <strong>{monthNames[view.getMonth()]} <b>{view.getFullYear()}</b></strong>
            <button type="button" onClick={() => setView(new Date(view.getFullYear(), view.getMonth() + 1, 1, 12))} aria-label={t("dp.moisSuivant")}>›</button>
          </header>
          <div className="pm-calendar-weekdays" aria-hidden="true">{weekDays.map((day, index) => <span key={`${day}-${index}`}>{day}</span>)}</div>
          <div className="pm-calendar-days">
            {days.map((day) => {
              const iso = localISO(day);
              const outside = day.getMonth() !== view.getMonth();
              return (
                <button
                  type="button"
                  key={iso}
                  className={`${outside ? "outside" : ""} ${iso === value ? "selected" : ""} ${iso === localISO(new Date()) ? "today" : ""}`}
                  onClick={() => choose(iso)}
                  disabled={!inRange(iso, min, max)}
                  aria-label={day.toLocaleDateString(intlLocale(), {dateStyle: "long"})}
                  aria-pressed={iso === value}
                >{day.getDate()}</button>
              );
            })}
          </div>
          <footer>
            {!required && <button type="button" onClick={() => choose("")}>{t("dp.effacer")}</button>}
            <button type="button" onClick={() => choose(localISO(new Date()))}>{t("dp.aujourdhui")}</button>
          </footer>
        </div>
      )}
    </div>
  );
}

export function MonthField({label, value, set, required = true, name, error}: Omit<PickerProps, "compact" | "min" | "max"> & { /** Form-level message (form-validation.ts), under the control. */ error?: string }) {
  const id = useId();
  const locale = useLocale();
  const { monthNames, monthShort } = useMemo(calendarNames, [locale]);
  const root = useRef<HTMLDivElement>(null);
  const shell = useRef<HTMLSpanElement>(null);
  const calendar = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const currentYear = /^\d{4}-\d{2}$/.test(value) ? Number(value.slice(0, 4)) : new Date().getFullYear();
  const [year, setYear] = useState(currentYear);
  const [open, setOpen] = useState(false);
  // Inside the window whatever box scrolls around the field (dialog body, table).
  useFloatingPlacement(open, calendar, shell, { gap: 7 });
  const [draft, setDraft] = useState(value ? `${value.slice(5, 7)}/${value.slice(0, 4)}` : "");
  const [invalid, setInvalid] = useState(false);
  useEffect(() => {
    setDraft(value ? `${value.slice(5, 7)}/${value.slice(0, 4)}` : "");
    if (/^\d{4}-\d{2}$/.test(value)) setYear(Number(value.slice(0, 4)));
  }, [value]);
  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", close);
    return () => document.removeEventListener("pointerdown", close);
  }, [open]);
  return (
    <div ref={root} className={`field pm-control date-field month-field ${invalid || error ? "invalid" : ""} ${open ? "is-open" : ""}`}>
      <label className="control-label" htmlFor={id}>{label}<small>{t("dp.mmAaaa")}</small></label>
      <span ref={shell} className="control-shell date-control-shell">
        <input
          ref={input}
          id={id}
          name={name}
          value={draft}
          required={required}
          inputMode="numeric"
          autoComplete="off"
          maxLength={7}
          aria-invalid={invalid || Boolean(error)}
          onChange={(event) => {
            const raw = event.target.value;
            const parsedISO = /^\d{4}-\d{2}$/.test(raw) ? parseMonthInput(raw) : null;
            const digits = raw.replace(/\D/g, "").slice(0, 6);
            const next = parsedISO ? `${parsedISO.slice(5, 7)}/${parsedISO.slice(0, 4)}` : [digits.slice(0, 2), digits.slice(2, 6)].filter(Boolean).join("/");
            setDraft(next);
            setInvalid(false);
            event.currentTarget.setCustomValidity("");
            const parsed = parseMonthInput(next);
            if (parsed) set(parsed);
          }}
          onBlur={() => {
            const parsed = parseMonthInput(draft);
            const valid = Boolean(parsed) || (!required && !draft);
            input.current?.setCustomValidity(valid ? "" : t("dp.saisissezUnMoisValide"));
            setInvalid(!valid);
            if (parsed) set(parsed);
          }}
        />
        <button type="button" className="date-trigger" onClick={() => setOpen((current) => !current)} aria-label={t("dp.choisirLeMois", { label })} aria-expanded={open}><CalendarIcon /></button>
      </span>
      {(invalid || error) && <small className="field-error">{invalid ? t("dp.moisInvalide") : error}</small>}
      {open && (
        <div ref={calendar} className="pm-calendar pm-month-picker" role="dialog" aria-label={`Mois — ${label}`}>
          <header>
            <button type="button" onClick={() => setYear((current) => current - 1)} aria-label={t("dp.anneePrecedente")}>‹</button>
            <strong><b>{year}</b></strong>
            <button type="button" onClick={() => setYear((current) => current + 1)} aria-label={t("dp.anneeSuivante")}>›</button>
          </header>
          <div className="pm-month-grid">
            {monthNames.map((month, index) => {
              const next = `${year}-${pad(index + 1)}`;
              return <button type="button" key={month} className={next === value ? "selected" : ""} onClick={() => { set(next); setInvalid(false); setOpen(false); }}>{monthShort[index]}</button>;
            })}
          </div>
          <footer><button type="button" onClick={() => { const today = new Date(); set(`${today.getFullYear()}-${pad(today.getMonth() + 1)}`); setOpen(false); }}>{t("dp.moisActuel")}</button></footer>
        </div>
      )}
    </div>
  );
}
