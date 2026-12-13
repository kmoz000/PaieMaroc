import { useCallback, useEffect, useState } from "react";
import {
  CheckForUpdates, DismissUpdateNotice, DismissUpgradeBackupNotice, GetUpdateJournal, GetUpdateStatus, GetUpgradeBackupNotice, RestartToUpdate,
  SetSilentUpdates,
} from "../wailsjs/go/main/App";
import { BrowserOpenURL, EventsOn } from "../wailsjs/runtime/runtime";

export const THIRD_PARTY_LICENSES_URL = "https://paie.radex.ma/licences-tiers";

export type UpdateStatus = {
  enabled: boolean;
  currentVersion: string;
  mode: string;
  reason?: string;
  state: string;
  availableVersion?: string;
  notes?: string;
  releaseDate?: string;
  downloadPage?: string;
  lastCheck?: string;
  error?: string;
  rolledBackFrom?: string;
  rolledBackTo?: string;
  rollbackReason?: string;
  backupPath?: string;
  downloaded?: number;
  total?: number;
  progress?: number;
  applyError?: string;
  silentUpdates?: boolean;
  silentUpdatesPolicy?: string;
};

export type UpdateJournalEntry = {
  at: string;
  level: string;
  event: string;
  version?: string;
  message: string;
  count?: number;
};

/** MSIX installs: Windows App Installer updates the package, not Radex Paie & RH. */
export const isManagedByWindows = (status: UpdateStatus) => status.mode === "managed";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

const megabytes = (bytes?: number) =>
  bytes ? `${(bytes / 1_000_000).toLocaleString("fr-FR", { maximumFractionDigits: 1 })} Mo` : "";

/** Human-readable state line for the settings section: every state ends in a clear French sentence. */
export function describeUpdate(status: UpdateStatus): string {
  if (isManagedByWindows(status)) return status.reason || "Mises à jour gérées par Windows (App Installer).";
  if (!status.enabled) return status.reason || "Mises à jour automatiques désactivées.";
  switch (status.state) {
    case "checking":
      return "Recherche d’une nouvelle version en cours…";
    case "downloading": {
      const size = status.total ? ` (${megabytes(status.downloaded)} sur ${megabytes(status.total)})` : "";
      return `Téléchargement de la version ${status.availableVersion} : ${status.progress ?? 0} %${size}…`;
    }
    case "ready": {
      const base = status.silentUpdates
        ? `Version ${status.availableVersion} prête : elle sera installée automatiquement au prochain démarrage.`
        : `Version ${status.availableVersion} prête au redémarrage : elle sera installée au prochain redémarrage.`;
      return status.applyError
        ? `${base} Le dernier essai d’installation a échoué (${status.applyError}) ; nouvel essai au prochain démarrage.`
        : base;
    }
    case "available":
      return `Nouvelle version ${status.availableVersion} disponible. ${status.reason || "Installez-la depuis la page de téléchargement."}`;
    case "uptodate":
      return "Radex Paie & RH est à jour.";
    case "stale":
      return "Mises à jour non vérifiables : les informations du serveur de mises à jour sont périmées. Réessayez plus tard.";
    case "error":
      return `Échec de la recherche : ${status.error || "erreur inconnue"}.`;
    default:
      return "Aucune recherche effectuée depuis le démarrage : la première a lieu quelques secondes après l’ouverture.";
  }
}

const journalDate = (value: string) => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString("fr-MA", { dateStyle: "short", timeStyle: "short" });
};

/** « Journal des mises à jour »: the last 20 events, for support. */
export function UpdateJournalView({ entries }: { entries: UpdateJournalEntry[] }) {
  if (entries.length === 0) return <p className="muted">Aucun événement enregistré.</p>;
  return (
    <ol className="update-journal">
      {entries.map((entry, index) => (
        <li key={`${entry.at}-${index}`} className={entry.level === "erreur" ? "update-journal-error" : undefined}>
          <small>{journalDate(entry.at)}{entry.count && entry.count > 1 ? ` (×${entry.count})` : ""}</small>{" "}
          {entry.message}
        </li>
      ))}
    </ol>
  );
}

function UpdateJournal({ refreshKey }: { refreshKey: string }) {
  const [open, setOpen] = useState(false);
  const [entries, setEntries] = useState<UpdateJournalEntry[]>([]);
  useEffect(() => {
    if (!open || !isNative()) return;
    let active = true;
    GetUpdateJournal()
      .then((value) => active && setEntries((value ?? []) as unknown as UpdateJournalEntry[]))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [open, refreshKey]);
  return (
    <details className="update-journal-box" onToggle={(event) => setOpen((event.target as HTMLDetailsElement).open)}>
      <summary>Journal des mises à jour</summary>
      <UpdateJournalView entries={entries} />
    </details>
  );
}

export function formatCheckDate(value?: string): string {
  if (!value) return "jamais";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "jamais";
  return date.toLocaleString("fr-MA", { dateStyle: "short", timeStyle: "short" });
}

/** Subscribes to updater status (initial read + backend events). */
export function useUpdateStatus() {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  useEffect(() => {
    if (!isNative()) return;
    let active = true;
    GetUpdateStatus()
      .then((value) => active && setStatus(value as UpdateStatus))
      .catch(() => undefined);
    const off = EventsOn("update:status", (value: UpdateStatus) => setStatus(value));
    return () => {
      active = false;
      off();
    };
  }, []);
  return [status, setStatus] as const;
}

export function UpdateBannerView({
  status,
  busy,
  error,
  onRestart,
  onLater,
}: {
  status: UpdateStatus;
  busy: boolean;
  error: string;
  onRestart: () => void;
  onLater: () => void;
}) {
  if (status.rolledBackFrom && status.state !== "ready") {
    return (
      <div className="banner update-banner warning" role="status">
        <div>
          <strong>La version {status.rolledBackFrom} n’a pas démarré correctement : retour à la version {status.currentVersion}.</strong>
          {status.rollbackReason && <small>Cause : {status.rollbackReason}.</small>}
          <small>
            {status.backupPath
              ? `Sauvegarde des données d’avant la mise à jour : ${status.backupPath}`
              : "Vos données n’ont pas été modifiées par la mise à jour."}
          </small>
        </div>
        <div className="update-banner-actions">
          <button type="button" className="button secondary" onClick={onLater}>Fermer</button>
        </div>
      </div>
    );
  }
  // Silent updates: no prompt, the swap happens at the next start.
  if (status.state !== "ready" || status.silentUpdates) return null;
  return (
    <div className="banner update-banner" role="status">
      <div>
        <strong>Mise à jour prête — redémarrer</strong>
        <small>{error || `Radex Paie & RH ${status.availableVersion} est téléchargée et vérifiée. Enregistrez votre travail avant de redémarrer.`}</small>
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={onLater} disabled={busy}>Plus tard</button>
        <button type="button" className="button primary" onClick={onRestart} disabled={busy}>Redémarrer maintenant</button>
      </div>
    </div>
  );
}

export type UpgradeBackupNotice = { version: string; fromVersion: string; path: string };

export function UpgradeBackupNoticeView({ notice, onClose }: { notice: UpgradeBackupNotice; onClose: () => void }) {
  return (
    <div className="banner update-banner" role="status">
      <div>
        <strong>
          Radex Paie & RH {notice.version} : les données ont été sauvegardées avant leur première ouverture
          {notice.fromVersion ? ` (version précédente ${notice.fromVersion})` : ""}.
        </strong>
        <small>Sauvegarde : {notice.path}</small>
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={onClose}>Fermer</button>
      </div>
    </div>
  );
}

/** One-time notice of the backup taken when the version changed outside the updater (MSIX). */
export function UpgradeBackupNoticeBanner() {
  const [notice, setNotice] = useState<UpgradeBackupNotice | null>(null);
  useEffect(() => {
    if (!isNative()) return;
    let active = true;
    GetUpgradeBackupNotice()
      .then((value) => active && value && setNotice(value as UpgradeBackupNotice))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);
  if (!notice) return null;
  return (
    <UpgradeBackupNoticeView
      notice={notice}
      onClose={() => {
        setNotice(null);
        void DismissUpgradeBackupNotice().catch(() => undefined);
      }}
    />
  );
}

/** Banner shown once an update is downloaded ("Plus tard" hides it until next launch). */
export function UpdateBanner() {
  const [status] = useUpdateStatus();
  const [dismissed, setDismissed] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!status) return null;
  const key = `${status.state}:${status.availableVersion ?? ""}:${status.rolledBackFrom ?? ""}`;
  if (dismissed === key) return null;
  return (
    <UpdateBannerView
      status={status}
      busy={busy}
      error={error}
      onLater={() => {
        setDismissed(key);
        // The rollback notice is shown once: forget it on the Go side too.
        if (status.rolledBackFrom && status.state !== "ready") void DismissUpdateNotice().catch(() => undefined);
      }}
      onRestart={() => {
        setBusy(true);
        RestartToUpdate().catch((reason) => {
          setError(errorText(reason));
          setBusy(false);
        });
      }}
    />
  );
}

/** "Mises à jour" section of Paramètres. */
export function UpdatesPanel() {
  const [status, setStatus] = useUpdateStatus();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const setSilent = useCallback(async (enabled: boolean) => {
    setBusy(true);
    setMessage("");
    try {
      setStatus((await SetSilentUpdates(enabled)) as UpdateStatus);
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }, [setStatus]);
  const check = useCallback(async () => {
    setBusy(true);
    setMessage("");
    try {
      setStatus((await CheckForUpdates()) as UpdateStatus);
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }, [setStatus]);
  return <UpdatesPanelView status={status} busy={busy} message={message} onCheck={() => void check()}
    onSilent={(enabled) => void setSilent(enabled)}
    onRestart={() => { setBusy(true); RestartToUpdate().catch((reason) => { setMessage(errorText(reason)); setBusy(false); }); }} />;
}

export function UpdatesPanelView({
  status,
  busy,
  message,
  onCheck,
  onSilent,
  onRestart,
}: {
  status: UpdateStatus | null;
  busy: boolean;
  message: string;
  onCheck: () => void;
  onSilent: (enabled: boolean) => void;
  onRestart: () => void;
}) {
  const managed = status ? isManagedByWindows(status) : false;
  return (
    <section className="panel settings-section" aria-labelledby="updates-title">
      <header className="settings-section-head">
        <div>
          <h3 id="updates-title">Mises à jour</h3>
          <p>
            Version installée : <strong>{status?.currentVersion ?? "—"}</strong>
            {!managed && <> · Dernière recherche : {formatCheckDate(status?.lastCheck)}</>}
          </p>
          <p>
            <small>
              © 2026 Radex. Tous droits réservés. ·{" "}
              <a href={THIRD_PARTY_LICENSES_URL} onClick={(event) => { event.preventDefault(); BrowserOpenURL(THIRD_PARTY_LICENSES_URL); }}>
                Licences tierces
              </a>
            </small>
          </p>
        </div>
      </header>
      <p className="settings-message" role="status">{status ? describeUpdate(status) : "Disponible dans l’application bureau."}</p>
      {status?.notes && (status.state === "ready" || status.state === "available" || status.state === "downloading") && (
        <p className="update-notes">{status.notes}</p>
      )}
      <div className="settings-actions">
        {status?.state === "ready" && (
          <button type="button" className="button primary" disabled={busy} onClick={onRestart}>
            Redémarrer maintenant
          </button>
        )}
        {!managed && (
          // Only the local call disables the button: a background state
          // (checking, downloading) never leaves it stuck.
          <button type="button" className="button secondary" disabled={busy || !status?.enabled} onClick={onCheck}>
            Rechercher maintenant
          </button>
        )}
      </div>
      {status?.state === "downloading" && (
        <progress className="update-progress" max={100} value={status.progress ?? 0} aria-label="Téléchargement de la mise à jour" />
      )}
      {status && !managed && (
        <>
          <label className="pm-check">
            <input type="checkbox" checked={Boolean(status.silentUpdates)} disabled={busy || Boolean(status.silentUpdatesPolicy)}
              onChange={(event) => onSilent(event.target.checked)} />
            Installer les mises à jour automatiquement
          </label>
          <p className="settings-message">
            {status.silentUpdatesPolicy
              ? `Réglage imposé par votre service informatique (${status.silentUpdatesPolicy}).`
              : "Une mise à jour téléchargée et vérifiée est installée au prochain démarrage, sans demande ; la version précédente reste restaurable automatiquement."}
          </p>
        </>
      )}
      {message && <p className="settings-message" role="alert">{message}</p>}
      {status && !managed && <UpdateJournal refreshKey={`${status.state}:${status.lastCheck ?? ""}`} />}
    </section>
  );
}
