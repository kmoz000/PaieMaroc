import { useEffect, useState } from "react";
import {
  GetStartupDiagnostic,
  GetStartupStatus,
  RepairDatabase,
  RetryStartup,
} from "../wailsjs/go/main/App";
import { ClipboardSetText } from "../wailsjs/runtime/runtime";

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
};

const nativeApi: Api = {
  status: () => GetStartupStatus() as Promise<StartupStatus>,
  retry: () => RetryStartup(),
  repair: () => RepairDatabase(),
  diagnostic: () => GetStartupDiagnostic(),
  copy: (text) => ClipboardSetText(text),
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
    [busy, setBusy] = useState(false);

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
      setNotice(ok ? "Diagnostic copié : collez-le dans votre message au support." : "Copie impossible.");
    } catch (error) {
      setNotice(String(error));
    }
  };

  const failed = status?.phase === "erreur";
  const percent = Math.max(0, Math.min(100, status?.percent ?? 0));
  const current = steps.indexOf(status?.phase ?? "");

  return (
    <div className={`boot startup-screen ${failed ? "error" : ""}`} role="status" aria-live="polite">
      <h1>{failed ? "La base de données n’a pas pu démarrer" : "Démarrage de Radex Paie & RH"}</h1>
      {!failed && (
        <>
          <div className="boot-progress startup-progress" aria-label={`Progression ${percent} %`}>
            <i style={{ width: `${percent}%` }} />
          </div>
          <p className="startup-message">
            {status?.message ?? "Démarrage…"} <strong>{percent} %</strong>
          </p>
          <ol className="startup-steps">
            {steps.map((step, index) => (
              <li key={step} className={index < current ? "done" : index === current ? "current" : ""}>
                {startupPhaseLabels[step]}
              </li>
            ))}
          </ol>
          <p className="startup-hint">Le premier démarrage peut prendre jusqu’à deux minutes.</p>
        </>
      )}
      {failed && (
        <>
          <p className="startup-error">{status?.error || status?.message}</p>
          {status?.code && <p className="startup-code">Code : {status.code}</p>}
          <div className="startup-actions">
            <button type="button" className="button primary" disabled={busy} onClick={() => act(api.retry, "Nouvel essai…")}>
              Réessayer
            </button>
            <button type="button" className="button secondary" disabled={busy} onClick={() => act(api.repair, "Réparation en cours…")}>
              Réparer la base
            </button>
            <button type="button" className="button secondary" disabled={busy} onClick={copyDiagnostic}>
              Copier le diagnostic
            </button>
          </div>
        </>
      )}
      {notice && <p className="startup-notice">{notice}</p>}
    </div>
  );
}
