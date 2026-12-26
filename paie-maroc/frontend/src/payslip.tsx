import { useCallback, useEffect, useState } from "react";
import { exactDaysWorked, isItemized, type Employee } from "./employee-validation";
import { PrintDialog, friendlyError, isCancelled, printOptionsFor } from "./document-output";
import type { PDFFile, PrinterState } from "./document-output";
import { t } from "./i18n";
import { warningsNote, type ExportWarning } from "./export-feedback";

export type PayslipRow = {
  employee: Employee;
  taxableGross?: number;
  employeeCnss: number;
  employeeAmo: number;
  employeeCimr?: number;
  professionalExpense?: number;
  incomeTax: number;
  netPay: number;
  employerCnss?: number;
  employerAmo?: number;
  employerCimr?: number;
  familyAllowance?: number;
  trainingTax?: number;
  employerCost: number;
  seniorityYears?: number;
  seniorityRateBp?: number;
  rulesVersion?: string;
  baseProrated?: number;
  overtimePay?: number;
  seniorityBonus?: number;
  /** Base of the seniority bonus (base, overtime, items « soumis ancienneté »). */
  seniorityBase?: number;
  /** Hours paid × 100 (hourly employees). */
  hoursHundredths?: number;
  taxableGains?: number;
  exemptGains?: number;
  otherDeductions?: number;
  mutuelleEmployee?: number;
  mutuelleEmployer?: number;
  netTaxable?: number;
  familyRelief?: number;
};

export type PayslipCompany = { name: string; address?: string; city?: string; affiliateCnss?: string; ice?: string };

export type PayslipCumuls = {
  gross: number;
  netTaxable: number;
  employeeSocial: number;
  cnssBase: number;
  incomeTax: number;
  familyRelief: number;
  daysWorked: number;
  netPay: number;
};

export type PayslipLine = {
  code: string;
  label: string;
  number?: string;
  base?: number;
  rate?: string;
  gain?: number;
  deduction?: number;
  employerRate?: string;
  employer?: number;
  total?: boolean;
};

/** Printed content of a part-month bulletin (hrdocs.PayslipView, App.PreviewPayslip). */
export type PayslipView = {
  from: string;
  to: string;
  monthLabel: string;
  lines: PayslipLine[];
  cumuls: { label: string; cumuls: PayslipCumuls; days: number }[];
  netPay: number;
  partial: boolean;
  note?: string;
};

// i18n-ignore-start — the payslip sheet is a legal document: it stays French
// (and LTR) whatever the interface language; see .legal-document.
const CNSS_CAP = 600_000;

/** French amount without currency: 1 532,88 */
export const amount = (centimes?: number) =>
  centimes == null || centimes === 0
    ? ""
    : (centimes / 100).toLocaleString("fr-FR", { minimumFractionDigits: 2, maximumFractionDigits: 2 });

/** Base column: three decimals, 3 431,270. */
const base3 = (centimes?: number) =>
  centimes == null || centimes === 0
    ? ""
    : (centimes / 100).toLocaleString("fr-FR", { minimumFractionDigits: 3, maximumFractionDigits: 3 });

/** Days and hours: two decimals, French comma (26,00). */
const fixed2 = (v: number) => v.toFixed(2).replace(".", ",");

const pct = (bp: number) => (bp / 100).toLocaleString("fr-FR", { minimumFractionDigits: 3, maximumFractionDigits: 3 });

const frenchMonths = ["Janvier", "Février", "Mars", "Avril", "Mai", "Juin", "Juillet", "Août", "Septembre", "Octobre", "Novembre", "Décembre"];

export function periodBounds(period: string) {
  const [year, month] = period.split("-").map(Number);
  const last = new Date(year, month, 0).getDate();
  const yy = String(year).slice(-2);
  const mm = String(month).padStart(2, "0");
  return { from: `01/${mm}/${yy}`, to: `${last}/${mm}/${yy}`, label: `${frenchMonths[month - 1] ?? ""} ${year}` };
}

const shortDate = (iso?: string) => {
  if (!iso || !/^\d{4}-\d{2}-\d{2}$/.test(iso)) return "";
  const [y, m, d] = iso.split("-");
  return `${d}/${m}/${y.slice(-2)}`;
};

export type PayslipField = { label: string; value: string };

/** Twin of PaidByTransfer (internal/payroll): empty, « Vir… » or "transfer". */
const paidByTransfer = (method?: string) => {
  const m = (method ?? "").trim().toLowerCase();
  return m === "" || m.startsWith("vir") || m === "transfer";
};

/** Bank name and last 4 RIB digits for a transfer; nothing for cash or cheque. */
export function maskedAccount(e: Employee): string {
  if (!paidByTransfer(e.paymentMethod)) return "";
  const digits = (e.rib ?? "").replace(/\D/g, "");
  const parts: string[] = [];
  if ((e.bankName ?? "").trim()) parts.push((e.bankName ?? "").trim());
  if (digits.length >= 4) parts.push(`•••• ${digits.slice(-4)}`);
  return parts.join(" ");
}

/** A membership number, empty when unset or "0". */
const setNumber = (v?: string) => {
  const t = (v ?? "").trim();
  return t.replace(/0/g, "") === "" ? "" : t;
};

/**
 * Employee identity grid of the built-in payslip. Twin of PayslipIdentity
 * (internal/hrdocs/payslip.go), pinned by testdata/payslip-lines*.json: the
 * mentions of arrêté 346-05 (art. 370 Code du travail) plus what the employee
 * needs to check the pay. No birth date, CIN, sex, marital status, children
 * count or full RIB (loi 09-08 art. 3).
 */
export function payslipIdentity(e: Employee): PayslipField[] {
  const fields: PayslipField[] = [{ label: "N° CNSS", value: (e.cnss ?? "").trim() || "Entrant" }];
  const hire = shortDate(e.hireDate);
  if (hire) fields.push({ label: "Date d'embauche", value: hire });
  fields.push({ label: "Contrat", value: (e.contractType ?? "").trim() || "CDI" });
  fields.push({ label: "Règlement", value: (e.paymentMethod ?? "").trim() || "Virement" });
  const account = maskedAccount(e);
  if (account) fields.push({ label: "Compte", value: account });
  const mutuelle = setNumber(e.mutuelleNumber);
  if (mutuelle) fields.push({ label: "N° Mutuelle", value: mutuelle });
  const cimr = setNumber(e.cimrNumber);
  if (cimr) fields.push({ label: "N° CIMR", value: cimr });
  fields.push({ label: "Nb déductions", value: String(e.dependants ?? 0) });
  return fields;
}

/** Employee name of the band: a civility only when the sex is set. */
export function payslipName(e: Employee): string {
  const name = `${(e.lastName ?? "").toUpperCase()} ${e.firstName ?? ""}`.trim();
  return e.gender === "F" ? `Mme ${name}` : e.gender === "M" ? `M. ${name}` : name;
}

/** Employer identifiers; an empty one is left out, never printed as a dash. */
export function companyIds(c: PayslipCompany): string {
  return ([["N° CNSS", c.affiliateCnss], ["ICE", c.ice]] as const)
    .filter(([, v]) => (v ?? "").trim())
    .map(([k, v]) => `${k} : ${(v ?? "").trim()}`)
    .join(" · ");
}

/**
 * "Salaire de base" of a calculated row: the prorated base for itemized pay,
 * otherwise gross minus exempt amounts (which already include the non-taxable
 * items) minus taxable items.
 */
export function baseSalaryCentimes(row: PayslipRow): number {
  const e = row.employee;
  // Itemized pay: the engine's prorated base, 0 included (hrdocs.baseSalary).
  return (row.baseProrated && row.baseProrated > 0) || isItemized(e)
    ? (row.baseProrated ?? 0)
    : e.grossCentimes - e.exemptCentimes - (row.taxableGains ?? 0);
}

/** Builds the Sage-style rubric lines of a payslip from a calculated row. */
export function payslipLines(row: PayslipRow): PayslipLine[] {
  const e = row.employee;
  const taxable = row.taxableGross ?? e.grossCentimes - e.exemptCentimes;
  const cnssBase = Math.min(taxable, CNSS_CAP);
  const lines: PayslipLine[] = [];
  const base = baseSalaryCentimes(row);
  // Payé à l'heure: hours × hourly rate (hrdocs.PayslipLines); otherwise the days to the half day.
  if (e.hourlyPaid)
    lines.push({ code: "30", label: "Salaire horaire", number: fixed2((row.hoursHundredths ?? 0) / 100), rate: amount(e.hourlyRateCentimes ?? 0), gain: base });
  else if (e.dailyPaid)
    lines.push({ code: "30", label: "Salaire journalier", number: fixed2(exactDaysWorked(e)), rate: amount(e.dailyRateCentimes ?? 0), gain: base });
  else lines.push({ code: "30", label: "Salaire de Base", number: fixed2(exactDaysWorked(e)), gain: base });
  const hours = [
    ["110", "Heures sup. 25 %", e.overtimeHours25],
    ["120", "Heures sup. 50 %", e.overtimeHours50],
    ["130", "Heures sup. 100 %", e.overtimeHours100],
  ] as const;
  const overtimeHours = hours.reduce((s, [, , h]) => s + (h ?? 0), 0);
  if ((row.overtimePay ?? 0) > 0) {
    const used = hours.filter(([, , h]) => (h ?? 0) > 0);
    if (used.length === 1) lines.push({ code: used[0][0], label: used[0][1], number: fixed2(used[0][2] ?? 0), gain: row.overtimePay });
    else lines.push({ code: "100", label: "Heures supplémentaires", number: fixed2(overtimeHours), gain: row.overtimePay });
  }
  if ((row.seniorityBonus ?? 0) > 0)
    lines.push({ code: "200", label: "Prime d'ancienneté", base: row.seniorityBase || base + (row.overtimePay ?? 0), rate: pct(row.seniorityRateBp ?? 0), gain: row.seniorityBonus });
  for (const item of e.items ?? []) {
    if (item.kind === "gain") lines.push({ code: item.code, label: item.label + (item.taxable ? "" : " (exonérée)"), gain: item.amountCentimes });
  }
  const itemExempt = (e.items ?? []).filter((i) => i.kind === "gain" && !i.taxable).reduce((s, i) => s + i.amountCentimes, 0);
  const legacyExempt = e.exemptCentimes - itemExempt;
  if (legacyExempt > 0) lines.push({ code: "5010", label: "Indemnité de Transport / Exonéré", gain: legacyExempt });
  lines.push({ code: "", label: "Total Brut", gain: e.grossCentimes, total: true });

  // Employer side as printed: CNSS and the AMO 2,26 % share only (display only;
  // the AMO participation, allocations familiales and taxe de formation stay in
  // the calculation, accounting and exports).
  const employerAmo = employerAmoShare(taxable);
  lines.push({ code: "7010", label: "Cotisation CNSS", base: cnssBase, rate: "4,480", deduction: row.employeeCnss, employerRate: "8,980", employer: row.employerCnss });
  lines.push({ code: "7020", label: "Cotisation AMO", base: taxable, rate: "2,260", deduction: row.employeeAmo, employerRate: "2,260", employer: employerAmo });
  if ((row.employeeCimr ?? 0) > 0) lines.push({ code: "7030", label: "Cotisation CIMR", base: taxable, rate: pct(e.cimrRateBp ?? 0), deduction: row.employeeCimr });
  if ((row.mutuelleEmployee ?? 0) > 0) lines.push({ code: "7040", label: "Mutuelle", deduction: row.mutuelleEmployee });
  const employeeSocial = row.employeeCnss + row.employeeAmo + (row.employeeCimr ?? 0) + (row.mutuelleEmployee ?? 0);
  lines.push({ code: "", label: "Total Cotisations", deduction: employeeSocial, employer: (row.employerCnss ?? 0) + employerAmo, total: true });
  if ((row.professionalExpense ?? 0) > 0) lines.push({ code: "7950", label: "Frais professionnels (déduits de l'IR)", number: amount(row.professionalExpense) });
  lines.push({
    code: "8010",
    label: "Prélèvement IGR",
    number: e.dependants > 0 ? `${e.dependants} pers.` : undefined,
    base: row.netTaxable,
    deduction: row.incomeTax,
  });
  if (e.advanceCentimes > 0) lines.push({ code: "9000", label: "Avance sur Salaire", deduction: e.advanceCentimes });
  for (const item of e.items ?? []) {
    if (item.kind === "deduction") lines.push({ code: item.code, label: item.label, deduction: item.amountCentimes });
  }
  return withoutZeroLines(lines);
}

/** Employer AMO printed on the bulletin: 2,26 % of the AMO base (hrdocs.EmployerAMOShare). */
export const employerAmoShare = (taxable: number) => (taxable > 0 ? Math.floor((taxable * 226 + 5_000) / 10_000) : 0);

/** Drops the rubrics with nothing to print (IR at 0, no CIMR…); totals stay. */
export const withoutZeroLines = (lines: PayslipLine[]) =>
  lines.filter((l) => l.total || (l.gain ?? 0) !== 0 || (l.deduction ?? 0) !== 0 || (l.employer ?? 0) !== 0 || (l.code === "7950" && Boolean(l.number)));

export const PAYSLIP_FOOTER = "Pour vous aider à faire valoir vos droits, conservez ce bulletin de paie sans limitation de durée.";

/** Monthly figures in the same shape as year-to-date cumuls. */
export function periodCumuls(row: PayslipRow): PayslipCumuls {
  const e = row.employee;
  const taxable = row.taxableGross ?? e.grossCentimes - e.exemptCentimes;
  return {
    gross: e.grossCentimes,
    netTaxable: row.netTaxable ?? 0,
    employeeSocial: row.employeeCnss + row.employeeAmo + (row.employeeCimr ?? 0) + (row.mutuelleEmployee ?? 0),
    cnssBase: Math.min(taxable, CNSS_CAP),
    incomeTax: row.incomeTax,
    familyRelief: row.familyRelief ?? 0,
    daysWorked: exactDaysWorked(e),
    netPay: row.netPay,
  };
}

/**
 * Printable bulletin de paie (layout of the Sage Paie bulletin used by Moroccan firms).
 * `loadCumuls` / `loadCompany` are injected so the sheet stays testable outside Wails.
 */
export function PayslipSheet({
  row,
  period,
  company,
  cumuls,
  view,
}: {
  row: PayslipRow;
  period: string;
  company: PayslipCompany;
  cumuls?: PayslipCumuls | null;
  /** A part-month bulletin computed by the backend (same figures as its PDF). */
  view?: PayslipView | null;
}) {
  const e = row.employee;
  const monthBounds = periodBounds(period);
  const bounds = view ? { from: view.from, to: view.to, label: view.monthLabel } : monthBounds;
  const lines = view ? view.lines : payslipLines(row);
  const month = periodCumuls(row);
  const year = cumuls ?? month;
  const cumulRows = view
    ? view.cumuls.map((r) => ({ label: r.label, c: r.cumuls, days: r.days }))
    : [
        { label: "Période", c: month, days: exactDaysWorked(row.employee) },
        { label: "Année", c: year, days: year.daysWorked },
      ];
  const net = view ? view.netPay : row.netPay;
  const identity = payslipIdentity(e);
  const cell = (value?: number) => <td className="n">{amount(value)}</td>;
  return (
    // Legal document: French and left-to-right whatever the interface language.
    <article dir="ltr" lang="fr" className="payslip-sheet sage-payslip legal-document" aria-label={`Bulletin de paie ${e.lastName} ${e.firstName} ${bounds.label}`}>
      <header className="sp-head">
        <div className="sp-company">
          <strong>{company.name || "Raison sociale à renseigner"}</strong>
          {company.address && <span>{company.address}{company.city ? ` — ${company.city}` : ""}</span>}
          {companyIds(company) && <span>{companyIds(company)}</span>}
        </div>
        <div className="sp-title">
          <h3>BULLETIN DE PAIE</h3>
          <span>Période du : <b>{bounds.from}</b> au <b>{bounds.to}</b></span>
          <span>Paie du mois de : <b>{bounds.label}</b></span>
        </div>
      </header>
      <section className="sp-employee">
        <div>
          <strong>{payslipName(e)}</strong>
          <span>{e.jobTitle || ""}{e.department ? ` · ${e.department}` : ""}</span>
        </div>
        <b className="sp-matricule">{e.id}</b>
      </section>
      <table className="sp-grid">
        <thead>
          <tr>{identity.map((f) => <th key={f.label}>{f.label}</th>)}</tr>
        </thead>
        <tbody>
          <tr>{identity.map((f) => <td key={f.label}>{f.value}</td>)}</tr>
        </tbody>
      </table>
      <table className="sp-lines payslip-table">
        <thead>
          <tr>
            <th rowSpan={2}>N°</th><th rowSpan={2}>Désignation</th><th rowSpan={2}>Nombre</th><th rowSpan={2}>Base</th>
            <th colSpan={3}>Part salariale</th><th colSpan={2}>Part patronale</th>
          </tr>
          <tr>
            <th>Taux</th><th>Gain</th><th>Retenue</th><th>Taux</th><th>Retenue</th>
          </tr>
        </thead>
        <tbody>
          {lines.map((line, index) => (
            <tr key={`${line.code}-${index}`} className={line.total ? "sp-total" : undefined}>
              <td>{line.code}</td>
              <td>{line.label}</td>
              <td className="n">{line.number ?? ""}</td>
              <td className="n">{base3(line.base)}</td>
              <td className="n">{line.rate ?? ""}</td>
              {cell(line.gain)}
              {cell(line.deduction)}
              <td className="n">{line.employerRate ?? ""}</td>
              {cell(line.employer)}
            </tr>
          ))}
        </tbody>
      </table>
      <table className="sp-cumuls">
        <thead>
          <tr>
            <th>Cumuls</th><th>Salaire brut</th><th>Net imposable</th><th>Charges salariales</th><th>Base CNSS</th>
            <th>Retenue IGR</th><th>Déd. Charges Familiales</th><th>Nbre jours travaillé</th><th className="sp-net-head">NET À PAYER</th>
          </tr>
        </thead>
        <tbody>
          {cumulRows.map(({ label, c, days }, index) => (
            <tr key={label}>
              <th scope="row">{label}</th>
              <td className="n">{amount(c.gross) || "0,00"}</td>
              <td className="n">{amount(c.netTaxable) || "0,00"}</td>
              <td className="n">{amount(c.employeeSocial) || "0,00"}</td>
              <td className="n">{amount(c.cnssBase) || "0,00"}</td>
              <td className="n">{amount(c.incomeTax) || "0,00"}</td>
              <td className="n">{amount(c.familyRelief) || "0,00"}</td>
              <td className="n">{fixed2(days)}</td>
              {index === 0 && <td rowSpan={2} className="sp-net">{amount(net) || "0,00"} MAD</td>}
            </tr>
          ))}
        </tbody>
      </table>
      {view?.note && <p className="sp-partial-note">{view.note}</p>}
      <footer className="sp-foot">{PAYSLIP_FOOTER}</footer>
    </article>
  );
}

// i18n-ignore-end
/** Loads company settings and year-to-date cumuls, then renders the sheet. */
export function PayslipWithData({
  row,
  period,
  loadCompany,
  loadCumuls,
  view,
}: {
  row: PayslipRow;
  period: string;
  loadCompany?: () => Promise<PayslipCompany>;
  loadCumuls?: (period: string, employeeId: string) => Promise<PayslipCumuls>;
  view?: PayslipView | null;
}) {
  const [company, setCompany] = useState<PayslipCompany>({ name: "" });
  const [cumuls, setCumuls] = useState<PayslipCumuls | null>(null);
  useEffect(() => {
    let alive = true;
    loadCompany?.().then((c) => alive && setCompany(c)).catch(() => undefined);
    loadCumuls?.(period, row.employee.id).then((c) => alive && c.daysWorked >= 0 && setCumuls(c)).catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [period, row.employee.id, loadCompany, loadCumuls]);
  return <PayslipSheet row={row} period={period} company={company} cumuls={cumuls} view={view} />;
}

export type PayslipRequest = { period: string; employeeIds: string[]; zip: boolean; startDay?: number; endDay?: number };

type PayslipBindings = {
  SavePayslipsPDF: (request: PayslipRequest) => Promise<{ path: string; warnings?: ExportWarning[] | null }>;
  PrintPayslips: (request: PayslipRequest, options: { printer: string; copies: number; pageImages: string[] }) => Promise<ExportWarning[] | null | void>;
  RenderPayslipsPDF: (request: PayslipRequest) => Promise<PDFFile>;
  PreviewPayslip: (request: PayslipRequest) => Promise<PayslipView>;
  ListDocumentPrinters: () => Promise<PrinterState>;
};

/** The part-month bulletin of one employee (desktop app only). */
export async function loadPayslipView(period: string, employeeId: string, startDay: number, endDay: number) {
  return (await payslipBindings()).PreviewPayslip({ period, employeeIds: [employeeId], zip: false, startDay, endDay });
}

const payslipBindings = async () => (await import("../wailsjs/go/main/App")) as unknown as PayslipBindings;

/**
 * « Enregistrer en PDF » / « Imprimer… » for one payslip (employeeIds = [id])
 * or every payslip of the month (employeeIds empty, optional ZIP of one PDF each).
 * The PDF is generated by the backend from the stored period data.
 */
export function PayslipExportActions({
  period,
  employeeIds = [],
  notify,
  disabled = false,
  startDay,
  endDay,
}: {
  period: string;
  employeeIds?: string[];
  notify: (message: string) => void;
  disabled?: boolean;
  /** A part-month bulletin (days of the period); omitted = the whole month. */
  startDay?: number;
  endDay?: number;
}) {
  const [working, setWorking] = useState("");
  const [printing, setPrinting] = useState(false);
  const batch = employeeIds.length === 0;
  const request = (zip: boolean): PayslipRequest =>
    startDay && endDay ? { period, employeeIds, zip, startDay, endDay } : { period, employeeIds, zip };
  const native = Boolean((window as unknown as { go?: unknown }).go);
  const loadPrinters = useCallback(async () => (await payslipBindings()).ListDocumentPrinters(), []);

  async function save(zip: boolean) {
    if (!native) return notify(t("ef.pdfDesktopOnly"));
    setWorking(zip ? t("slip.preparationDuZip") : t("slip.generationDuPdf"));
    try {
      const saved = await (await payslipBindings()).SavePayslipsPDF(request(zip));
      // An employee whose payroll cannot be calculated is left out (listed here).
      notify(`${batch ? t("slip.bulletinsEnregistres") : t("slip.bulletinEnregistre")} : ${saved.path}${warningsNote(saved.warnings)}`);
    } catch (error) {
      if (!isCancelled(error)) notify(friendlyError(error).replace(/^(startDay|endDay|period):\s*/, ""));
    } finally {
      setWorking("");
    }
  }

  async function print(printer: string, copies: number) {
    setPrinting(false);
    setWorking("Envoi à l’imprimante…");
    try {
      const api = await payslipBindings();
      const options = await printOptionsFor(printer, copies, () => api.RenderPayslipsPDF(request(false)));
      const left = await api.PrintPayslips(request(false), options);
      notify(`${batch ? t("slip.bulletinsEnvoyes") : t("slip.bulletinEnvoye")} à ${printer}.${warningsNote(left || null)}`);
    } catch (error) {
      notify(friendlyError(error).replace(/^(startDay|endDay|period):\s*/, ""));
    } finally {
      setWorking("");
    }
  }

  const busy = disabled || Boolean(working) || !period;
  return (
    <>
      <button type="button" className="button secondary" disabled={busy} onClick={() => save(false)} title={batch ? t("slip.unPdfUnBulletinPar") : undefined}>
        {working && !printing ? working : batch ? t("slip.bulletinsDuMoisPdf") : t("hr.enregistrerEnPdf")}
      </button>
      {batch && (
        <button type="button" className="button secondary" disabled={busy} onClick={() => save(true)} title={t("slip.unPdfParSalarieDans")}>
          Bulletins (ZIP)
        </button>
      )}
      <button type="button" className={batch ? "button secondary" : "button primary"} disabled={busy} onClick={() => (native ? setPrinting(true) : notify(t("livre.limpressionNecessiteLapplicationDeBureau")))}>
        {batch ? t("slip.imprimerLesBulletins") : "Imprimer…"}
      </button>
      {printing && (
        <PrintDialog
          title={batch ? t("slip.imprimerLesBulletins2", { period }) : t("slip.imprimerLeBulletin")}
          load={loadPrinters}
          close={() => setPrinting(false)}
          confirm={print}
        />
      )}
    </>
  );
}
