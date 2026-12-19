import { t } from "./i18n";

/** Result of ImportEmployeesCSV / ImportEmployeesCSVToPeriod (store.ImportStats). */
export type EmployeeImportResult = {
  imported: number;
  rejected: number;
  errors?: string[] | null;
  warnings?: string[] | null;
};

const SHOWN = 5;

function excerpt(items: string[], separator: string): string {
  return items.slice(0, SHOWN).join(separator) + (items.length > SHOWN ? " …" : "");
}

/**
 * Status-bar text of an employee CSV import: counts, then the rejected rows
 * with their line numbers and reasons (never only a count), then the notices
 * of imported rows.
 */
export function employeeImportSummary(result: EmployeeImportResult, period = ""): string {
  const errors = result.errors ?? [];
  const warnings = result.warnings ?? [];
  return (
    t("app.collaborateurSImporteSRejet", { imported: result.imported.toLocaleString("fr"), rejected: result.rejected }) +
    (period ? t("app.ajoutesALaPaie", { activePeriod: period }) : "") +
    (errors.length ? t("app.importRejectedRows", { list: excerpt(errors, " · ") }) : "") +
    (warnings.length ? ` — ${warnings.length} point(s) à vérifier : ${excerpt(warnings, " ")}` : "")
  );
}
