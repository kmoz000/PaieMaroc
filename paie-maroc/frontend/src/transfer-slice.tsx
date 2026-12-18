import { t } from "./i18n";
import "./transfer-slice.css";

/** « Période du virement »: the whole month, or a day range of it (bank transfers only). */
export type TransferSlice = {
  partial: boolean;
  start: string;
  end: string;
  /** Chosen length in days (15 or 7) that ties the end to the start; 0 = free days. */
  span?: number;
};

export const WHOLE_MONTH: TransferSlice = { partial: false, start: "1", end: "15", span: 15 };

/** Formats that accept a day range (exporter.IsBankTransfer). */
export function isBankTransferFormat(format: string) {
  return format === "simt500" || format === "iso20022";
}

/** Calendar days of a pay month "AAAA-MM" (31 when unreadable). */
export function daysInPeriod(period: string) {
  const [year, month] = period.split("-").map(Number);
  return year && month ? new Date(Date.UTC(year, month, 0)).getUTCDate() : 31;
}

/**
 * The startDay/endDay sent with an export: {} for the whole month or a non bank
 * transfer format, the typed days otherwise (the server checks the range). A
 * partial slice with an empty day is an error, never the whole month.
 */
export function transferSliceDays(
  slice: TransferSlice,
  format: string,
): { startDay?: number; endDay?: number; error?: string } {
  return isBankTransferFormat(format) ? sliceDays(slice) : {};
}

/** The day range of a slice whatever the document (payslip): {} for the whole month. */
export function sliceDays(slice: TransferSlice): { startDay?: number; endDay?: number; error?: string } {
  if (!slice.partial) return {};
  const startDay = Number(slice.start),
    endDay = Number(slice.end);
  if (!Number.isInteger(startDay) || startDay < 1) return { error: t("slice.startRequired") };
  if (!Number.isInteger(endDay) || endDay < 1) return { error: t("slice.endRequired") };
  return { startDay, endDay };
}

/** Lengths offered in « Durée »: a quinzaine, a week, or free days (0). */
export const SLICE_SPANS = [
  { days: 15, label: "slice.span15" },
  { days: 7, label: "slice.span7" },
  { days: 0, label: "slice.spanFree" },
] as const;

/** The slice length in force: the chosen one, else read from the typed days. */
export function sliceSpan(slice: TransferSlice): number {
  if (slice.span !== undefined) return slice.span;
  const length = Number(slice.end) - Number(slice.start) + 1;
  return length === 15 || length === 7 ? length : 0;
}

/**
 * Last day of a span from its first day, inside the month. The second quinzaine
 * (from the 16th) runs to the month end, as payroll counts it.
 */
export function spanEnd(start: number, span: number, last: number) {
  if (span === 15 && start === 16) return last;
  return Math.min(start + span - 1, last);
}

/** First day of a span from its last day (the month end closes the second quinzaine). */
export function spanStart(end: number, span: number, last: number) {
  if (span === 15 && end === last && last >= 16) return 16;
  return Math.max(end - span + 1, 1);
}

/** A slice with the start typed: with a span, the end follows. */
export function withStart(slice: TransferSlice, text: string, last: number): TransferSlice {
  const span = sliceSpan(slice),
    start = Number(text);
  if (!span || !Number.isInteger(start) || start < 1 || start > last) return { ...slice, start: text };
  return { ...slice, start: text, end: String(spanEnd(start, span, last)) };
}

/** A slice with the end typed: with a span, the start follows. */
export function withEnd(slice: TransferSlice, text: string, last: number): TransferSlice {
  const span = sliceSpan(slice),
    end = Number(text);
  if (!span || !Number.isInteger(end) || end < 1 || end > last) return { ...slice, end: text };
  return { ...slice, end: text, start: String(spanStart(end, span, last)) };
}

/** A slice with a new span: the start stays (1 when empty), the end follows. */
export function withSpan(slice: TransferSlice, span: number, last: number): TransferSlice {
  if (!span) return { ...slice, span: 0 };
  const typed = Number(slice.start),
    start = Number.isInteger(typed) && typed >= 1 && typed <= last ? typed : 1;
  return { ...slice, span, start: String(start), end: String(spanEnd(start, span, last)) };
}

/**
 * Always mounted at a fixed height: the day inputs and the warning use
 * visibility, so choosing « Partie du mois » (or another format) never moves
 * the export panel.
 */
export function TransferSliceControl({
  format,
  period,
  value,
  onChange,
  disabled,
  available: availableOverride,
  name = "transfer-slice",
  title,
  warning,
}: {
  format: string;
  period: string;
  value: TransferSlice;
  onChange: (next: TransferSlice) => void;
  disabled?: boolean;
  /** Overrides the bank-transfer check (the payslip dialog). */
  available?: boolean;
  /** Radio group name, unique per mounted control. */
  name?: string;
  title?: string;
  warning?: string;
}) {
  const available = availableOverride ?? isBankTransferFormat(format);
  const partial = available && value.partial;
  const last = daysInPeriod(period);
  return (
    <fieldset
      className={`transfer-slice${available ? "" : " is-unavailable"}${partial ? " is-partial" : ""}`}
      aria-hidden={!available}
      disabled={disabled || !available}
      data-testid="transfer-slice"
    >
      <legend>{title ?? t("slice.title")}</legend>
      <div className="transfer-slice-row">
        <label className="transfer-slice-choice">
          <input
            type="radio"
            name={name}
            checked={!value.partial}
            onChange={() => onChange({ ...value, partial: false })}
          />
          {t("slice.wholeMonth")}
        </label>
        <label className="transfer-slice-choice">
          <input
            type="radio"
            name={name}
            checked={value.partial}
            onChange={() => onChange({ ...value, partial: true })}
          />
          {t("slice.partOfMonth")}
        </label>
        <span className="transfer-slice-days" aria-hidden={!partial}>
          <select
            className="transfer-slice-preset"
            aria-label={t("slice.span")}
            value={sliceSpan(value)}
            disabled={!partial}
            onChange={(event) => onChange(withSpan(value, Number(event.target.value), last))}
          >
            {SLICE_SPANS.map((span) => (
              <option key={span.days} value={span.days}>
                {t(span.label)}
              </option>
            ))}
          </select>
          <label>
            {t("slice.from")}
            <input
              type="number"
              inputMode="numeric"
              min={1}
              max={last}
              value={value.start}
              disabled={!partial}
              aria-label={t("slice.startDay")}
              onChange={(event) => onChange(withStart(value, event.target.value, last))}
            />
          </label>
          <label>
            {t("slice.to")}
            <input
              type="number"
              inputMode="numeric"
              min={1}
              max={last}
              value={value.end}
              disabled={!partial}
              aria-label={t("slice.endDay")}
              onChange={(event) => onChange(withEnd(value, event.target.value, last))}
            />
          </label>
          <small>{t("slice.ofPeriod", { period, last })}</small>
        </span>
      </div>
      <p className="transfer-slice-warning" role={partial ? "alert" : undefined} aria-hidden={!partial}>
        {warning ?? t("slice.warning")}
      </p>
    </fieldset>
  );
}
