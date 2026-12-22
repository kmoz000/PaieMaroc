import { useId } from "react";
import type { Employee, PayItem } from "./employee-validation";
import { LegalTip, LegalTips } from "./rules/legal-tip";
import type { ReactNode } from "react";
import { Combobox } from "./combobox";
import { t, translate, type MessageKey } from "./i18n";
import { Select } from "./ds-select";
import { ENGINE_RULES } from "./rules/engine-values.generated";

export type PayMode = "gross" | "base" | "net";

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
  if ((employee.targetNetCentimes ?? 0) > 0) return "net";
  if ((employee.baseSalaryCentimes ?? 0) > 0) return "base";
  return "gross";
}

/** Switches pay mode, seeding the new amount from the current one. */
export function withPayMode(employee: Employee, mode: PayMode): Employee {
  const reference =
    employee.targetNetCentimes || employee.baseSalaryCentimes || employee.grossCentimes || 0;
  switch (mode) {
    case "gross":
      return { ...employee, baseSalaryCentimes: 0, targetNetCentimes: 0, grossCentimes: employee.grossCentimes || reference };
    case "base":
      return { ...employee, baseSalaryCentimes: reference, targetNetCentimes: 0 };
    case "net":
      return { ...employee, targetNetCentimes: reference, baseSalaryCentimes: 0 };
  }
}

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

export const toHours = (value: string) => {
  const parsed = Number(value.replace(",", "."));
  return Number.isFinite(parsed) ? Math.min(200, Math.max(0, Math.round(parsed * 100) / 100)) : 0;
};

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

function Hours({ label, value, onChange }: { label: string; value?: number; onChange: (h: number) => void }) {
  const id = useId();
  return (
    <label className="field pm-control compact-control" htmlFor={id}>
      <span className="control-label">{label}</span>
      <span className="control-shell">
        <input id={id} type="number" min={0} max={200} step={0.25} inputMode="decimal" value={value ? String(value) : ""} onChange={(e) => onChange(toHours(e.target.value))} />
      </span>
    </label>
  );
}

/**
 * Edits how gross pay is built for the month: typed gross (legacy), base salary
 * (prorated on days worked + overtime + seniority bonus) or target net (net → brut),
 * plus variable rubrics (primes, indemnités, retenues) and mutuelle contributions.
 */
export function PayItemsEditor({ employee, onChange, disabled = false }: { employee: Employee; onChange: (next: Employee) => void; disabled?: boolean }) {
  const mode = payModeOf(employee);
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
        ] as const).map(([value, label]) => (
          <button key={value} type="button" role="radio" aria-checked={mode === value} className={`button ${mode === value ? "primary" : "secondary"}`} onClick={() => onChange(withPayMode(employee, value))}>
            {label}
          </button>
        ))}
      </div>
      {mode === "base" && (
        <Amount label={t("pie.salaireDeBaseMensuelMad")} tip={<LegalTips rules={["minimumWage", "seniority"]} />} hint={t("pie.proratiseSur26JoursAnciennete")} value={employee.baseSalaryCentimes} onChange={(c) => onChange({ ...employee, baseSalaryCentimes: c })} />
      )}
      {mode === "net" && (
        <Amount label={t("pie.netAPayerCibleMad")} tip={<LegalTip rule="netToGross" />} hint={t("pie.avantAvancesEtRetenuesLe")} value={employee.targetNetCentimes} onChange={(c) => onChange({ ...employee, targetNetCentimes: c })} />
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
