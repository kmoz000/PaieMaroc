import { useId } from "react";
import type { Employee, PayItem } from "./employee-validation";
import { isItemized, seniorityRatePercent, seniorityYears } from "./employee-validation";
import { LegalTip, LegalTips } from "./rules/legal-tip";
import type { ReactNode } from "react";
import { Combobox } from "./combobox";
import { t, translate, type MessageKey } from "./i18n";
import { Select } from "./ds-select";
import { ENGINE_RULES } from "./rules/engine-values.generated";
import { OPEN_HOURLY_GATE, type HourlyGate } from "./hourly-gate";

export type PayMode = "gross" | "base" | "net" | "hourly" | "daily";

/**
 * Codes kept out of the seniority base although taxable (Code du travail
 * art. 351): gratifications and profit-sharing, tips, indemnités de
 * responsabilité, pénibilité or intérim of a higher job. Read from the Go
 * engine (payroll.SeniorityExcludedCodes, via engine-values.generated.ts).
 */
export const SENIORITY_EXCLUDED_CODES: readonly string[] = ENGINE_RULES.seniorityExcludedCodes;

/** « Soumis ancienneté » default of an item type (payroll.DefaultSeniorityBase). */
export const defaultSeniority = (item: Pick<PayItem, "code" | "kind" | "taxable">) =>
  item.kind === "gain" && item.taxable && !SENIORITY_EXCLUDED_CODES.includes(item.code.trim());

/** The item's flag when set, otherwise the default of its type; never for a deduction. */
export const inSeniorityBase = (item: PayItem) => item.kind === "gain" && (item.seniority ?? defaultSeniority(item));

/** Common Moroccan pay rubrics, with their usual tax and seniority treatment. */
// Labels: pie.preset.<code> in the locales. The stored label is French (it is
// printed on the payslip); the menu shows the interface language.
const presetKey = (code: string) => `pie.preset.${code}` as MessageKey;
export const PAY_ITEM_PRESETS: PayItem[] = (
  [
    ["5010", "gain", false],
    ["5020", "gain", false],
    ["5030", "gain", false],
    ["3010", "gain", true],
    ["3020", "gain", true],
    ["3030", "gain", true],
    ["3040", "gain", true],
    ["3050", "gain", true],
    ["3065", "gain", true],
    ["3070", "gain", true],
    ["3080", "gain", true],
    ["3090", "gain", true],
    ["3095", "gain", true],
    ["9100", "deduction", false],
    ["9110", "deduction", false],
    ["9120", "deduction", false],
  ] as const
).map(([code, kind, taxable]) => {
  const item: PayItem = { code, label: translate("fr", presetKey(code)), kind, amountCentimes: 0, taxable };
  return { ...item, seniority: defaultSeniority(item) };
});

export function payModeOf(employee: Employee): PayMode {
  if (employee.hourlyPaid) return "hourly";
  if (employee.dailyPaid) return "daily";
  if ((employee.targetNetCentimes ?? 0) > 0) return "net";
  if ((employee.baseSalaryCentimes ?? 0) > 0) return "base";
  return "gross";
}

/** Switches pay mode, seeding the new amount from the current one. */
export function withPayMode(employee: Employee, mode: PayMode): Employee {
  // Leaving hourly or daily pay: the base component on the monthly convention
  // (rate × 191 h, rate × 26 days; the inverse of the seeds below), never the
  // whole gross (seniority, primes and overtime included).
  const unitBase = employee.hourlyPaid
    ? Math.round((employee.hourlyRateCentimes ?? 0) * ENGINE_RULES.workTime.standardMonthlyHours)
    : employee.dailyPaid
      ? (employee.dailyRateCentimes ?? 0) * ENGINE_RULES.workTime.standardMonthlyDays
      : 0;
  const reference =
    unitBase || employee.targetNetCentimes || employee.baseSalaryCentimes || employee.grossCentimes || 0;
  // Leaving hourly or daily pay clears the flag and its rate (payroll.Employee.HourlyPaid, DailyPaid).
  const notDaily = { dailyPaid: undefined, dailyRateCentimes: 0 };
  const notHourly = { hourlyPaid: undefined, hourlyRateCentimes: 0, hoursWorked: 0, ...notDaily };
  switch (mode) {
    case "gross":
      return { ...employee, ...notHourly, baseSalaryCentimes: 0, targetNetCentimes: 0, grossCentimes: employee.grossCentimes || reference };
    case "base":
      return { ...employee, ...notHourly, baseSalaryCentimes: reference, targetNetCentimes: 0 };
    case "net":
      return { ...employee, ...notHourly, targetNetCentimes: reference, baseSalaryCentimes: 0 };
    case "hourly":
      // The monthly amount becomes a rate on the legal 191-hour month.
      return {
        ...employee,
        ...notDaily,
        hourlyPaid: true,
        hourlyRateCentimes: employee.hourlyRateCentimes || Math.round(reference / ENGINE_RULES.workTime.standardMonthlyHours),
        baseSalaryCentimes: 0,
        targetNetCentimes: 0,
      };
    case "daily":
      // The monthly amount becomes a rate on the 26-day month.
      return {
        ...employee,
        ...notHourly,
        dailyPaid: true,
        dailyRateCentimes: employee.dailyRateCentimes || Math.round(reference / ENGINE_RULES.workTime.standardMonthlyDays),
        baseSalaryCentimes: 0,
        targetNetCentimes: 0,
      };
  }
}

/** Prime d'ancienneté of the fiche: "" follows the company setting. */
export type SeniorityMode = "" | "on" | "off";

/** The bonus is set aside for this employee (fiche « Non appliquée », or the company default resolved by the store). */
export const seniorityWaived = (employee: Employee) =>
  employee.seniorityMode === "off" || (employee.seniorityMode !== "on" && Boolean(employee.seniorityOff));

/** Last day of the employee's month (payroll.Employee.PeriodReferenceDate), else today. */
const periodReference = (period?: string) => {
  const m = /^(\d{4})-(\d{2})$/.exec((period ?? "").trim());
  if (!m) return undefined;
  const last = new Date(Date.UTC(Number(m[1]), Number(m[2]), 0)).getUTCDate();
  return `${m[1]}-${m[2]}-${String(last).padStart(2, "0")}`;
};

/**
 * The seniority-waived warning (payroll.SeniorityWaivedWarns): set aside, in a
 * mode where the engine computes the bonus (not a typed gross), and a service
 * giving a legal rate > 0 at the end of the month (today without a month).
 */
export const seniorityWaivedWarns = (employee: Employee, refDate = periodReference(employee.period)) =>
  seniorityWaived(employee) && isItemized(employee) && seniorityRatePercent(seniorityYears(employee.hireDate, refDate)) > 0;

/**
 * Parses an amount typed or pasted the way the app displays it ("8.589,02 MAD",
 * "1 234,56", "1234.5"). Returns NaN for an unreadable amount so callers keep the
 * previous value instead of silently storing 0; an empty field is 0.
 */
export const toCentimes = (value: string) => {
  let text = value.replace(/[\s\u00a0\u202f]/g, "").replace(/(MAD|DH)$/i, "");
  if (text === "") return 0;
  if (text.includes(",")) text = text.replace(/\./g, "").replace(",", "."); // fr-MA: "." groups thousands
  else if ((text.match(/\./g) ?? []).length > 1) text = text.replace(/\./g, "");
  if (!/^\d+(\.\d*)?$/.test(text)) return Number.NaN;
  return Math.round(Number(text) * 100);
};

const ifReadable = (centimes: number, apply: (value: number) => void) => {
  if (!Number.isNaN(centimes)) apply(centimes);
};

export const toHours = (value: string, max = 200) => {
  const parsed = Number(value.replace(",", "."));
  return Number.isFinite(parsed) ? Math.min(max, Math.max(0, Math.round(parsed * 100) / 100)) : 0;
};

/** Normal hours of an hourly employee's month (payroll.MaxHoursWorked). */
export const MAX_HOURS_WORKED = 300;

const madInput = (centimes = 0) => (centimes ? String(centimes / 100) : "");

function Amount({ label, value, onChange, hint, tip }: { label: string; value?: number; onChange: (c: number) => void; hint?: string; /** Legal help beside the label. */ tip?: ReactNode }) {
  const id = useId();
  return (
    <label className="field pm-control" htmlFor={id}>
      <span className="control-label">
        {/* Label and its legal tip stay together; the hint goes to the end. */}
        <span className="control-label-main">
          {label}
          {tip}
        </span>
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input id={id} type="number" min={0} step={0.01} inputMode="decimal" value={madInput(value)} onChange={(e) => ifReadable(toCentimes(e.target.value), onChange)} />
      </span>
    </label>
  );
}

function Hours({ label, value, onChange, max = 200, hint, compact = true }: { label: string; value?: number; onChange: (h: number) => void; max?: number; hint?: string; compact?: boolean }) {
  const id = useId();
  return (
    <label className={`field pm-control${compact ? " compact-control" : ""}`} htmlFor={id}>
      <span className="control-label">
        {label}
        {hint && <small>{hint}</small>}
      </span>
      <span className="control-shell">
        <input id={id} type="number" min={0} max={max} step={0.25} inputMode="decimal" value={value ? String(value) : ""} onChange={(e) => onChange(toHours(e.target.value, max))} />
      </span>
    </label>
  );
}

/**
 * Edits how gross pay is built for the month: typed gross (legacy), base salary
 * (prorated on days worked + overtime + seniority bonus) or target net (net → brut),
 * plus variable rubrics (primes, indemnités, retenues) and mutuelle contributions.
 */
export function PayItemsEditor({ employee, onChange, disabled = false, monthly = false, hourlyGate = OPEN_HOURLY_GATE }: { employee: Employee; onChange: (next: Employee) => void; disabled?: boolean; /** A month's variables (not the fiche): the hours of the month are edited here. */ monthly?: boolean; /** Hourly pay blocked by older postes of the sync group (hourly-gate.ts). */ hourlyGate?: HourlyGate }) {
  const mode = payModeOf(employee);
  const postes = hourlyGate.unread ? t("pie.hourlyPostesUnread") : hourlyGate.postes.join(", ");
  const dailyPostes = hourlyGate.unread ? t("pie.hourlyPostesUnread") : (hourlyGate.dailyPostes ?? []).join(", ");
  const dailyBlocked = Boolean(hourlyGate.dailyBlocked);
  // One gate line: the mode kept, or what the group blocks.
  const gateNote =
    mode === "daily" && dailyBlocked
      ? t("pie.dailyKept", { postes: dailyPostes })
      : mode === "hourly" && hourlyGate.blocked
        ? t("pie.hourlyKept", { postes })
        : hourlyGate.blocked
          ? t("pie.unitPayBlocked", { postes })
          : dailyBlocked
            ? t("pie.dailyBlocked", { postes: dailyPostes })
            : "";
  const seniorityId = useId();
  const seniorityMode = (employee.seniorityMode ?? "") as SeniorityMode;
  const items = employee.items ?? [];
  const setItems = (next: PayItem[]) => onChange({ ...employee, items: next });
  // Changing the type, code or « imposable » resets « soumis ancienneté » to
  // the default of the new type; only its own checkbox overrides it.
  const patchItem = (index: number, patch: Partial<PayItem>) =>
    setItems(
      items.map((item, i) => {
        if (i !== index) return item;
        const next = { ...item, ...patch };
        const retyped = "kind" in patch || "code" in patch || "taxable" in patch;
        return retyped && !("seniority" in patch) ? { ...next, seniority: defaultSeniority(next) } : next;
      }),
    );

  return (
    <fieldset className="pay-items-editor" disabled={disabled}>
      <legend>
        {t("pie.compositionDeLaPaie")} <LegalTips rules={["irScale", "professionalExpense"]} />
      </legend>
      <div className="pay-mode" role="radiogroup" aria-label={t("pie.modeDeCalculDuSalaire")}>
        {([
          ["gross", t("pie.mode.gross")],
          ["base", t("pie.mode.base")],
          ["net", t("pie.mode.net")],
          ["hourly", t("pie.mode.hourly")],
          ["daily", t("pie.mode.daily")],
        ] as const).map(([value, label]) => (
          <button key={value} type="button" role="radio" aria-checked={mode === value} className={`button ${mode === value ? "primary" : "secondary"}`} disabled={((value === "hourly" && hourlyGate.blocked) || (value === "daily" && dailyBlocked)) && mode !== value} onClick={() => onChange(withPayMode(employee, value))}>
            {label}
          </button>
        ))}
      </div>
      {gateNote && (
        <p className="form-warning pay-mode-note" role="note">
          {gateNote}
        </p>
      )}
      {mode === "base" && (
        <Amount label={t("pie.salaireDeBaseMensuelMad")} tip={<LegalTips rules={["minimumWage", "seniority"]} />} hint={t("pie.proratiseSur26JoursAnciennete")} value={employee.baseSalaryCentimes} onChange={(c) => onChange({ ...employee, baseSalaryCentimes: c })} />
      )}
      {mode === "net" && (
        <Amount label={t("pie.netAPayerCibleMad")} tip={<LegalTip rule="netToGross" />} hint={t("pie.avantAvancesEtRetenuesLe")} value={employee.targetNetCentimes} onChange={(c) => onChange({ ...employee, targetNetCentimes: c })} />
      )}
      {mode === "hourly" && (
        <Amount label={t("pie.tauxHoraireMad")} tip={<LegalTips rules={["minimumWage", "overtime"]} />} hint={t("pie.tauxHoraireHint")} value={employee.hourlyRateCentimes} onChange={(c) => onChange({ ...employee, hourlyRateCentimes: c })} />
      )}
      {mode === "daily" && (
        <Amount label={t("pie.tauxJournalierMad")} tip={<LegalTips rules={["minimumWage", "overtime"]} />} hint={t("pie.tauxJournalierHint")} value={employee.dailyRateCentimes} onChange={(c) => onChange({ ...employee, dailyRateCentimes: c })} />
      )}
      {mode !== "gross" && !monthly && (
        <label className="field pm-control" htmlFor={seniorityId}>
          <span className="control-label">
            <span className="control-label-main">
              {t("pie.seniorityMode")}
              <LegalTip rule="seniority" />
            </span>
          </span>
          <span className="control-shell">
            <Select id={seniorityId} value={seniorityMode} onChange={(e) => onChange({ ...employee, seniorityMode: e.target.value || undefined })}>
              <option value="">{t(employee.seniorityOff && seniorityMode === "" ? "pie.seniorityInheritOff" : "pie.seniorityInherit")}</option>
              {/* An older poste of the group drops the choice: held until it updates (app_daily_gate.go). */}
              <option value="on" disabled={dailyBlocked && seniorityMode !== "on"}>{t("pie.seniorityOn")}</option>
              <option value="off" disabled={dailyBlocked && seniorityMode !== "off"}>{t("pie.seniorityOff")}</option>
            </Select>
          </span>
        </label>
      )}
      {seniorityWaivedWarns(employee) && (
        <p className="form-warning pay-mode-note" role="note" data-testid="seniority-waived">
          {t("pie.seniorityWaived")}
        </p>
      )}
      {mode === "hourly" && monthly && (
        <Hours label={t("pie.heuresDuMois")} hint={t("pie.heuresDuMoisHint")} compact={false} max={MAX_HOURS_WORKED} value={employee.hoursWorked} onChange={(h) => onChange({ ...employee, hoursWorked: h })} />
      )}
      {mode !== "gross" && (
        <div className="pay-overtime">
          <span className="control-label">
            <span className="control-label-main">
              {t("pie.heuresSupplementairesDuMois")}
              <LegalTip rule="overtime" />
            </span>
          </span>
          <Hours label="+25 %" value={employee.overtimeHours25} onChange={(h) => onChange({ ...employee, overtimeHours25: h })} />
          <Hours label="+50 %" value={employee.overtimeHours50} onChange={(h) => onChange({ ...employee, overtimeHours50: h })} />
          <Hours label="+100 %" value={employee.overtimeHours100} onChange={(h) => onChange({ ...employee, overtimeHours100: h })} />
        </div>
      )}
      <div className="pay-items">
        <div className="pay-items-head">
          <span className="control-label">{t("pie.rubriquesVariables")}</span>
          <Select
            aria-label={t("pie.ajouterUneRubrique")}
            value=""
            onChange={(e) => {
              const preset = PAY_ITEM_PRESETS.find((p) => p.code === e.target.value);
              if (preset) setItems([...items, { ...preset }]);
            }}
          >
            <option value="">{t("pie.ajouterUneRubrique2")}</option>
            {PAY_ITEM_PRESETS.map((p) => (
              <option key={p.code} value={p.code}>
                {p.code} · {t(presetKey(p.code))} {p.kind === "deduction" ? "(retenue)" : p.taxable ? "(imposable)" : t("pie.exoneree")}
              </option>
            ))}
          </Select>
          <button type="button" className="button secondary" onClick={() => setItems([...items, { code: "", label: "", kind: "gain", amountCentimes: 0, taxable: true, seniority: true }])}>
            {t("pie.rubriqueLibre")}
          </button>
        </div>
        {items.length > 0 && (
          <table className="pay-items-table">
            <thead>
              <tr>
                <th>{t("app.code")}</th>
                <th>{t("app.libelle")}</th>
                <th>{t("app.type")}</th>
                <th>{t("pie.imposable")}</th>
                <th title={t("pie.soumisAnciennete")}>{t("pie.anciennete")}</th>
                <th>{t("pie.montantMad")}</th>
                <th aria-label={t("app.actions")} />
              </tr>
            </thead>
            <tbody>
              {items.map((item, index) => (
                <tr key={index}>
                  <td><input aria-label={t("app.code")} value={item.code} maxLength={8} onChange={(e) => patchItem(index, { code: e.target.value })} /></td>
                  <td><Combobox bare kind="payItemLabel" label={t("app.libelle")} value={item.label} maxLength={60} set={(label) => patchItem(index, { label })} /></td>
                  <td>
                    <Select aria-label={t("app.type")} value={item.kind} onChange={(e) => patchItem(index, { kind: e.target.value as PayItem["kind"], taxable: e.target.value === "gain" ? item.taxable : false })}>
                      <option value="gain">{t("pie.gain")}</option>
                      <option value="deduction">{t("ef.deduction")}</option>
                    </Select>
                  </td>
                  <td>
                    <input type="checkbox" aria-label={t("pie.imposableCnssIr")} checked={item.taxable} disabled={item.kind === "deduction"} onChange={(e) => patchItem(index, { taxable: e.target.checked })} />
                  </td>
                  <td>
                    <input type="checkbox" aria-label={t("pie.soumisAnciennete")} checked={inSeniorityBase(item)} disabled={item.kind === "deduction"} onChange={(e) => patchItem(index, { seniority: e.target.checked })} />
                  </td>
                  <td><input aria-label={t("pie.montant")} type="number" min={0} step={0.01} value={madInput(item.amountCentimes)} onChange={(e) => ifReadable(toCentimes(e.target.value), (amountCentimes) => patchItem(index, { amountCentimes }))} /></td>
                  <td><button type="button" className="button secondary" aria-label={`Supprimer ${item.label || "la rubrique"}`} onClick={() => setItems(items.filter((_, i) => i !== index))}>✕</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div className="pay-mutuelle">
        <Amount label={t("pie.mutuelleSalarieMadMois")} hint={t("pie.deductibleDeLIr")} value={employee.mutuelleEmployeeCentimes} onChange={(c) => onChange({ ...employee, mutuelleEmployeeCentimes: c })} />
        <Amount label={t("pie.mutuellePatronaleMadMois")} value={employee.mutuelleEmployerCentimes} onChange={(c) => onChange({ ...employee, mutuelleEmployerCentimes: c })} />
      </div>
    </fieldset>
  );
}
