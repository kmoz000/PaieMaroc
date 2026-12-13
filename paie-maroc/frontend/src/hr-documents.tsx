import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ComputeSTC,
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
import { Input, Select } from "./form-controls";
import { formatMAD, parseDirhamsToCentimes } from "./format";
import { HelpTip } from "./guide/help-tip";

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
}: {
  employees: Employee[];
  notify: (message: string) => void;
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
  const [doc, setDoc] = useState<PDFFile | null>(null);
  const [busy, setBusy] = useState(false);
  const [working, setWorking] = useState("");
  const [printing, setPrinting] = useState(false);
  const [roster, setRoster] = useState<Employee[] | null>(null);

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

  async function generate() {
    if (Object.keys(errors).length) {
      notify(Object.values(errors)[0] ?? "Formulaire incomplet");
      return;
    }
    if (!isNative()) {
      notify("La génération des documents RH nécessite l’application de bureau.");
      return;
    }
    setBusy(true);
    try {
      const result = (await RenderHRDocumentPDF(toHRDocumentInput(form) as never)) as PDFFile;
      setDoc(result);
      notify(`${result.title} généré`);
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
      notify(`PDF enregistré : ${saved.path}`);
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
      const options = await printOptionsFor(printer, copies, async () => doc ?? ((await RenderHRDocumentPDF(input as never)) as PDFFile));
      await PrintHRDocument(input as never, options as never);
      notify(`Document envoyé à ${printer} (${copies} exemplaire${copies > 1 ? "s" : ""}).`);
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
          <span className="eyebrow">DOCUMENTS · RESSOURCES HUMAINES</span>
          <h1>Documents RH</h1>
          <p>Attestations, certificat de travail et solde de tout compte prêts à imprimer au format A4.</p>
        </div>
      </div>

      <div className="hrdocs-layout">
        <section className="panel hrdocs-form">
          <h2>Document</h2>
          <div className="hrdocs-kinds" role="radiogroup" aria-label="Type de document">
            {documentKinds.map((k) => (
              <button
                key={k.value}
                type="button"
                role="radio"
                aria-checked={form.kind === k.value}
                className={form.kind === k.value ? "selected" : ""}
                onClick={() => {
                  update("kind", k.value);
                  setDoc(null);
                }}
              >
                {k.label}
              </button>
            ))}
          </div>

          <Input label="Rechercher un collaborateur" hint="nom, matricule, CIN, CNSS" value={query} set={setQuery} />
          <Select label={`Collaborateur (${matches.length})`} value={form.employeeId} set={(v) => { update("employeeId", v); setDoc(null); }}>
            <option value="">Choisir…</option>
            {matches.map((e) => (
              <option key={e.id} value={e.id}>
                {e.lastName} {e.firstName} · {e.id}
              </option>
            ))}
          </Select>
          {errors.employeeId && form.employeeId === "" && <small className="field-hint">{errors.employeeId}</small>}
          {employee && (
            <p className="hrdocs-employee">
              Embauche : <b>{employee.hireDate || "non renseignée"}</b> · Brut : <b>{formatMAD(employee.grossCentimes)}</b>
              {employee.contractType ? ` · ${employee.contractType}` : ""}
            </p>
          )}

          <div className="hrdocs-row">
            {/* The app's JJ/MM/AAAA picker, as on every other page (not the OS date control). */}
            <div>
              <DateField label="Date d’émission" value={form.issueDate} set={(v) => update("issueDate", v)} />
              {errors.issueDate && <small className="field-error">{errors.issueDate}</small>}
            </div>
            {kind.needsExit && (
              <div>
                <DateField label="Date de sortie" value={form.exitDate} set={(v) => update("exitDate", v)} required={false} />
                {form.exitDate && errors.exitDate && <small className="field-error">{errors.exitDate}</small>}
              </div>
            )}
          </div>
          <div className="hrdocs-row">
            <Input label="Signataire" value={form.signatoryName} set={(v) => update("signatoryName", v)} placeholder="Nom et prénom" />
            <Input label="Qualité" value={form.signatoryTitle} set={(v) => update("signatoryTitle", v)} />
          </div>

          {isSTC && (
            <fieldset className="hrdocs-stc">
              <legend>Solde de tout compte</legend>
              <HelpTip topic="stc" />
              <Select label="Motif de départ" value={form.stc.reason} set={(v) => updateSTC("reason", v)}>
                {stcReasons.map((r) => (
                  <option key={r.value} value={r.value}>
                    {r.label}
                  </option>
                ))}
              </Select>
              <div className="hrdocs-row">
                <Input
                  label="Salaire mensuel de référence"
                  hint={employee ? `vide ou 0 = salaire calculé (≈ ${formatMAD(employee.grossCentimes)})` : "vide ou 0 = salaire calculé"}
                  value={form.stc.monthlyGross}
                  set={(v) => updateSTC("monthlyGross", v)}
                  inputMode="decimal"
                  error={errors.monthlyGross}
                />
                <Input label="Jours travaillés le dernier mois" value={form.stc.daysWorkedLastMonth} set={(v) => updateSTC("daysWorkedLastMonth", v)} inputMode="decimal" error={errors.daysWorkedLastMonth} />
              </div>
              <div className="hrdocs-row">
                <Input
                  label="Jours de congé restants"
                  hint={leaveAuto !== null ? `vide ou 0 = solde ${leaveAuto} j` : "vide ou 0 = solde calculé"}
                  value={form.stc.remainingLeaveDays}
                  set={(v) => updateSTC("remainingLeaveDays", v)}
                  inputMode="decimal"
                  error={errors.remainingLeaveDays}
                />
                <Input label="Jours de préavis payés" value={form.stc.noticeDaysPaid} set={(v) => updateSTC("noticeDaysPaid", v)} inputMode="decimal" error={errors.noticeDaysPaid} />
              </div>
              <div className="hrdocs-row">
                <Input label="Autres sommes dues (MAD)" value={form.stc.other} set={(v) => updateSTC("other", v)} inputMode="decimal" error={errors.other} />
                <Input label="Avances à déduire (MAD)" value={form.stc.advances} set={(v) => updateSTC("advances", v)} inputMode="decimal" error={errors.advances} />
              </div>
              <STCPreview result={preview} error={previewError} waiting={!form.exitDate || !employee} />
            </fieldset>
          )}

          <div className="hrdocs-actions">
            <button type="button" className="button primary" onClick={generate} disabled={busy || Object.keys(errors).length > 0}>
              {busy ? "Génération…" : "Générer"}
            </button>
          </div>
        </section>

        <section className="panel hrdocs-preview" aria-label="Aperçu du document">
          {doc ? (
            <>
              <header>
                <h2>
                  {doc.title}
                  <small>
                    {" "}· {doc.pages} page{doc.pages > 1 ? "s" : ""} · A4
                  </small>
                </h2>
                <div className="docout-actions">
                  <button type="button" className="button secondary" onClick={savePDF} disabled={Boolean(working)}>
                    Enregistrer en PDF
                  </button>
                  <button type="button" className="button primary" onClick={() => setPrinting(true)} disabled={Boolean(working)}>
                    Imprimer…
                  </button>
                </div>
              </header>
              {working && <p className="docout-muted" role="status">{working}</p>}
              <PDFPages file={doc} label={doc.title} />
            </>
          ) : (
            <p className="hrdocs-placeholder">Renseignez le formulaire puis cliquez sur « Générer » pour afficher l’aperçu A4.</p>
          )}
        </section>
      </div>
      {printing && (
        <PrintDialog title={`Imprimer · ${doc?.title ?? "document"}`} load={loadPrinters} close={() => setPrinting(false)} confirm={printDocument} />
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
    [`Indemnité de licenciement (${result.severanceHours} h)`, formatMAD(result.severanceIndemnity)],
    ["Autres sommes", formatMAD(result.other)],
    ["Avances déduites", `− ${formatMAD(result.advances)}`],
  ];
  return (
    <table className="hrdocs-stc-table" aria-live="polite">
      <caption>Aperçu du solde de tout compte (brut)</caption>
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
          <th scope="row">Total</th>
          <td>{formatMAD(result.total)}</td>
        </tr>
      </tfoot>
    </table>
  );
}
