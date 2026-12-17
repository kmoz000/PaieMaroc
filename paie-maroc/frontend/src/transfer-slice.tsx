import { t } from "./i18n";
import "./transfer-slice.css";

/** « Période du virement »: the whole month, or a day range of it (bank transfers only). */
export type TransferSlice = { partial: boolean; start: string; end: string };

export const WHOLE_MONTH: TransferSlice = { partial: false, start: "1", end: "15" };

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
  if (!slice.partial || !isBankTransferFormat(format)) return {};
  const startDay = Number(slice.start),
    endDay = Number(slice.end);
  if (!Number.isInteger(startDay) || startDay < 1) return { error: t("slice.startRequired") };
  if (!Number.isInteger(endDay) || endDay < 1) return { error: t("slice.endRequired") };
  return { startDay, endDay };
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
}: {
  format: string;
  period: string;
  value: TransferSlice;
  onChange: (next: TransferSlice) => void;
  disabled?: boolean;
}) {
  const available = isBankTransferFormat(format);
  const partial = available && value.partial;
  const last = daysInPeriod(period);
  return (
    <fieldset
      className={`transfer-slice${available ? "" : " is-unavailable"}${partial ? " is-partial" : ""}`}
      aria-hidden={!available}
      disabled={disabled || !available}
      data-testid="transfer-slice"
    >
      <legend>{t("slice.title")}</legend>
      <div className="transfer-slice-row">
        <label className="transfer-slice-choice">
          <input
            type="radio"
            name="transfer-slice"
            checked={!value.partial}
            onChange={() => onChange({ ...value, partial: false })}
          />
          {t("slice.wholeMonth")}
        </label>
        <label className="transfer-slice-choice">
          <input
            type="radio"
            name="transfer-slice"
            checked={value.partial}
            onChange={() => onChange({ ...value, partial: true })}
          />
          {t("slice.partOfMonth")}
        </label>
        <span className="transfer-slice-days" aria-hidden={!partial}>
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
              onChange={(event) => onChange({ ...value, start: event.target.value })}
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
              onChange={(event) => onChange({ ...value, end: event.target.value })}
            />
          </label>
          <small>{t("slice.ofPeriod", { period, last })}</small>
        </span>
      </div>
      <p className="transfer-slice-warning" role={partial ? "alert" : undefined} aria-hidden={!partial}>
        {t("slice.warning")}
      </p>
    </fieldset>
  );
}
