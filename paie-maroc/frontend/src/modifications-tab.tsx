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

const message = (error: unknown) => String(error).replace(/^Error:\s*/, "");

function formatAt(at: string): string {
  if (!at) return "en attente";
  const ms = Date.parse(at);
  if (Number.isNaN(ms)) return at;
  // Stored timestamps are UTC; render them as UTC so the "(UTC)" header holds.
  return new Date(ms).toLocaleString(undefined, { timeZone: "UTC" });
}

function sourceLabel(source: string): string {
  if (source === "pending") return "En attente";
  if (source === "account") return "Comptes";
  if (source === "remote") return "Autre installation";
  if (source === "local") return "Cette installation";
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
        setError(message(err));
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
    <section className="panel settings-section modifications-tab" aria-label="Modifications">
      <header>
        <h2>Modifications</h2>
        <p>
          Journal d'administration des comptes échangé entre les instances du groupe
          et modifications locales en attente d'envoi. Vue en lecture seule.
        </p>
      </header>

      <div className="settings-body">
        <form className="modifications-filters" aria-label="Filtres" onSubmit={onSubmit}>
          <label className="control">
            <span className="control-label">Type</span>
            <span className="control-shell">
              <input
                value={kind}
                placeholder="ex. employee.save"
                spellCheck={false}
                onChange={(e) => setKind(e.target.value)}
              />
            </span>
          </label>
          <label className="control">
            <span className="control-label">Site</span>
            <span className="control-shell">
              <input
                value={site}
                placeholder="ex. SITE-02"
                spellCheck={false}
                onChange={(e) => setSite(e.target.value)}
              />
            </span>
          </label>
          <label className="control">
            <span className="control-label">Auteur</span>
            <span className="control-shell">
              <input
                value={author}
                placeholder="nom ou appareil"
                spellCheck={false}
                onChange={(e) => setAuthor(e.target.value)}
              />
            </span>
          </label>
          <BusyButton busy={loading} busyText={"Chargement…"} type="submit" className="button secondary" disabled={loading}>
            Actualiser
          </BusyButton>
        </form>

        {error && (
          <p className="form-error" role="alert">
            {error}
          </p>
        )}

        <h3>Dans le groupe</h3>
        {!loading && rows.length === 0 && !error ? (
          <p className="banner" role="note">
            Aucune modification à afficher pour ces filtres. Seuls le journal
            d'administration des comptes (entre instances, sur l'instance
            principale) et les changements locaux non encore envoyés sont
            disponibles ici.
          </p>
        ) : (
          <div className="table-scroll">
          <table className="mcp-table modifications-table">
            <thead>
              <tr>
                <th>Date (UTC)</th>
                <th>Auteur</th>
                <th>Type</th>
                <th>Site</th>
                <th>Détail</th>
                <th>Origine</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row, i) => (
                <tr key={`${row.source}-${row.seq}-${i}`}>
                  <td>{formatAt(row.at)}</td>
                  <td>{row.authorLabel || row.author || "—"}</td>
                  <td>{row.kind || "—"}</td>
                  <td>{row.site || "—"}</td>
                  <td>{row.summary || "—"}</td>
                  <td>
                    <span className="badge">{sourceLabel(row.source)}</span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          </div>
        )}

        <h3>Mes modifications (cette session)</h3>
        {!hasLocal ? (
          <p className="banner" role="note">
            Aucun historique local. L'historique d'un écran n'existe que pendant
            qu'il est ouvert ; il disparaît quand vous quittez l'écran et n'est
            pas synchronisé.
          </p>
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
                      <th>Modification</th>
                      <th>Heure (UTC)</th>
                      <th>Action</th>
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
                              <span className="badge">actuel</span>
                            ) : (
                              <button
                                type="button"
                                className="button secondary small"
                                onClick={() => history.jumpTo(entry.id)}
                              >
                                Aller à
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
  return entry.field ? entry.field : "Modification";
}
