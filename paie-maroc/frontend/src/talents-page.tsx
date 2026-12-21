import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent } from "react";
import {
  DeleteTalent,
  GetTalentOnboarding,
  ListDocumentPrinters,
  ListTalents,
  PeekMatricule,
  PrintTalentDocument,
  RenderTalentDocumentPDF,
  SaveTalent,
  SaveTalentDocumentPDF,
  SaveTalentOnboarding,
  TalentReport,
  UpgradeTalentToEmployee,
} from "../wailsjs/go/main/App";
import { PDFPages, PrintDialog, friendlyError, isCancelled, printOptionsFor } from "./document-output";
import type { PDFFile, PrinterState } from "./document-output";
import { DateField } from "./date-picker";
import { BusyButton, Input, SearchInput, Select } from "./form-controls";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";
import type { Accessor } from "./sortable-table";
import { confirmDialog } from "./ui-dialogs";
import { formatMAD, parseDirhamsToCentimes } from "./format";
import { t } from "./i18n";
import "./talents-page.css";

// ---------- Types (mirror internal/talents, JSON tags) ----------

export type TalentKind = "talent" | "stagiaire";
export type TalentStatus = "candidate" | "active" | "ended" | "converted";

export type StageConvention = {
  regime: string;
  startDate?: string;
  endDate?: string;
  etablissement?: string;
  diploma?: string;
  anapecNumber?: string;
  tuteurName?: string;
  tuteurEmail?: string;
  indemniteMonthlyCentimes?: number;
  conventionRef?: string;
};

export type Talent = {
  id: string;
  kind: TalentKind;
  status: TalentStatus;
  firstName: string;
  lastName: string;
  cin?: string;
  cnss?: string;
  birthDate?: string;
  gender?: string;
  email?: string;
  phone?: string;
  address?: string;
  city?: string;
  siteId?: string;
  jobTitle?: string;
  department?: string;
  stage?: StageConvention;
  skills?: string[];
  notes?: string;
  convertedEmployeeId?: string;
  personUid?: string;
  updatedAt?: string;
  [key: string]: unknown;
};

type OnboardingStep = { key: string; label: string; done: boolean; doneAt?: string; doneBy?: string; notes?: string };
type Onboarding = { talentId: string; steps: OnboardingStep[]; notes?: string; updatedAt?: string };

type Report = {
  total: number;
  withinDays: number;
  byKind: Record<string, number>;
  byStatus: Record<string, number>;
  activeStagiaires: number;
  converted: number;
  stagesEndingSoon: { talentId: string; firstName: string; lastName: string; endDate: string; daysLeft: number }[];
};

type SiteRef = { id: string; name: string };

export type TalentDocKind = "attestation_fin_stage" | "lettre_recommandation";

// ---------- Pure helpers ----------

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const today = () => new Date().toISOString().slice(0, 10);
const PAGE_SIZE = 200;
const MAX_PAGES = 100;
const REPORT_DAYS = 30;

export const statusKeys = {
  candidate: "tal.status.candidate",
  active: "tal.status.active",
  ended: "tal.status.ended",
  converted: "tal.status.converted",
} as const;

export const regimeKeys = {
  "": "tal.regime.none",
  stage_academique: "tal.regime.academic",
  stage_pre_embauche: "tal.regime.preEmploi",
  contrat_insertion_anapec: "tal.regime.anapec",
} as const;

const statusBadge: Record<TalentStatus, string> = {
  candidate: "neutral",
  active: "success",
  ended: "warning",
  converted: "neutral",
};

/** Form state of the create/edit dialog: the loaded talent plus money as text. */
export type TalentForm = { talent: Talent; indemnite: string };

export function blankTalent(kind: TalentKind, siteId: string): Talent {
  return {
    id: "",
    kind,
    status: "active",
    firstName: "",
    lastName: "",
    siteId: siteId && siteId !== "ALL" ? siteId : "",
    stage: kind === "stagiaire" ? { regime: "stage_academique" } : undefined,
  };
}

export function toForm(talent: Talent): TalentForm {
  const cents = talent.stage?.indemniteMonthlyCentimes ?? 0;
  return { talent, indemnite: cents ? (cents / 100).toFixed(2).replace(".", ",") : "" };
}

/** Field → message (i18n'd) for the create/edit form. */
export function validateTalentForm(form: TalentForm): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {};
  const x = form.talent;
  if (!x.lastName.trim()) errors.lastName = t("tal.err.lastName");
  if (!x.firstName.trim()) errors.firstName = t("tal.err.firstName");
  if (x.kind === "stagiaire") {
    const cents = parseDirhamsToCentimes(form.indemnite);
    if (form.indemnite.trim() && (Number.isNaN(cents) || cents < 0)) errors.indemnite = t("tal.err.amount");
    const s = x.stage;
    if (s?.startDate && s?.endDate && s.endDate < s.startDate) errors.endDate = t("tal.err.dates");
  }
  return errors;
}

/** Payload for SaveTalent: every loaded field survives (the store saves the whole record). */
export function toTalentPayload(form: TalentForm): Talent {
  const x = form.talent;
  const out: Talent = { ...x, firstName: x.firstName.trim(), lastName: x.lastName.trim() };
  if (x.kind === "stagiaire") {
    const cents = parseDirhamsToCentimes(form.indemnite);
    out.stage = {
      ...(x.stage ?? { regime: "" }),
      indemniteMonthlyCentimes: Number.isFinite(cents) && cents > 0 ? cents : 0,
    };
  } else {
    delete out.stage;
  }
  return out;
}

export function fullName(x: { firstName: string; lastName: string }) {
  return `${x.lastName} ${x.firstName}`.trim();
}

// ---------- Screen ----------

export default function TalentsPage({
  sites,
  activeSiteId = "ALL",
  notify,
  canEdit = true,
  canDocs = true,
}: {
  sites: SiteRef[];
  activeSiteId?: string;
  notify: (message: string) => void;
  /** Go: modulesEmployeeEdit (employees, payroll) — save, delete, onboarding, upgrade. */
  canEdit?: boolean;
  /** Go: modulesHRDocs — attestation / lettre generation. */
  canDocs?: boolean;
}) {
  const [items, setItems] = useState<Talent[] | null>(null);
  const [report, setReport] = useState<Report | null>(null);
  const [loadError, setLoadError] = useState("");
  const [loading, setLoading] = useState(false);
  const [segment, setSegment] = useState<TalentKind>("talent");
  const [query, setQuery] = useState("");
  const [selectedId, setSelectedId] = useState("");
  const [editing, setEditing] = useState<TalentForm | null>(null);
  const [upgrading, setUpgrading] = useState<Talent | null>(null);
  const [docFor, setDocFor] = useState<Talent | null>(null);
  const inFlight = useRef(false);
  const mounted = useRef(true);
  useEffect(
    () => () => {
      mounted.current = false;
    },
    [],
  );

  // One load: every page of the list (sequential), then the report. Segments,
  // search and the active site are filtered client-side (no request).
  const reload = useCallback(async () => {
    if (!isNative() || inFlight.current) return;
    inFlight.current = true;
    setLoading(true);
    try {
      const all: Talent[] = [];
      let cursor = "";
      for (let i = 0; i < MAX_PAGES; i++) {
        const page = await ListTalents(cursor, "", "", "", PAGE_SIZE);
        all.push(...((page.items ?? []) as unknown as Talent[]));
        if (!page.nextCursor || page.nextCursor === cursor) break;
        cursor = page.nextCursor;
      }
      const rep = (await TalentReport(REPORT_DAYS)) as unknown as Report;
      if (!mounted.current) return;
      setItems(all);
      setReport(rep);
      setLoadError("");
    } catch (error) {
      if (mounted.current) setLoadError(friendlyError(error));
    } finally {
      inFlight.current = false;
      if (mounted.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void reload();
  }, [reload]);

  const siteName = useCallback(
    (id?: string) => {
      const key = (id || "SITE-01").toUpperCase();
      return sites.find((s) => s.id.toUpperCase() === key)?.name || key;
    },
    [sites],
  );

  const scoped = useMemo(() => {
    const all = items ?? [];
    if (activeSiteId === "ALL") return all;
    return all.filter((x) => (x.siteId || "SITE-01") === activeSiteId);
  }, [items, activeSiteId]);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return scoped.filter(
      (x) =>
        x.kind === segment &&
        (!q || `${x.firstName} ${x.lastName} ${x.cin ?? ""} ${x.jobTitle ?? ""} ${x.stage?.etablissement ?? ""}`.toLowerCase().includes(q)),
    );
  }, [scoped, segment, query]);

  const counts = useMemo(
    () => ({
      talent: scoped.filter((x) => x.kind === "talent").length,
      stagiaire: scoped.filter((x) => x.kind === "stagiaire").length,
    }),
    [scoped],
  );

  const { sort, onSort } = useSort();
  const accessors: Record<string, Accessor<Talent>> = useMemo(
    () => ({
      name: (x) => fullName(x),
      job: (x) => x.jobTitle,
      site: (x) => siteName(x.siteId),
      status: (x) => x.status,
      school: (x) => x.stage?.etablissement,
      end: (x) => x.stage?.endDate,
    }),
    [siteName],
  );
  const sorted = useSortedRows(rows, sort, accessors);
  const selected = (items ?? []).find((x) => x.id === selectedId) ?? null;
  const isStage = segment === "stagiaire";

  async function remove(x: Talent) {
    const ok = await confirmDialog({
      title: t("tal.deleteTitle"),
      message: t("tal.deleteConfirm", { name: fullName(x) }),
      confirmLabel: t("common.delete"),
      danger: true,
    });
    if (!ok) return;
    try {
      await DeleteTalent(x.id);
      if (selectedId === x.id) setSelectedId("");
      notify(t("tal.deleted", { name: fullName(x) }));
    } catch (error) {
      notify(friendlyError(error));
    }
    await reload();
  }

  return (
    <div className="talents">
      <div className="page-title pm-solo-title">
        <div>
          <span className="eyebrow">{t("tal.eyebrow")}</span>
          <h1>{t("nav.talents")}</h1>
          <p>{t("tal.intro")}</p>
        </div>
        {canEdit && (
          <div className="page-title-actions">
            <button type="button" className="button primary" onClick={() => setEditing(toForm(blankTalent(segment, activeSiteId)))}>
              {isStage ? t("tal.newStagiaire") : t("tal.newTalent")}
            </button>
          </div>
        )}
      </div>

      <ReportStrip report={report} loading={loading} onOpen={(id) => setSelectedId(id)} />

      <div className="talents-toolbar">
        <div className="segmented" role="tablist" aria-label={t("tal.segments")}>
          {(["talent", "stagiaire"] as const).map((k) => (
            <button
              key={k}
              type="button"
              role="tab"
              aria-selected={segment === k}
              className={segment === k ? "active" : ""}
              onClick={() => setSegment(k)}
            >
              {k === "talent" ? t("tal.segTalents", { count: counts.talent }) : t("tal.segStagiaires", { count: counts.stagiaire })}
            </button>
          ))}
        </div>
        <div className="talents-search">
          <SearchInput label={t("tal.search")} value={query} set={setQuery} placeholder={t("tal.searchHint")} />
        </div>
        <button type="button" className="button secondary" onClick={() => void reload()} disabled={loading} aria-busy={loading}>
          {t("tal.refresh")}
        </button>
      </div>

      {/* A failed refresh floats over the page (the table never moves); a
          failed first load takes the table's empty-state slot instead. */}
      {loadError && items && (
        <div className="banner action-toast talents-load-error" role="alert">
          <div>{loadError}</div>
          <button type="button" className="button ghost small icon" aria-label={t("common.close")} onClick={() => setLoadError("")}>
            ×
          </button>
        </div>
      )}

      <div className={selected ? "talents-layout with-side" : "talents-layout"}>
        <section className="panel table-panel">
          <div className="table-scroll tall">
            <table className="talents-table">
              <thead>
                <tr>
                  <SortableTh sortKey="name" sort={sort} onSort={onSort}>{t("tal.col.name")}</SortableTh>
                  <SortableTh sortKey="job" sort={sort} onSort={onSort}>{t("tal.col.job")}</SortableTh>
                  <SortableTh sortKey="site" sort={sort} onSort={onSort}>{t("tal.col.site")}</SortableTh>
                  {isStage && <SortableTh sortKey="school" sort={sort} onSort={onSort}>{t("tal.col.school")}</SortableTh>}
                  {isStage && <SortableTh sortKey="end" sort={sort} onSort={onSort}>{t("tal.col.end")}</SortableTh>}
                  <SortableTh sortKey="status" sort={sort} onSort={onSort}>{t("tal.col.status")}</SortableTh>
                  <th className="col-actions">
                    <span className="visually-hidden">{t("tal.col.actions")}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {sorted.map((x) => (
                  <tr key={x.id} className={x.id === selectedId ? "selected" : undefined}>
                    <td>
                      <button type="button" className="link-button" onClick={() => setSelectedId(x.id === selectedId ? "" : x.id)}>
                        {fullName(x)}
                      </button>
                      {x.convertedEmployeeId && <small className="talents-sub">{t("tal.convertedTo", { id: x.convertedEmployeeId })}</small>}
                    </td>
                    <td>{x.jobTitle || "—"}</td>
                    <td>{siteName(x.siteId)}</td>
                    {isStage && <td>{x.stage?.etablissement || "—"}</td>}
                    {isStage && <td>{x.stage?.endDate || "—"}</td>}
                    <td>
                      <em className={`badge ${statusBadge[x.status] ?? "neutral"}`}>{t(statusKeys[x.status] ?? "tal.status.active")}</em>
                    </td>
                    <td className="col-actions">
                      <div className="row-actions talents-actions">
                        {canEdit && (
                          <button type="button" className="button secondary small" onClick={() => setEditing(toForm(x))}>
                            {t("common.edit")}
                          </button>
                        )}
                        {canDocs && (
                          <button type="button" className="button secondary small" onClick={() => setDocFor(x)}>
                            {t("tal.documents")}
                          </button>
                        )}
                        {/* Secondary actions: icon buttons in fixed slots, so a
                            converted row keeps the same actions width. */}
                        {canEdit &&
                          (x.status !== "converted" && !x.convertedEmployeeId ? (
                            <button
                              type="button"
                              className="icon-button"
                              onClick={() => setUpgrading(x)}
                              title={t("tal.upgrade")}
                              aria-label={t("tal.upgrade")}
                            >
                              <ActionGlyph d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2M9 11a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM19 8v6M22 11h-6" />
                            </button>
                          ) : (
                            <span className="row-action-slot" aria-hidden="true" />
                          ))}
                        {canEdit && (
                          <button
                            type="button"
                            className="icon-button talents-delete"
                            onClick={() => void remove(x)}
                            title={t("common.delete")}
                            aria-label={t("common.delete")}
                          >
                            <ActionGlyph d="M3 6h18M8 6V4h8v2M19 6l-1 15H6L5 6M10 11v6M14 11v6" />
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {items && sorted.length === 0 && <div className="empty-table">{isStage ? t("tal.emptyStagiaires") : t("tal.emptyTalents")}</div>}
            {!items && !loadError && <div className="empty-table">{isNative() ? t("common.loading") : t("tal.nativeOnly")}</div>}
            {!items && loadError && <div className="empty-table talents-load-failed" role="alert">{loadError}</div>}
          </div>
        </section>
        {selected && (
          <OnboardingPanel
            key={selected.id}
            talent={selected}
            canEdit={canEdit}
            notify={notify}
            close={() => setSelectedId("")}
          />
        )}
      </div>

      {editing && (
        <TalentDialog
          initial={editing}
          sites={sites}
          close={() => setEditing(null)}
          notify={notify}
          saved={async (x) => {
            setEditing(null);
            setSegment(x.kind);
            await reload();
          }}
        />
      )}
      {upgrading && (
        <UpgradeDialog
          talent={upgrading}
          close={() => setUpgrading(null)}
          done={() => void reload()}
        />
      )}
      {docFor && <DocumentDialog talent={docFor} close={() => setDocFor(null)} notify={notify} />}
    </div>
  );
}

// ---------- Report strip ----------

/** 15 px stroke glyph for the compact row actions (same drawing rules as the app icons). */
function ActionGlyph({ d }: { d: string }) {
  return (
    <svg width={15} height={15} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={d} />
    </svg>
  );
}

/** Report cards. Rendered with « — » until the report arrives, so the toolbar
 *  and the table do not jump down by a whole card row (only the « ending
 *  soon » list may still add a few lines). */
function ReportStrip({ report, loading, onOpen }: { report: Report | null; loading: boolean; onOpen: (id: string) => void }) {
  const soon = report?.stagesEndingSoon ?? [];
  const blank = " ";
  return (
    <div className="talents-report" aria-label={t("tal.report")} aria-busy={loading && !report}>
      <article className="panel metric">
        <div>
          <span>{t("tal.rep.total")}</span>
        </div>
        <strong>{report ? report.total : "—"}</strong>
        <small>{report ? t("tal.rep.split", { talents: report.byKind?.talent ?? 0, stagiaires: report.byKind?.stagiaire ?? 0 }) : blank}</small>
      </article>
      <article className="panel metric">
        <div>
          <span>{t("tal.rep.activeStagiaires")}</span>
        </div>
        <strong>{report ? report.activeStagiaires : "—"}</strong>
        <small>{report ? t("tal.rep.candidates", { count: report.byStatus?.candidate ?? 0 }) : blank}</small>
      </article>
      <article className="panel metric">
        <div>
          <span>{t("tal.rep.converted")}</span>
        </div>
        <strong>{report ? report.converted : "—"}</strong>
        <small>{t("tal.rep.convertedHint")}</small>
      </article>
      <article className="panel metric talents-soon">
        <div>
          <span>{t("tal.rep.endingSoon", { days: report?.withinDays ?? REPORT_DAYS })}</span>
        </div>
        <strong>{report ? soon.length : "—"}</strong>
        {!report ? (
          <small>{blank}</small>
        ) : soon.length === 0 ? (
          <small>{t("tal.rep.none")}</small>
        ) : (
          <ul>
            {soon.slice(0, 4).map((s) => (
              <li key={s.talentId}>
                <button type="button" className="link-button" onClick={() => onOpen(s.talentId)}>
                  {fullName(s)}
                </button>{" "}
                <small>{t("tal.rep.daysLeft", { count: s.daysLeft })}</small>
              </li>
            ))}
          </ul>
        )}
      </article>
    </div>
  );
}

// ---------- Onboarding ----------

function OnboardingPanel({
  talent,
  canEdit,
  notify,
  close,
}: {
  talent: Talent;
  canEdit: boolean;
  notify: (message: string) => void;
  close: () => void;
}) {
  const [onboarding, setOnboarding] = useState<Onboarding | null>(null);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const busy = useRef(false);

  useEffect(() => {
    if (!isNative()) return;
    let cancelled = false;
    GetTalentOnboarding(talent.id)
      .then((o) => !cancelled && setOnboarding(o as unknown as Onboarding))
      .catch((e) => !cancelled && setError(friendlyError(e)));
    return () => {
      cancelled = true;
    };
  }, [talent.id]);

  async function toggle(index: number, done: boolean) {
    if (!onboarding || busy.current) return;
    busy.current = true;
    setSaving(true);
    const next: Onboarding = {
      ...onboarding,
      steps: onboarding.steps.map((s, i) => (i === index ? { ...s, done, doneAt: done ? today() : "" } : s)),
    };
    // Optimistic: the box shows the click at once (a controlled checkbox would
    // otherwise spring back until the save answers); rolled back on failure.
    const previous = onboarding;
    setOnboarding(next);
    try {
      const saved = (await SaveTalentOnboarding(next as never)) as unknown as Onboarding;
      setOnboarding(saved);
    } catch (e) {
      setOnboarding(previous);
      notify(friendlyError(e));
    } finally {
      busy.current = false;
      setSaving(false);
    }
  }

  const steps = onboarding?.steps ?? [];
  const doneCount = steps.filter((s) => s.done).length;
  return (
    <aside className="panel talents-side" aria-label={t("tal.onboarding")}>
      <div className="talents-side-head">
        <div>
          <span className="eyebrow">{t("tal.onboarding")}</span>
          <h2>{fullName(talent)}</h2>
        </div>
        <button type="button" className="icon-button" onClick={close} aria-label={t("common.close")}>
          ×
        </button>
      </div>
      {error && <p className="field-error" role="alert">{error}</p>}
      {!onboarding && !error && <p className="talents-empty">{t("common.loading")}</p>}
      {onboarding && (
        <>
          <div className="talents-progress" role="progressbar" aria-valuemin={0} aria-valuemax={steps.length} aria-valuenow={doneCount}>
            <span style={{ width: steps.length ? `${(doneCount / steps.length) * 100}%` : "0%" }} />
          </div>
          <p className="talents-sub">{t("tal.progress", { done: doneCount, total: steps.length })}</p>
          <ul className="talents-steps">
            {steps.map((s, i) => (
              <li key={s.key}>
                <label className="pm-check">
                  <input type="checkbox" checked={s.done} disabled={!canEdit || saving} onChange={(e) => void toggle(i, e.target.checked)} />
                  <span>
                    {s.label}
                    {s.done && s.doneAt && <small> · {s.doneAt}</small>}
                  </span>
                </label>
              </li>
            ))}
          </ul>
        </>
      )}
      {talent.kind === "stagiaire" && talent.stage && (
        <dl className="talents-facts">
          <dt>{t("tal.f.regime")}</dt>
          <dd>{t(regimeKeys[(talent.stage.regime || "") as keyof typeof regimeKeys] ?? "tal.regime.none")}</dd>
          <dt>{t("tal.f.tutor")}</dt>
          <dd>{talent.stage.tuteurName || "—"}</dd>
          <dt>{t("tal.f.indemnite")}</dt>
          <dd>{talent.stage.indemniteMonthlyCentimes ? formatMAD(talent.stage.indemniteMonthlyCentimes) : "—"}</dd>
        </dl>
      )}
    </aside>
  );
}

// ---------- Create / edit ----------

function DialogHead({ eyebrow, title, close }: { eyebrow: string; title: string; close: () => void }) {
  return (
    <div className="dialog-head">
      <div>
        <span className="eyebrow">{eyebrow}</span>
        <h2>{title}</h2>
      </div>
      <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
        ×
      </button>
    </div>
  );
}

function TalentDialog({
  initial,
  sites,
  close,
  notify,
  saved,
}: {
  initial: TalentForm;
  sites: SiteRef[];
  close: () => void;
  notify: (message: string) => void;
  saved: (talent: Talent) => void | Promise<void>;
}) {
  const [form, setForm] = useState<TalentForm>(initial);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [tried, setTried] = useState(false);
  const x = form.talent;
  const isNew = !initial.talent.id;
  const errors = validateTalentForm(form);
  const show = (key: string) => (tried ? errors[key] : undefined);

  const set = <K extends keyof Talent>(key: K, value: Talent[K]) => setForm((f) => ({ ...f, talent: { ...f.talent, [key]: value } }));
  const setStage = <K extends keyof StageConvention>(key: K, value: StageConvention[K]) =>
    setForm((f) => ({ ...f, talent: { ...f.talent, stage: { ...(f.talent.stage ?? { regime: "" }), [key]: value } } }));
  const setKind = (kind: TalentKind) =>
    setForm((f) => ({ ...f, talent: { ...f.talent, kind, stage: kind === "stagiaire" ? (f.talent.stage ?? { regime: "stage_academique" }) : f.talent.stage } }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    setTried(true);
    if (busy || Object.keys(errors).length) return;
    if (!isNative()) {
      notify(t("tal.nativeOnly"));
      return;
    }
    setBusy(true);
    setError("");
    try {
      const result = await SaveTalent(toTalentPayload(form) as never);
      const talent = result.talent as unknown as Talent;
      const warnings = result.warnings ?? [];
      notify(warnings.length ? t("tal.savedWarnings", { name: fullName(talent), count: warnings.length }) : t("tal.saved", { name: fullName(talent) }));
      await saved(talent);
    } catch (e) {
      setError(friendlyError(e));
      setBusy(false);
    }
  }

  return (
    <div className="backdrop" onMouseDown={close}>
      <form className="dialog talents-dialog" noValidate onSubmit={submit} onMouseDown={(e) => e.stopPropagation()} aria-label={isNew ? t("tal.createTitle") : t("tal.editTitle")}>
        <DialogHead eyebrow={x.kind === "stagiaire" ? t("tal.kind.stagiaire") : t("tal.kind.talent")} title={isNew ? t("tal.createTitle") : t("tal.editTitle")} close={close} />
        <div className="talents-dialog-body">
          <h3 className="pm-form-section">{t("tal.sec.identity")}</h3>
          <div className="form-grid two">
            <Select label={t("tal.f.kind")} value={x.kind} set={(v) => setKind(v as TalentKind)} disabled={!isNew}>
              <option value="talent">{t("tal.kind.talent")}</option>
              <option value="stagiaire">{t("tal.kind.stagiaire")}</option>
            </Select>
            <Select label={t("tal.col.status")} value={x.status} set={(v) => set("status", v as TalentStatus)} disabled={x.status === "converted"}>
              {(["candidate", "active", "ended"] as const).map((s) => (
                <option key={s} value={s}>{t(statusKeys[s])}</option>
              ))}
              {x.status === "converted" && <option value="converted">{t(statusKeys.converted)}</option>}
            </Select>
            <Input label={t("field.lastName")} value={x.lastName} set={(v) => set("lastName", v)} error={show("lastName")} required />
            <Input label={t("field.firstName")} value={x.firstName} set={(v) => set("firstName", v)} error={show("firstName")} required />
            <Input label={t("field.cin")} value={x.cin ?? ""} set={(v) => set("cin", v)} />
            <Select label={t("field.gender")} value={x.gender ?? ""} set={(v) => set("gender", v)}>
              <option value="">—</option>
              <option value="M">{t("app.masculin")}</option>
              <option value="F">{t("app.feminin")}</option>
            </Select>
            <DateField label={t("field.birthDate")} value={x.birthDate ?? ""} set={(v) => set("birthDate", v)} required={false} />
            <Input label={t("field.phone")} value={x.phone ?? ""} set={(v) => set("phone", v)} inputMode="tel" />
            <div className="span-two">
              <Input label={t("field.email")} value={x.email ?? ""} set={(v) => set("email", v)} inputMode="email" />
            </div>
          </div>

          <h3 className="pm-form-section">{t("tal.sec.poste")}</h3>
          <div className="form-grid two">
            <Input label={t("field.jobTitle")} value={x.jobTitle ?? ""} set={(v) => set("jobTitle", v)} />
            <Input label={t("field.department")} value={x.department ?? ""} set={(v) => set("department", v)} />
            <Select label={t("tal.col.site")} value={x.siteId ?? ""} set={(v) => set("siteId", v)}>
              <option value="">{t("tal.defaultSite")}</option>
              {sites.map((s) => (
                <option key={s.id} value={s.id}>{s.name || s.id}</option>
              ))}
            </Select>
          </div>

          {x.kind === "stagiaire" && (
            <>
              <h3 className="pm-form-section">{t("tal.sec.convention")}</h3>
              <div className="form-grid two">
                <Select label={t("tal.f.regime")} value={x.stage?.regime ?? ""} set={(v) => setStage("regime", v)}>
                  {Object.entries(regimeKeys).map(([value, key]) => (
                    <option key={value} value={value}>{t(key)}</option>
                  ))}
                </Select>
                <Input label={t("tal.f.school")} value={x.stage?.etablissement ?? ""} set={(v) => setStage("etablissement", v)} />
                <Input label={t("tal.f.diploma")} value={x.stage?.diploma ?? ""} set={(v) => setStage("diploma", v)} />
                <Input label={t("tal.f.conventionRef")} value={x.stage?.conventionRef ?? ""} set={(v) => setStage("conventionRef", v)} />
                <DateField label={t("tal.f.start")} value={x.stage?.startDate ?? ""} set={(v) => setStage("startDate", v)} required={false} />
                <div>
                  <DateField label={t("tal.f.end")} value={x.stage?.endDate ?? ""} set={(v) => setStage("endDate", v)} required={false} />
                  {show("endDate") && <small className="field-error">{show("endDate")}</small>}
                </div>
                <Input label={t("tal.f.tutor")} value={x.stage?.tuteurName ?? ""} set={(v) => setStage("tuteurName", v)} />
                <Input label={t("tal.f.tutorEmail")} value={x.stage?.tuteurEmail ?? ""} set={(v) => setStage("tuteurEmail", v)} inputMode="email" />
                <Input
                  label={t("tal.f.indemnite")}
                  hint={t("tal.f.indemniteHint")}
                  value={form.indemnite}
                  set={(v) => setForm((f) => ({ ...f, indemnite: v }))}
                  inputMode="decimal"
                  error={show("indemnite")}
                />
                {x.stage?.regime === "contrat_insertion_anapec" && (
                  <Input label={t("tal.f.anapec")} value={x.stage?.anapecNumber ?? ""} set={(v) => setStage("anapecNumber", v)} />
                )}
              </div>
            </>
          )}
        </div>
        {error && <div className="form-error dialog-error" role="alert">{error}</div>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close}>{t("common.cancel")}</button>
          <BusyButton type="submit" busy={busy} busyText={t("common.saving")} className="button primary">{t("common.save")}</BusyButton>
        </div>
      </form>
    </div>
  );
}

// ---------- Passer collaborateur ----------

export type UpgradeForm = { matricule: string; hireDate: string; contractType: string; gross: string };

/** talents.UpgradeInput has no JSON tags: Go field names are the keys. */
export function toUpgradeInput(form: UpgradeForm) {
  const gross = parseDirhamsToCentimes(form.gross);
  return {
    Matricule: form.matricule.trim(),
    HireDate: form.hireDate,
    ContractType: form.contractType,
    GrossCentimes: Number.isFinite(gross) && gross > 0 ? gross : 0,
    BaseSalaryCentimes: 0,
    Period: form.hireDate.slice(0, 7),
  };
}

export function validateUpgradeForm(form: UpgradeForm): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {};
  if (!form.matricule.trim()) errors.matricule = t("tal.err.matricule");
  if (!/^\d{4}-\d{2}-\d{2}$/.test(form.hireDate)) errors.hireDate = t("tal.err.hireDate");
  const gross = parseDirhamsToCentimes(form.gross);
  if (!form.gross.trim() || Number.isNaN(gross) || gross <= 0) errors.gross = t("tal.err.gross");
  return errors;
}

function UpgradeDialog({ talent, close, done }: { talent: Talent; close: () => void; done: () => void }) {
  const [form, setForm] = useState<UpgradeForm>({
    matricule: "",
    hireDate: today(),
    contractType: talent.stage?.regime === "contrat_insertion_anapec" ? "ANAPEC" : "CDI",
    gross: "",
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [created, setCreated] = useState<{ id: string; warnings: number } | null>(null);
  const [tried, setTried] = useState(false);
  const inFlight = useRef(false);
  const touched = useRef(false);
  const errors = validateUpgradeForm(form);

  // One proposal of the next matricule when the dialog opens (not reserved).
  useEffect(() => {
    if (!isNative()) return;
    let cancelled = false;
    PeekMatricule(talent.siteId || "SITE-01", today())
      .then((p) => {
        // Never written under the user's caret: a proposal arriving while a
        // field of the form has focus would merge with what is being typed.
        const typing = document.activeElement instanceof HTMLInputElement && document.activeElement.closest(".talents-upgrade");
        if (!cancelled && !touched.current && !typing && p?.value) setForm((f) => ({ ...f, matricule: p.value }));
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [talent.siteId]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setTried(true);
    if (inFlight.current || Object.keys(errors).length) return;
    inFlight.current = true;
    setBusy(true);
    setError("");
    try {
      const result = await UpgradeTalentToEmployee(talent.id, toUpgradeInput(form) as never);
      setCreated({ id: result.employee?.id ?? form.matricule, warnings: result.warnings?.length ?? 0 });
    } catch (e) {
      // Shown verbatim: one error means the employee exists but the talent was
      // not marked — the message says not to retry.
      setError(friendlyError(e));
    } finally {
      setBusy(false);
      done();
    }
  }

  if (created) {
    return (
      <div className="backdrop" onMouseDown={close}>
        <div className="dialog compact" role="dialog" aria-label={t("tal.upgradeDone")} onMouseDown={(e) => e.stopPropagation()}>
          <DialogHead eyebrow={t("tal.upgrade")} title={t("tal.upgradeDone")} close={close} />
          <p className="dialog-intro">{t("tal.upgradeCreated", { name: fullName(talent) })}</p>
          <p className="talents-matricule">
            {t("field.matricule")} : <strong data-testid="created-matricule">{created.id}</strong>
          </p>
          {created.warnings > 0 && <p className="talents-sub">{t("tal.upgradeWarnings", { count: created.warnings })}</p>}
          <div className="dialog-actions">
            <button type="button" className="button primary" onClick={close}>{t("common.close")}</button>
          </div>
        </div>
      </div>
    );
  }

  const show = (key: string) => (tried ? errors[key] : undefined);
  return (
    <div className="backdrop" onMouseDown={busy ? undefined : close}>
      <form className="dialog compact talents-upgrade" noValidate onSubmit={submit} onMouseDown={(e) => e.stopPropagation()} aria-label={t("tal.upgradeTitle")}>
        <DialogHead eyebrow={t("tal.upgrade")} title={t("tal.upgradeTitle")} close={close} />
        <div className="form-warning" role="note">{t("tal.upgradeWarn", { name: fullName(talent) })}</div>
        <Input
          label={t("field.matricule")}
          value={form.matricule}
          set={(v) => {
            touched.current = true;
            setForm((f) => ({ ...f, matricule: v }));
          }}
          error={show("matricule")}
          required
        />
        <DateField label={t("field.hireDate")} value={form.hireDate} set={(v) => setForm((f) => ({ ...f, hireDate: v }))} />
        {show("hireDate") && <small className="field-error">{show("hireDate")}</small>}
        <Select label={t("field.contractType")} value={form.contractType} set={(v) => setForm((f) => ({ ...f, contractType: v }))}>
          {/* Contract acronyms are the same in every language. */}
          {["CDI", "CDD"].map((c) => (
            <option key={c} value={c}>
              {c}
            </option>
          ))}
          <option value="ANAPEC">{t("app.anapecIdmaj")}</option>
        </Select>
        <Input label={t("tal.f.gross")} value={form.gross} set={(v) => setForm((f) => ({ ...f, gross: v }))} inputMode="decimal" error={show("gross")} required />
        {error && <div className="form-error dialog-error" role="alert">{error}</div>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={close} disabled={busy}>{t("common.cancel")}</button>
          <BusyButton type="submit" busy={busy} busyText={t("tal.upgrading")} className="button primary">{t("tal.upgradeSubmit")}</BusyButton>
        </div>
      </form>
    </div>
  );
}

// ---------- Documents ----------

export type TalentDocForm = { kind: TalentDocKind; issueDate: string; signatoryName: string; signatoryTitle: string; appreciation: string };

export function toTalentDocInput(talentId: string, form: TalentDocForm) {
  return {
    kind: form.kind,
    talentId,
    issueDate: form.issueDate,
    signatoryName: form.signatoryName.trim(),
    signatoryTitle: form.signatoryTitle.trim(),
    appreciation: form.kind === "lettre_recommandation" ? form.appreciation.trim() : "",
  };
}

function DocumentDialog({ talent, close, notify }: { talent: Talent; close: () => void; notify: (message: string) => void }) {
  const kinds: TalentDocKind[] = talent.kind === "stagiaire" ? ["attestation_fin_stage", "lettre_recommandation"] : ["lettre_recommandation"];
  const [form, setForm] = useState<TalentDocForm>({
    kind: kinds[0],
    issueDate: today(),
    signatoryName: "",
    signatoryTitle: t("tal.doc.defaultTitle"),
    appreciation: "",
  });
  const [doc, setDoc] = useState<PDFFile | null>(null);
  const [docKey, setDocKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [working, setWorking] = useState("");
  const [printing, setPrinting] = useState(false);
  const input = toTalentDocInput(talent.id, form);
  const key = JSON.stringify(input);
  const fresh = Boolean(doc) && docKey === key;
  const valid = Boolean(input.signatoryName) && /^\d{4}-\d{2}-\d{2}$/.test(input.issueDate);
  const kindLabel = (k: TalentDocKind) => (k === "attestation_fin_stage" ? t("tal.doc.attestation") : t("tal.doc.lettre"));

  async function generate() {
    if (busy || !valid) return;
    if (!isNative()) {
      notify(t("tal.nativeOnly"));
      return;
    }
    setBusy(true);
    try {
      const result = (await RenderTalentDocumentPDF(input as never)) as PDFFile;
      setDoc(result);
      setDocKey(key);
    } catch (e) {
      notify(friendlyError(e));
    } finally {
      setBusy(false);
    }
  }

  async function savePDF() {
    setWorking(t("common.saving"));
    try {
      const saved = await SaveTalentDocumentPDF(input as never);
      notify(t("ef.pdfSaved", { path: saved.path }));
    } catch (e) {
      if (!isCancelled(e)) notify(friendlyError(e));
    } finally {
      setWorking("");
    }
  }

  async function printDocument(printer: string, copies: number) {
    setPrinting(false);
    setWorking(t("tal.doc.printing"));
    try {
      const options = await printOptionsFor(printer, copies, async () => (fresh && doc ? doc : ((await RenderTalentDocumentPDF(input as never)) as PDFFile)));
      await PrintTalentDocument(input as never, options as never);
      notify(t("doc.sentToPrinter", { printer, count: copies }));
    } catch (e) {
      notify(friendlyError(e));
    } finally {
      setWorking("");
    }
  }

  const loadPrinters = useCallback(() => ListDocumentPrinters() as Promise<PrinterState>, []);
  return (
    <div className="backdrop" onMouseDown={close}>
      <div className="dialog talents-doc-dialog" role="dialog" aria-label={t("tal.documents")} onMouseDown={(e) => e.stopPropagation()}>
        <DialogHead eyebrow={fullName(talent)} title={t("tal.documents")} close={close} />
        <div className="talents-doc-layout">
          <div className="talents-doc-form">
            <div className="hrdocs-kinds" role="radiogroup" aria-label={t("hr.typeDeDocument")}>
              {kinds.map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={form.kind === k}
                  className={form.kind === k ? "hrdocs-kind selected" : "hrdocs-kind"}
                  onClick={() => setForm((f) => ({ ...f, kind: k }))}
                >
                  {kindLabel(k)}
                </button>
              ))}
            </div>
            <DateField label={t("hr.dateDemission")} value={form.issueDate} set={(v) => setForm((f) => ({ ...f, issueDate: v }))} />
            <Input label={t("hr.signataire")} value={form.signatoryName} set={(v) => setForm((f) => ({ ...f, signatoryName: v }))} placeholder={t("hr.nomEtPrenom")} required />
            <Input label={t("hr.qualite")} value={form.signatoryTitle} set={(v) => setForm((f) => ({ ...f, signatoryTitle: v }))} />
            {form.kind === "lettre_recommandation" && (
              <label className="field pm-control">
                <span className="control-label">
                  {t("tal.doc.appreciation")}
                  <small>{t("tal.doc.appreciationHint")}</small>
                </span>
                <span className="control-shell">
                  <textarea rows={6} value={form.appreciation} onChange={(e) => setForm((f) => ({ ...f, appreciation: e.target.value }))} />
                </span>
              </label>
            )}
            <div className="hrdocs-actions">
              <BusyButton busy={busy} busyText={t("hr.generation")} type="button" className="button primary" onClick={() => void generate()} disabled={busy || !valid}>
                {t("hr.generer")}
              </BusyButton>
            </div>
          </div>
          <section className="talents-doc-preview" aria-label={t("hr.apercuDuDocument")}>
            <header className="hrdocs-preview-head">
              <div className="hrdocs-preview-id">
                <h2>{fresh && doc ? doc.title : kindLabel(form.kind)}</h2>
              </div>
              {fresh && (
                <div className="docout-actions">
                  <button type="button" className="button secondary" onClick={() => void savePDF()} disabled={Boolean(working)}>
                    {t("hr.enregistrerEnPdf")}
                  </button>
                  <button type="button" className="button primary" onClick={() => setPrinting(true)} disabled={Boolean(working)}>
                    {t("tal.doc.print")}
                  </button>
                </div>
              )}
            </header>
            {working && <p className="docout-muted" role="status">{working}</p>}
            {fresh && doc ? <PDFPages file={doc} label={doc.title} /> : <p className="hrdocs-placeholder">{t("hr.renseignezLeFormulairePuisCliquez")}</p>}
          </section>
        </div>
        {printing && (
          <PrintDialog title={`${t("tal.doc.print")} · ${kindLabel(form.kind)}`} load={loadPrinters} close={() => setPrinting(false)} confirm={printDocument} />
        )}
      </div>
    </div>
  );
}
