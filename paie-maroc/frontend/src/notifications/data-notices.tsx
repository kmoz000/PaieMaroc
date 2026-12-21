import { useCallback, useEffect, useRef, useState } from "react";
import { GetDataNotices, ResolveSyncConflict } from "../../wailsjs/go/main/App";
import "./data-notices.css";
import { t } from "../i18n";
import { Select } from "../ds-select";
import { BusyButton } from "../form-controls";
import { ReminderSection, emptyReminders, loadReminders, type AnnualReminderList } from "./annual-reminders";

// Notifications centre: missing or invalid data computed by the backend
// (GetDataNotices: mavalid + payroll.Validate rules). Nothing is stored: a
// notice disappears by itself once the data is fixed.

export type NoticeSeverity = "blocking" | "todo";
/**
 * "system": automatic snapshots (Paramètres › Données), administrators only.
 * "sync": a relay change refused because its matricule (or installation
 * code) belongs to someone else here; resolved by hand.
 */
export type NoticeScope = "company" | "site" | "employee" | "period" | "system" | "sync";

export type DataNoticeField = { field: string; label: string; message: string; severity: NoticeSeverity };
export type DataNotice = {
  id: string;
  scope: NoticeScope;
  entityId: string;
  siteId: string;
  label: string;
  severity: NoticeSeverity;
  fields: DataNoticeField[];
};
export type DataNoticeSite = { siteId: string; name: string; blocking: number; todo: number };
export type DataNotices = {
  blocking: number;
  todo: number;
  sites: DataNoticeSite[];
  general: DataNotice[];
  employees: DataNotice[];
  nextCursor: string;
  employeeMatches: number;
};

/** Where « Compléter » leads: the record and the exact form field. */
export type NoticeTarget = { scope: NoticeScope; entityId: string; field: string };

const isNative = Boolean((window as unknown as { go?: unknown }).go);
const empty: DataNotices = { blocking: 0, todo: 0, sites: [], general: [], employees: [], nextCursor: "", employeeMatches: 0 };

/** Refresh rules: one request in flight, at most every MIN_INTERVAL, polled every POLL_INTERVAL. */
export const MIN_INTERVAL = 15_000;
export const POLL_INTERVAL = 120_000;
export const PAGE_SIZE = 30;
/** Fired after a save that may fix a notice (the bell refreshes, throttled). */
export const DATA_CHANGED_EVENT = "radex:data-changed";
const TARGET_EVENT = "radex:notice-target";
const OPEN_EVENT = "radex:open-notices";

export async function loadNotices(siteId: string, cursor: string, blockingOnly: boolean): Promise<DataNotices> {
  if (!isNative) return empty;
  const result = (await GetDataNotices(siteId === "ALL" ? "" : siteId, cursor, PAGE_SIZE, blockingOnly)) as unknown as DataNotices;
  return { ...empty, ...result, general: result.general || [], employees: result.employees || [], sites: result.sites || [] };
}

// ---- Deep links ------------------------------------------------------------

let pendingTarget: NoticeTarget | null = null;

/** Hands a target to the page that owns it (the page may mount later). */
export function sendNoticeTarget(target: NoticeTarget) {
  pendingTarget = target;
  window.dispatchEvent(new CustomEvent(TARGET_EVENT));
}

/** Calls handler with the pending target of this scope, now and on later sends. */
export function onNoticeTarget(scope: NoticeScope, handler: (target: NoticeTarget) => void): () => void {
  const take = () => {
    if (pendingTarget && pendingTarget.scope === scope) {
      const target = pendingTarget;
      pendingTarget = null;
      handler(target);
    }
  };
  take();
  window.addEventListener(TARGET_EVENT, take);
  return () => window.removeEventListener(TARGET_EVENT, take);
}

/** Focuses the form field named `field` once it is rendered (lazy pages, dialogs). */
export function focusFieldWhenReady(field: string, timeoutMs = 4000): void {
  const started = Date.now();
  const attempt = () => {
    const element = document.querySelector<HTMLElement>(`[name="${CSS.escape(field)}"]`);
    if (element) {
      element.scrollIntoView({ block: "center" });
      element.focus();
      const control = element.closest(".field") || element;
      control.classList.add("notice-flash");
      window.setTimeout(() => control.classList.remove("notice-flash"), 2400);
      return;
    }
    if (Date.now() - started < timeoutMs) window.setTimeout(attempt, 80);
  };
  window.setTimeout(attempt, 0);
}

/** Opens the notifications panel from anywhere (banner « Voir »). */
export function openNotices(blockingOnly = false) {
  window.dispatchEvent(new CustomEvent(OPEN_EVENT, { detail: { blockingOnly } }));
}

/** Tells the bell that data changed (after a save); it refreshes, throttled. */
export function notifyDataChanged() {
  window.dispatchEvent(new CustomEvent(DATA_CHANGED_EVENT));
}

// ---- Throttled loader --------------------------------------------------------

function useThrottledNotices(siteId: string) {
  const [data, setData] = useState<DataNotices>(empty);
  const [reminders, setReminders] = useState<AnnualReminderList>(emptyReminders);
  const [error, setError] = useState("");
  const inFlight = useRef(false);
  const last = useRef(0);
  const alive = useRef(true);
  const refresh = useCallback(
    async (force = false) => {
      if (inFlight.current) return;
      if (!force && Date.now() - last.current < MIN_INTERVAL) return;
      inFlight.current = true;
      last.current = Date.now();
      try {
        // Same request cycle: the yearly reminders never add a second poller.
        const [next, nextReminders] = await Promise.all([loadNotices(siteId, "", false), loadReminders(siteId)]);
        if (alive.current) {
          setData(next);
          setReminders(nextReminders);
          setError("");
        }
      } catch (reason) {
        if (alive.current) setError(String((reason as Error)?.message || reason));
      } finally {
        inFlight.current = false;
      }
    },
    [siteId],
  );
  useEffect(() => {
    alive.current = true;
    void refresh(true);
    const timer = window.setInterval(() => void refresh(), POLL_INTERVAL);
    const onFocus = () => void refresh();
    window.addEventListener("focus", onFocus);
    window.addEventListener(DATA_CHANGED_EVENT, onFocus);
    return () => {
      alive.current = false;
      window.clearInterval(timer);
      window.removeEventListener("focus", onFocus);
      window.removeEventListener(DATA_CHANGED_EVENT, onFocus);
    };
  }, [refresh]);
  return { data, setData, reminders, error, refresh };
}

// ---- Bell and panel --------------------------------------------------------------

function BellIcon() {
  return (
    <svg viewBox="0 0 24 24" width="18" height="18" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d="M6 8a6 6 0 0 1 12 0c0 7 3 8 3 8H3s3-1 3-8" />
      <path d="M10.3 20a1.9 1.9 0 0 0 3.4 0" />
    </svg>
  );
}

const severityTitle = (severity: NoticeSeverity) =>
  severity === "blocking" ? t("notices.severity.blocking") : t("notices.severity.todo");

function NoticeItem({
  notice,
  onComplete,
  onResolve,
}: {
  notice: DataNotice;
  onComplete: (target: NoticeTarget) => void;
  /** Relay conflicts ("sync"): mark as handled instead of « Compléter ». */
  onResolve?: (notice: DataNotice) => void;
}) {
  const first = notice.fields.find((field) => field.severity === notice.severity) || notice.fields[0];
  if (notice.scope === "sync")
    return (
      <li className={`notice-item ${notice.severity}`} data-testid="sync-conflict">
        <div className="notice-item-head">
          <strong>{notice.label}</strong>
          {onResolve && (
            <button type="button" className="button secondary small" onClick={() => onResolve(notice)}>
              {t("notif.resolve")}
            </button>
          )}
        </div>
        <ul className="notice-fields">
          {notice.fields.map((field) => (
            <li key={field.field} className={field.severity}>
              {field.message}
            </li>
          ))}
        </ul>
      </li>
    );
  return (
    <li className={`notice-item ${notice.severity}`}>
      <div className="notice-item-head">
        <strong>{notice.label}</strong>
        {first && (
          <button
            type="button"
            className="button secondary small"
            onClick={() => onComplete({ scope: notice.scope, entityId: notice.entityId, field: first.field })}
          >
            {t("notif.completer")}
          </button>
        )}
      </div>
      <ul className="notice-fields">
        {notice.fields.map((field) => (
          <li key={field.field} className={field.severity}>
            <button
              type="button"
              className="link-button"
              onClick={() => onComplete({ scope: notice.scope, entityId: notice.entityId, field: field.field })}
            >
              {field.label}
            </button>{" "}
            — {field.message}
          </li>
        ))}
      </ul>
    </li>
  );
}

export function NotificationBell({
  activeSiteId,
  onComplete,
}: {
  activeSiteId: string;
  onComplete: (target: NoticeTarget) => void;
}) {
  const [siteFilter, setSiteFilter] = useState(activeSiteId || "ALL");
  useEffect(() => setSiteFilter(activeSiteId || "ALL"), [activeSiteId]);
  const { data, setData, reminders, error, refresh } = useThrottledNotices(siteFilter);
  const [open, setOpen] = useState(false);
  const [blockingOnly, setBlockingOnly] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const total = data.blocking + data.todo + reminders.items.length;

  useEffect(() => {
    const onOpen = (event: Event) => {
      setBlockingOnly(Boolean((event as CustomEvent<{ blockingOnly?: boolean }>).detail?.blockingOnly));
      setOpen(true);
      void refresh(true);
    };
    window.addEventListener(OPEN_EVENT, onOpen);
    return () => window.removeEventListener(OPEN_EVENT, onOpen);
  }, [refresh]);
  useEffect(() => {
    if (!open) return;
    const close = (event: PointerEvent) => {
      if (!root.current?.contains(event.target as Node)) setOpen(false);
    };
    const escape = (event: KeyboardEvent) => event.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", close);
    document.addEventListener("keydown", escape);
    return () => {
      document.removeEventListener("pointerdown", close);
      document.removeEventListener("keydown", escape);
    };
  }, [open]);

  async function more() {
    if (!data.nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const next = await loadNotices(siteFilter, data.nextCursor, false);
      setData({ ...data, employees: [...data.employees, ...next.employees], nextCursor: next.nextCursor });
    } finally {
      setLoadingMore(false);
    }
  }

  function complete(target: NoticeTarget) {
    setOpen(false);
    onComplete(target);
  }
  function resolve(notice: DataNotice) {
    ResolveSyncConflict(Number(notice.entityId))
      .then(() => refresh())
      .catch(() => undefined);
  }

  const all = [...data.general, ...data.employees];
  const sections = (["blocking", "todo"] as NoticeSeverity[])
    .filter((severity) => !blockingOnly || severity === "blocking")
    .map((severity) => ({ severity, items: all.filter((notice) => notice.severity === severity) }));

  return (
    <div className="notice-bell" ref={root}>
      <button
        type="button"
        className={`button secondary notice-bell-button${data.blocking > 0 ? " has-blocking" : ""}`}
        aria-label={total ? t("notif.notificationsElementSATraiter", { total, blocking: data.blocking }) : t("notif.notificationsAucuneDonneeManquante")}
        aria-expanded={open}
        aria-haspopup="dialog"
        title={t("notif.donneesManquantesOuInvalides")}
        onClick={() => {
          setOpen(!open);
          if (!open) void refresh(true);
        }}
      >
        <BellIcon />
        {total > 0 && <span className="notice-count">{total > 99 ? "99+" : total}</span>}
      </button>
      {open && (
        <div className="notice-panel" role="dialog" aria-label={t("notif.donneesManquantesOuInvalides")}>
          <header className="notice-panel-head">
            <strong>{t("notif.donneesACompleter")}</strong>
            <span className="notice-summary">
              <span className="blocking">{data.blocking} bloquant(s)</span> · <span className="todo">{data.todo} à compléter</span>
            </span>
          </header>
          <div className="notice-filters">
            {data.sites.length > 1 && (
              <label className="notice-site-filter">
                <span>{t("field.siteId")}</span>
                <Select value={siteFilter} onChange={(event) => setSiteFilter(event.target.value)}>
                  <option value="ALL">{t("app.tousLesSites")}</option>
                  {data.sites.map((site) => (
                    <option key={site.siteId} value={site.siteId}>
                      {site.name} — {site.blocking} bloquant(s), {site.todo} à compléter
                    </option>
                  ))}
                </Select>
              </label>
            )}
            <label className="notice-toggle">
              <input type="checkbox" checked={blockingOnly} onChange={(event) => setBlockingOnly(event.target.checked)} />
              {t("notif.bloquantsSeulement")}
            </label>
          </div>
          {error && <p className="rx-alert">{error}</p>}
          {data.blocking + data.todo === 0 && !error && <p className="notice-empty">{t("notif.aucuneDonneeManquanteToutEst")}</p>}
          <div className="notice-scroll">
            {sections.map(
              ({ severity, items }) =>
                items.length > 0 && (
                  <section key={severity} className={`notice-section ${severity}`}>
                    <h4>{severityTitle(severity)}</h4>
                    <ul>
                      {items.map((notice) => (
                        <NoticeItem key={notice.id} notice={notice} onComplete={complete} onResolve={resolve} />
                      ))}
                    </ul>
                  </section>
                ),
            )}
            {!blockingOnly && (
              <ReminderSection
                reminders={reminders.items}
                onChanged={() => {
                  void refresh(true);
                  notifyDataChanged();
                }}
              />
            )}
            {data.nextCursor && (
              <BusyButton busy={loadingMore} busyText={t("common.loading")} type="button" className="button secondary wide" disabled={loadingMore} onClick={() => void more()}>
                {t("notif.afficherPlusDeSalariesSur", { employeesCount: data.employees.length, employeeMatches: data.employeeMatches })}
              </BusyButton>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/**
 * Shown before calcul / export: the blocking items of the active site, with a
 * link to the panel. Renders nothing when everything is complete.
 */
export function BlockingNoticesBanner({ siteId, action }: { siteId: string; action: string }) {
  const [data, setData] = useState<DataNotices | null>(null);
  useEffect(() => {
    let cancelled = false;
    loadNotices(siteId, "", true)
      .then((next) => !cancelled && setData(next))
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [siteId]);
  if (!data) return null;
  const items = [...data.general, ...data.employees];
  if (items.length === 0) return null;
  const count = data.general.length + data.employeeMatches;
  return (
    <div className="rx-alert warning notice-banner" role="alert">
      <strong>
        {count} élément(s) bloquant(s) avant {action}
      </strong>
      <ul>
        {items.slice(0, 3).map((notice) => (
          <li key={notice.id}>
            {notice.label} : {notice.fields.filter((field) => field.severity === "blocking").map((field) => field.label).join(", ")}
          </li>
        ))}
      </ul>
      <button type="button" className="link-button" onClick={() => openNotices(true)}>
        {t("notif.voirEtCompleter")}
      </button>
    </div>
  );
}
