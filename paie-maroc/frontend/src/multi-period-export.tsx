// Multi-period bank export and payroll analytics summary. Both run on the
// backend from the selected pay months: the bank export packs one validated
// transfer file per period into a ZIP (SIMT headers carry a single date / lot /
// control total, so periods are never merged), and the analytics export writes
// a per-site / per-period summary CSV alongside the raw virement file.
import { useEffect, useRef, useState } from "react";
import { ListPeriods, SaveAnalyticsExport, SaveMultiPeriodExport } from "../wailsjs/go/main/App";
import { friendlyError } from "./document-output";
import { ExportFeedback, useExportFeedback, type ExportWarning } from "./export-feedback";
import { formatMAD } from "./format";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

// A pay period as ListPeriods returns it (only the fields we read).
type ExportPeriod = { period: string; status: string; employeeCount: number };

// The bank formats that make sense as a multi-period batch; the accounting and
// book formats (CNSS, Sage, livre) stay single-period.
const BANK_FORMATS = new Set(["simt500", "iso20022", "csv"]);

export function BatchExportActions({
  format,
  siteId,
  scopeLabel,
  defaultPeriod,
  resolveCompany,
  notify,
  feedback,
  disabled = false,
}: {
  /** Current format of the exports screen (used by the bank batch export). */
  format: string;
  /** Site selector of the header ("ALL" = every site). */
  siteId: string;
  scopeLabel: string;
  /** Pre-selected month (the active period). */
  defaultPeriod: string;
  /** Resolves the ordering-party company (RIB of the selected site), like the single-period export. */
  resolveCompany: () => Promise<unknown>;
  notify: (message: string) => void;
  /** Shared result panel of the exports screen (else this panel shows its own). */
  feedback?: ReturnType<typeof useExportFeedback>;
  disabled?: boolean;
}) {
  const ownFeedback = useExportFeedback(notify);
  const result = feedback ?? ownFeedback;
  const fail = (title: string) => result.show({ tone: "error", title, warnings: [] });
  const [open, setOpen] = useState(false);
  const [periods, setPeriods] = useState<ExportPeriod[]>([]);
  const [selected, setSelected] = useState<string[]>(defaultPeriod ? [defaultPeriod] : []);
  const [working, setWorking] = useState("");
  // Hold notify in a ref so loading the periods never re-fires on a parent
  // re-render (a fresh notify identity would otherwise re-hit ListPeriods).
  const notifyRef = useRef(notify);
  notifyRef.current = notify;

  // Load the period list once the panel is opened (and only then).
  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    if (!isNative()) {
      // Web preview: offer the active period so the controls are still usable.
      setPeriods(defaultPeriod ? [{ period: defaultPeriod, status: "draft", employeeCount: 0 }] : []);
      return;
    }
    (async () => {
      try {
        const list = (await ListPeriods()) as ExportPeriod[];
        if (!cancelled) setPeriods(list);
      } catch (error) {
        if (!cancelled) notifyRef.current(friendlyError(error));
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [open, defaultPeriod]);

  function toggle(period: string) {
    setSelected((current) =>
      current.includes(period) ? current.filter((item) => item !== period) : [...current, period],
    );
  }

  const bankFormat = BANK_FORMATS.has(format);
  const busy = disabled || Boolean(working);

  async function exportBundle() {
    if (!bankFormat) return fail("L’export multi-périodes est réservé aux formats SIMT 500, ISO 20022 et CSV.");
    if (!selected.length) return fail("Sélectionnez au moins une période.");
    setWorking("Génération du lot…");
    try {
      await result.run(
        async () => {
          if (!isNative()) return null;
          const company = await resolveCompany();
          return (await SaveMultiPeriodExport({
            format,
            company,
            periods: selected,
            batchNumber: 1,
            siteId,
          } as never)) as { recordCount?: number; totalCentimes?: number; fileCount?: number; warnings?: ExportWarning[] };
        },
        (saved) =>
          saved
            ? {
                title:
                  `Lot ${format.toUpperCase()} enregistré (${scopeLabel}) · ${saved.fileCount ?? selected.length} fichier(s) · ` +
                  `${saved.recordCount ?? 0} ligne(s) · ${formatMAD(saved.totalCentimes ?? 0)}`,
                warnings: saved.warnings,
              }
            : { title: `Aperçu : lot ${format.toUpperCase()} de ${selected.length} période(s).` },
      );
    } finally {
      setWorking("");
    }
  }

  async function exportAnalytics() {
    if (!selected.length) return fail("Sélectionnez au moins une période.");
    setWorking("Génération de la synthèse…");
    try {
      await result.run(
        async () =>
          isNative()
            ? ((await SaveAnalyticsExport({ periods: selected, siteId } as never)) as {
                rowCount?: number;
                periodCount?: number;
                warnings?: ExportWarning[];
              })
            : null,
        (saved) =>
          saved
            ? {
                title:
                  `Synthèse analytique enregistrée (${scopeLabel}) · ${saved.periodCount ?? selected.length} période(s) · ` +
                  `${saved.rowCount ?? 0} ligne(s).`,
                warnings: saved.warnings,
              }
            : { title: `Aperçu : synthèse analytique de ${selected.length} période(s).` },
      );
    } finally {
      setWorking("");
    }
  }

  return (
    <>
      <button type="button" className="button secondary multi-period-toggle" disabled={disabled} onClick={() => setOpen((v) => !v)}>
        {open ? "Masquer les exports multi-périodes" : "Exports multi-périodes et synthèse"}
      </button>
      {open && (
        <section className="panel export-panel" data-testid="batch-export">
          <div className="export-head">
            <div>
              <h2 className="export-title">Plusieurs périodes en un seul export</h2>
              <p>
                Choisissez les mois à inclure. Le lot bancaire produit un fichier par période dans une archive ZIP ; la
                synthèse analytique agrège les totaux par site et par période.
              </p>
            </div>
          </div>
          <div className="format-picker" role="group" aria-label="Périodes à exporter">
            {periods.length === 0 ? (
              <p className="export-scope">Aucune période disponible.</p>
            ) : (
              periods.map((item) => (
                <button
                  key={item.period}
                  type="button"
                  className={selected.includes(item.period) ? "selected" : ""}
                  aria-pressed={selected.includes(item.period)}
                  onClick={() => toggle(item.period)}
                >
                  <small>{item.status === "closed" ? "Clôturée" : "Brouillon"}</small>
                  <span>{item.period}</span>
                </button>
              ))
            )}
          </div>
          <p className="export-scope" data-testid="batch-export-scope">
            {selected.length} période(s) sélectionnée(s) · périmètre <strong>{scopeLabel}</strong>
          </p>
          <div className="export-actions">
            <button
              type="button"
              className="button primary"
              disabled={busy || !bankFormat || !selected.length}
              title={
                bankFormat
                  ? "Un fichier bancaire par période, regroupés dans un ZIP"
                  : "Disponible pour SIMT 500, ISO 20022 et CSV"
              }
              onClick={() => void exportBundle()}
            >
              {working && working.includes("lot") ? working : `Exporter le lot ${format.toUpperCase()} (ZIP)`}
            </button>
            <button
              type="button"
              className="button secondary"
              disabled={busy || !selected.length}
              title="Totaux par site et par période (effectif, brut, retenues, net, charges)"
              onClick={() => void exportAnalytics()}
            >
              {working && working.includes("synthèse") ? working : "Synthèse analytique (CSV)"}
            </button>
          </div>
        </section>
      )}
      {!feedback && <ExportFeedback feedback={ownFeedback.feedback} dismiss={ownFeedback.dismiss} />}
    </>
  );
}
