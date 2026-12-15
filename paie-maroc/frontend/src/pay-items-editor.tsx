import { useId } from "react";
import type { Employee, PayItem } from "./employee-validation";
import { LegalTip } from "./rules/legal-tip";
import { Combobox } from "./combobox";
import { t } from "./i18n";
import { Select } from "./ds-select";

export type PayMode = "gross" | "base" | "net";

/** Common Moroccan pay rubrics, with their usual tax treatment. */
export const PAY_ITEM_PRESETS: PayItem[] = [
  { code: "5010", label: "Indemnité de transport", kind: "gain", amountCentimes: 0, taxable: false },
  { code: "5020", label: "Prime de panier", kind: "gain", amountCentimes: 0, taxable: false },
  { code: "5030", label: "Indemnité de représentation", kind: "gain", amountCentimes: 0, taxable: false },
  { code: "3010", label: "Prime de rendement", kind: "gain", amountCentimes: 0, taxable: true },
  { code: "3020", label: "Prime d'assiduité", kind: "gain", amountCentimes: 0, taxable: true },
  { code: "3030", label: "Commission", kind: "gain", amountCentimes: 0, taxable: true },
  { code: "3040", label: "Gratification / 13e mois", kind: "gain", amountCentimes: 0, taxable: true },
  { code: "3050", label: "Indemnité de logement", kind: "gain", amountCentimes: 0, taxable: true },
  { code: "9100", label: "Remboursement prêt", kind: "deduction", amountCentimes: 0, taxable: false },
  { code: "9110", label: "Retenue diverse", kind: "deduction", amountCentimes: 0, taxable: false },
  { code: "9120", label: "Opposition sur salaire", kind: "deduction", amountCentimes: 0, taxable: false },
];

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

function Amount({ label, value, onChange, hint }: { label: string; value?: number; onChange: (c: number) => void; hint?: string }) {
  const id = useId();
  return (
    <label className="field pm-control" htmlFor={id}>
      <span className="control-label">
        {label}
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
  const patchItem = (index: number, patch: Partial<PayItem>) =>
    setItems(items.map((item, i) => (i === index ? { ...item, ...patch } : item)));

  return (
    <fieldset className="pay-items-editor" disabled={disabled}>
      <legend>{t("pie.compositionDeLaPaie")}</legend>
      <div className="pay-mode" role="radiogroup" aria-label={t("pie.modeDeCalculDuSalaire")}>
        {([
          ["gross", "Brut saisi"],
          ["base", "Salaire de base"],
          ["net", "Net cible (net → brut)"],
        ] as const).map(([value, label]) => (
          <button key={value} type="button" role="radio" aria-checked={mode === value} className={`button ${mode === value ? "primary" : "secondary"}`} onClick={() => onChange(withPayMode(employee, value))}>
            {label}
          </button>
        ))}
      </div>
      <div className="pay-help">
        <LegalTip rule="irScale" />
        <LegalTip rule="professionalExpense" />
        {mode === "base" && <LegalTip rule="seniority" />}
        {mode === "base" && <LegalTip rule="minimumWage" />}
        {mode === "net" && <LegalTip rule="netToGross" />}
      </div>
      {mode === "base" && (
        <Amount label={t("pie.salaireDeBaseMensuelMad")} hint={t("pie.proratiseSur26JoursAnciennete")} value={employee.baseSalaryCentimes} onChange={(c) => onChange({ ...employee, baseSalaryCentimes: c })} />
      )}
      {mode === "net" && (
        <Amount label={t("pie.netAPayerCibleMad")} hint={t("pie.avantAvancesEtRetenuesLe")} value={employee.targetNetCentimes} onChange={(c) => onChange({ ...employee, targetNetCentimes: c })} />
      )}
      {mode !== "gross" && (
        <div className="pay-overtime">
          <span className="control-label">{t("pie.heuresSupplementairesDuMois")}</span>
          <LegalTip rule="overtime" />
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
                {p.code} · {p.label} {p.kind === "deduction" ? "(retenue)" : p.taxable ? "(imposable)" : t("pie.exoneree")}
              </option>
            ))}
          </Select>
          <button type="button" className="button secondary" onClick={() => setItems([...items, { code: "", label: "", kind: "gain", amountCentimes: 0, taxable: true }])}>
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
