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

/** Presets of the day range: quinzaines and weeks, the last one to the month end. */
export const SLICE_PRESETS = [
  { id: "q1", label: "slice.presetQ1", start: 1, end: 15 },
  { id: "q2", label: "slice.presetQ2", start: 16, end: 0 },
  { id: "w1", label: "slice.presetW1", start: 1, end: 7 },
  { id: "w2", label: "slice.presetW2", start: 8, end: 14 },
  { id: "w3", label: "slice.presetW3", start: 15, end: 21 },
  { id: "w4", label: "slice.presetW4", start: 22, end: 0 },
] as const;

/** The preset matching the typed days ("" when custom); end 0 = the month end. */
export function matchingPreset(slice: TransferSlice, last: number) {
  return (
    SLICE_PRESETS.find((preset) => String(preset.start) === slice.start && String(preset.end || last) === slice.end)?.id ?? ""
  );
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
            aria-label={t("slice.preset")}
            value={matchingPreset(value, last)}
            disabled={!partial}
            onChange={(event) => {
              const preset = SLICE_PRESETS.find((p) => p.id === event.target.value);
              if (preset) onChange({ ...value, start: String(preset.start), end: String(preset.end || last) });
            }}
          >
            <option value="">{t("slice.presetCustom")}</option>
            {SLICE_PRESETS.map((preset) => (
              <option key={preset.id} value={preset.id}>
                {t(preset.label)}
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
        {warning ?? t("slice.warning")}
      </p>
    </fieldset>
  );
}
