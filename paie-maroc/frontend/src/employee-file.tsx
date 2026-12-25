// Fiche collaborateur: identity summary and the full history of one employee
// (payslips, HR documents, leaves, attendance, advances, hire and changes),
// read page by page from GetEmployeeTimeline.
import { useCallback, useEffect, useRef, useState } from "react";
import type { Employee } from "./employee-validation";
import { formatMAD } from "./format";
import { PayslipExportActions, PayslipWithData } from "./payslip";
import type { PayslipCompany, PayslipCumuls, PayslipRow } from "./payslip";
import { EmployeeJournal } from "./employee-journal";
import { EmployeeDocuments } from "./employee-documents";
import "./employee-file.css";
import { catalogs, formatMonth, getLocale, isolateLTR, t, type MessageKey } from "./i18n";
import { translateError } from "./i18n/errors";

export type TimelineKind = "payslip" | "document" | "leave" | "attendance" | "advance" | "hire" | "change" | "transfer";

type HRDocumentInput = {
  kind: string;
  employeeId: string;
  issueDate: string;
  exitDate: string;
  signatoryName: string;
  signatoryTitle: string;
  stc?: unknown;
};

export type TimelineItem = {
  id: string;
  kind: TimelineKind;
  at: string;
  period?: string;
  actor?: string;
  event?: "hire" | "create" | "exit";
  /** Exit reason of an "exit" event. */
  reason?: string;
  payslip?: { status: string; grossCentimes?: number; netCentimes?: number; result?: PayslipRow; error?: string };
  advance?: { advanceCentimes: number; deductions: { code: string; label: string; amountCentimes: number }[] };
  document?: { kind: string; title: string; lastAction: string; uses: number; input?: HRDocumentInput };
  leave?: { type: string; startDate: string; endDate: string; days: number; status: string; note?: string };
  attendance?: { source: "punches" | "navette"; count: number; corrected?: number; first?: string; last?: string; codes?: Record<string, number> };
  changes?: { field: string; before: string; after: string; hidden?: boolean }[];
};

export type EmployeeTimeline = {
  employee: Employee;
  amountsHidden: boolean;
  kinds: TimelineKind[];
  items: TimelineItem[];
  nextCursor: string;
};

export type TimelineQuery = { employeeId: string; kinds: TimelineKind[]; cursor: string; limit: number };

export const PAGE_SIZE = 30;

// Labels resolve at render time in the interface language (i18n keys).
const label = (prefix: string, value: string, fallback = value) => {
  const key = `${prefix}.${value}` as MessageKey;
  return key in catalogs.fr ? t(key) : fallback;
};
export const kindLabel = (kind: TimelineKind) => t(`ef.kind.${kind}` as MessageKey);
const fieldLabel = (field: string) => label("field", field);
const leaveLabel = (type: string) => label("leave", type, t("leave.absence"));
const leaveStatusLabel = (status: string) => (status ? label("leaveStatus", status, "") : "");
const documentLabel = (kind: string) => (kind ? label("doc", kind, "") : "");
const actionLabel = (action: string) => (action ? label("docAction", action, "") : "");

const months = ["janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"];

/** « novembre 2026 » for 2026-11. */
export function monthLabel(period = "") {
  const [year, month] = period.split("-").map(Number);
  if (!(year && month >= 1 && month <= 12)) return period;
  return getLocale() === "fr" ? `${months[month - 1]} ${year}` : formatMonth(period);
}

/** 2026-11-03 → 03/11/2026; "2026-11-03 10:15:00" keeps the time. */
export function displayDate(value = "") {
  const match = /^(\d{4})-(\d{2})-(\d{2})(?:[ T](\d{2}):(\d{2}))?/.exec(value);
  if (!match) return value;
  const date = `${match[3]}/${match[2]}/${match[1]}`;
  return isolateLTR(match[4] ? `${date} · ${match[4]}:${match[5]}` : date);
}

function changeValue(field: string, value: string) {
  if (value === "") return "—";
  if (field.endsWith("Centimes")) return formatMAD(Number(value));
  if (field === "cimrRateBp") return isolateLTR(`${(Number(value) / 100).toLocaleString(getLocale() === "fr" ? "fr-MA" : "en")} %`);
  if (/Date$/.test(field)) return displayDate(value);
  return value;
}

export type ItemText = { title: string; detail: string; badge?: string; tone?: "success" | "neutral" | "warning" };

/** Title and one-line detail of a history item, without any amount when hidden. */
export function describeItem(item: TimelineItem, amountsHidden: boolean): ItemText {
  const money = (centimes?: number) => (amountsHidden || centimes === undefined ? "" : formatMAD(centimes));
  switch (item.kind) {
    case "payslip": {
      const slip = item.payslip;
      const closed = slip?.status === "closed";
      const parts = [money(slip?.grossCentimes) && t("ef.gross", { amount: money(slip?.grossCentimes) }), money(slip?.netCentimes) && t("ef.net", { amount: money(slip?.netCentimes) })];
      return {
        title: t("ef.payslipTitle", { month: monthLabel(item.period) }),
        detail: parts.filter(Boolean).join(" · ") || (amountsHidden ? t("ef.amountsHidden") : slip?.error ? translateError(slip.error) : ""),
        badge: closed ? t("ef.closedBadge") : t("common.draft"),
        tone: closed ? "success" : "neutral",
      };
    }
    case "advance": {
      const advance = item.advance;
      const parts = [];
      if (advance && advance.advanceCentimes > 0) parts.push(t("ef.advance", { amount: money(advance.advanceCentimes) }));
      for (const deduction of advance?.deductions ?? []) parts.push(`${deduction.label || t("ef.deduction")} ${money(deduction.amountCentimes)}`);
      return { title: t("ef.advancesTitle", { month: monthLabel(item.period) }), detail: parts.join(" · ") };
    }
    case "document": {
      const doc = item.document;
      const title = documentLabel(doc?.kind ?? "") || doc?.title || t("doc.generic");
      const action = actionLabel(doc?.lastAction ?? "");
      const dates = [doc?.input?.issueDate && t("ef.issuedOn", { date: displayDate(doc.input.issueDate) }), doc?.input?.exitDate && t("ef.exitOn", { date: displayDate(doc.input.exitDate) })];
      return {
        title,
        detail: [dates.filter(Boolean).join(", "), action && t("ef.lastAction", { action }), doc && doc.uses > 1 ? t("ef.times", { count: doc.uses }) : ""].filter(Boolean).join(" · "),
      };
    }
    case "leave": {
      const leave = item.leave;
      const days = leave ? t("ef.days", { days: leave.days.toLocaleString(getLocale() === "fr" ? "fr-MA" : "en") }) : "";
      return {
        title: leaveLabel(leave?.type ?? ""),
        detail: [t("ef.fromTo", { from: displayDate(leave?.startDate), to: displayDate(leave?.endDate) }), days, leave?.note].filter(Boolean).join(" · "),
        badge: leaveStatusLabel(leave?.status ?? "") || undefined,
        tone: leave?.status === "approved" ? "success" : leave?.status === "rejected" ? "warning" : "neutral",
      };
    }
    case "attendance": {
      const att = item.attendance;
      if (att?.source === "navette") {
        const codes = Object.entries(att.codes ?? {}).map(([code, count]) => `${code} ${count}`).join(" · ");
        return { title: t("ef.navetteTitle", { month: monthLabel(item.period) }), detail: codes };
      }
      const corrected = att?.corrected ? t("ef.corrected", { count: att.corrected }) : "";
      return { title: t("ef.attendanceTitle", { month: monthLabel(item.period) }), detail: `${t("ef.punches", { count: att?.count ?? 0 })}${corrected}` };
    }
    case "hire":
      if (item.event === "exit")
        return {
          title: t("ef.exit"),
          detail: t("ef.exitOn", { date: displayDate(item.at) }),
          badge: item.reason ? label("exitReason", item.reason) : undefined,
          tone: "warning",
        };
      return item.event === "create"
        ? { title: t("ef.created"), detail: item.actor ? t("ef.by", { name: item.actor }) : "" }
        : { title: t("ef.hire"), detail: t("ef.hiredOn", { date: displayDate(item.at) }) };
    case "transfer": {
      const change = item.changes?.[0];
      return { title: t("ef.transfer"), detail: change ? `${change.before || "—"} ${getLocale() === "ar" ? "←" : "→"} ${change.after || "—"}` : "" };
    }
    case "change": {
      const names = (item.changes ?? []).map((change) => fieldLabel(change.field));
      return { title: t("ef.changed"), detail: names.join(getLocale() === "ar" ? "، " : ", ") };
    }
  }
  return { title: item.kind, detail: "" };
}

/** Demo history for the browser preview (no desktop backend). */
export function demoTimeline(employee: Employee): EmployeeTimeline {
  const items: TimelineItem[] = [
    { id: "payslip:2026-10", kind: "payslip", at: "2026-10", period: "2026-10", payslip: { status: "draft", grossCentimes: employee.grossCentimes, netCentimes: Math.round(employee.grossCentimes * 0.82) } },
    { id: "attendance:p:2026-10", kind: "attendance", at: "2026-10", period: "2026-10", attendance: { source: "punches", count: 42, corrected: 1 } },
    { id: "document:1", kind: "document", at: "2026-09-30 10:12:00", actor: "Karim Benali", document: { kind: "attestation_travail", title: "Attestation de travail", lastAction: "print", uses: 2, input: { kind: "attestation_travail", employeeId: employee.id, issueDate: "2026-09-30", exitDate: "", signatoryName: "", signatoryTitle: "" } } },
    { id: "payslip:2026-09", kind: "payslip", at: "2026-09", period: "2026-09", payslip: { status: "closed", grossCentimes: employee.grossCentimes, netCentimes: Math.round(employee.grossCentimes * 0.82) } },
    { id: "advance:2026-09", kind: "advance", at: "2026-09", period: "2026-09", advance: { advanceCentimes: 100000, deductions: [] } },
    { id: "leave:1", kind: "leave", at: "2026-08-10", leave: { type: "conge_paye", startDate: "2026-08-10", endDate: "2026-08-21", days: 10, status: "approved" } },
    { id: "change:c:1", kind: "change", at: "2026-06-01 09:00:00", actor: "Karim Benali", changes: [{ field: "jobTitle", before: "Comptable", after: employee.jobTitle || "Chef comptable" }] },
    { id: "hire:hire", kind: "hire", at: employee.hireDate || "2019-03-01", event: "hire" },
  ];
  return { employee, amountsHidden: false, kinds: ["payslip", "document", "leave", "attendance", "advance", "hire", "change", "transfer"], items, nextCursor: "" };
}

type FileBindings = {
  GetEmployeeTimeline: (query: TimelineQuery) => Promise<EmployeeTimeline>;
  SaveHRDocumentPDF: (input: HRDocumentInput) => Promise<{ path: string }>;
  GetCompanySettings: () => Promise<PayslipCompany>;
  GetEmployeeCumuls: (period: string, employeeId: string) => Promise<PayslipCumuls>;
};

const bindings = async () => (await import("../wailsjs/go/main/App")) as unknown as FileBindings;

export const isDesktop = () => Boolean((window as unknown as { go?: unknown }).go);

async function defaultLoad(query: TimelineQuery, fallback: Employee): Promise<EmployeeTimeline> {
  if (!isDesktop()) {
    const demo = demoTimeline(fallback);
    return { ...demo, items: query.kinds.length ? demo.items.filter((item) => query.kinds.includes(item.kind)) : demo.items };
  }
  return (await bindings()).GetEmployeeTimeline(query);
}

const friendly = (error: unknown) => translateError(error);

const SKELETON_ROWS = 6;

export default function EmployeeFilePage({
  employee: initial,
  siteName,
  onBack,
  notify,
  load,
}: {
  employee: Employee;
  siteName?: (siteId?: string) => string;
  onBack: () => void;
  notify: (message: string) => void;
  load?: (query: TimelineQuery) => Promise<EmployeeTimeline>;
}) {
  const [employee, setEmployee] = useState<Employee>(initial);
  const [amountsHidden, setAmountsHidden] = useState(false);
  const [kinds, setKinds] = useState<TimelineKind[]>([]);
  const [filter, setFilter] = useState<TimelineKind | "all">("all");
  const [items, setItems] = useState<TimelineItem[]>([]);
  const [cursor, setCursor] = useState("");
  const [status, setStatus] = useState<"loading" | "ready" | "more" | "error">("loading");
  const [error, setError] = useState("");
  const [openSlip, setOpenSlip] = useState<TimelineItem | null>(null);
  const [savingDoc, setSavingDoc] = useState("");
  const [tab, setTab] = useState<"history" | "journal" | "documents">("history");
  const backRef = useRef<HTMLButtonElement>(null);
  const request = useRef(0);
  const initialRef = useRef(initial);
  initialRef.current = initial;
  const fetchPage = useCallback(
    (query: TimelineQuery) => (load ? load(query) : defaultLoad(query, initialRef.current)),
    [load],
  );

  useEffect(() => {
    backRef.current?.focus({ preventScroll: true });
  }, []);

  useEffect(() => {
    const id = ++request.current;
    setStatus("loading");
    setError("");
    fetchPage({ employeeId: initial.id, kinds: filter === "all" ? [] : [filter], cursor: "", limit: PAGE_SIZE })
      .then((page) => {
        if (id !== request.current) return;
        setEmployee({ ...initialRef.current, ...page.employee });
        setAmountsHidden(page.amountsHidden);
        setKinds(page.kinds ?? []);
        setItems(page.items ?? []);
        setCursor(page.nextCursor ?? "");
        setStatus("ready");
      })
      .catch((reason) => {
        if (id !== request.current) return;
        setError(friendly(reason));
        setItems([]);
        setCursor("");
        setStatus("error");
      });
  }, [filter, fetchPage, initial.id]);

  async function more() {
    const id = ++request.current;
    setStatus("more");
    try {
      const page = await fetchPage({ employeeId: initial.id, kinds: filter === "all" ? [] : [filter], cursor, limit: PAGE_SIZE });
      if (id !== request.current) return;
      setItems((current) => [...current, ...(page.items ?? [])]);
      setCursor(page.nextCursor ?? "");
      setStatus("ready");
    } catch (reason) {
      if (id !== request.current) return;
      notify(friendly(reason));
      setStatus("ready");
    }
  }

  async function saveDocument(item: TimelineItem) {
    const input = item.document?.input;
    if (!input) return;
    if (!isDesktop()) return notify(t("ef.pdfDesktopOnly"));
    setSavingDoc(item.id);
    try {
      const saved = await (await bindings()).SaveHRDocumentPDF(input);
      notify(t("ef.pdfSaved", { path: saved.path }));
    } catch (reason) {
      if (!/annul/i.test(String(reason))) notify(friendly(reason));
    } finally {
      setSavingDoc("");
    }
  }

  const fullName = `${employee.firstName} ${employee.lastName}`.trim();
  const facts: [string, string][] = [
    [t("field.matricule"), employee.id],
    [t("field.jobTitle"), employee.jobTitle || "—"],
    [t("field.siteId"), siteName ? siteName(employee.siteId) : employee.siteId || "SITE-01"],
    [t("field.contractType"), employee.contractType || "—"],
    [t("ef.hire"), employee.hireDate ? displayDate(employee.hireDate) : "—"],
    [t("field.department"), employee.department || "—"],
    [t("field.category"), employee.category || "—"],
    [t("field.costCenter"), employee.costCenter || "—"],
    ["CNSS", amountsHidden ? t("ef.hidden") : employee.cnss || "—"],
    [t("field.grossCentimes"), amountsHidden ? t("ef.hidden") : formatMAD(employee.grossCentimes ?? 0)],
  ];
  if (!amountsHidden) {
    facts.push(
      [t("field.city"), employee.city || "—"],
      [t("field.nationality"), employee.nationality || t("emp.moroccan")],
    );
    if (employee.idDocType === "passport" || employee.idDocType === "residence")
      facts.push([t(`idDoc.${employee.idDocType}`), employee.idDocNumber || "—"]);
  }
  if (employee.exitDate)
    facts.push([t("field.exitDate"), `${displayDate(employee.exitDate)}${employee.exitReason ? ` · ${label("exitReason", employee.exitReason)}` : ""}`]);
  const initials = fullName
    .split(/\s+/)
    .map((part) => part[0])
    .join("")
    .slice(0, 2)
    .toUpperCase();
  const busy = status === "loading";

  return (
    <div className="employee-file">
      <div className="page-title ef-title">
        <div>
          <button ref={backRef} type="button" className="ef-back" onClick={onBack}>
            <span aria-hidden="true" className="icon-directional">←</span> {t("ef.back")}
          </button>
          <span className="eyebrow">{t("ef.eyebrow", { id: employee.id })}</span>
          <h1>{fullName || employee.id}</h1>
          <p>{t("ef.lead")}</p>
        </div>
      </div>
      <section className="panel ef-summary" aria-label={t("ef.summaryAria")}>
        <b className="avatar ef-avatar" aria-hidden="true">{initials || "?"}</b>
        <dl>
          {facts.map(([label, value]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd><bdi>{value}</bdi></dd>
            </div>
          ))}
        </dl>
      </section>
      <div className="folder-tabs ef-tabs" role="tablist" aria-label={t("ef.summaryAria")}>
        {(["history", "journal", "documents"] as const).map((id) => (
          <button key={id} type="button" role="tab" id={`ef-tab-${id}`} aria-selected={tab === id} aria-controls={`ef-panel-${id}`} className={tab === id ? "active" : ""} onClick={() => setTab(id)}>
            {id === "history" ? t("ef.history") : id === "journal" ? t("ef.journal.title") : t("ef.docs.title")}
          </button>
        ))}
      </div>
      {tab === "journal" && (
        <div role="tabpanel" id="ef-panel-journal" aria-labelledby="ef-tab-journal">
          <EmployeeJournal employee={employee} />
        </div>
      )}
      {tab === "documents" && (
        <div role="tabpanel" id="ef-panel-documents" aria-labelledby="ef-tab-documents">
          <EmployeeDocuments employee={employee} />
        </div>
      )}
      <section className="panel ef-history" id="ef-panel-history" role="tabpanel" aria-labelledby="ef-tab-history" hidden={tab !== "history"}>
        <div className="ef-filters" role="group" aria-label={t("ef.filterAria")}>
          {(["all", ...kinds] as (TimelineKind | "all")[]).map((kind) => (
            <button key={kind} type="button" aria-pressed={filter === kind} className={filter === kind ? "active" : ""} onClick={() => setFilter(kind)}>
              {kind === "all" ? t("ef.all") : kindLabel(kind)}
            </button>
          ))}
        </div>
        <ol className={`ef-timeline${busy && items.length ? " is-refreshing" : ""}`} aria-busy={busy}>
          {busy && !items.length
            ? Array.from({ length: SKELETON_ROWS }, (_, index) => (
                <li key={index} className="ef-item ef-skeleton" aria-hidden="true">
                  <span className="ef-dot" />
                  <div>
                    <i />
                    <i />
                  </div>
                </li>
              ))
            : items.map((item) => {
                const text = describeItem(item, amountsHidden);
                const slip = item.kind === "payslip" && item.payslip?.result && !amountsHidden;
                const doc = item.kind === "document" && item.document?.input;
                return (
                  <li key={item.id} className={`ef-item kind-${item.kind}`}>
                    <span className="ef-dot" aria-hidden="true" />
                    <div className="ef-body">
                      <div className="ef-line">
                        <strong>{text.title}</strong>
                        {text.badge && <em className={`badge ${text.tone ?? "neutral"}`}>{text.badge}</em>}
                        <time>{item.period ? monthLabel(item.period) : displayDate(item.at)}</time>
                      </div>
                      {text.detail && <small>{text.detail}</small>}
                      {item.changes && item.kind === "change" && (
                        <ul className="ef-changes">
                          {item.changes.map((change) => (
                            <li key={change.field}>
                              <span>{fieldLabel(change.field)}</span>
                              {change.hidden ? (
                                <em>{t("ef.valueHidden")}</em>
                              ) : (
                                <>
                                  <s>{changeValue(change.field, change.before)}</s> <span className="icon-directional">→</span> <b>{changeValue(change.field, change.after)}</b>
                                </>
                              )}
                            </li>
                          ))}
                        </ul>
                      )}
                      {item.actor && item.kind !== "hire" && <small className="ef-actor">{t("ef.by", { name: item.actor })}</small>}
                    </div>
                    {(slip || doc) && (
                      <div className="ef-actions">
                        {slip && (
                          <button type="button" className="button secondary small" onClick={() => setOpenSlip(item)}>
                            {t("ef.open")}
                          </button>
                        )}
                        {doc && (
                          <button type="button" className="button secondary small" disabled={Boolean(savingDoc)} onClick={() => saveDocument(item)} aria-busy={savingDoc === item.id}>
                            PDF
                          </button>
                        )}
                      </div>
                    )}
                  </li>
                );
              })}
        </ol>
        {status === "error" && (
          <div className="ef-empty" role="alert">
            {error}
          </div>
        )}
        {status !== "error" && !busy && items.length === 0 && <div className="ef-empty">{t("ef.empty")}</div>}
        <div className="ef-foot">
          {cursor ? (
            <button type="button" className="button secondary" disabled={status === "more" || busy} onClick={more} aria-busy={status === "more"}>
              {t("ef.more")}
            </button>
          ) : (
            <span>{items.length ? t("ef.count", { count: items.length }) : ""}</span>
          )}
        </div>
      </section>
      {openSlip?.payslip?.result && (
        <PayslipFileDialog row={openSlip.payslip.result} period={openSlip.period ?? ""} close={() => setOpenSlip(null)} notify={notify} />
      )}
    </div>
  );
}

async function loadCompany(): Promise<PayslipCompany> {
  if (!isDesktop()) return { name: "" };
  const company = await (await bindings()).GetCompanySettings();
  return { name: company.name, address: company.address, city: company.city, affiliateCnss: company.affiliateCnss, ice: company.ice };
}

async function loadCumuls(period: string, employeeId: string): Promise<PayslipCumuls> {
  if (!isDesktop()) throw new Error("hors application");
  return (await bindings()).GetEmployeeCumuls(period, employeeId);
}

function PayslipFileDialog({ row, period, close, notify }: { row: PayslipRow; period: string; close: () => void; notify: (message: string) => void }) {
  const e = row.employee;
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("ef.payslipAria", { name: `${e.firstName} ${e.lastName}` })} onMouseDown={close}>
      <div className="dialog payslip-dialog" onMouseDown={(event) => event.stopPropagation()}>
        <div className="dialog-head">
          <div>
            <span className="eyebrow">{t("ef.payslipEyebrow", { period })}</span>
            <h2>
              {e.gender === "F" ? t("ef.mrs") : t("ef.mr")} {e.lastName} {e.firstName} · {e.id}
            </h2>
          </div>
          <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>
            ×
          </button>
        </div>
        <PayslipWithData row={row} period={period} loadCompany={loadCompany} loadCumuls={loadCumuls} />
        <div className="dialog-foot">
          <button type="button" className="button secondary" onClick={close}>
            {t("common.close")}
          </button>
          <PayslipExportActions period={period} employeeIds={[e.id]} notify={notify} />
        </div>
      </div>
    </div>
  );
}
