import { useCallback, useEffect, useState } from "react";
import {
  BackupDatabase,
  ChooseBackupToRestore,
  GetDatabaseStatus,
  GetStartupDiagnostic,
  GetSystemPermissions,
  ListEmployees,
  LoadDemoData,
  RemoveLegacyDatabaseServices,
  RepairDatabase,
  RequestSystemPermission,
  RestoreDatabase,
} from "../wailsjs/go/main/App";
import { ClipboardSetText } from "../wailsjs/runtime/runtime";
import { DatabaseNoticeView, type DatabaseNotice } from "./database-notice";
import { SnapshotsPanel } from "./snapshots-panel";
import { intlLocale, t } from "./i18n";
import { translateError } from "./i18n/errors";
import { BusyButton } from "./form-controls";

export type PermissionCheck = {
  id: string;
  label: string;
  status: "ok" | "warning" | "missing" | "unknown" | string;
  detail: string;
  actionLabel?: string;
  canRequest: boolean;
};

type BackupCandidate = {
  path: string;
  info: {
    employees: number; periods: number; lastMonth: string;
    createdAt?: string; users?: string[] | null; lastMonthStatus?: string; navette?: number;
  };
  group?: { room: string; label: string; joinPending: boolean } | null;
};

// What tells two backups of one company apart: file, date written, accounts,
// last month and its state, navette cells.
export function BackupSummary({ candidate }: { candidate: BackupCandidate }) {
  const { info } = candidate;
  const file = candidate.path.split(/[\\/]/).pop() || candidate.path;
  const written = info.createdAt ? new Date(info.createdAt).toLocaleString(intlLocale()) : "—";
  const status = info.lastMonthStatus === "closed" ? t("backup.statusClosed") : info.lastMonthStatus ? t("backup.statusOpen") : "";
  return (
    <dl className="backup-summary">
      <dt>{t("backup.file")}</dt><dd>{file}</dd>
      <dt>{t("backup.createdAt")}</dt><dd>{written}</dd>
      <dt>{t("backup.users")}</dt><dd>{(info.users ?? []).join(", ") || "—"}</dd>
      <dt>{t("backup.lastMonth")}</dt><dd>{info.lastMonth ? `${info.lastMonth}${status ? ` (${status})` : ""}` : "—"}</dd>
      <dt>{t("backup.navette")}</dt><dd>{info.navette ?? 0}</dd>
    </dl>
  );
}

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const errorText = (reason: unknown) => (reason ? translateError(reason) : t("common.operationFailed"));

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
      setMessage(updated.status === "ok" ? t("sys.autorise", { updatedLabel: updated.label }) : t("sys.terminezLOperationDansLa"));
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy("");
    }
  }

  const blocking = checks.filter((c) => c.status === "missing").length;
  return (
    <section className="panel settings-section settings-wide" aria-labelledby="perm-title">
      <header className="settings-section-head">
        <div>
          <h3 id="perm-title">{t("settings.tab.system")}</h3>
          <p>{t("sys.pareFeuReseauLocalImprimantes")}</p>
        </div>
        <BusyButton busy={busy === "refresh"} busyText={t("sst.verification")} type="button" className="button secondary" onClick={() => void refresh()} disabled={busy !== ""}>
          {t("sys.verifierANouveau")}
        </BusyButton>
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
              <BusyButton busy={busy === check.id} busyText={t("sys.enAttente")}
                type="button"
                className={`button ${check.status === "missing" ? "primary" : "secondary"}`}
                disabled={!isAdmin || busy !== ""}
                title={isAdmin ? undefined : t("sys.reserveAuxAdministrateurs")}
                onClick={() => void request(check)}
              >
                {check.actionLabel}
              </BusyButton>
            )}
          </li>
        ))}
        {checks.length === 0 && <li className="perm-item">{isNative() ? t("common.loading") : t("relay.disponibleDansLApplicationDe")}</li>}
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
      if (!/annul/i.test(String(reason))) setMessage(text);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel settings-section settings-wide" aria-labelledby="backup-title">
      <header className="settings-section-head">
        <div>
          <h3 id="backup-title">{t("sys.sauvegardeEtRestauration")}</h3>
          <p>{t("sys.copieCompleteDesDonnees")}</p>
        </div>
      </header>
      <div className="settings-actions">
        <button type="button" className="button primary" disabled={!isAdmin || busy}
          onClick={() => void run(async () => setMessage(t("sys.sauvegardeEnregistree", { BackupDatabase: await BackupDatabase() })))}>
          {t("sys.sauvegarderMaintenant")}
        </button>
        <button type="button" className="button secondary" disabled={!isAdmin || busy}
          onClick={() => void run(async () => setCandidate((await ChooseBackupToRestore()) as BackupCandidate))}>
          {t("sys.restaurerUneSauvegarde")}
        </button>
      </div>
      {candidate && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("wizard.restoreConfirmAria")}>
          <p>
            <strong>{t("sys.remplacerLaBaseActuelle")}</strong> La sauvegarde contient {candidate.info.employees} salarié(s) et{" "}
            {candidate.info.periods} mois (dernier : {candidate.info.lastMonth || "—"}). Une copie de sécurité de la base actuelle
            est conservée ; vous devrez vous reconnecter.
          </p>
          <BackupSummary candidate={candidate} />
          {candidate.group && (
            <p className="rx-alert warning" role="alert">
              {t("backup.groupBlocked", {
                group: (candidate.group.label || candidate.group.room) + (candidate.group.joinPending ? t("backup.joinPending") : ""),
              })}
            </p>
          )}
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setCandidate(null)} disabled={busy}>{t("common.cancel")}</button>
            <button type="button" className="button danger" disabled={busy || !!candidate.group}
              onClick={() => void run(async () => {
                const safety = await RestoreDatabase(candidate.path);
                setCandidate(null);
                setMessage(t("sys.baseRestaureeCopieDeSecurite", { safety }));
                onRestored?.();
              })}>
              {t("wizard.restore")}
            </button>
          </div>
        </div>
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
      <SnapshotsPanel isAdmin={isAdmin} onRestored={onRestored} />
    </section>
  );
}

export function DemoDataPanel({ isAdmin, onLoaded }: { isAdmin: boolean; onLoaded?: () => void }) {
  const [count, setCount] = useState(60);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  // Demo data only installs on an empty base: once a collaborateur exists the
  // action is disabled (the backend refuses it too). null = not known yet.
  const [hasEmployees, setHasEmployees] = useState<boolean | null>(null);
  useEffect(() => {
    let live = true;
    // Through a promise: in the browser preview (no backend) the binding
    // throws synchronously, which would take the whole settings page down.
    Promise.resolve()
      .then(() => ListEmployees("", "", 1))
      .then((page) => { if (live) setHasEmployees(((page as { items?: unknown[] })?.items?.length ?? 0) > 0); })
      .catch(() => { if (live) setHasEmployees(null); });
    return () => { live = false; };
  }, []);
  const blocked = hasEmployees === true;
  return (
    <section className="panel settings-section" aria-labelledby="demo-title">
      <header className="settings-section-head">
        <div>
          <h3 id="demo-title">{t("wizard.task.demo")}</h3>
          <p>{t("sys.installeUneSocieteFictiveComplete")}</p>
        </div>
      </header>
      <div className="settings-actions">
        <label className="field pm-control compact-control">
          <span className="control-label">{t("sys.nombreDeSalaries")}</span>
          <span className="control-shell">
            <input type="number" min={5} max={5000} value={count} disabled={blocked} onChange={(e) => setCount(Math.max(5, Math.min(5000, Number(e.target.value) || 5)))} />
          </span>
        </label>
        <BusyButton busy={busy} busyText={t("sys.installation")} type="button" className="button secondary" disabled={!isAdmin || busy || blocked}
          title={blocked ? t("sys.indisponibleLaBaseContientDeja") : undefined}
          onClick={async () => {
            setBusy(true);
            setMessage("");
            try {
              const result = (await LoadDemoData(count)) as { employees: number; periods: string[] };
              setMessage(t("sys.salariesEtMoisInstalles", { employees: result.employees, periodsCount: result.periods.length }));
              setHasEmployees(true);
              onLoaded?.();
            } catch (reason) {
              setMessage(errorText(reason));
            } finally {
              setBusy(false);
            }
          }}>
          {t("sys.installerLesDonnees")}
        </BusyButton>
      </div>
      {blocked && !message && (
        <p className="settings-message" role="status">
          {t("sys.desactiveDesCollaborateursExistentDeja")}
        </p>
      )}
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
    ? t("sys.redemarrageSAutomatiqueS", {
        restarts: health.restarts,
        lastRestart: health.lastRestart ? t("sys.lastRestart", { date: new Date(health.lastRestart).toLocaleString(intlLocale()) }) : "",
      })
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
    setRepairMessage(ok ? t("sys.diagnosticCopie") : t("start.copieImpossible"));
  }

  useEffect(() => {
    // Outside the desktop app (browser demo) the Wails binding throws
    // synchronously: calling it here took the whole page to the error screen.
    if (!isAdmin || !isNative()) return;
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
          <h3 id="database-title">{t("sys.baseDeDonnees")}</h3>
          <p>{t("sys.postgresqlTourneEnArrierePlan")}</p>
        </div>
      </header>
      {!isAdmin && <p className="muted">{t("priv.reserveAuxAdministrateurs")}</p>}
      {error && <p className="form-error" role="alert">{error}</p>}
      {status && (
        <dl className="settings-facts">
          <dt>{t("sys.moteur")}</dt><dd>{status.engine}</dd>
          <dt>{t("field.department")}</dt><dd>{status.supervisor || "—"}</dd>
          <dt>{t("app.etat2")}</dt>
          <dd className={`database-health database-health-${status.health?.state ?? "unknown"}`} role="status">
            {databaseHealthText(status.health)}
            {(status.health?.state === "failed" || status.health?.state === "down") && (
              <span className="startup-actions">
                <button type="button" className="button secondary" disabled={repairing} onClick={repairDatabase}>{t("start.reparerLaBase")}</button>
                <button type="button" className="button secondary" onClick={copyDiagnostic}>{t("start.copierLeDiagnostic")}</button>
                {repairMessage && <span className="muted">{repairMessage}</span>}
              </span>
            )}
          </dd>
          <dt>{t("sys.portLocal")}</dt><dd>{status.port}</dd>
          <dt>{t("sys.dossierDesDonnees")}</dt><dd><code>{status.dataDir}</code></dd>
          {status.legacyServices && status.legacyServices.length > 0 && (
            <>
              <dt>{t("sys.ancienServiceWindows")}</dt>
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
              <dt>{t("sys.migrationSqlite")}</dt>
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
