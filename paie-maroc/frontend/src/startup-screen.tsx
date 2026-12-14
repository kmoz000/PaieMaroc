import { useEffect, useState } from "react";
import {
  GetRestorableSnapshot,
  GetStartupDiagnostic,
  GetStartupStatus,
  RepairDatabase,
  RescueDatabaseFromSnapshot,
  RetryStartup,
} from "../wailsjs/go/main/App";
import { ClipboardSetText } from "../wailsjs/runtime/runtime";
import { t } from "./i18n";
import { StartupSnapshotHint, useRestorableSnapshot, type RestorableSnapshot } from "./snapshot-recovery";
import { formatWhen } from "./snapshots-panel";

export type StartupStatus = {
  phase: string;
  percent: number;
  message: string;
  error?: string;
  code?: string;
  attempt: number;
};

export const startupPhaseLabels: Record<string, string> = {
  preparation: "Préparation",
  extraction: "Installation de PostgreSQL",
  initialisation: "Création de la base",
  demarrage: "Démarrage de la base",
  reparation: "Réparation",
  migration: "Mise à jour des données",
  "nouvel-essai": "Nouvel essai",
  pret: "Prêt",
  erreur: "Erreur",
};

const steps = ["extraction", "initialisation", "demarrage", "migration"];

type Api = {
  status: () => Promise<StartupStatus>;
  retry: () => Promise<unknown>;
  repair: () => Promise<unknown>;
  diagnostic: () => Promise<string>;
  copy: (text: string) => Promise<boolean>;
  /** Latest verified snapshot (rescue offer); absent: no rescue offered. */
  restorable?: () => Promise<RestorableSnapshot | null>;
  /** « Mettre la base de côté et restaurer le dernier snapshot » (confirmed). */
  rescue?: (name: string) => Promise<unknown>;
};

const noSnapshot = async () => null;

const nativeApi: Api = {
  status: () => GetStartupStatus() as Promise<StartupStatus>,
  retry: () => RetryStartup(),
  repair: () => RepairDatabase(),
  diagnostic: () => GetStartupDiagnostic(),
  copy: (text) => ClipboardSetText(text),
  restorable: async () => {
    if (!(window as unknown as { go?: unknown }).go) return null;
    return (await GetRestorableSnapshot()) as unknown as RestorableSnapshot | null;
  },
  rescue: (name) => RescueDatabaseFromSnapshot(name, true),
};

/**
 * Shown while the local database starts (first start: extraction and
 * creation, up to a few minutes) and when it fails: never a blank or dead
 * window. Calls onReady once the backend reports "pret".
 */
export function StartupScreen({
  onReady,
  api = nativeApi,
  pollMs = 400,
}: {
  onReady: () => void;
  api?: Api;
  pollMs?: number;
}) {
  const [status, setStatus] = useState<StartupStatus | null>(null),
    [notice, setNotice] = useState(""),
    [busy, setBusy] = useState(false),
    [rescueOpen, setRescueOpen] = useState(false),
    [rescueConfirmed, setRescueConfirmed] = useState(false);
  // Read once the start has failed (and again after each new failure).
  const failedNow = status?.phase === "erreur";
  const snapshot = useRestorableSnapshot((failedNow && api.restorable) || noSnapshot);

  useEffect(() => {
    let stopped = false,
      timer = 0;
    const poll = async () => {
      try {
        const next = await api.status();
        if (stopped) return;
        setStatus(next);
        if (next.phase === "pret") {
          onReady();
          return;
        }
      } catch {
        // The backend is still binding: keep polling.
      }
      if (!stopped) timer = window.setTimeout(poll, pollMs);
    };
    void poll();

    return () => {
      stopped = true;
      window.clearTimeout(timer);
    };
  }, [api, onReady, pollMs]);

  const act = async (action: () => Promise<unknown>, message: string) => {
    setBusy(true);
    setNotice(message);
    try {
      await action();
      setStatus(await api.status());
    } catch (error) {
      setNotice(String(error));
    } finally {
      setBusy(false);
    }
  };

  const copyDiagnostic = async () => {
    try {
      const text = await api.diagnostic();
      const ok = await api.copy(text);
      setNotice(ok ? t("start.diagnosticCopieCollezLeDans") : t("start.copieImpossible"));
    } catch (error) {
      setNotice(String(error));
    }
  };

  const failed = status?.phase === "erreur";
  const percent = Math.max(0, Math.min(100, status?.percent ?? 0));
  const current = steps.indexOf(status?.phase ?? "");

  return (
    <div className={`boot startup-screen ${failed ? "error" : ""}`} role="status" aria-live="polite">
      <h1>{failed ? t("start.laBaseDeDonneesNa") : t("start.demarrageDeRadexPaieRh")}</h1>
      {!failed && (
        <>
          <div className="boot-progress startup-progress" aria-label={`Progression ${percent} %`}>
            <i style={{ width: `${percent}%` }} />
          </div>
          <p className="startup-message">
            {status?.message ?? t("app.demarrage")} <strong>{percent} %</strong>
          </p>
          <ol className="startup-steps">
            {steps.map((step, index) => (
              <li key={step} className={index < current ? "done" : index === current ? "current" : ""}>
                {startupPhaseLabels[step]}
              </li>
            ))}
          </ol>
          <p className="startup-hint">{t("start.lePremierDemarragePeutPrendre")}</p>
        </>
      )}
      {failed && (
        <>
          <p className="startup-error">{status?.error || status?.message}</p>
          {status?.code && <p className="startup-code">Code : {status.code}</p>}
          <StartupSnapshotHint />
          <div className="startup-actions">
            <button type="button" className="button primary" disabled={busy} onClick={() => act(api.retry, "Nouvel essai…")}>
              {t("common.retry")}
            </button>
            <button type="button" className="button secondary" disabled={busy} onClick={() => act(api.repair, "Réparation en cours…")}>
              {t("start.reparerLaBase")}
            </button>
            <button type="button" className="button secondary" disabled={busy} onClick={copyDiagnostic}>
              {t("start.copierLeDiagnostic")}
            </button>
            {snapshot && !snapshot.emptyDatabase && api.rescue && (
              <button type="button" className="button secondary" disabled={busy} onClick={() => setRescueOpen(true)}>
                {t("rescue.action")}
              </button>
            )}
          </div>
          {rescueOpen && snapshot && api.rescue && (
            <div className="settings-confirm startup-rescue" role="alertdialog" aria-label={t("rescue.title")}>
              <p>
                <strong>{t("rescue.title")}</strong>
              </p>
              <p>
                {t("rescue.body", { date: formatWhen(snapshot.createdAt), employees: snapshot.employees, periods: snapshot.periods })}
              </p>
              <p>{t("rescue.lost")}</p>
              <label className="check-row">
                <input type="checkbox" checked={rescueConfirmed} disabled={busy} onChange={(event) => setRescueConfirmed(event.target.checked)} />
                <span>{t("rescue.confirm")}</span>
              </label>
              <div className="startup-actions">
                <button
                  type="button"
                  className="button secondary"
                  disabled={busy}
                  onClick={() => {
                    setRescueOpen(false);
                    setRescueConfirmed(false);
                  }}
                >
                  {t("common.cancel")}
                </button>
                <button
                  type="button"
                  className="button danger"
                  disabled={busy || !rescueConfirmed}
                  onClick={() => {
                    const rescue = api.rescue!;
                    setRescueOpen(false);
                    setRescueConfirmed(false);
                    void act(() => rescue(snapshot.name), t("rescue.running"));
                  }}
                >
                  {t("rescue.start")}
                </button>
              </div>
            </div>
          )}
        </>
      )}
      {notice && <p className="startup-notice">{notice}</p>}
    </div>
  );
}
