import { useCallback, useEffect, useState } from "react";
import {
  CheckForUpdates, DismissUpdateNotice, DismissUpgradeBackupNotice, GetUpdateJournal, GetUpdateStatus, GetUpgradeBackupNotice, InstallWindowsUpdate,
  RestartToUpdate, SetSilentUpdates,
} from "../wailsjs/go/main/App";
import { EventsOn } from "../wailsjs/runtime/runtime";
import { openExternal } from "./system-bridge";
import { intlLocale, t } from "./i18n";
import { translateError } from "./i18n/errors";

export const THIRD_PARTY_LICENSES_URL = "https://paie.radex.ma/licences-tiers";

export type UpdateStatus = {
  enabled: boolean;
  currentVersion: string;
  mode: string;
  reason?: string;
  /** Microsoft Store package: the Store installs updates. */
  store?: boolean;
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

const errorText = (reason: unknown) => (reason ? translateError(reason) : t("common.operationFailed"));

const megabytes = (bytes?: number) =>
  bytes ? `${(bytes / 1_000_000).toLocaleString("fr-FR", { maximumFractionDigits: 1 })} Mo` : "";

/** Human-readable state line for the settings section: every state ends in a clear French sentence. */
export function describeUpdate(status: UpdateStatus): string {
  if (isManagedByWindows(status)) {
    if (status.state === "available")
      return `Version ${status.availableVersion} disponible. « Installer avec Windows » ouvre App Installer, qui remplace l’application ; vos données restent en place.`;
    if (status.state !== "uptodate" && status.state !== "error" && status.state !== "stale" && status.state !== "checking")
      return status.reason || "Mises à jour gérées par Windows (App Installer).";
  }
  if (!status.enabled) return status.reason || "Mises à jour automatiques désactivées.";
  switch (status.state) {
    case "checking":
      return "Recherche d’une nouvelle version en cours…";
    case "downloading": {
      const size = status.total ? ` (${megabytes(status.downloaded)} sur ${megabytes(status.total)})` : "";
      return t("upd.telechargementDeLaVersion", { availableVersion: status.availableVersion, progress: status.progress ?? 0, size });
    }
    case "ready": {
      const base = status.silentUpdates
        ? t("upd.versionPreteElleSeraInstallee", { availableVersion: status.availableVersion })
        : t("upd.versionPreteAuRedemarrageElle", { availableVersion: status.availableVersion });
      return status.applyError
        ? t("upd.leDernierEssaiDinstallationA", { base, applyError: status.applyError })
        : base;
    }
    case "available":
      return t("upd.nouvelleVersionDisponible", { availableVersion: status.availableVersion, reason: status.reason || t("upd.installezLaDepuisLaPage") });
    case "uptodate":
      return "Radex Paie & RH est à jour.";
    case "stale":
      return "Mises à jour non vérifiables : les informations du serveur de mises à jour sont périmées. Réessayez plus tard.";
    case "error":
      return t("upd.echecDeLaRecherche", { error: status.error || t("upd.erreurInconnue") });
    default:
      return "Aucune recherche effectuée depuis le démarrage : la première a lieu quelques secondes après l’ouverture.";
  }
}

const journalDate = (value: string) => {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleString(intlLocale(), { dateStyle: "short", timeStyle: "short" });
};

/** « Journal des mises à jour »: the last 20 events, for support. */
export function UpdateJournalView({ entries }: { entries: UpdateJournalEntry[] }) {
  if (entries.length === 0) return <p className="muted">{t("upd.aucunEvenementEnregistre")}</p>;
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
      <summary>{t("upd.journalDesMisesAJour")}</summary>
      <UpdateJournalView entries={entries} />
    </details>
  );
}

export function formatCheckDate(value?: string): string {
  if (!value) return "jamais";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "jamais";
  return date.toLocaleString(intlLocale(), { dateStyle: "short", timeStyle: "short" });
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
              ? t("upd.sauvegardeDesDonneesDavantLa", { backupPath: status.backupPath })
              : t("upd.vosDonneesNontPasEte")}
          </small>
        </div>
        <div className="update-banner-actions">
          <button type="button" className="button secondary" onClick={onLater}>{t("common.close")}</button>
        </div>
      </div>
    );
  }
  // Silent updates: no prompt, the swap happens at the next start.
  if (status.state !== "ready" || status.silentUpdates) return null;
  return (
    <div className="banner update-banner" role="status">
      <div>
        <strong>{t("upd.miseAJourPreteRedemarrer")}</strong>
        <small>{error || t("upd.radexPaieRhEstTelechargee", { availableVersion: status.availableVersion })}</small>
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={onLater} disabled={busy}>{t("upd.plusTard")}</button>
        <button type="button" className="button primary" onClick={onRestart} disabled={busy}>{t("upd.redemarrerMaintenant")}</button>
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
          {notice.fromVersion ? t("upd.versionPrecedente", { fromVersion: notice.fromVersion }) : ""}.
        </strong>
        <small>Sauvegarde : {notice.path}</small>
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={onClose}>{t("common.close")}</button>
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
  const installWindows = useCallback(async () => {
    setBusy(true);
    setMessage("");
    try {
      await InstallWindowsUpdate();
      setMessage("App Installer est ouvert : cliquez sur « Mettre à jour ». L’application se fermera puis se relancera.");
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy(false);
    }
  }, []);
  return <UpdatesPanelView status={status} busy={busy} message={message} onCheck={() => void check()}
    onInstallWindows={() => void installWindows()}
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
  onInstallWindows,
}: {
  status: UpdateStatus | null;
  busy: boolean;
  message: string;
  onCheck: () => void;
  onSilent: (enabled: boolean) => void;
  onRestart: () => void;
  onInstallWindows?: () => void;
}) {
  const managed = status ? isManagedByWindows(status) : false;
  return (
    <section className="panel settings-section" aria-labelledby="updates-title">
      <header className="settings-section-head">
        <div>
          <h3 id="updates-title">{t("upd.misesAJour")}</h3>
          <p>
            Version installée : <strong>{status?.currentVersion ?? "—"}</strong>
            {<> · Dernière recherche : {formatCheckDate(status?.lastCheck)}</>}
          </p>
          <p>
            <small>
              © 2026 Radex. Tous droits réservés. ·{" "}
              <a href={THIRD_PARTY_LICENSES_URL} onClick={(event) => { event.preventDefault(); openExternal(THIRD_PARTY_LICENSES_URL); }}>
                {t("upd.licencesTierces")}
              </a>
            </small>
          </p>
        </div>
      </header>
      <p className="settings-message" role="status">{status ? describeUpdate(status) : t("upd.disponibleDansLapplicationBureau")}</p>
      {status?.notes && (status.state === "ready" || status.state === "available" || status.state === "downloading") && (
        <p className="update-notes">{status.notes}</p>
      )}
      <div className="settings-actions">
        {status?.state === "ready" && (
          <button type="button" className="button primary" disabled={busy} onClick={onRestart}>
            {t("upd.redemarrerMaintenant")}
          </button>
        )}
        {managed && !status?.store && status?.state === "available" && onInstallWindows && (
          <button type="button" className="button primary" disabled={busy} onClick={onInstallWindows}>
            Installer avec Windows
          </button>
        )}
        {/* Only the local call disables the button: a background state
            (checking, downloading) never leaves it stuck. */}
        {!status?.store && (
          <button type="button" className="button secondary" disabled={busy || !status?.enabled} onClick={onCheck}>
            {t("upd.rechercherMaintenant")}
          </button>
        )}
      </div>
      {status?.state === "downloading" && (
        <progress className="update-progress" max={100} value={status.progress ?? 0} aria-label={t("upd.telechargementDeLaMiseA")} />
      )}
      {status && !managed && (
        <>
          <label className="pm-check">
            <input type="checkbox" checked={Boolean(status.silentUpdates)} disabled={busy || Boolean(status.silentUpdatesPolicy)}
              onChange={(event) => onSilent(event.target.checked)} />
            {t("upd.installerLesMisesAJour")}
          </label>
          <p className="settings-message">
            {status.silentUpdatesPolicy
              ? t("upd.reglageImposeParVotreService", { silentUpdatesPolicy: status.silentUpdatesPolicy })
              : t("upd.uneMiseAJourTelechargee")}
          </p>
        </>
      )}
      {message && <p className="settings-message" role="alert">{message}</p>}
      {status && !managed && <UpdateJournal refreshKey={`${status.state}:${status.lastCheck ?? ""}`} />}
    </section>
  );
}
