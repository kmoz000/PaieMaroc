import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ComputeSTC,
  GenerateHRDocument,
  GetLeaveBalance,
  ListDocumentPrinters,
  ListEmployees,
  PrintHRDocument,
  RenderHRDocumentPDF,
  SaveHRDocumentPDF,
} from "../wailsjs/go/main/App";
import { PDFPages, PrintDialog, friendlyError, isCancelled, printOptionsFor } from "./document-output";
import type { PDFFile, PrinterState } from "./document-output";
import type { Employee } from "./employee-validation";
import { DateField } from "./date-picker";
import { BusyButton, Input, Select } from "./form-controls";
import { Combobox } from "./combobox";
import { formatMAD, parseDirhamsToCentimes } from "./format";
import { LegalTip } from "./rules/legal-tip";
import { t } from "./i18n";

// ---------- Pure helpers ----------

export type HRDocumentKind = "attestation_travail" | "attestation_salaire" | "certificat_travail" | "solde_tout_compte";
export type STCReason = "demission" | "licenciement" | "fin_cdd" | "rupture_conventionnelle" | "retraite";

export const documentKinds: { value: HRDocumentKind; label: string; needsExit: boolean }[] = [
  { value: "attestation_travail", label: "Attestation de travail", needsExit: false },
  { value: "attestation_salaire", label: "Attestation de salaire", needsExit: false },
  { value: "certificat_travail", label: "Certificat de travail (Art. 72)", needsExit: true },
  { value: "solde_tout_compte", label: "Reçu pour solde de tout compte (Art. 73)", needsExit: true },
];

export const stcReasons: { value: STCReason; label: string }[] = [
  { value: "demission", label: "Démission" },
  { value: "licenciement", label: "Licenciement" },
  { value: "fin_cdd", label: "Fin de CDD" },
  { value: "rupture_conventionnelle", label: "Rupture d’un commun accord" },
  { value: "retraite", label: "Départ à la retraite" },
];

export type STCForm = {
  reason: STCReason;
  monthlyGross: string; // dirhams, "" = auto
  daysWorkedLastMonth: string;
  remainingLeaveDays: string; // "" = auto (leave balance)
  noticeDaysPaid: string;
  other: string; // dirhams
  advances: string; // dirhams
};

export type HRForm = {
  kind: HRDocumentKind;
  employeeId: string;
  issueDate: string;
  exitDate: string;
  signatoryName: string;
  signatoryTitle: string;
  stc: STCForm;
};

export const blankSTC: STCForm = {
  reason: "demission",
  monthlyGross: "",
  daysWorkedLastMonth: "0",
  remainingLeaveDays: "",
  noticeDaysPaid: "0",
  other: "",
  advances: "",
};

const isoDate = /^\d{4}-\d{2}-\d{2}$/;
const parseDays = (value: string) => {
  const cleaned = value.trim().replace(",", ".");
  if (cleaned === "") return 0;
  const n = Number(cleaned);
  return Number.isFinite(n) && n >= 0 ? n : Number.NaN;
};

/** Field → message for an incomplete or invalid HR document form. */
export function validateHRForm(form: HRForm): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {};
  const kind = documentKinds.find((k) => k.value === form.kind);
  if (!form.employeeId) errors.employeeId = "Choisissez un collaborateur.";
  if (!isoDate.test(form.issueDate)) errors.issueDate = "Date d’émission requise.";
  if (kind?.needsExit && !isoDate.test(form.exitDate)) errors.exitDate = "Date de sortie requise pour ce document.";
  if (!form.signatoryName.trim()) errors.signatoryName = "Nom du signataire requis.";
  if (form.kind === "solde_tout_compte") {
    for (const key of ["monthlyGross", "other", "advances"] as const) {
      const value = parseDirhamsToCentimes(form.stc[key]);
      if (Number.isNaN(value) || value < 0) errors[key] = "Montant invalide (ex. 8 500,00).";
    }
    for (const key of ["daysWorkedLastMonth", "remainingLeaveDays", "noticeDaysPaid"] as const) {
      if (Number.isNaN(parseDays(form.stc[key]))) errors[key] = "Nombre de jours invalide.";
    }
    if (parseDays(form.stc.daysWorkedLastMonth) > 31) errors.daysWorkedLastMonth = "31 jours maximum.";
  }
  return errors;
}

/** STC payload for the backend. 0 for gross / leave days means "auto" server-side. */
export function toSTCInput(stc: STCForm, hireDate = "", exitDate = "") {
  return {
    hireDate,
    exitDate,
    reason: stc.reason,
    monthlyGrossCentimes: Math.max(0, parseDirhamsToCentimes(stc.monthlyGross) || 0),
    daysWorkedLastMonth: parseDays(stc.daysWorkedLastMonth) || 0,
    remainingLeaveDays: parseDays(stc.remainingLeaveDays) || 0,
    noticeDaysPaid: parseDays(stc.noticeDaysPaid) || 0,
    otherCentimes: Math.max(0, parseDirhamsToCentimes(stc.other) || 0),
    advancesCentimes: Math.max(0, parseDirhamsToCentimes(stc.advances) || 0),
  };
}

export function toHRDocumentInput(form: HRForm) {
  return {
    kind: form.kind,
    employeeId: form.employeeId,
    issueDate: form.issueDate,
    exitDate: form.exitDate,
    signatoryName: form.signatoryName.trim(),
    signatoryTitle: form.signatoryTitle.trim(),
    stc: form.kind === "solde_tout_compte" ? toSTCInput(form.stc) : undefined,
  };
}

export function filterEmployees(employees: Employee[], query: string) {
  const q = query.trim().toLowerCase();
  if (!q) return employees;
  return employees.filter((e) => `${e.id} ${e.firstName} ${e.lastName} ${e.cin} ${e.cnss}`.toLowerCase().includes(q));
}

const today = () => new Date().toISOString().slice(0, 10);
const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const friendly = friendlyError;

/**
 * The document HTML carries its page margins in `@page`, which only applies when
 * printing. For the on-screen iframe we mirror those margins as body padding so
 * the live draft matches the printed A4 instead of sitting flush to the edge.
 */
export function screenReadyHTML(html: string): string {
  const margin = html.match(/@page\{[^}]*margin:\s*([^;}]+)/)?.[1]?.trim() || "20mm";
  const style = `<style>@media screen{html,body{margin:0}body{box-sizing:border-box;padding:${margin}}}</style>`;
  return html.includes("</head>") ? html.replace("</head>", `${style}</head>`) : style + html;
}

type STCResult = {
  seniorityYears: number;
  seniorityMonths: number;
  dailyRate: number;
  hourlyRate: number;
  lastSalary: number;
  leaveIndemnity: number;
  noticeIndemnity: number;
  severanceHours: number;
  severanceIndemnity: number;
  other: number;
  advances: number;
  total: number;
};

// ---------- Screen ----------

export default function HRDocumentsPage({
  employees,
  notify,
  stcPrefill,
}: {
  employees: Employee[];
  notify: (message: string) => void;
  /** « Préparer le STC » of a leaver (Préparer la paie): opens the solde de tout compte for them. */
  stcPrefill?: { employeeId: string; nonce: number } | null;
}) {
  const [form, setForm] = useState<HRForm>({
    kind: "attestation_travail",
    employeeId: "",
    issueDate: today(),
    exitDate: "",
    signatoryName: "",
    signatoryTitle: "Directeur des Ressources Humaines",
    stc: blankSTC,
  });
  const [query, setQuery] = useState("");
  const [preview, setPreview] = useState<STCResult | null>(null);
  const [previewError, setPreviewError] = useState("");
  const [leaveAuto, setLeaveAuto] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [working, setWorking] = useState("");
  const [printing, setPrinting] = useState(false);
  const [roster, setRoster] = useState<Employee[] | null>(null);
  // The committed, pixel-accurate PDF (pdf.js, true A4 scale) from « Générer ».
  // docKey records the input it was rendered from, so we know when it's stale.
  const [doc, setDoc] = useState<PDFFile | null>(null);
  const [docKey, setDocKey] = useState("");
  // Live A4 draft rendered as HTML straight from the form, with no backend side
  // effect. The journaled PDF (RecordHRDocument) is produced only by Générer /
  // Enregistrer / Imprimer — never while the user types.
  const [docHtml, setDocHtml] = useState("");
  const [docHtmlTitle, setDocHtmlTitle] = useState("");
  const [docHtmlError, setDocHtmlError] = useState("");
  const [previewStale, setPreviewStale] = useState(false);
  const latestKey = useRef("");
  const renderedKey = useRef("");
  const erroredKey = useRef("");
  const inFlight = useRef(false);
  const mounted = useRef(true);
  useEffect(() => () => void (mounted.current = false), []);

  // Full employee master list (the workspace list is scoped to the active period).
  useEffect(() => {
    if (!isNative()) return;
    let cancelled = false;
    (async () => {
      const all: Employee[] = [];
      let cursor = "";
      for (let i = 0; i < 100; i++) {
        const page = await ListEmployees(cursor, "", 200);
        all.push(...((page.items ?? []) as unknown as Employee[]));
        if (!page.nextCursor || page.nextCursor === cursor) break;
        cursor = page.nextCursor;
      }
      if (!cancelled) setRoster(all);
    })().catch((error) => notify(friendly(error)));
    return () => {
      cancelled = true;
    };
  }, [notify]);
  const people = roster ?? employees;

  const employee = people.find((e) => e.id === form.employeeId);
  const matches = useMemo(() => filterEmployees(people, query).slice(0, 300), [people, query]);
  const errors = validateHRForm(form);
  const kind = documentKinds.find((k) => k.value === form.kind)!;
  const isSTC = form.kind === "solde_tout_compte";
  const formValid = Object.keys(errors).length === 0;
  // The exact input the live preview should reflect ("" = nothing to render yet).
  const docInputKey = useMemo(() => (formValid ? JSON.stringify(toHRDocumentInput(form)) : ""), [formValid, form]);
  // The committed PDF matches what's on screen; the live HTML draft matches it.
  const pdfFresh = Boolean(doc) && Boolean(docInputKey) && docKey === docInputKey;
  const draftFresh = Boolean(docInputKey) && renderedKey.current === docInputKey;

  // A leaver opened from « Préparer la paie »: solde de tout compte for them.
  useEffect(() => {
    if (stcPrefill?.employeeId) setForm((f) => ({ ...f, kind: "solde_tout_compte", employeeId: stcPrefill.employeeId }));
  }, [stcPrefill?.employeeId, stcPrefill?.nonce]);
  // The exit date and reason of the fiche prefill the STC (still editable).
  useEffect(() => {
    if (!isSTC || !employee?.exitDate) return;
    setForm((f) => {
      if (f.employeeId !== employee.id || f.exitDate) return f;
      const reason = stcReasons.some((r) => r.value === employee.exitReason) ? (employee.exitReason as STCReason) : f.stc.reason;
      return { ...f, exitDate: employee.exitDate ?? "", stc: { ...f.stc, reason } };
    });
  }, [isSTC, employee?.id, employee?.exitDate, employee?.exitReason]);
  const update = <K extends keyof HRForm>(key: K, value: HRForm[K]) => setForm((f) => ({ ...f, [key]: value }));
  const updateSTC = (key: keyof STCForm, value: string) => setForm((f) => ({ ...f, stc: { ...f.stc, [key]: value } }));

  // Auto leave balance at exit date (mirrors the backend default).
  useEffect(() => {
    setLeaveAuto(null);
    if (!isSTC || !isNative() || !form.employeeId || !isoDate.test(form.exitDate)) return;
    let cancelled = false;
    GetLeaveBalance(form.employeeId, form.exitDate)
      .then((b) => !cancelled && setLeaveAuto(b.remainingDays))
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [isSTC, form.employeeId, form.exitDate]);

  // Live STC preview.
  useEffect(() => {
    setPreview(null);
    setPreviewError("");
    if (!isSTC || !isNative() || !employee) return;
    if (!employee.hireDate) {
      setPreviewError("Date d’embauche absente de la fiche salarié.");
      return;
    }
    if (!isoDate.test(form.exitDate)) return;
    const input = toSTCInput(form.stc, employee.hireDate, form.exitDate);
    if (!input.monthlyGrossCentimes) input.monthlyGrossCentimes = employee.grossCentimes;
    if (!input.remainingLeaveDays && leaveAuto) input.remainingLeaveDays = leaveAuto;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      ComputeSTC(input as never)
        .then((r) => !cancelled && setPreview(r as STCResult))
        .catch((e) => !cancelled && setPreviewError(friendly(e)));
    }, 250);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [isSTC, employee, form.exitDate, form.stc, leaveAuto]);

  // Render the live A4 preview for the newest input. One request at a time: a
  // change while a render is running waits, then the latest input is rendered
  // (older responses are dropped); a failed input is not retried on its own.
  const pumpPreview = useCallback(() => {
    const key = latestKey.current;
    if (!isNative() || !key || inFlight.current || key === renderedKey.current || key === erroredKey.current) return;
    inFlight.current = true;
    Promise.resolve()
      .then(() => GenerateHRDocument(JSON.parse(key) as never))
      .then((out) => {
        if (!mounted.current || key !== latestKey.current) return; // a newer edit won
        const rendered = out as unknown as { title: string; html: string };
        renderedKey.current = key;
        setDocHtml(screenReadyHTML(rendered.html ?? ""));
        setDocHtmlTitle(rendered.title ?? "");
        setDocHtmlError("");
      })
      .catch((error) => {
        if (!mounted.current || key !== latestKey.current) return;
        erroredKey.current = key;
        setDocHtmlError(friendly(error));
      })
      .finally(() => {
        inFlight.current = false;
        if (!mounted.current) return;
        const next = latestKey.current;
        if (next && next !== renderedKey.current && next !== erroredKey.current) pumpPreview();
        else setPreviewStale(false);
      });
  }, []);

  // Live document preview, debounced: every edit re-renders the A4, cancelling
  // the pending render on the next change so we never hammer the backend.
  useEffect(() => {
    latestKey.current = docInputKey;
    if (!isNative() || !docInputKey || docInputKey === renderedKey.current) {
      setPreviewStale(false);
      return;
    }
    setPreviewStale(true);
    const timer = window.setTimeout(pumpPreview, 350);
    return () => window.clearTimeout(timer);
  }, [docInputKey, pumpPreview]);

  async function generate() {
    if (Object.keys(errors).length) {
      notify(Object.values(errors)[0] ?? t("hr.formulaireIncomplet"));
      return;
    }
    if (!isNative()) {
      notify(t("hr.laGenerationDesDocumentsRh"));
      return;
    }
    setBusy(true);
    try {
      const result = (await RenderHRDocumentPDF(toHRDocumentInput(form) as never)) as PDFFile;
      setDoc(result);
      setDocKey(docInputKey);
      notify(t("hr.genere", { title: result.title }));
    } catch (error) {
      notify(friendly(error));
    } finally {
      setBusy(false);
    }
  }

  async function savePDF() {
    setWorking("Enregistrement…");
    try {
      const saved = await SaveHRDocumentPDF(toHRDocumentInput(form) as never);
      notify(t("ef.pdfSaved", { path: saved.path }));
    } catch (error) {
      if (!isCancelled(error)) notify(friendly(error));
    } finally {
      setWorking("");
    }
  }

  async function printDocument(printer: string, copies: number) {
    setPrinting(false);
    setWorking("Envoi à l’imprimante…");
    try {
      const input = toHRDocumentInput(form);
      // Reuse the committed PDF when it still matches the form, so a Windows
      // print doesn't write an extra "generate" row to the document journal.
      const options = await printOptionsFor(printer, copies, async () =>
        pdfFresh && doc ? doc : ((await RenderHRDocumentPDF(input as never)) as PDFFile),
      );
      await PrintHRDocument(input as never, options as never);
      notify(t("doc.sentToPrinter", { printer, count: copies }));
    } catch (error) {
      notify(friendly(error));
    } finally {
      setWorking("");
    }
  }

  const loadPrinters = useCallback(() => ListDocumentPrinters() as Promise<PrinterState>, []);

  return (
    <div className="hrdocs">
      <div className="page-title pm-solo-title">
        <div>
          <span className="eyebrow">{t("hr.documentsRessourcesHumaines")}</span>
          <h1>{t("nav.hrdocs")}</h1>
          <p>{t("hr.attestationsCertificatDeTravailEt")}</p>
        </div>
      </div>

      <div className="hrdocs-layout">
        <section className="panel hrdocs-form" aria-label={t("hr.document")}>
          <div className="hrdocs-group">
            <h2 className="hrdocs-group-title">{t("hr.typeDeDocument")}</h2>
            <div className="hrdocs-kinds" role="radiogroup" aria-label={t("hr.typeDeDocument")}>
              {documentKinds.map((k) => (
                <button
                  key={k.value}
                  type="button"
                  role="radio"
                  aria-checked={form.kind === k.value}
                  className={form.kind === k.value ? "hrdocs-kind selected" : "hrdocs-kind"}
                  onClick={() => update("kind", k.value)}
                >
                  {k.label}
                </button>
              ))}
            </div>
          </div>

          <div className="hrdocs-group">
            <h2 className="hrdocs-group-title">Collaborateur</h2>
            <Input label={t("hr.rechercherUnCollaborateur")} hint={t("hr.nomMatriculeCinCnss")} value={query} set={setQuery} />
            <Select label={`Collaborateur (${matches.length})`} value={form.employeeId} set={(v) => update("employeeId", v)}>
              <option value="">{t("hr.choisir")}</option>
              {matches.map((e) => (
                <option key={e.id} value={e.id}>
                  {e.lastName} {e.firstName} · {e.id}
                </option>
              ))}
            </Select>
            {errors.employeeId && form.employeeId === "" && <small className="field-hint">{errors.employeeId}</small>}
            {employee && (
              <p className="hrdocs-employee">
                Embauche : <b>{employee.hireDate || t("hr.nonRenseignee")}</b> {t("hr.brut")} <b>{formatMAD(employee.grossCentimes)}</b>
                {employee.contractType ? ` · ${employee.contractType}` : ""}
              </p>
            )}
          </div>

          <div className="hrdocs-group">
            <h2 className="hrdocs-group-title">Dates et signature</h2>
            <div className="hrdocs-row">
              {/* The app's JJ/MM/AAAA picker, as on every other page (not the OS date control). */}
              <div>
                <DateField label={t("hr.dateDemission")} value={form.issueDate} set={(v) => update("issueDate", v)} />
                {errors.issueDate && <small className="field-error">{errors.issueDate}</small>}
              </div>
              {kind.needsExit && (
                <div>
                  <DateField label={t("hr.dateDeSortie")} value={form.exitDate} set={(v) => update("exitDate", v)} required={false} />
                  {form.exitDate && errors.exitDate && <small className="field-error">{errors.exitDate}</small>}
                </div>
              )}
            </div>
            <div className="hrdocs-row">
              <Combobox kind="signatoryName" label={t("hr.signataire")} value={form.signatoryName} set={(v) => update("signatoryName", v)} placeholder={t("hr.nomEtPrenom")} />
              <Combobox kind="signatoryTitle" label={t("hr.qualite")} value={form.signatoryTitle} set={(v) => update("signatoryTitle", v)} />
            </div>
          </div>

          {isSTC && (
            <fieldset className="hrdocs-stc">
              <legend>{t("doc.solde_tout_compte")}</legend>
              <LegalTip rule="severance" />
              <Select label={t("hr.motifDeDepart")} value={form.stc.reason} set={(v) => updateSTC("reason", v)}>
                {stcReasons.map((r) => (
                  <option key={r.value} value={r.value}>
                    {r.label}
                  </option>
                ))}
              </Select>
              <div className="hrdocs-row">
                <Input
                  label={t("hr.salaireMensuelDeReference")}
                  hint={employee ? t("hr.videOu0SalaireCalcule", { grossCentimes: formatMAD(employee.grossCentimes) }) : t("hr.videOu0SalaireCalcule2")}
                  value={form.stc.monthlyGross}
                  set={(v) => updateSTC("monthlyGross", v)}
                  inputMode="decimal"
                  error={errors.monthlyGross}
                />
                <Input label={t("hr.joursTravaillesLeDernierMois")} value={form.stc.daysWorkedLastMonth} set={(v) => updateSTC("daysWorkedLastMonth", v)} inputMode="decimal" error={errors.daysWorkedLastMonth} />
              </div>
              <div className="hrdocs-row">
                <Input
                  label={t("hr.joursDeCongeRestants")}
                  hint={leaveAuto !== null ? t("hr.videOu0SoldeJ", { leaveAuto }) : t("hr.videOu0SoldeCalcule")}
                  value={form.stc.remainingLeaveDays}
                  set={(v) => updateSTC("remainingLeaveDays", v)}
                  inputMode="decimal"
                  error={errors.remainingLeaveDays}
                />
                <Input label={t("hr.joursDePreavisPayes")} value={form.stc.noticeDaysPaid} set={(v) => updateSTC("noticeDaysPaid", v)} inputMode="decimal" error={errors.noticeDaysPaid} />
              </div>
              <div className="hrdocs-row">
                <Input label={t("hr.autresSommesDuesMad")} value={form.stc.other} set={(v) => updateSTC("other", v)} inputMode="decimal" error={errors.other} />
                <Input label={t("hr.avancesADeduireMad")} value={form.stc.advances} set={(v) => updateSTC("advances", v)} inputMode="decimal" error={errors.advances} />
              </div>
              <STCPreview result={preview} error={previewError} waiting={!form.exitDate || !employee} />
            </fieldset>
          )}

          <div className="hrdocs-actions">
            <BusyButton busy={busy} busyText={t("hr.generation")} type="button" className="button primary" onClick={generate} disabled={busy || !formValid}>
              {t("hr.generer")}
            </BusyButton>
          </div>
        </section>

        <section className="panel hrdocs-preview" aria-label={t("hr.apercuDuDocument")}>
          <header className="hrdocs-preview-head">
            <div className="hrdocs-preview-id">
              <h2>{pdfFresh && doc ? doc.title : draftFresh || previewStale ? docHtmlTitle || kind.label : kind.label}</h2>
              <p className="hrdocs-preview-status" role="status" aria-live="polite">
                {!isNative()
                  ? "Aperçu disponible dans l’application."
                  : pdfFresh && doc
                    ? `Document généré · ${doc.pages} page${doc.pages > 1 ? "s" : ""} · A4`
                    : previewStale
                      ? "Brouillon · mise à jour…"
                      : draftFresh
                        ? "Brouillon · A4"
                        : "A4"}
              </p>
            </div>
            {pdfFresh && (
              <div className="docout-actions">
                <button type="button" className="button secondary" onClick={savePDF} disabled={Boolean(working)}>
                  {t("hr.enregistrerEnPdf")}
                </button>
                <button type="button" className="button primary" onClick={() => setPrinting(true)} disabled={Boolean(working)}>
                  Imprimer…
                </button>
              </div>
            )}
          </header>
          {working && <p className="docout-muted" role="status">{working}</p>}
          {docHtmlError && !pdfFresh && <p className="field-error" role="alert">{docHtmlError}</p>}
          {pdfFresh && doc ? (
            <PDFPages file={doc} label={doc.title} />
          ) : isNative() && docHtml && (draftFresh || previewStale) ? (
            <iframe
              className={previewStale ? "hrdocs-paper is-updating" : "hrdocs-paper"}
              title={docHtmlTitle || kind.label}
              srcDoc={docHtml}
              sandbox=""
            />
          ) : (
            <p className="hrdocs-placeholder">{t("hr.renseignezLeFormulairePuisCliquez")}</p>
          )}
        </section>
      </div>
      {printing && (
        <PrintDialog title={`Imprimer · ${docHtmlTitle || kind.label}`} load={loadPrinters} close={() => setPrinting(false)} confirm={printDocument} />
      )}
    </div>
  );
}

function STCPreview({ result, error, waiting }: { result: STCResult | null; error: string; waiting: boolean }) {
  if (error) return <p className="field-error" role="alert">{error}</p>;
  if (!result) return <p className="hrdocs-placeholder">{waiting ? "Choisissez un collaborateur et une date de sortie pour l’aperçu du calcul." : "Calcul…"}</p>;
  const rows: [string, string][] = [
    ["Ancienneté", `${result.seniorityYears} an(s) ${result.seniorityMonths} mois`],
    ["Taux journalier / horaire", `${formatMAD(result.dailyRate)} / ${formatMAD(result.hourlyRate)}`],
    ["Salaire du dernier mois", formatMAD(result.lastSalary)],
    ["Indemnité compensatrice de congés", formatMAD(result.leaveIndemnity)],
    ["Indemnité de préavis", formatMAD(result.noticeIndemnity)],
    [t("hr.indemniteDeLicenciementH", { severanceHours: result.severanceHours }), formatMAD(result.severanceIndemnity)],
    ["Autres sommes", formatMAD(result.other)],
    ["Avances déduites", `− ${formatMAD(result.advances)}`],
  ];
  return (
    <table className="hrdocs-stc-table" aria-live="polite">
      <caption>{t("hr.apercuDuSoldeDeTout")}</caption>
      <tbody>
        {rows.map(([label, value]) => (
          <tr key={label}>
            <th scope="row">{label}</th>
            <td>{value}</td>
          </tr>
        ))}
      </tbody>
      <tfoot>
        <tr>
          <th scope="row">{t("app.total")}</th>
          <td>{formatMAD(result.total)}</td>
        </tr>
      </tfoot>
    </table>
  );
}
