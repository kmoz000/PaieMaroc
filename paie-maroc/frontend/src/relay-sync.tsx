import { useCallback, useEffect, useRef, useState } from "react";
import {
  RelayBackupDelete,
  RelayBackupList,
  RelayBackupRestore,
  RelayBackupUpload,
  RelayCreateGroup,
  RelayIssueJoinToken,
  RelayJoin,
  RelayMembers,
  RelayReset,
  RelayRevokeMember,
  RelaySetDailyBackup,
  RelaySetEnabled,
  RelaySetOwnerOnlyAdmit,
  RelayStatus,
} from "../wailsjs/go/main/App";
import { BrowserOpenURL } from "../wailsjs/runtime/runtime";
import { copyText, mailtoHref, openExternal, validateJoinToken, validEmail } from "./sync-tokens";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import { Select } from "./ds-select";

export type RelayStatusInfo = {
  configured: boolean;
  enabled: boolean;
  connected: boolean;
  state: string;
  relayUrl: string;
  room: string;
  roomLabel: string;
  kid: string;
  label: string;
  role: string;
  sites: string;
  isOwner: boolean;
  epoch: number;
  lastSeq: number;
  headSeq: number;
  pending: number;
  skipped: number;
  lastError: string;
  lastSyncAt: string;
  tokenMaxUses: number;
  backupEnabled?: boolean;
  backupQuotaBytes?: number;
  backupUsedBytes?: number;
  ownerOnlyAdmit?: boolean;
  dailyBackup?: boolean;
  lastBackupAt?: string;
  defaultRelayUrl: string;
  contactEmail: string;
};

export type RelayBackup = {
  name: string;
  size: number;
  createdAt: number;
  createdBy: string;
  automatic: boolean;
};

export type RelayBackupListInfo = {
  backups: RelayBackup[];
  usedBytes: number;
  quotaBytes: number;
  canManage: boolean;
};

export type RelayMember = {
  kid: string;
  label: string;
  role: string;
  sites: string;
  status: string;
  joinedAt: number;
  lastSeenAt: number;
  isSelf: boolean;
};

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const errorText = (reason: unknown) => (reason ? translateError(reason) : t("common.operationFailed"));

export const relayRoleLabel: Record<string, string> = {
  owner: "Principal (propriétaire)",
  admin: "Administrateur",
  paie: "Gestionnaire de paie",
  lecteur: "Lecture seule",
};

const stateLabel: Record<string, [string, string]> = {
  off: ["Désactivée", "neutral"],
  connecting: ["Connexion…", "warning"],
  online: ["Connectée en temps réel", "success"],
  pending: ["En attente d'admission", "warning"],
  revoked: ["Révoquée", "danger"],
  error: ["Erreur — nouvel essai automatique", "danger"],
};

/** Badge text and tone for an engine state. */
export function describeRelayState(status: Pick<RelayStatusInfo, "configured" | "enabled" | "state">): [string, string] {
  if (!status.configured) return ["Non configurée", "neutral"];
  if (!status.enabled) return stateLabel.off;
  return stateLabel[status.state] ?? [status.state, "neutral"];
}

export function sitesLabel(sites: string): string {
  return !sites || sites === "*" ? "Tous les sites" : sites.split(",").join(", ");
}

/** Parses "SITE-01, site-02" into ids ("" → all sites). */
export function parseSites(text: string): string[] {
  return text
    .split(/[,;\s]+/)
    .map((site) => site.trim().toUpperCase())
    .filter(Boolean);
}

export function contactURL(email: string): string {
  const subject = encodeURIComponent("Déployer notre propre relais Radex Paie & RH");
  return `mailto:${email}?subject=${subject}`;
}

const formatTime = (ms: number) => (ms ? new Date(ms).toLocaleString("fr-MA") : "—");

export function formatBytes(bytes: number): string {
  if (!bytes) return "0 o";
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} Ko`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1).replace(".", ",")} Mo`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(1).replace(".", ",")} Go`;
}

/** Owner, or administrator of all sites: may upload and delete backups (relay rule). */
export const canManageBackups = (status: Pick<RelayStatusInfo, "role" | "sites">) =>
  status.role === "owner" || (status.role === "admin" && status.sites === "*");

export function DeployOwnRelayButton({ email }: { email: string }) {
  return (
    <button type="button" className="button secondary" onClick={() => BrowserOpenURL(contactURL(email || "karim@radex.ma"))}>
      {t("relay.deployerVotrePropreRelais")}
    </button>
  );
}

export function RelaySyncPanel({ isAdmin }: { isAdmin: boolean }) {
  const [status, setStatus] = useState<RelayStatusInfo | null>(null);
  const [members, setMembers] = useState<RelayMember[]>([]);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState("");

  // One status request at a time: a slow relay must not stack the 5 s polls.
  const inFlight = useRef(false);
  const refresh = useCallback(async (withMembers = false) => {
    if (!isNative() || !isAdmin || inFlight.current) return;
    inFlight.current = true;
    try {
      const next = (await RelayStatus()) as unknown as RelayStatusInfo;
      setStatus(next);
      if (withMembers && next.configured && next.state !== "pending") {
        setMembers((await RelayMembers()) as unknown as RelayMember[]);
      }
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      inFlight.current = false;
    }
  }, [isAdmin]);

  useEffect(() => {
    void refresh(true);
    const timer = window.setInterval(() => void refresh(false), 5000);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const run = async (name: string, action: () => Promise<string | void>) => {
    setBusy(name);
    setMessage("");
    try {
      const text = await action();
      if (text) setMessage(text);
      await refresh(true);
    } catch (reason) {
      setMessage(errorText(reason));
    } finally {
      setBusy("");
    }
  };

  if (!isAdmin) {
    return (
      <section className="panel settings-section">
        <p className="muted">{t("priv.reserveAuxAdministrateurs")}</p>
      </section>
    );
  }
  if (!isNative()) {
    return (
      <section className="panel settings-section">
        <p className="muted">{t("relay.disponibleDansLApplicationDe")}</p>
      </section>
    );
  }
  if (!status) return <section className="panel settings-section"><p className="muted">{t("common.loading")}</p></section>;

  return (
    <div className="settings-stack">
      {status.configured ? (
        <RelayStatusSection status={status} busy={busy} onToggle={() => run("toggle", async () => {
          await RelaySetEnabled(!status.enabled);
          return status.enabled ? t("relay.synchronisationSuspendueSurCePoste") : t("relay.synchronisationReprise");
        })} />
      ) : (
        <RelaySetupSection status={status} busy={busy} run={run} />
      )}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && (status.role === "owner" || status.role === "admin") && (
        <RelayInviteSection status={status} />
      )}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && (status.role === "owner" || status.role === "admin") && (
        <RelayAdmissionSection
          status={status}
          busy={busy}
          onChange={(on) => run("admission", async () => {
            await RelaySetOwnerOnlyAdmit(on);
            return on
              ? t("relay.seulLeProprietaireAdmetDesormais")
              : t("relay.lesAdministrateursPeuventDeNouveau");
          })}
        />
      )}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && <RelayBackupSection status={status} onStatus={() => void refresh(false)} />}
      {status.configured && status.state !== "pending" && (
        <RelayMembersSection
          members={members}
          canRevoke={status.role === "owner" || status.role === "admin"}
          busy={busy}
          onRevoke={(member) => run("revoke", async () => {
            await RelayRevokeMember(member.kid);
            return t("relay.aEteRevoqueLaCle", { kid: member.label || member.kid });
          })}
        />
      )}
      {status.configured && (
        <RelayResetSection
          status={status}
          busy={busy}
          onReset={() => run("reset", async () => {
            await RelayReset();
            setMembers([]);
            return "Synchronisation réinitialisée sur ce poste. Vous pouvez rejoindre un groupe avec un nouveau jeton.";
          })}
        />
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
    </div>
  );
}

export function RelayAdmissionSection({ status, busy, onChange }: {
  status: RelayStatusInfo;
  busy: string;
  onChange: (on: boolean) => void;
}) {
  const on = Boolean(status.ownerOnlyAdmit);
  return (
    <section className="panel settings-section" aria-labelledby="relay-admission-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-admission-title">{t("relay.admissionDesNouvellesInstances")}</h3>
          <p>
            {t("relay.admissionNote")}
          </p>
        </div>
      </header>
      {status.isOwner ? (
        <label className="pm-check">
          <input type="checkbox" checked={on} disabled={busy !== ""} onChange={(e) => onChange(e.target.checked)} />
          <span>{t("relay.seulLeProprietairePeutAdmettre")}</span>
        </label>
      ) : (
        <p className="muted" role="status">
          {on
            ? t("relay.seulLeProprietaireAdmetLes")
            : t("relay.lesAdministrateursPeuventAdmettreLes")}
        </p>
      )}
    </section>
  );
}

export function RelayBackupSectionView({
  status, list, busy, error, onUpload, onRestore, onDelete, onDaily,
}: {
  status: RelayStatusInfo;
  list: RelayBackupListInfo | null;
  busy: string;
  error: string;
  onUpload: () => void;
  onRestore: (backup: RelayBackup) => void;
  onDelete: (backup: RelayBackup) => void;
  onDaily: (on: boolean) => void;
}) {
  const [confirm, setConfirm] = useState<{ action: "restore" | "delete"; backup: RelayBackup } | null>(null);
  const manage = canManageBackups(status);
  if (!status.backupEnabled) {
    return (
      <section className="panel settings-section" aria-labelledby="relay-backup-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-backup-title">{t("relay.sauvegardesChiffreesSurLeRelais")}</h3>
            <p>{t("relay.servicePremiumNonActivePour")}</p>
          </div>
          <span className="badge neutral">{t("relay.nonActive")}</span>
        </header>
        <div className="settings-actions">
          <button type="button" className="button secondary" onClick={() => BrowserOpenURL(`mailto:${status.contactEmail || "karim@radex.ma"}?subject=${encodeURIComponent("Activer les sauvegardes chiffrées Radex Paie & RH")}`)}>
            {t("relay.demanderLActivation")}
          </button>
        </div>
      </section>
    );
  }
  const used = list?.usedBytes ?? status.backupUsedBytes ?? 0;
  const quota = list?.quotaBytes ?? status.backupQuotaBytes ?? 0;
  return (
    <section className="panel settings-section" aria-labelledby="relay-backup-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-backup-title">{t("relay.sauvegardesChiffreesSurLeRelais")}</h3>
          <p>{t("relay.sauvegardeCompleteDeLaBase")}</p>
        </div>
        <span className="badge success">{t("relay.active")}</span>
      </header>
      <dl className="settings-facts">
        <dt>{t("relay.espaceUtilise")}</dt><dd>{formatBytes(used)} / {formatBytes(quota)}</dd>
        <dt>{t("relay.dernierEnvoiDepuisCePoste")}</dt><dd>{status.lastBackupAt ? new Date(status.lastBackupAt).toLocaleString("fr-MA") : "—"}</dd>
      </dl>
      {manage ? (
        <>
          <label className="pm-check">
            <input type="checkbox" checked={Boolean(status.dailyBackup)} disabled={busy !== ""} onChange={(e) => onDaily(e.target.checked)} />
            <span>{t("relay.envoyerAutomatiquementUneSauvegardeChaqu")}</span>
          </label>
          <div className="settings-actions">
            <button type="button" className="button primary" disabled={busy !== ""} onClick={onUpload}>
              {busy === "upload" ? t("priv.envoi") : t("sys.sauvegarderMaintenant")}
            </button>
          </div>
        </>
      ) : (
        <p className="muted">{t("relay.lEnvoiEtLaSuppression")}</p>
      )}
      {error && <p className="form-error" role="alert">{error}</p>}
      <div className="table-scroll">
        <table>
          <thead>
            <tr><th>{t("relay.sauvegarde")}</th><th>{t("app.date")}</th><th>{t("relay.taille")}</th><th /></tr>
          </thead>
          <tbody>
            {(list?.backups ?? []).map((backup) => (
              <tr key={backup.name}>
                <td><code>{backup.name}</code>{backup.automatic && " (automatique)"}</td>
                <td>{formatTime(backup.createdAt)}</td>
                <td>{formatBytes(backup.size)}</td>
                <td className="settings-actions">
                  <button type="button" className="button secondary" disabled={busy !== ""} onClick={() => setConfirm({ action: "restore", backup })}>{t("wizard.restore")}</button>
                  {manage && <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm({ action: "delete", backup })}>{t("common.delete")}</button>}
                </td>
              </tr>
            ))}
            {list && list.backups.length === 0 && <tr><td colSpan={4} className="muted">{t("relay.aucuneSauvegardeSurLeRelais")}</td></tr>}
            {!list && <tr><td colSpan={4} className="muted">{t("common.loading")}</td></tr>}
          </tbody>
        </table>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label={confirm.action === "restore" ? t("wizard.restoreConfirmAria") : t("relay.confirmerLaSuppression")}>
          <p>
            {confirm.action === "restore"
              ? t("relay.restaurerToutesLesDonneesDe", { name: confirm.backup.name })
              : t("relay.supprimerDefinitivementDuRelais", { name: confirm.backup.name })}
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(null)}>{t("common.cancel")}</button>
            <button type="button" className="button danger" onClick={() => {
              if (confirm.action === "restore") onRestore(confirm.backup);
              else onDelete(confirm.backup);
              setConfirm(null);
            }}>
              {confirm.action === "restore" ? t("wizard.restore") : t("common.delete")}
            </button>
          </div>
        </div>
      )}
    </section>
  );
}

function RelayBackupSection({ status, onStatus }: { status: RelayStatusInfo; onStatus: () => void }) {
  const [list, setList] = useState<RelayBackupListInfo | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const enabled = Boolean(status.backupEnabled);
  const load = useCallback(async () => {
    if (!enabled) return;
    try {
      setList((await RelayBackupList()) as unknown as RelayBackupListInfo);
    } catch (reason) {
      setError(errorText(reason));
    }
  }, [enabled]);
  useEffect(() => {
    void load();
  }, [load]);
  const act = async (name: string, action: () => Promise<string | void>) => {
    setBusy(name);
    setError("");
    try {
      const text = await action();
      if (text) setError(text);
      await load();
      onStatus();
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy("");
    }
  };
  return (
    <RelayBackupSectionView
      status={status}
      list={list}
      busy={busy}
      error={error}
      onUpload={() => void act("upload", async () => {
        const item = await RelayBackupUpload();
        return t("relay.sauvegardeEnvoyee", { name: item.name, size: formatBytes(item.size) });
      })}
      onRestore={(backup) => void act("restore", async () => {
        const result = await RelayBackupRestore(backup.name);
        window.setTimeout(() => window.location.reload(), 2500);
        return t("relay.donneesRestaureesDepuisCopieDe", { name: backup.name, safetyPath: result.safetyPath });
      })}
      onDelete={(backup) => void act("delete", async () => {
        await RelayBackupDelete(backup.name);
      })}
      onDaily={(on) => void act("daily", async () => {
        await RelaySetDailyBackup(on);
      })}
    />
  );
}

export function RelayResetSection({ status, busy, onReset }: { status: RelayStatusInfo; busy: string; onReset: () => void }) {
  const [confirm, setConfirm] = useState(false);
  return (
    <section className="panel settings-section" aria-labelledby="relay-reset-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-reset-title">{t("relay.quitterReinitialiserLaSynchronisation")}</h3>
          <p>
            {status.state === "revoked"
              ? t("relay.cePosteAEteRetire")
              : t("relay.effaceLIdentiteDeSynchronisation")}
          </p>
        </div>
      </header>
      <div className="settings-actions">
        <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm(true)}>
          {t("relay.quitterReinitialiserLaSynchronisation")}
        </button>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("relay.confirmerLaReinitialisation")}>
          <p>
            Réinitialiser la synchronisation sur ce poste ? Les {status.pending} modification(s) pas encore envoyée(s) seront perdues pour le groupe.
            {status.isOwner && " Ce poste est le propriétaire du groupe : sans lui, plus personne ne pourra nommer d'administrateur ni changer les règles du groupe."}
            {status.state !== "revoked" && " L'ancienne identité reste listée dans le groupe tant qu'un administrateur ne l'a pas révoquée."}
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(false)}>{t("common.cancel")}</button>
            <button type="button" className="button danger" onClick={() => { setConfirm(false); onReset(); }}>{t("relay.reinitialiser")}</button>
          </div>
        </div>
      )}
    </section>
  );
}

function RelayStatusSection({ status, busy, onToggle }: { status: RelayStatusInfo; busy: string; onToggle: () => void }) {
  const [label, tone] = describeRelayState(status);
  return (
    <section className="panel settings-section" aria-labelledby="relay-status-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-status-title">{t("relay.synchronisationMultiSites")}</h3>
          <p>{t("relay.lesModificationsDePaieSalaries")}</p>
        </div>
        <span className={`badge ${tone}`}>{label}</span>
      </header>
      <dl className="settings-facts">
        <dt>{t("wizard.step.join")}</dt><dd>{status.roomLabel || "—"} <code>{status.room}</code></dd>
        <dt>{t("relay.cetteInstance")}</dt><dd>{status.label} — {relayRoleLabel[status.role] ?? (status.role || t("app.enAttente"))} · {sitesLabel(status.sites)}</dd>
        <dt>{t("relay.relais")}</dt><dd><code>{status.relayUrl}</code></dd>
        <dt>{t("relay.chaine")}</dt><dd>événement {status.lastSeq} / {status.headSeq} · clé n° {status.epoch || 1}</dd>
        <dt>{t("relay.enAttenteDEnvoi")}</dt><dd>{status.pending} modification(s)</dd>
        {status.skipped > 0 && <><dt>{t("relay.ignores")}</dt><dd>{status.skipped} événement(s) refusé(s) à la vérification</dd></>}
        <dt>{t("relay.derniereSynchronisation")}</dt><dd>{status.lastSyncAt ? new Date(status.lastSyncAt).toLocaleString("fr-MA") : "—"}</dd>
      </dl>
      {status.state === "pending" && (
        <p className="settings-alert" role="status">
          Demande envoyée. Un administrateur du groupe doit être en ligne pour admettre ce poste ; l'admission est automatique dès qu'il se connecte.
        </p>
      )}
      {status.lastError && <p className="form-error" role="alert">{status.lastError}</p>}
      <div className="settings-actions">
        {status.state !== "revoked" && (
          <button type="button" className="button secondary" disabled={busy !== ""} onClick={onToggle}>
            {status.enabled ? t("relay.suspendreLaSynchronisation") : t("relay.reprendreLaSynchronisation")}
          </button>
        )}
        {status.isOwner && <DeployOwnRelayButton email={status.contactEmail} />}
      </div>
    </section>
  );
}

export function RelaySetupSection({ status, busy, run }: {
  status: RelayStatusInfo;
  busy: string;
  run: (name: string, action: () => Promise<string | void>) => Promise<void>;
}) {
  const [relayUrl, setRelayUrl] = useState(status.defaultRelayUrl);
  const [groupLabel, setGroupLabel] = useState("");
  const [instanceLabel, setInstanceLabel] = useState("Siège");
  const [token, setToken] = useState("");
  const [tokenError, setTokenError] = useState("");
  const [joinLabel, setJoinLabel] = useState("");
  return (
    <>
      <section className="panel settings-section" aria-labelledby="relay-create-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-create-title">{t("relay.creerUnGroupeDeSynchronisation")}</h3>
            <p>{t("relay.cePosteDevientLInstance")}</p>
          </div>
        </header>
        <div className="settings-actions">
          <label className="field pm-control">
            <span className="control-label">{t("relay.adresseDuRelais")}</span>
            <span className="control-shell"><input value={relayUrl} onChange={(e) => setRelayUrl(e.target.value)} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">{t("relay.nomDuGroupe")}</span>
            <span className="control-shell"><input value={groupLabel} maxLength={80} placeholder={t("relay.maSociete")} onChange={(e) => setGroupLabel(e.target.value)} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">{t("wizard.instanceName")}</span>
            <span className="control-shell"><input value={instanceLabel} maxLength={80} onChange={(e) => setInstanceLabel(e.target.value)} /></span>
          </label>
        </div>
        <div className="settings-actions">
          <button type="button" className="button primary" disabled={busy !== ""}
            onClick={() => run("create", async () => {
              await RelayCreateGroup({ relayUrl, groupLabel, instanceLabel });
              return "Groupe créé. Les données actuelles sont en cours de publication.";
            })}>
            {busy === "create" ? t("wizard.creating") : t("relay.creerLeGroupe")}
          </button>
          <DeployOwnRelayButton email={status.contactEmail} />
        </div>
      </section>
      <section className="panel settings-section" aria-labelledby="relay-join-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-join-title">{t("wizard.path.join")}</h3>
            <p>{t("relay.collezLeJetonDInvitation")}</p>
          </div>
        </header>
        <label className="field pm-control">
          <span className="control-label">{t("relay.jetonDInvitation")}</span>
          <span className="control-shell"><textarea rows={3} value={token} spellCheck={false} aria-invalid={tokenError ? true : undefined}
            onChange={(e) => { setToken(e.target.value); setTokenError(""); }} /></span>
        </label>
        {tokenError && <p className="form-error" role="alert">{tokenError}</p>}
        <div className="settings-actions">
          <label className="field pm-control">
            <span className="control-label">{t("wizard.instanceName")}</span>
            <span className="control-shell"><input value={joinLabel} maxLength={80} placeholder={t("relay.siteDeTanger")} onChange={(e) => setJoinLabel(e.target.value)} /></span>
          </label>
          <button type="button" className="button primary" disabled={busy !== "" || !token.trim()}
            onClick={() => {
              const issue = validateJoinToken(token);
              if (issue) {
                setTokenError(issue);
                return;
              }
              void run("join", async () => {
              await RelayJoin({ token, instanceLabel: joinLabel });
              setToken("");
              return "Demande envoyée au groupe.";
              });
            }}>
            {busy === "join" ? t("auth.signingIn") : t("relay.rejoindre")}
          </button>
        </div>
      </section>
    </>
  );
}

export function RelayInviteSection({ status }: { status: RelayStatusInfo }) {
  const [role, setRole] = useState("paie");
  const [sites, setSites] = useState(status.sites === "*" ? "" : status.sites);
  const usesCap = status.tokenMaxUses > 0 ? status.tokenMaxUses : 3;
  const [maxUses, setMaxUses] = useState(usesCap);
  const [ttlHours, setTtlHours] = useState(72);
  const [issued, setIssued] = useState<{ token: string; expiresAt: number; maxUses: number } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState<"" | "ok" | "fail">("");
  const [recipient, setRecipient] = useState("");
  const [mailError, setMailError] = useState("");
  return (
    <section className="panel settings-section" aria-labelledby="relay-invite-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-invite-title">{t("relay.ajouterUneInstanceJumelle")}</h3>
          <p>Génère un jeton à usage limité ({usesCap} utilisations au plus pour ce groupe) à saisir sur l'autre poste. Il n'est affiché qu'une seule fois.</p>
        </div>
      </header>
      <div className="settings-actions">
        <label className="field pm-control">
          <span className="control-label">{t("app.role")}</span>
          <span className="control-shell">
            <Select value={role} onChange={(e) => setRole(e.target.value)}>
              {status.role === "owner" && <option value="admin">{relayRoleLabel.admin}</option>}
              <option value="paie">{relayRoleLabel.paie}</option>
              <option value="lecteur">{relayRoleLabel.lecteur}</option>
            </Select>
          </span>
        </label>
        <label className="field pm-control">
          <span className="control-label">Sites (vide = tous)</span>
          <span className="control-shell"><input value={sites} placeholder={t("relay.site02")} onChange={(e) => setSites(e.target.value)} /></span>
        </label>
        <label className="field pm-control compact-control">
          <span className="control-label">{t("relay.utilisations")}</span>
          <span className="control-shell"><input type="number" min={1} max={usesCap} value={maxUses} onChange={(e) => setMaxUses(Math.max(1, Math.min(usesCap, Number(e.target.value) || 1)))} /></span>
        </label>
        <label className="field pm-control compact-control">
          <span className="control-label">{t("relay.validiteHeures")}</span>
          <span className="control-shell"><input type="number" min={1} max={720} value={ttlHours} onChange={(e) => setTtlHours(Math.max(1, Math.min(720, Number(e.target.value) || 72)))} /></span>
        </label>
        <button type="button" className="button primary" disabled={busy}
          onClick={async () => {
            setBusy(true);
            setError("");
            try {
              const result = await RelayIssueJoinToken({ role, sites: parseSites(sites), maxUses, ttlHours });
              setIssued({ token: result.token, expiresAt: result.expiresAt, maxUses: result.maxUses });
              setCopied("");
              setMailError("");
            } catch (reason) {
              setError(errorText(reason));
            } finally {
              setBusy(false);
            }
          }}>
          {busy ? t("hr.generation") : t("relay.genererUnJeton")}
        </button>
      </div>
      {error && <p className="form-error" role="alert">{error}</p>}
      {issued && (
        <div className="settings-confirm" role="status">
          <p>Jeton valable jusqu'au {formatTime(issued.expiresAt)}, {issued.maxUses} utilisation(s). Copiez-le maintenant : il ne sera plus affiché.</p>
          <code className="relay-token">{issued.token}</code>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={async () => setCopied((await copyText(issued.token)) ? "ok" : "fail")}>{t("priv.copier")}</button>
            <button type="button" className="button secondary" onClick={() => setIssued(null)}>{t("common.hide")}</button>
          </div>
          {copied === "ok" && <p role="status">{t("relay.jetonCopieDansLePresse")}</p>}
          {copied === "fail" && <p className="form-error" role="alert">{t("relay.copieImpossibleSelectionnezLeJeton")}</p>}
          <div className="settings-actions">
            <label className="field pm-control">
              <span className="control-label">{t("relay.eMailDuDestinataire")}</span>
              <span className="control-shell"><input type="email" value={recipient} placeholder={t("relay.responsableSiteMa")}
                onChange={(e) => { setRecipient(e.target.value); setMailError(""); }} /></span>
            </label>
            <button type="button" className="button secondary" onClick={() => {
              if (!validEmail(recipient)) {
                setMailError("Saisissez une adresse e-mail valide (ex. nom@domaine.ma).");
                return;
              }
              openExternal(mailtoHref({ to: recipient.trim(), ...joinTokenEmail(status.roomLabel, issued) }));
            }}>{t("relay.envoyerParEMail")}</button>
          </div>
          {mailError && <p className="form-error" role="alert">{mailError}</p>}
        </div>
      )}
    </section>
  );
}

export function joinTokenEmail(group: string, invite: { token: string; expiresAt: number; maxUses: number }) {
  const label = group || "Radex Paie & RH";
  return {
    subject: t("relay.invitationAuGroupeDeSynchronisation", { label }),
    body: [
      "Bonjour,",
      "",
      t("relay.voiciLeJetonDInvitation", { label }),
      "",
      `Jeton : ${invite.token}`,
      "",
      t("relay.ilFonctionnePourUtilisationS", { maxUses: invite.maxUses, expiresAt: formatTime(invite.expiresAt) }),
      "Important : supprimez cet e-mail (et la corbeille) dès que le poste a rejoint le groupe. Quiconque possède ce jeton peut rejoindre le groupe tant qu'il est valide.",
    ].join("\n"),
  };
}

export function RelayMembersSection({ members, canRevoke, busy, onRevoke }: {
  members: RelayMember[];
  canRevoke: boolean;
  busy: string;
  onRevoke: (member: RelayMember) => void;
}) {
  const [confirm, setConfirm] = useState<RelayMember | null>(null);
  return (
    <section className="panel settings-section" aria-labelledby="relay-members-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-members-title">{t("relay.instancesDuGroupe")}</h3>
          <p>{t("relay.postesEtSitesPartageantLes")}</p>
        </div>
      </header>
      <div className="table-scroll">
        <table>
          <thead>
            <tr><th>{t("relay.poste")}</th><th>{t("app.role")}</th><th>{t("relay.sites")}</th><th>{t("app.etat2")}</th><th>{t("relay.vu")}</th><th /></tr>
          </thead>
          <tbody>
            {members.map((member) => (
              <tr key={member.kid}>
                <td>{member.label || "—"}{member.isSelf && " (ce poste)"}<br /><code>{member.kid.slice(0, 12)}</code></td>
                <td>{relayRoleLabel[member.role] ?? member.role}</td>
                <td>{sitesLabel(member.sites)}</td>
                <td><span className={`badge ${member.status === "active" ? "success" : member.status === "pending" ? "warning" : "danger"}`}>{memberStatus[member.status] ?? member.status}</span></td>
                <td>{formatTime(member.lastSeenAt)}</td>
                <td>
                  {canRevoke && !member.isSelf && member.role !== "owner" && member.status !== "revoked" && (
                    <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm(member)}>{t("relay.revoquer")}</button>
                  )}
                </td>
              </tr>
            ))}
            {members.length === 0 && <tr><td colSpan={6} className="muted">{t("relay.aucuneAutreInstance")}</td></tr>}
          </tbody>
        </table>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("relay.confirmerLaRevocation")}>
          <p>Révoquer « {confirm.label || confirm.kid} » ? Ce poste ne recevra plus aucune modification du groupe.</p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(null)}>{t("common.cancel")}</button>
            <button type="button" className="button danger" onClick={() => { onRevoke(confirm); setConfirm(null); }}>{t("relay.revoquer")}</button>
          </div>
        </div>
      )}
    </section>
  );
}

const memberStatus: Record<string, string> = {
  active: "Actif",
  pending: "En attente",
  revoked: "Révoqué",
  unverified: "Non vérifiable",
};
