// Paramètres › Modifications.
//
// Two sections:
//   1. Changes in the group — from the backend App.ListChangeLog. This surfaces
//      the authored + timestamped change metadata available read-only at the
//      app layer: the account-administration audit (commands exchanged between
//      the group's instances; main instance only) and this clone's pending
//      outbox (local changes not yet sent). It is NOT a full replay of the
//      relay chain: the chain is applied and discarded locally, only its cursor
//      is persisted (see app_changelog.go). Newest first, filterable by
//      kind / site / author.
//   2. This session's local edits — from useRegisteredHistories() (undo-redo).
//      These live only while an editable screen is mounted and are not synced;
//      each entry can be jumped to. NOTE: this is empty until an
//      UndoRedoProvider is mounted above the app and editable screens call
//      useRegisterHistory (not wired yet — see the delivery note).
//
// The backend method App.ListChangeLog is injected as the `load` prop so this
// file never imports a Wails binding that may not be generated yet (see the
// wiring note in the delivery report). Strings are plain French to avoid adding
// i18n keys. Reuses the MCP panel's table styling and the global `.badge`.

import { useCallback, useEffect, useRef, useState } from "react";
import type { FormEvent } from "react";
import { useRegisteredHistories, type HistoryEntry } from "./undo-redo";
import "./mcp-settings.css";
import { BusyButton } from "./form-controls";
import { intlLocale, t } from "./i18n";
import { translateError } from "./i18n/errors";

/** Mirror of main.ChangeLogFilter (app_changelog.go); matches the Wails model. */
export interface ChangeLogFilter {
  kind: string;
  site: string;
  author: string;
  limit: number;
  cursor: string;
}

/** Mirror of main.ChangeLogRow (app_changelog.go). */
export interface ChangeLogRow {
  seq: number;
  source: string;
  kind: string;
  site: string;
  author: string;
  authorLabel: string;
  at: string;
  summary: string;
}

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

/** Backend messages translated; JavaScript runtime errors are never shown raw. */
const message = (error: unknown) =>
  error instanceof TypeError || error instanceof ReferenceError || error instanceof SyntaxError
    ? t("common.operationFailed")
    : translateError(error);

/** Browser preview (no Go backend): a few sample rows. */
function demoRows(): ChangeLogRow[] {
  const at = (hoursAgo: number) => new Date(Date.now() - hoursAgo * 3_600_000).toISOString();
  return [
    { seq: 3, source: "pending", kind: "employee", site: "SITE-01", author: "admin", authorLabel: "Administrateur", at: "", summary: "Fiche AT-0018 modifiée" },
    { seq: 2, source: "remote", kind: "period", site: "SITE-02", author: "rh.agadir", authorLabel: "RH Agadir", at: at(5), summary: "Paie du mois recalculée" },
    { seq: 1, source: "account", kind: "user", site: "SITE-01", author: "admin", authorLabel: "Administrateur", at: at(26), summary: "Compte rh.agadir créé" },
  ];
}

function formatAt(at: string): string {
  if (!at) return t("modt.enAttenteLower");
  const ms = Date.parse(at);
  if (Number.isNaN(ms)) return at;
  // Stored timestamps are UTC; render them as UTC so the "(UTC)" header holds.
  return new Date(ms).toLocaleString(intlLocale(), { timeZone: "UTC", dateStyle: "short", timeStyle: "short" });
}

function sourceLabel(source: string): string {
  if (source === "pending") return t("modt.enAttente");
  if (source === "account") return t("modt.comptes");
  if (source === "remote") return t("modt.autreInstallation");
  if (source === "local") return t("modt.cetteInstallation");
  return source || "—";
}

/**
 * Paramètres › Modifications. `load` is App.ListChangeLog (injected so the
 * Wails binding is wired by the host, not imported here).
 */
export function ModificationsTab({
  load,
}: {
  load: (filter: ChangeLogFilter) => Promise<ChangeLogRow[]>;
}) {
  const [rows, setRows] = useState<ChangeLogRow[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [kind, setKind] = useState("");
  const [site, setSite] = useState("");
  const [author, setAuthor] = useState("");

  // Keep the loader and the live filter values in refs so the fetch effect runs
  // on mount only (never per keystroke) while still reading the latest filters
  // when the user presses « Actualiser ». One request in flight; the latest
  // wins and a stale / unmounted reply is dropped. No polling.
  const loadRef = useRef(load);
  loadRef.current = load;
  const filterRef = useRef({ kind, site, author });
  filterRef.current = { kind, site, author };
  const runRef = useRef(0);

  const refresh = useCallback(() => {
    const run = ++runRef.current;
    setLoading(true);
    setError("");
    const { kind, site, author } = filterRef.current;
    // Resolve via a Promise so a binding that throws synchronously (no Wails
    // runtime in tests / browser) is caught here instead of crashing the tab.
    Promise.resolve()
      .then(() => loadRef.current({ kind, site, author, limit: 200, cursor: "" }))
      .then((result) => {
        if (run !== runRef.current) return;
        setRows(Array.isArray(result) ? result : []);
      })
      .catch((err) => {
        if (run !== runRef.current) return;
        if (!isNative()) setRows(demoRows());
        else setError(message(err));
      })
      .finally(() => {
        if (run === runRef.current) setLoading(false);
      });
  }, []);

  useEffect(() => {
    refresh();
    return () => {
      runRef.current += 1; // invalidate any in-flight reply on unmount
    };
  }, [refresh]);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    refresh();
  };

  const histories = useRegisteredHistories();
  const hasLocal = histories.some((h) => h.entries.length > 0);

  return (
    <section className="panel settings-section settings-wide modifications-tab" aria-label={t("modt.modifications")}>
      <header>
        <h2>{t("modt.modifications")}</h2>
        <p>{t("modt.lead")}</p>
      </header>

      <div className="settings-body">
        <form className="modifications-filters" noValidate aria-label={t("modt.filtres")} onSubmit={onSubmit}>
          <label className="control">
            <span className="control-label">{t("modt.type")}</span>
            <span className="control-shell">
              <input
                value={kind}
                spellCheck={false}
                onChange={(e) => setKind(e.target.value)}
              />
            </span>
          </label>
          <label className="control">
            <span className="control-label">{t("modt.site")}</span>
            <span className="control-shell">
              <input
                value={site}
                spellCheck={false}
                onChange={(e) => setSite(e.target.value)}
              />
            </span>
          </label>
          <label className="control">
            <span className="control-label">{t("modt.auteur")}</span>
            <span className="control-shell">
              <input
                value={author}
                spellCheck={false}
                onChange={(e) => setAuthor(e.target.value)}
              />
            </span>
          </label>
          <BusyButton busy={loading} busyText={t("common.loading")} type="submit" className="button secondary" disabled={loading}>
            {t("modt.actualiser")}
          </BusyButton>
        </form>

        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}

        <h3>{t("modt.dansLeGroupe")}</h3>
        {!loading && rows.length === 0 && !error ? (
          <p className="banner" role="note">{t("modt.aucuneModification")}</p>
        ) : (
          <div className="table-scroll">
          <table className="mcp-table modifications-table">
            <thead>
              <tr>
                <th>{t("modt.dateUtc")}</th>
                <th>{t("modt.auteur")}</th>
                <th>{t("modt.detail")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row, i) => (
                <tr key={`${row.source}-${row.seq}-${i}`}>
                  <td>{formatAt(row.at)}</td>
                  <td>{row.authorLabel || row.author || "—"}</td>
                  <td className="modifications-detail">
                    {row.summary || "—"}
                    <small>
                      {row.kind || "—"} · {row.site || "—"} · {sourceLabel(row.source)}
                    </small>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          </div>
        )}

        <h3>{t("modt.mesModifications")}</h3>
        {!hasLocal ? (
          <p className="banner" role="note">{t("modt.aucunHistoriqueLocal")}</p>
        ) : (
          histories
            .filter((h) => h.entries.length > 0)
            .map((history) => (
              <div key={history.id}>
                <h4>{history.id}</h4>
                <div className="table-scroll">
                <table className="mcp-table modifications-table">
                  <thead>
                    <tr>
                      <th>{t("modt.modification")}</th>
                      <th>{t("modt.heureUtc")}</th>
                      <th>{t("modt.action")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {history.entries
                      .map((entry, index) => ({ entry, index }))
                      .reverse()
                      .map(({ entry, index }) => (
                        <tr key={entry.id}>
                          <td>{entryLabel(entry)}</td>
                          <td>{formatAt(entry.at)}</td>
                          <td>
                            {index === history.cursor ? (
                              <span className="badge">{t("modt.actuel")}</span>
                            ) : (
                              <button
                                type="button"
                                className="button secondary small"
                                onClick={() => history.jumpTo(entry.id)}
                              >
                                {t("modt.allerA")}
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                  </tbody>
                </table>
                </div>
              </div>
            ))
        )}
      </div>
    </section>
  );
}

function entryLabel(entry: HistoryEntry<unknown>): string {
  const label = entry.label.trim();
  if (label) return label;
  return entry.field ? entry.field : t("modt.modification");
}
