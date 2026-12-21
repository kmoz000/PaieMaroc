import { t } from "./i18n";
import { parseRowMessage, type WarningItem } from "./warnings-list";

/** Result of ImportEmployeesCSV / ImportEmployeesCSVToPeriod (store.ImportStats). */
export type EmployeeImportResult = {
  imported: number;
  rejected: number;
  errors?: string[] | null;
  warnings?: string[] | null;
};

export type ImportNotice = {
  /** Counts (and the payroll month): status bar and toast headline. */
  text: string;
  /** Rejected rows then the notices of imported rows, one per line of the file. */
  items: WarningItem[];
  /** Real number of problems (the server keeps at most 100 messages per list). */
  total: number;
};

/**
 * Outcome of an employee CSV import: a short headline with the counts, and
 * every rejected row and notice as a list (row · state · reason) shown by
 * <WarningsToast/>, never as one long sentence.
 */
export function employeeImportNotice(result: EmployeeImportResult, period = ""): ImportNotice {
  const errors = result.errors ?? [];
  const warnings = result.warnings ?? [];
  const text =
    t("app.collaborateurSImporteSRejet", { imported: result.imported.toLocaleString("fr"), rejected: result.rejected }) +
    (period ? t("app.ajoutesALaPaie", { activePeriod: period }) : "");
  const items: WarningItem[] = [
    ...errors.map((message) => ({ ...parseRowMessage(message), status: t("warn.rejected") })),
    ...warnings.map((message) => ({ ...parseRowMessage(message), status: t("warn.toCheck") })),
  ];
  const total = Math.max(errors.length, result.rejected || 0) + warnings.length;
  return { text, items, total };
}
