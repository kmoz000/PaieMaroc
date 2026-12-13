import { useCallback, useEffect, useState } from "react";
import {
  BackupDatabase,
  ChooseBackupToRestore,
  GetDatabaseStatus,
  GetStartupDiagnostic,
  GetSystemPermissions,
  LoadDemoData,
  RemoveLegacyDatabaseServices,
  RepairDatabase,
  RequestSystemPermission,
  RestoreDatabase,
} from "../wailsjs/go/main/App";
import { ClipboardSetText } from "../wailsjs/runtime/runtime";
import { DatabaseNoticeView, type DatabaseNotice } from "./database-notice";

export type PermissionCheck = {
  id: string;
  label: string;
  status: "ok" | "warning" | "missing" | "unknown" | string;
  detail: string;
  actionLabel?: string;
  canRequest: boolean;
};

type BackupCandidate = { path: string; info: { employees: number; periods: number; lastMonth: string } };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

export const statusLabel: Record<string, string> = {
  ok: "Autorisé",
  warning: "À vérifier",
  missing: "Action requise",
  unknown: "Inconnu",
  unchecked: "Non vérifié",
};

/** Orders checks so blocking problems come first. */
export function sortChecks(checks: PermissionCheck[]) {
  const rank: Record<string, number> = { missing: 0, warning: 1, unchecked: 2, unknown: 2, ok: 3 };
  return [...checks].sort((a, b) => (rank[a.status] ?? 9) - (rank[b.status] ?? 9));
}

export function SystemPermissionsPanel({ isAdmin }: { isAdmin: boolean }) {
  const [checks, setChecks] = useState<PermissionCheck[]>([]);
  const [busy, setBusy] = useState<string>("");
  const [message, setMessage] = useState("");

  const refresh = useCallback(async () => {
    if (!isNative()) return;
    setBusy("refresh");
    try {
      setChecks(sortChecks((await GetSystemPermissions()) as PermissionCheck[]));
      setMessage("");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy("");
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  async function request(check: PermissionCheck) {
    setBusy(check.id);
    try {
      const updated = (await RequestSystemPermission(check.id)) as PermissionCheck;
      setChecks((current) => sortChecks(current.map((c) => (c.id === updated.id ? updated : c))));
      setMessage(updated.status === "ok" ? `${updated.label} : autorisé.` : "Terminez l'opération dans la fenêtre du système, puis cliquez sur « Vérifier à nouveau ».");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy("");
    }
  }

  const blocking = checks.filter((c) => c.status === "missing").length;
  return (
    <section className="panel settings-section" aria-labelledby="perm-title">
      <header className="settings-section-head">
        <div>
          <h3 id="perm-title">Autorisations système</h3>
          <p>Pare-feu, réseau local, imprimantes et dossier de données utilisés par Radex Paie & RH sur cet ordinateur.</p>
        </div>
        <button type="button" className="button secondary" onClick={() => void refresh()} disabled={busy !== ""}>
          {busy === "refresh" ? "Vérification…" : "Vérifier à nouveau"}
        </button>
      </header>
      {blocking > 0 && <p className="settings-alert" role="status">{blocking} autorisation(s) requise(s) pour les pointeuses ou l'impression.</p>}
      <ul className="perm-list">
        {checks.map((check) => (
          <li key={check.id} className={`perm-item perm-${check.status}`}>
            <span className={`badge perm-badge perm-${check.status}`}>{statusLabel[check.status] ?? check.status}</span>
            <div className="perm-text">
              <strong>{check.label}</strong>
              <small>{check.detail}</small>
            </div>
            {check.canRequest && check.actionLabel && (
              <button
                type="button"
                className={`button ${check.status === "missing" ? "primary" : "secondary"}`}
                disabled={!isAdmin || busy !== ""}
                title={isAdmin ? undefined : "Réservé aux administrateurs"}
                onClick={() => void request(check)}
              >
                {busy === check.id ? "En attente…" : check.actionLabel}
              </button>
            )}
          </li>
        ))}
        {checks.length === 0 && <li className="perm-item">{isNative() ? "Chargement…" : "Disponible dans l'application de bureau."}</li>}
      </ul>
      {message && <p className="settings-message" role="status">{message}</p>}
    </section>
  );
}

export function BackupPanel({ isAdmin, onRestored }: { isAdmin: boolean; onRestored?: () => void }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [candidate, setCandidate] = useState<BackupCandidate | null>(null);

  async function run(action: () => Promise<void>) {
    setBusy(true);
    setMessage("");
    try {
      await action();
    } catch (reason) {
      const text = errorText(reason);
      if (!/annul/i.test(text)) setMessage(text);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel settings-section" aria-labelledby="backup-title">
      <header className="settings-section-head">
        <div>
          <h3 id="backup-title">Sauvegarde et restauration</h3>
          <p>Copie complète de la base de paie (salariés, mois, pointages, paramètres). Conservez une sauvegarde après chaque clôture.</p>
        </div>
      </header>
      <div className="settings-actions">
        <button type="button" className="button primary" disabled={!isAdmin || busy}
          onClick={() => void run(async () => setMessage(`Sauvegarde enregistrée : ${await BackupDatabase()}`))}>
          Sauvegarder maintenant
        </button>
        <button type="button" className="button secondary" disabled={!isAdmin || busy}
          onClick={() => void run(async () => setCandidate((await ChooseBackupToRestore()) as BackupCandidate))}>
          Restaurer une sauvegarde…
        </button>
      </div>
      {candidate && (
        <div className="settings-confirm" role="alertdialog" aria-label="Confirmer la restauration">
          <p>
            <strong>Remplacer la base actuelle ?</strong> La sauvegarde contient {candidate.info.employees} salarié(s) et{" "}
            {candidate.info.periods} mois (dernier : {candidate.info.lastMonth || "—"}). Une copie de sécurité de la base actuelle
            est conservée ; vous devrez vous reconnecter.
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setCandidate(null)} disabled={busy}>Annuler</button>
            <button type="button" className="button danger" disabled={busy}
              onClick={() => void run(async () => {
                const safety = await RestoreDatabase(candidate.path);
                setCandidate(null);
                setMessage(`Base restaurée. Copie de sécurité : ${safety}`);
                onRestored?.();
              })}>
              Restaurer
            </button>
          </div>
        </div>
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
    </section>
  );
}

export function DemoDataPanel({ isAdmin, onLoaded }: { isAdmin: boolean; onLoaded?: () => void }) {
  const [count, setCount] = useState(60);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  return (
    <section className="panel settings-section" aria-labelledby="demo-title">
      <header className="settings-section-head">
        <div>
          <h3 id="demo-title">Données de démonstration</h3>
          <p>Installe une société fictive complète (3 sites, 3 mois de paie, congés) sur une base vide, pour découvrir ou former.</p>
        </div>
      </header>
      <div className="settings-actions">
        <label className="field pm-control compact-control">
          <span className="control-label">Nombre de salariés</span>
          <span className="control-shell">
            <input type="number" min={5} max={5000} value={count} onChange={(e) => setCount(Math.max(5, Math.min(5000, Number(e.target.value) || 5)))} />
          </span>
        </label>
        <button type="button" className="button secondary" disabled={!isAdmin || busy}
          onClick={async () => {
            setBusy(true);
            setMessage("");
            try {
              const result = (await LoadDemoData(count)) as { employees: number; periods: string[] };
              setMessage(`${result.employees} salariés et ${result.periods.length} mois installés.`);
              onLoaded?.();
            } catch (reason) {
              setMessage(errorText(reason));
            } finally {
              setBusy(false);
            }
          }}>
          {busy ? "Installation…" : "Installer les données"}
        </button>
      </div>
      {message && <p className="settings-message" role="status">{message}</p>}
    </section>
  );
}

type DatabaseStatusView = {
  engine: string;
  supervisor: string;
  port: number;
  dataDir: string;
  legacyFile: string;
  legacyServices?: string[];
  notice?: DatabaseNotice | null;
  migration?: { migratedAt: string; source: string; backup: string; rows: number };
  health?: { state: string; message: string; restarts: number; lastRestart?: string; lastError?: string; nextAttempt?: string } | null;
};

/** Watchdog state shown as « État » (ok / restarting / down). */
export function databaseHealthText(health: DatabaseStatusView["health"]): string {
  if (!health) return "—";
  const restarts = health.restarts > 0
    ? ` · ${health.restarts} redémarrage(s) automatique(s)${health.lastRestart ? `, dernier le ${new Date(health.lastRestart).toLocaleString("fr-FR")}` : ""}`
    : "";
  const detail = (health.state === "down" || health.state === "failed") && health.lastError ? ` (${health.lastError})` : "";
  return `${health.message}${detail}${restarts}`;
}

/** Read-only view of the PostgreSQL service the app runs on. */
export function DatabaseStatusPanel({ isAdmin }: { isAdmin: boolean }) {
  const [status, setStatus] = useState<DatabaseStatusView | null>(null);
  const [error, setError] = useState("");
  const [removing, setRemoving] = useState(false);
  const [removeMessage, setRemoveMessage] = useState("");

  // One UAC prompt, only on this click: never at start-up.
  async function removeLegacyServices() {
    setRemoving(true);
    setRemoveMessage("Autorisation administrateur demandée (90 s au plus)…");
    try {
      setStatus((await RemoveLegacyDatabaseServices()) as DatabaseStatusView);
      setRemoveMessage("Ancien service Windows retiré. Redémarrez Radex Paie & RH : la base sera déplacée dans votre profil Windows si elle ne l’est pas déjà.");
    } catch (reason) {
      setRemoveMessage(errorText(reason));
    } finally {
      setRemoving(false);
    }
  }

  const [repairing, setRepairing] = useState(false),
    [repairMessage, setRepairMessage] = useState("");
  async function repairDatabase() {
    setRepairing(true);
    setRepairMessage("Réparation en cours…");
    try {
      await RepairDatabase();
      setRepairMessage("Base réparée et redémarrée.");
    } catch (reason) {
      setRepairMessage(errorText(reason));
    } finally {
      setRepairing(false);
    }
  }
  async function copyDiagnostic() {
    const ok = await ClipboardSetText(await GetStartupDiagnostic());
    setRepairMessage(ok ? "Diagnostic copié." : "Copie impossible.");
  }

  useEffect(() => {
    if (!isAdmin) return;
    let alive = true;
    const load = () =>
      GetDatabaseStatus()
        .then((value) => {
          if (!alive) return;
          setError("");
          // During an outage only the health is known: keep the other facts.
          setStatus((previous) => {
            const next = value as DatabaseStatusView;
            return previous && !next.dataDir ? { ...previous, health: next.health } : next;
          });
        })
        .catch((reason) => alive && setError(errorText(reason)));
    load();
    // The watchdog state changes on its own (PostgreSQL restarted): refresh.
    const timer = window.setInterval(load, 5000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, [isAdmin]);

  return (
    <section className="panel settings-section" aria-labelledby="database-title">
      <header className="settings-section-head">
        <div>
          <h3 id="database-title">Base de données</h3>
          <p>PostgreSQL tourne en arrière-plan pour votre compte, accessible uniquement en local. Sous Windows, chaque compte a sa propre base privée.</p>
        </div>
      </header>
      {!isAdmin && <p className="muted">Réservé aux administrateurs.</p>}
      {error && <p className="form-error" role="alert">{error}</p>}
      {status && (
        <dl className="settings-facts">
          <dt>Moteur</dt><dd>{status.engine}</dd>
          <dt>Service</dt><dd>{status.supervisor || "—"}</dd>
          <dt>État</dt>
          <dd className={`database-health database-health-${status.health?.state ?? "unknown"}`} role="status">
            {databaseHealthText(status.health)}
            {(status.health?.state === "failed" || status.health?.state === "down") && (
              <span className="startup-actions">
                <button type="button" className="button secondary" disabled={repairing} onClick={repairDatabase}>Réparer la base</button>
                <button type="button" className="button secondary" onClick={copyDiagnostic}>Copier le diagnostic</button>
                {repairMessage && <span className="muted">{repairMessage}</span>}
              </span>
            )}
          </dd>
          <dt>Port local</dt><dd>{status.port}</dd>
          <dt>Dossier des données</dt><dd><code>{status.dataDir}</code></dd>
          {status.legacyServices && status.legacyServices.length > 0 && (
            <>
              <dt>Ancien service Windows</dt>
              <dd>
                <p className="muted">
                  Le service {status.legacyServices.join(", ")} d’une version précédente est encore enregistré. Il n’est plus utilisé :
                  un administrateur peut le retirer (une seule demande d’autorisation). Vos données ne sont pas supprimées.
                </p>
                <button type="button" className="button secondary" disabled={removing} onClick={removeLegacyServices}>
                  Retirer l’ancien service Windows (administrateur)
                </button>
              </dd>
            </>
          )}
          {status.migration && (
            <>
              <dt>Migration SQLite</dt>
              <dd>{status.migration.rows} lignes importées le {status.migration.migratedAt}. Copie conservée : <code>{status.migration.backup}</code></dd>
            </>
          )}
        </dl>
      )}
      {status?.notice && <DatabaseNoticeView notice={status.notice} />}
      {removeMessage && <p className="settings-message" role="status">{removeMessage}</p>}
    </section>
  );
}
