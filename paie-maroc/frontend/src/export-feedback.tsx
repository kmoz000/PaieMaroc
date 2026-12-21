// Feedback of every export button: a click always ends in a visible result,
// never in silence. settleExport() turns any outcome of the export call (value,
// rejected promise, synchronous throw, cancelled save dialog) into one of
// success / warnings / cancelled / error; <ExportFeedback/> shows it as a
// panel below the export buttons (never over them) with the warnings as a readable list. Each
// result gets a new id, so the same message twice still shows again.
import { useCallback, useRef, useState } from "react";
import { friendlyError, isCancelled } from "./document-output";
import { t } from "./i18n";

/** A data problem the export worked around (Go exporter.Warning). */
export type ExportWarning = { employeeId?: string; employee?: string; field: string; message: string; action: string };

export type ExportOutcome = {
  tone: "success" | "warning" | "cancelled" | "error";
  title: string;
  detail?: string;
  warnings: ExportWarning[];
};

export type ExportSuccess = { title: string; detail?: string; warnings?: ExportWarning[] | null };

const fieldLabels: Record<string, string> = {
  rib: "RIB",
  cnss: "N° CNSS",
  netPay: "Net à payer",
  firstName: "Prénom",
  lastName: "Nom",
  grossCentimes: "Salaire brut",
  id: "Matricule",
  cin: "CIN",
  daysWorked: "Jours travaillés",
  affiliateCnss: "Affiliation CNSS",
  journalCode: "Code journal",
};

/** One readable line: who, which field, what is wrong, what was done. */
export function formatExportWarning(warning: ExportWarning): string {
  const who = warning.employee
    ? `${warning.employee}${warning.employeeId ? ` (${warning.employeeId})` : ""}`
    : warning.employeeId || "";
  const field = fieldLabels[warning.field] ?? warning.field;
  const what = [field, warning.message].filter(Boolean).join(" : ");
  return `${who ? `${who} · ` : ""}${what}${warning.action ? ` — ${warning.action}` : ""}`;
}

/** Status-bar note for a document saved without some employees (payslips, livre). */
export function warningsNote(warnings?: ExportWarning[] | null): string {
  if (!warnings?.length) return "";
  const shown = warnings.slice(0, 3).map(formatExportWarning).join(" ; ");
  return t("exp.warningsNote", { count: warnings.length, shown, more: warnings.length > 3 ? " …" : "" });
}

/**
 * Runs an export call and always resolves with an outcome. `describe` builds
 * the success message from the result; anything that throws (the call itself,
 * synchronously or not, or describe) becomes an error outcome.
 */
export async function settleExport<T>(task: () => Promise<T> | T, describe: (value: T) => ExportSuccess): Promise<ExportOutcome> {
  try {
    const value = await task();
    const success = describe(value);
    const warnings = success.warnings ?? [];
    return {
      tone: warnings.length ? "warning" : "success",
      title: success.title,
      detail: success.detail,
      warnings,
    };
  } catch (error) {
    if (isCancelled(error)) return { tone: "cancelled", title: "Export annulé · aucun fichier enregistré.", warnings: [] };
    // Field-prefixed server errors (startDay: …) read without their prefix.
    const detail = friendlyError(error).replace(/^(startDay|endDay|period):\s*/, "") || "Erreur inconnue.";
    return { tone: "error", title: "L’export a échoué", detail, warnings: [] };
  }
}

/** One-line summary for the status bar. */
export function outcomeSummary(outcome: ExportOutcome): string {
  if (outcome.tone === "error") return `${outcome.title} : ${outcome.detail ?? ""}`;
  if (outcome.tone === "warning") return `${outcome.title} · ${outcome.warnings.length} point(s) à vérifier`;
  return outcome.title;
}

type Shown = ExportOutcome & { id: number };

const AUTO_DISMISS_MS = 6000;

/** State of the feedback panel; run() settles an export and shows the result. */
export function useExportFeedback(notify?: (message: string) => void) {
  const [shown, setShown] = useState<Shown | null>(null);
  const seq = useRef(0);
  const show = useCallback(
    (outcome: ExportOutcome) => {
      seq.current += 1;
      const id = seq.current;
      setShown({ ...outcome, id });
      notify?.(outcomeSummary(outcome));
      // A plain success or a cancel steps aside by itself (it must never sit
      // over the export buttons); warnings and errors stay until closed.
      if (outcome.tone === "success" || outcome.tone === "cancelled")
        setTimeout(() => setShown((current) => (current?.id === id ? null : current)), AUTO_DISMISS_MS);
    },
    [notify],
  );
  const run = useCallback(
    async <T,>(task: () => Promise<T> | T, describe: (value: T) => ExportSuccess) => {
      const outcome = await settleExport(task, describe);
      show(outcome);
      return outcome;
    },
    [show],
  );
  const dismiss = useCallback(() => setShown(null), []);
  return { feedback: shown, run, show, dismiss };
}

/** Result of the last export, shown in the flow below the export buttons (never over them). */
export function ExportFeedback({ feedback, dismiss }: { feedback: Shown | null; dismiss: () => void }) {
  if (!feedback) return null;
  const alert = feedback.tone === "error";
  return (
    <div
      key={feedback.id}
      className={`banner action-toast export-feedback is-${feedback.tone}`}
      role={alert ? "alert" : "status"}
      data-testid="export-feedback"
    >
      <div>
        <strong>{feedback.title}</strong>
        {feedback.detail && <small className="export-feedback-detail">{feedback.detail}</small>}
        {feedback.warnings.length > 0 && (
          <>
            <small>{feedback.warnings.length} point(s) à vérifier :</small>
            <ul className="export-feedback-list">
              {feedback.warnings.map((warning, index) => (
                <li key={index}>{formatExportWarning(warning)}</li>
              ))}
            </ul>
          </>
        )}
      </div>
      <button type="button" className="button ghost small icon" aria-label={t("common.close")} onClick={dismiss}>
        ×
      </button>
    </div>
  );
}
