// « Contrôler et exporter » (Exports bancaires): scope, issuing account and
// messages. The payroll pages follow the site selector of the header, so the
// export does too: one site exports its own employees from its own RIB and
// CNSS affiliation (when the site has them), « Tous les sites » the company.
import { formatMAD } from "./format";

export type ExportEmployee = { id: string; siteId?: string };
export type ExportSite = { id: string; name: string; rib?: string; cnssAffiliate?: string };
export type ExportSettings = { name: string; affiliateCnss: string; rib: string; participant?: string };
export type ExportCompany = { name: string; affiliateCnss: string; rib: string; participant: string };

export const ALL_SITES = "ALL";
const MAIN_SITE = "SITE-01";
const digits = (value: string | undefined) => (value ?? "").replace(/\D/g, "");

/** Site of an employee as the payroll pages show it (blank = main site). */
export const employeeSiteId = (employee: ExportEmployee) => employee.siteId || MAIN_SITE;

export type ExportScope<E extends ExportEmployee> = { siteId: string; label: string; employees: E[]; site?: ExportSite };

/** Employees covered by an export for the selected site ("ALL" = every site). */
export function exportScope<E extends ExportEmployee>(employees: E[], sites: ExportSite[] | undefined, siteId: string | undefined): ExportScope<E> {
  if (!siteId || siteId === ALL_SITES) {
    const count = sites?.length ?? 0;
    return { siteId: ALL_SITES, label: count > 1 ? `Tous les sites (${count})` : "Toute la société", employees };
  }
  const site = sites?.find((item) => item.id === siteId);
  return {
    siteId,
    site,
    label: site?.name || siteId,
    employees: employees.filter((employee) => employeeSiteId(employee) === siteId),
  };
}

/** Formats whose every line carries the ordering account (company RIB required). */
export const BANK_TRANSFER_FORMATS = new Set(["simt500", "iso20022"]);

/**
 * Issuing company of the file: the site's RIB and CNSS affiliation when it has
 * its own (24-digit RIB), else the company's (Paramètres société). Only a bank
 * transfer file needs the RIB (requireRib); the other exports (Sage, livre,
 * CNSS, CSV) are written without it and the server reports what is missing.
 */
export function exportCompanyFor(settings: ExportSettings, site?: ExportSite, requireRib = true): ExportCompany {
  const siteRib = digits(site?.rib);
  const rib = siteRib.length === 24 ? siteRib : digits(settings.rib);
  if (requireRib && (!(settings.name ?? "").trim() || rib.length !== 24))
    throw new Error("Renseignez la raison sociale et le RIB (24 chiffres) dans Paramètres société.");
  const ownAccount = siteRib.length === 24 && siteRib !== digits(settings.rib);
  return {
    name: (settings.name ?? "").trim(),
    affiliateCnss: digits(site?.cnssAffiliate) || settings.affiliateCnss,
    rib,
    // The participant code is the issuing bank: a site account may be elsewhere.
    participant: ownAccount ? rib.slice(0, 3) : settings.participant || rib.slice(0, 3),
  };
}

/** What the control total of each format adds up. */
export function exportTotalLabel(format: string) {
  if (format === "livre" || format === "cnss-control") return "brut";
  if (format === "sage100") return "total débit";
  return "net à payer";
}

export type ExportOutcome = { name?: string; path?: string; recordCount: number; totalCentimes: number };

export function exportSavedMessage(format: string, scopeLabel: string, outcome: ExportOutcome) {
  const where = outcome.path ? ` · ${outcome.path}` : "";
  return `${outcome.name || format.toUpperCase()} contrôlé et enregistré (${scopeLabel}) · ${outcome.recordCount} ligne(s) · ${exportTotalLabel(format)} ${formatMAD(outcome.totalCentimes)}${where}`;
}

/** A cancelled save dialog is not an error. */
export const isCancelledExport = (error: unknown) => /annulé/i.test(String(error));

export type ScopeRow = { employee: ExportEmployee & { grossCentimes: number }; netPay: number; employerCost: number };
export type ScopeTotals = { count: number; netCentimes: number; grossCentimes: number; employerChargesCentimes: number };

/** Totals of one site (the metric tiles of « Exports bancaires » follow the export scope). */
export function scopeTotals(rows: ScopeRow[], siteId: string): ScopeTotals {
  const totals: ScopeTotals = { count: 0, netCentimes: 0, grossCentimes: 0, employerChargesCentimes: 0 };
  for (const row of rows) {
    if (employeeSiteId(row.employee) !== siteId) continue;
    totals.count++;
    totals.netCentimes += row.netPay;
    totals.grossCentimes += row.employee.grossCentimes;
    totals.employerChargesCentimes += row.employerCost - row.employee.grossCentimes;
  }
  return totals;
}
