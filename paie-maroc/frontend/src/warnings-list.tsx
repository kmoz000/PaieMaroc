// Readable list of skipped / rejected rows or non-blocking notices, shared by
// every bulk action (saves, imports; exports may reuse <WarningsList/>):
// - <WarningsList items/> : a table « Ligne · Collaborateur · État · Motif », the
//   columns nobody fills are dropped;
// - <WarningsToast notice/> : floating toast (fixed position, no layout shift)
//   with the headline, the count and « Voir le détail » opening the list in a
//   small dialog;
// - showWarnings() / clearWarnings() + <WarningsHost/> (mounted once by the
//   workspace): any page shows the toast without prop drilling.
import { useEffect, useState, useSyncExternalStore } from "react";
import { t } from "./i18n";
import "./warnings-list.css";

export type WarningItem = {
  /** File line or table row, when known. */
  row?: number | string;
  /** Who the row is about (name, matricule), when known. */
  employee?: string;
  reason: string;
  /** Outcome of the row when the list mixes them (« Rejetée », « Importée, à vérifier »). */
  status?: string;
};

export type WarningsNotice = {
  /** New value for every notice, so the same text twice still shows again. */
  id: number;
  /** Headline of the action (« 12 collaborateur(s) importé(s) · 2 rejet(s) »). */
  text: string;
  items: WarningItem[];
  /** Real number of problems when the server capped `items` (100 max). */
  total?: number;
  tone?: "warning" | "error";
};

/** "ligne 12: motif" / "ligne 12 : motif" → { row: 12, reason: "motif" }. */
export function parseRowMessage(message: string): WarningItem {
  const match = /^\s*ligne\s+(\d+)\s*:\s*(.*)$/is.exec(message);
  if (!match) return { reason: message.trim() };
  return { row: Number(match[1]), reason: match[2].trim() };
}

export function WarningsList({ items, caption }: { items: WarningItem[]; caption?: string }) {
  const hasRow = items.some((item) => item.row !== undefined && item.row !== "");
  const hasEmployee = items.some((item) => Boolean(item.employee));
  const hasStatus = items.some((item) => Boolean(item.status));
  return (
    <div className="warnings-list" data-testid="warnings-list">
      <table>
        {caption && <caption>{caption}</caption>}
        <thead>
          <tr>
            {hasRow && <th scope="col">{t("warn.row")}</th>}
            {hasEmployee && <th scope="col">{t("warn.employee")}</th>}
            {hasStatus && <th scope="col">{t("warn.status")}</th>}
            <th scope="col">{t("warn.reason")}</th>
          </tr>
        </thead>
        <tbody>
          {items.map((item, index) => (
            <tr key={index}>
              {hasRow && <td className="num">{item.row ?? ""}</td>}
              {hasEmployee && <td>{item.employee ?? ""}</td>}
              {hasStatus && <td className="nowrap">{item.status ?? ""}</td>}
              <td>{item.reason}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function WarningsDialog({ title, items, total, close }: { title: string; items: WarningItem[]; total?: number; close: () => void }) {
  const hidden = Math.max(0, (total ?? items.length) - items.length);
  return (
    <div
      className="backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={title}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) close();
      }}
    >
      <div className="dialog compact warnings-dialog">
        <div className="dialog-head">
          <h2>{title}</h2>
        </div>
        <WarningsList items={items} />
        {hidden > 0 && <p className="muted">{t("warn.moreHidden", { count: hidden })}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" data-dialog-close autoFocus onClick={close}>
            {t("common.close")}
          </button>
        </div>
      </div>
    </div>
  );
}

export function WarningsToast({ notice, dismiss }: { notice: WarningsNotice | null; dismiss: () => void }) {
  const [open, setOpen] = useState(false);
  useEffect(() => setOpen(false), [notice?.id]);
  if (!notice) return null;
  const count = notice.total ?? notice.items.length;
  return (
    <>
      <div
        key={notice.id}
        className={`banner action-toast warnings-toast is-${notice.tone ?? "warning"}`}
        role="status"
        data-testid="warnings-toast"
      >
        <div>
          <strong>{notice.text}</strong>
          {count > 0 && <small>{t("warn.count", { count })}</small>}
        </div>
        {notice.items.length > 0 && (
          <button type="button" className="button secondary small" onClick={() => setOpen(true)}>
            {t("warn.showDetail")}
          </button>
        )}
        <button type="button" className="button ghost small icon" aria-label={t("common.close")} onClick={dismiss}>
          ×
        </button>
      </div>
      {open && <WarningsDialog title={notice.text} items={notice.items} total={notice.total} close={() => setOpen(false)} />}
    </>
  );
}

// ---------- One toast for the whole workspace ----------

let shown: WarningsNotice | null = null;
let seq = 0;
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((listener) => listener());

/** Shows the toast (replaces the previous one). */
export function showWarnings(notice: Omit<WarningsNotice, "id">) {
  shown = { ...notice, id: ++seq };
  emit();
}

/** Hides the toast: a newer status message makes the old detail stale. */
export function clearWarnings() {
  if (!shown) return;
  shown = null;
  emit();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function WarningsHost() {
  const notice = useSyncExternalStore(subscribe, () => shown, () => null);
  useEffect(() => clearWarnings, []); // signed out / unmounted: nothing left over
  return <WarningsToast notice={notice} dismiss={clearWarnings} />;
}
