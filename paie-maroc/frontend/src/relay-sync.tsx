import { useCallback, useEffect, useRef, useState } from "react";
import {
  RelayBackupDelete,
  RelayBackupList,
  RelayBackupRestore,
  RelayBackupUpload,
  RelayCreateGroup,
  RelayIssueJoinToken,
  RelayJoin,
  RelayJoinPreview,
  RelayKeyBackupDelete,
  RelayKeyBackupRestore,
  RelayKeyBackupUpload,
  RelayMembers,
  RelayRegrantMember,
  RelayReset,
  RelayRevokeMember,
  RelaySetDailyBackup,
  RelaySetEnabled,
  RelaySetOwnerOnlyAdmit,
  RelaySafetyNumber,
  RelaySetRotation,
  RelaySetTestMode,
  RelaySetVerified,
  RelayStatus,
  ListSites,
} from "../wailsjs/go/main/App";
import { BrowserOpenURL } from "../wailsjs/runtime/runtime";
import { copyText, mailtoHref, openExternal, validateJoinToken, validEmail } from "./sync-tokens";
import { t, type MessageKey } from "./i18n";
import { rawErrorText, translateError } from "./i18n/errors";
import { SortableTh, useSort, useSortedRows } from "./sortable-table";
import { Select } from "./ds-select";
import { BusyButton } from "./form-controls";
import {
  RelayJoinChoice,
  RelayJoinProgress,
  emptyJoinChoice,
  type RelayJoinChoiceValue,
  type RelayJoinInfo,
  type RelayJoinPreviewInfo,
} from "./relay-join-choice";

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
  /** Protocol v2 (absent or 1: v1 group). */
  protocol?: number;
  kind?: string;
  limits?: RelayLimits | null;
  usage?: RelayUsage | null;
  backfilling?: boolean;
  lastKeyBackupAt?: string;
  /** Protocol v3 (V3.2–V3.3). */
  keyAlerts?: RelayKeyAlert[] | null;
  rotateEveryDays?: number;
  epochSince?: number;
  testMode?: boolean;
  testModeExpiresAt?: number;
  testCoordinators?: string[] | null;
  /** Join with local data in progress or finished (app_relay_join.go). */
  join?: RelayJoinInfo | null;
  defaultRelayUrl: string;
  contactEmail: string;
};

export type RelayLimits = { maxClonesPerSite: number; maxBranchSites: number; maxUsersPerInstallation: number };
/** clones: active members per site set ("*" = main site, owner included). */
export type RelayUsage = { clones?: Record<string, number> | null; branchSites: number };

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
  kind?: string;
  joinedAt: number;
  lastSeenAt: number;
  isSelf: boolean;
  /** Safety number compared and marked on this computer. */
  verified?: boolean;
  /** Its label reappears under a new key (« Nouvel appareil »). */
  newDevice?: boolean;
};

export type RelayKeyAlert = { kind: "new_device" | "verification_lost" | string; kid: string; label: string; oldKid?: string };
export type RelaySafety = { kid: string; label: string; number: string; verified: boolean };

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const MAIN_SITE = "SITE-01";

/** Relay error codes (suffix « (code) » of the backend message) → friendly text. */
const relayErrorKeys: Record<string, MessageKey> = {
  limit_clones: "relay.v2.err.limitClones",
  limit_branches: "relay.v2.err.limitBranches",
  wrap_exists: "relay.v2.err.wrapExists",
  forbidden_backups: "relay.v2.err.forbiddenBackups",
  owner_only_branch: "relay.v2.err.ownerOnlyBranch",
};

/** Error text for a relay action: known relay codes get a friendly message. */
export function relayErrorText(reason: unknown): string {
  if (!reason) return t("common.operationFailed");
  const text = rawErrorText(reason);
  const code = Object.keys(relayErrorKeys).find((name) => text.includes(`(${name})`));
  return code ? t(relayErrorKeys[code]) : translateError(reason);
}
const errorText = relayErrorText;

const kindKeys: Record<string, MessageKey> = {
  main: "relay.v2.kindShort.main",
  clone: "relay.v2.kindShort.clone",
  branch: "relay.v2.kindShort.branch",
};
/** Short label of an installation kind (main / clone / branch). */
export const kindLabel = (kind?: string) => (kind && kindKeys[kind] ? t(kindKeys[kind]) : kind || "—");

/** Relay site-set key: sorted, de-duplicated ids, "*" for all sites. */
export const siteSetKey = (sites: string[]) => (sites.length === 0 || sites.includes("*") ? "*" : [...new Set(sites)].sort().join(","));

/** Ids a branch may carry: never SITE-01, never "*". */
const branchIds = (sites: string[]) => [...new Set(sites)].filter((id) => id !== MAIN_SITE && id !== "*");

/** Passphrase robustness hint (the backend only enforces ≥ 12 characters). */
export function passphraseStrength(passphrase: string): { score: number; key: MessageKey } {
  if (passphrase.length < 12) return { score: 0, key: "relay.v2.kb.strength.weak" };
  const classes = [/[a-z]/, /[A-Z]/, /[0-9]/, /[^A-Za-z0-9]/].filter((re) => re.test(passphrase)).length;
  if (passphrase.length >= 20 || (passphrase.length >= 16 && classes >= 3)) return { score: 3, key: "relay.v2.kb.strength.strong" };
  if (passphrase.length >= 16 || classes >= 3) return { score: 2, key: "relay.v2.kb.strength.good" };
  return { score: 1, key: "relay.v2.kb.strength.fair" };
}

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
/** Table cells: date and time without seconds. */
const formatShortTime = (ms: number) => (ms ? new Date(ms).toLocaleString("fr-MA", { dateStyle: "short", timeStyle: "short" }) : "—");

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

  // Site ids for branch invitations and upgrades (owner of a v2 group only; read once).
  const [siteIds, setSiteIds] = useState<string[]>([]);
  const ownerV2 = Boolean(status?.isOwner && status.protocol === 2);
  useEffect(() => {
    if (!ownerV2 || !isNative()) return;
    let live = true;
    ListSites()
      .then((sites) => live && setSiteIds((sites ?? []).map((site) => site.id)))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, [ownerV2]);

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
      {status.configured && <RelayKeyAlerts alerts={status.keyAlerts ?? []} />}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && (status.role === "owner" || status.role === "admin") && (
        <RelayInviteSection status={status} siteIds={siteIds} />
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
      {status.configured && status.state !== "pending" && status.state !== "revoked" && status.isOwner && (
        <RelayRotationSection
          status={status}
          busy={busy}
          onChange={(days) => run("rotation", async () => {
            await RelaySetRotation(days);
            return days ? t("relay.v3.rotationOn", { days }) : t("relay.v3.rotationOff");
          })}
        />
      )}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && (
        <RelayTestModeSection
          status={status}
          members={members}
          busy={busy}
          onChange={(on, coordinators) => run("testmode", async () => {
            await RelaySetTestMode(on, coordinators);
            return on ? t("relay.v3.testOnDone") : t("relay.v3.testOffDone");
          })}
        />
      )}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && <RelayBackupSection status={status} onStatus={() => void refresh(false)} />}
      {status.configured && status.state !== "pending" && status.state !== "revoked" && ownerV2 && (
        <RelayKeyBackupSection status={status} onChanged={() => void refresh(false)} />
      )}
      {status.configured && status.state !== "pending" && (
        <RelayMembersSection
          members={members}
          canRevoke={status.role === "owner" || status.role === "admin"}
          busy={busy}
          canRegrant={ownerV2}
          siteIds={siteIds}
          onSafetyNumber={async (kid) => (await RelaySafetyNumber(kid)) as unknown as RelaySafety}
          onSetVerified={async (kid, verified) => {
            await RelaySetVerified(kid, verified);
            await refresh(true);
          }}
          onRegrant={(member, sites) => run("regrant", async () => {
            const updated = await RelayRegrantMember({ kid: member.kid, sites });
            return t("relay.v2.upgradeDone", { name: updated.label || member.label || member.kid, sites: sitesLabel(updated.sites) });
          })}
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
  const { sort, onSort } = useSort();
  const sortedBackups = useSortedRows(list?.backups ?? [], sort, {
    name: (b) => b.name,
    date: (b) => b.createdAt,
  });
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
            <BusyButton busy={busy === "upload"} busyText={t("priv.envoi")} type="button" className="button primary" disabled={busy !== ""} onClick={onUpload}>
              {t("sys.sauvegarderMaintenant")}
            </BusyButton>
          </div>
        </>
      ) : (
        <p className="muted">{t("relay.lEnvoiEtLaSuppression")}</p>
      )}
      {error && <p className="form-error" role="alert">{error}</p>}
      <div className="table-scroll">
        <table>
          <thead>
            <tr><SortableTh sortKey="name" sort={sort} onSort={onSort}>{t("relay.sauvegarde")}</SortableTh><SortableTh sortKey="date" sort={sort} onSort={onSort}>{t("app.date")}</SortableTh><th className="col-actions"><span className="visually-hidden">{t("app.actions")}</span></th></tr>
          </thead>
          <tbody>
            {sortedBackups.map((backup) => (
              <tr key={backup.name}>
                <td><span><code>{backup.name}</code><small>{formatBytes(backup.size)}{backup.automatic && " · automatique"}</small></span></td>
                <td className="nowrap">{formatShortTime(backup.createdAt)}</td>
                <td className="col-actions">
                  <div className="row-actions">
                    <button type="button" className="button secondary" disabled={busy !== ""} onClick={() => setConfirm({ action: "restore", backup })}>{t("wizard.restore")}</button>
                    {manage && <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm({ action: "delete", backup })}>{t("common.delete")}</button>}
                  </div>
                </td>
              </tr>
            ))}
            {list && list.backups.length === 0 && <tr><td colSpan={3} className="muted">{t("relay.aucuneSauvegardeSurLeRelais")}</td></tr>}
            {!list && <tr><td colSpan={3} className="muted">{t("common.loading")}</td></tr>}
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

/** Owner key backup (V2.6): passphrase-sealed identity stored on the relay. */
export function RelayKeyBackupSection({ status, onChanged }: { status: RelayStatusInfo; onChanged: () => void }) {
  const [passphrase, setPassphrase] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [errors, setErrors] = useState<{ passphrase?: string; confirmation?: string }>({});
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [copied, setCopied] = useState<"" | "ok" | "fail">("");
  const [confirmDelete, setConfirmDelete] = useState(false);
  // The backend answers with the new status; shown until the panel refreshes.
  const [last, setLast] = useState<string | null>(null);
  const lastAt = last ?? status.lastKeyBackupAt ?? "";
  const strength = passphraseStrength(passphrase);

  const act = async (name: string, action: () => Promise<string>) => {
    setBusy(name);
    setError("");
    setMessage("");
    try {
      setMessage(await action());
      onChanged();
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy("");
    }
  };

  const upload = () => {
    const found: typeof errors = {};
    if (passphrase.length < 12) found.passphrase = t("relay.v2.kb.tooShort");
    else if (confirmation !== passphrase) found.confirmation = t("relay.v2.kb.mismatch");
    setErrors(found);
    if (found.passphrase || found.confirmation) return;
    void act("upload", async () => {
      const next = await RelayKeyBackupUpload(passphrase);
      setLast(next.lastKeyBackupAt || new Date().toISOString());
      setPassphrase("");
      setConfirmation("");
      return t("relay.v2.kb.uploaded");
    });
  };

  return (
    <section className="panel settings-section" aria-labelledby="relay-keybackup-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-keybackup-title">{t("relay.v2.kb.title")}</h3>
          <p>{t("relay.v2.kb.intro")}</p>
        </div>
        <span className={`badge ${lastAt ? "success" : "neutral"}`}>{lastAt ? t("relay.active") : t("relay.v2.kb.none")}</span>
      </header>
      <dl className="settings-facts">
        <dt>{t("relay.v2.kb.recoveryId")}</dt>
        <dd>
          <code>{status.room}</code>{" "}
          <button type="button" className="button secondary" onClick={async () => setCopied((await copyText(status.room)) ? "ok" : "fail")}>
            {t("priv.copier")}
          </button>
        </dd>
        <dt>{t("relay.v2.kb.last")}</dt>
        <dd>{lastAt ? new Date(lastAt).toLocaleString("fr-MA") : t("relay.v2.kb.never")}</dd>
      </dl>
      {copied === "ok" && <p role="status">{t("relay.v2.kb.copied")}</p>}
      {copied === "fail" && <p className="form-error" role="alert">{t("relay.v2.kb.copyFailed")}</p>}
      <p className="rx-alert warning" role="note">{t("relay.v2.kb.warning")}</p>
      <div className="settings-grid">
        <label className="field pm-control">
          <span className="control-label">{t("relay.v2.kb.passphrase")}</span>
          <span className="control-shell">
            <input type="password" autoComplete="new-password" value={passphrase} aria-invalid={errors.passphrase ? true : undefined}
              aria-describedby="relay-kb-strength" onChange={(e) => { setPassphrase(e.target.value); setErrors({}); }} />
          </span>
        </label>
        <label className="field pm-control">
          <span className="control-label">{t("relay.v2.kb.confirmation")}</span>
          <span className="control-shell">
            <input type="password" autoComplete="new-password" value={confirmation} aria-invalid={errors.confirmation ? true : undefined}
              onChange={(e) => { setConfirmation(e.target.value); setErrors({}); }} />
          </span>
        </label>
      </div>
      <p id="relay-kb-strength" className="muted" data-score={strength.score}>
        {passphrase ? t("relay.v2.kb.strength", { label: t(strength.key) }) : t("relay.v2.kb.rule")}
      </p>
      {errors.passphrase && <p className="form-error" role="alert">{errors.passphrase}</p>}
      {errors.confirmation && <p className="form-error" role="alert">{errors.confirmation}</p>}
      <div className="settings-actions">
        <BusyButton busy={busy === "upload"} busyText={t("relay.v2.kb.uploading")} type="button" className="button primary" disabled={busy !== ""} onClick={upload}>
          {lastAt ? t("relay.v2.kb.replace") : t("relay.v2.kb.upload")}
        </BusyButton>
        {lastAt && (
          <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirmDelete(true)}>
            {t("relay.v2.kb.delete")}
          </button>
        )}
      </div>
      {confirmDelete && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("relay.v2.kb.deleteAria")}>
          <p>{t("relay.v2.kb.deleteConfirm")}</p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirmDelete(false)}>{t("common.cancel")}</button>
            <button type="button" className="button danger" onClick={() => {
              setConfirmDelete(false);
              void act("delete", async () => {
                await RelayKeyBackupDelete();
                setLast("");
                return t("relay.v2.kb.deleted");
              });
            }}>{t("common.delete")}</button>
          </div>
        </div>
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
      {error && <p className="form-error" role="alert">{error}</p>}
    </section>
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
        <dt>{t("relay.v2.protocol")}</dt><dd>{t("relay.v2.protocolValue", { n: status.protocol || 1 })}</dd>
        {status.protocol === 2 && status.kind && <><dt>{t("relay.v2.thisKind")}</dt><dd><span className="badge neutral">{kindLabel(status.kind)}</span></dd></>}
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
      {status.backfilling && <p className="rx-alert unavailable" role="status">{t("relay.v2.backfilling")}</p>}
      {status.join && <RelayJoinProgress join={status.join} lastSeq={status.lastSeq} headSeq={status.headSeq} />}
      {status.lastError && <p className="form-error" role="alert">{relayErrorText(status.lastError)}</p>}
      <div className="settings-actions">
        {/* Sync off: edits are queued and sent when it is turned back on. The
            slot is always there (hidden while on), so pausing moves nothing. */}
        {status.state !== "revoked" && (
          <span className="relay-paused-pending" role="status" aria-hidden={status.enabled || undefined} data-on={status.enabled ? "" : undefined}>
            {t("relay.pausedPending", { count: status.pending })}
          </span>
        )}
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
  // Joining with local data: the preview, the user's choice and its error (inline).
  const [joinPreview, setJoinPreview] = useState<RelayJoinPreviewInfo | null>(null);
  const [joinChoice, setJoinChoice] = useState<RelayJoinChoiceValue>(emptyJoinChoice);
  const [joinError, setJoinError] = useState("");
  const resetJoin = () => {
    setJoinPreview(null);
    setJoinChoice(emptyJoinChoice);
    setJoinError("");
  };
  const sendJoin = (choice: RelayJoinChoiceValue) =>
    run("join", async () => {
      try {
        await RelayJoin({ token, instanceLabel: joinLabel, ...choice });
      } catch (reason) {
        setJoinError(errorText(reason));
        return;
      }
      setToken("");
      resetJoin();
      return "Demande envoyée au groupe.";
    });
  const [recovery, setRecovery] = useState({ relayUrl: status.defaultRelayUrl, room: "", passphrase: "" });
  const [recoveryError, setRecoveryError] = useState("");
  return (
    <>
      <section className="panel settings-section" aria-labelledby="relay-create-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-create-title">{t("relay.creerUnGroupeDeSynchronisation")}</h3>
            <p>{t("relay.cePosteDevientLInstance")}</p>
          </div>
        </header>
        <div className="settings-grid">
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
          <BusyButton busy={busy === "create"} busyText={t("wizard.creating")} type="button" className="button primary" disabled={busy !== ""}
            onClick={() => run("create", async () => {
              await RelayCreateGroup({ relayUrl, groupLabel, instanceLabel });
              return "Groupe créé. Les données actuelles sont en cours de publication.";
            })}>
            {t("relay.creerLeGroupe")}
          </BusyButton>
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
            onChange={(e) => { setToken(e.target.value); setTokenError(""); resetJoin(); }} /></span>
        </label>
        {tokenError && <p className="form-error" role="alert">{tokenError}</p>}
        <div className="settings-actions settings-inline">
          <label className="field pm-control">
            <span className="control-label">{t("wizard.instanceName")}</span>
            <span className="control-shell"><input value={joinLabel} maxLength={80} placeholder={t("relay.siteDeTanger")} onChange={(e) => setJoinLabel(e.target.value)} /></span>
          </label>
          <BusyButton busy={busy === "join" && !joinPreview} busyText={t("auth.signingIn")} type="button" className="button primary"
            disabled={busy !== "" || !token.trim() || joinPreview !== null}
            onClick={() => {
              const issue = validateJoinToken(token);
              if (issue) {
                setTokenError(issue);
                return;
              }
              setJoinError("");
              void run("join", async () => {
                let preview: RelayJoinPreviewInfo;
                try {
                  preview = (await RelayJoinPreview(token)) as unknown as RelayJoinPreviewInfo;
                } catch (reason) {
                  setJoinError(errorText(reason));
                  return;
                }
                if (preview.needsChoice) {
                  setJoinPreview(preview); // the user chooses below
                  return;
                }
                try {
                  await RelayJoin({ token, instanceLabel: joinLabel, ...emptyJoinChoice });
                } catch (reason) {
                  setJoinError(errorText(reason));
                  return;
                }
                setToken("");
                return "Demande envoyée au groupe.";
              });
            }}>
            {t("relay.rejoindre")}
          </BusyButton>
        </div>
        {joinPreview && (
          <>
            <RelayJoinChoice preview={joinPreview} value={joinChoice} onChange={setJoinChoice} disabled={busy !== ""} />
            <div className="settings-actions">
              <button type="button" className="button secondary" disabled={busy !== ""} onClick={resetJoin}>{t("common.cancel")}</button>
              <BusyButton busy={busy === "join"} busyText={t("auth.signingIn")} type="button" className="button primary"
                disabled={busy !== "" || joinChoice.mode === ""} onClick={() => void sendJoin(joinChoice)}>
                {t("relay.join.confirm")}
              </BusyButton>
            </div>
          </>
        )}
        {joinError && <p className="form-error" role="alert">{joinError}</p>}
      </section>
      <section className="panel settings-section" aria-labelledby="relay-recover-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-recover-title">{t("wizard.path.recover")}</h3>
            <p>{t("wizard.path.recoverText")}</p>
          </div>
        </header>
        <div className="settings-grid">
          <label className="field pm-control">
            <span className="control-label">{t("wizard.recoverRelay")}</span>
            <span className="control-shell"><input value={recovery.relayUrl} onChange={(e) => setRecovery({ ...recovery, relayUrl: e.target.value })} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">{t("wizard.recoverRoom")}</span>
            <span className="control-shell"><input value={recovery.room} maxLength={32} spellCheck={false}
              onChange={(e) => { setRecovery({ ...recovery, room: e.target.value }); setRecoveryError(""); }} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">{t("wizard.recoverPassphrase")}</span>
            <span className="control-shell"><input type="password" autoComplete="off" value={recovery.passphrase}
              onChange={(e) => { setRecovery({ ...recovery, passphrase: e.target.value }); setRecoveryError(""); }} /></span>
          </label>
        </div>
        <p className="rx-alert warning" role="note">{t("wizard.recoverWarning")}</p>
        {recoveryError && <p className="form-error" role="alert">{recoveryError}</p>}
        <div className="settings-actions">
          <BusyButton busy={busy === "recover"} busyText={t("wizard.restoring")} type="button" className="button primary" disabled={busy !== ""}
            onClick={() => {
              const room = recovery.room.trim().toLowerCase();
              const issue = !/^[0-9a-f]{32}$/.test(room)
                ? t("wizard.err.recoverRoom")
                : recovery.passphrase.length < 12 ? t("wizard.err.recoverPassphrase") : "";
              setRecoveryError(issue);
              if (issue) return;
              void run("recover", async () => {
                await RelayKeyBackupRestore({ relayUrl: recovery.relayUrl.trim(), room, passphrase: recovery.passphrase });
                setRecovery((r) => ({ ...r, passphrase: "" }));
                return t("wizard.recoverDone");
              });
            }}>
            {t("wizard.restore")}
          </BusyButton>
        </div>
      </section>
    </>
  );
}

export function RelayInviteSection({ status, siteIds = [] }: { status: RelayStatusInfo; siteIds?: string[] }) {
  const v2 = status.protocol === 2;
  const canBranch = v2 && status.isOwner;
  const [kind, setKind] = useState<"clone" | "branch">("clone");
  const branch = canBranch && kind === "branch";
  const [picked, setPicked] = useState<string[]>([]);
  const [otherSites, setOtherSites] = useState("");
  const [role, setRole] = useState("paie");
  const [sites, setSites] = useState(status.sites === "*" ? "" : status.sites);
  const usesCap = status.tokenMaxUses > 0 ? status.tokenMaxUses : 3;
  const [maxUses, setMaxUses] = useState(usesCap);
  const [ttlHours, setTtlHours] = useState(72);
  const [issued, setIssued] = useState<{ token: string; expiresAt: number; maxUses: number; kind?: string } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [copied, setCopied] = useState<"" | "ok" | "fail">("");
  const [recipient, setRecipient] = useState("");
  const [mailError, setMailError] = useState("");
  const branchChoices = siteIds.filter((id) => id !== MAIN_SITE);
  const branchSites = branchIds([...picked, ...parseSites(otherSites)]);
  // Limits (V2.2), counted by the relay per site set, owner included.
  const limits = v2 ? status.limits : null;
  const cloneKey = siteSetKey(parseSites(sites));
  const cloneUsed = status.usage?.clones?.[cloneKey] ?? 0;
  const branchUsed = status.usage?.branchSites ?? 0;
  const cloneFull = Boolean(limits && limits.maxClonesPerSite > 0 && cloneUsed >= limits.maxClonesPerSite);
  const branchFull = Boolean(limits && limits.maxBranchSites > 0 && branchUsed >= limits.maxBranchSites);
  const full = branch ? branchFull : cloneFull;
  const blocked = full || (branch && branchSites.length === 0);
  return (
    <section className="panel settings-section" aria-labelledby="relay-invite-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-invite-title">{t("relay.ajouterUneInstanceJumelle")}</h3>
          <p>Génère un jeton à usage limité ({usesCap} utilisations au plus pour ce groupe) à saisir sur l'autre poste. Il n'est affiché qu'une seule fois.</p>
        </div>
      </header>
      {v2 && (
        <>
          <div className="folder-tabs" role="tablist" aria-label={t("relay.v2.kindLabel")}>
            <button type="button" role="tab" aria-selected={!branch} className={!branch ? "active" : ""} onClick={() => setKind("clone")}>
              {t("relay.v2.kind.clone")}
            </button>
            {canBranch && (
              <button type="button" role="tab" aria-selected={branch} className={branch ? "active" : ""} onClick={() => setKind("branch")}>
                {t("relay.v2.kind.branch")}
              </button>
            )}
          </div>
          <p className="muted">{branch ? t("relay.v2.kind.branchHelp") : t("relay.v2.kind.cloneHelp")}</p>
          {limits && (
            <ul className="muted" aria-label={t("relay.v2.limitsAria")}>
              <li>
                {cloneKey === "*"
                  ? t("relay.v2.usageClones", { used: status.usage?.clones?.["*"] ?? 0, max: limits.maxClonesPerSite })
                  : t("relay.v2.usageClonesOf", { sites: sitesLabel(cloneKey), used: cloneUsed, max: limits.maxClonesPerSite })}
              </li>
              {status.isOwner && <li>{t("relay.v2.usageBranches", { used: branchUsed, max: limits.maxBranchSites })}</li>}
              <li>{t("relay.v2.usersPerInstallation", { max: limits.maxUsersPerInstallation })}</li>
            </ul>
          )}
          {full && (
            <p className="rx-alert warning" role="status">
              {branch
                ? t("relay.v2.limitBranchesReached", { max: limits?.maxBranchSites ?? 0 })
                : t("relay.v2.limitClonesReached", { max: limits?.maxClonesPerSite ?? 0 })}
            </p>
          )}
        </>
      )}
      {branch && (
        <fieldset className="settings-actions">
          <legend className="control-label">{t("relay.v2.branchSites")}</legend>
          {branchChoices.map((id) => (
            <label key={id} className="pm-check">
              <input type="checkbox" checked={picked.includes(id)}
                onChange={(e) => setPicked((list) => (e.target.checked ? [...list, id] : list.filter((x) => x !== id)))} />
              <span>{id}</span>
            </label>
          ))}
          <label className="field pm-control">
            <span className="control-label">{t("relay.v2.branchSitesOther")}</span>
            <span className="control-shell"><input value={otherSites} placeholder={t("relay.site02")} onChange={(e) => setOtherSites(e.target.value)} /></span>
          </label>
          <p className="muted">{t("relay.v2.branchSitesHint")}</p>
        </fieldset>
      )}
      <div className="settings-actions settings-inline">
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
        {!branch && (
          <label className="field pm-control">
            <span className="control-label">Sites (vide = tous)</span>
            <span className="control-shell"><input value={sites} placeholder={t("relay.site02")} onChange={(e) => setSites(e.target.value)} /></span>
          </label>
        )}
        <label className="field pm-control compact-control">
          <span className="control-label">{t("relay.utilisations")}</span>
          <span className="control-shell"><input type="number" min={1} max={usesCap} value={maxUses} onChange={(e) => setMaxUses(Math.max(1, Math.min(usesCap, Number(e.target.value) || 1)))} /></span>
        </label>
        <label className="field pm-control compact-control">
          <span className="control-label">{t("relay.validiteHeures")}</span>
          <span className="control-shell"><input type="number" min={1} max={720} value={ttlHours} onChange={(e) => setTtlHours(Math.max(1, Math.min(720, Number(e.target.value) || 72)))} /></span>
        </label>
        <BusyButton busy={busy} busyText={t("hr.generation")} type="button" className="button primary" disabled={busy || blocked}
          onClick={async () => {
            setBusy(true);
            setError("");
            try {
              const result = await RelayIssueJoinToken({
                kind: v2 ? (branch ? "branch" : "clone") : "",
                role,
                sites: branch ? branchSites : parseSites(sites),
                maxUses,
                ttlHours,
              });
              setIssued({ token: result.token, expiresAt: result.expiresAt, maxUses: result.maxUses, kind: result.kind });
              setCopied("");
              setMailError("");
            } catch (reason) {
              setError(errorText(reason));
            } finally {
              setBusy(false);
            }
          }}>
          {t("relay.genererUnJeton")}
        </BusyButton>
      </div>
      {error && <p className="form-error" role="alert">{error}</p>}
      {issued && (
        <div className="settings-confirm" role="status">
          <p>Jeton valable jusqu'au {formatTime(issued.expiresAt)}, {issued.maxUses} utilisation(s). Copiez-le maintenant : il ne sera plus affiché.</p>
          {issued.kind && <p>{t("relay.v2.issuedKind", { kind: kindLabel(issued.kind) })}</p>}
          <code className="relay-token">{issued.token}</code>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={async () => setCopied((await copyText(issued.token)) ? "ok" : "fail")}>{t("priv.copier")}</button>
            <button type="button" className="button secondary" onClick={() => setIssued(null)}>{t("common.hide")}</button>
          </div>
          {copied === "ok" && <p role="status">{t("relay.jetonCopieDansLePresse")}</p>}
          {copied === "fail" && <p className="form-error" role="alert">{t("relay.copieImpossibleSelectionnezLeJeton")}</p>}
          <div className="settings-actions settings-inline">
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

export function RelayMembersSection({ members, canRevoke, busy, onRevoke, canRegrant = false, siteIds = [], onRegrant, onSafetyNumber, onSetVerified }: {
  members: RelayMember[];
  canRevoke: boolean;
  busy: string;
  onRevoke: (member: RelayMember) => void;
  /** Owner of a v2 group: may add site ids to a branch (« Mettre à niveau »). */
  canRegrant?: boolean;
  siteIds?: string[];
  /** Called with the complete new site list (current + added). */
  onRegrant?: (member: RelayMember, sites: string[]) => void;
  /** Safety number of a member (V3.2), read from the last verified roster. */
  onSafetyNumber?: (kid: string) => Promise<RelaySafety>;
  onSetVerified?: (kid: string, verified: boolean) => Promise<void>;
}) {
  const [confirm, setConfirm] = useState<RelayMember | null>(null);
  const [safety, setSafety] = useState<RelaySafety | null>(null);
  const [safetyError, setSafetyError] = useState("");
  const [safetyBusy, setSafetyBusy] = useState(false);
  const openSafety = async (member: RelayMember) => {
    if (!onSafetyNumber) return;
    setSafetyError("");
    try {
      setSafety(await onSafetyNumber(member.kid));
    } catch (reason) {
      setSafety(null);
      setSafetyError(errorText(reason));
    }
  };
  const markVerified = async (verified: boolean) => {
    if (!safety || !onSetVerified) return;
    setSafetyBusy(true);
    setSafetyError("");
    try {
      await onSetVerified(safety.kid, verified);
      setSafety({ ...safety, verified });
    } catch (reason) {
      setSafetyError(errorText(reason));
    } finally {
      setSafetyBusy(false);
    }
  };
  const [upgrade, setUpgrade] = useState<{ member: RelayMember; picked: string[]; other: string; confirming: boolean } | null>(null);
  const showKind = members.some((member) => member.kind);
  const { sort, onSort } = useSort();
  const sortedMembers = useSortedRows(members, sort, {
    poste: (m) => m.label,
    kind: (m) => m.kind,
    role: (m) => m.role,
    status: (m) => m.status,
  });
  const current = upgrade ? parseSites(upgrade.member.sites) : [];
  const added = upgrade ? branchIds([...upgrade.picked, ...parseSites(upgrade.other)]).filter((id) => !current.includes(id)) : [];
  const fullList = siteSetKey([...current, ...added]).split(",");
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
            <tr><SortableTh sortKey="poste" sort={sort} onSort={onSort}>{t("relay.poste")}</SortableTh>{showKind && <SortableTh sortKey="kind" sort={sort} onSort={onSort}>{t("relay.v2.colKind")}</SortableTh>}<SortableTh sortKey="role" sort={sort} onSort={onSort}>{t("app.role")}</SortableTh><SortableTh sortKey="status" sort={sort} onSort={onSort}>{t("app.etat2")}</SortableTh><th className="col-actions"><span className="visually-hidden">{t("app.actions")}</span></th></tr>
          </thead>
          <tbody>
            {sortedMembers.map((member) => (
              <tr key={member.kid}>
                <td>
                  {member.label || "—"}{member.isSelf && " (ce poste)"}
                  {member.verified && <> <span className="badge success">{t("relay.v3.verifiedBadge")}</span></>}
                  {member.newDevice && <> <span className="badge warning">{t("relay.v3.newDeviceBadge")}</span></>}
                  <br /><code>{member.kid.slice(0, 12)}</code>
                </td>
                {showKind && <td>{member.kind ? <span className="badge neutral">{kindLabel(member.kind)}</span> : "—"}</td>}
                <td><span>{relayRoleLabel[member.role] ?? member.role}<small>{sitesLabel(member.sites)}</small></span></td>
                <td><span><span className={`badge ${member.status === "active" ? "success" : member.status === "pending" ? "warning" : "danger"}`}>{memberStatus[member.status] ?? member.status}</span><small>{t("relay.vu")} {formatShortTime(member.lastSeenAt)}</small></span></td>
                <td className="col-actions">
                  <div className="row-actions">
                  {onSafetyNumber && !member.isSelf && member.status === "active" && (
                    <button type="button" className="button secondary" disabled={busy !== ""} title={t("relay.v3.safetyNumber")} onClick={() => void openSafety(member)}>
                      {t("relay.v3.verify")}
                    </button>
                  )}
                  {canRegrant && onRegrant && member.kind === "branch" && member.status === "active" && (
                    <button type="button" className="button secondary" disabled={busy !== ""}
                      onClick={() => setUpgrade({ member, picked: [], other: "", confirming: false })}>{t("relay.v2.upgrade")}</button>
                  )}
                  {canRevoke && !member.isSelf && member.role !== "owner" && member.status !== "revoked" && (
                    <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm(member)}>{t("relay.revoquer")}</button>
                  )}
                  </div>
                </td>
              </tr>
            ))}
            {members.length === 0 && <tr><td colSpan={showKind ? 5 : 4} className="muted">{t("relay.aucuneAutreInstance")}</td></tr>}
          </tbody>
        </table>
      </div>
      {safetyError && !safety && <p className="form-error" role="alert">{safetyError}</p>}
      {safety && (
        <div className="settings-confirm" role="dialog" aria-label={t("relay.v3.safetyTitle", { name: safety.label || safety.kid })}>
          <p><strong>{t("relay.v3.safetyTitle", { name: safety.label || safety.kid })}</strong></p>
          <p className="relay-safety-number" data-testid="safety-number"><code>{safety.number}</code></p>
          <p className="muted">{t("relay.v3.safetyHelp")}</p>
          {safety.verified && <p role="status"><span className="badge success">{t("relay.v3.verifiedBadge")}</span></p>}
          {safetyError && <p className="form-error" role="alert">{safetyError}</p>}
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setSafety(null)}>{t("common.close")}</button>
            {onSetVerified && (safety.verified ? (
              <button type="button" className="button secondary" disabled={safetyBusy} onClick={() => void markVerified(false)}>
                {t("relay.v3.unmarkVerified")}
              </button>
            ) : (
              <button type="button" className="button primary" disabled={safetyBusy} onClick={() => void markVerified(true)}>
                {t("relay.v3.markVerified")}
              </button>
            ))}
          </div>
        </div>
      )}
      {upgrade && !upgrade.confirming && (
        <div className="settings-confirm" role="dialog" aria-label={t("relay.v2.upgradeAria")}>
          <p><strong>{t("relay.v2.upgradeTitle", { name: upgrade.member.label || upgrade.member.kid })}</strong></p>
          <p className="muted">{t("relay.v2.upgradeHelp")}</p>
          <div className="settings-actions">
            {siteIds.filter((id) => id !== MAIN_SITE && !current.includes(id)).map((id) => (
              <label key={id} className="pm-check">
                <input type="checkbox" checked={upgrade.picked.includes(id)}
                  onChange={(e) => setUpgrade({ ...upgrade, picked: e.target.checked ? [...upgrade.picked, id] : upgrade.picked.filter((x) => x !== id) })} />
                <span>{id}</span>
              </label>
            ))}
            <label className="field pm-control">
              <span className="control-label">{t("relay.v2.branchSitesOther")}</span>
              <span className="control-shell"><input value={upgrade.other} placeholder={t("relay.site02")} onChange={(e) => setUpgrade({ ...upgrade, other: e.target.value })} /></span>
            </label>
          </div>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setUpgrade(null)}>{t("common.cancel")}</button>
            <button type="button" className="button primary" disabled={added.length === 0} onClick={() => setUpgrade({ ...upgrade, confirming: true })}>
              {t("relay.v2.upgrade")}
            </button>
          </div>
          {added.length === 0 && <p className="muted">{t("relay.v2.upgradeNone")}</p>}
        </div>
      )}
      {upgrade && upgrade.confirming && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("relay.v2.upgradeConfirmAria")}>
          <p>{t("relay.v2.upgradeConfirm", { sites: added.join(", "), name: upgrade.member.label || upgrade.member.kid, all: fullList.join(", ") })}</p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setUpgrade({ ...upgrade, confirming: false })}>{t("common.cancel")}</button>
            <button type="button" className="button primary" onClick={() => { onRegrant?.(upgrade.member, fullList); setUpgrade(null); }}>
              {t("relay.v2.upgradeConfirmButton")}
            </button>
          </div>
        </div>
      )}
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

/** Key alerts (V3.2): new device under a known label, verified mark lost. */
export function RelayKeyAlerts({ alerts }: { alerts: RelayKeyAlert[] }) {
  if (alerts.length === 0) return null;
  return (
    <section className="panel settings-section" aria-labelledby="relay-key-alerts-title">
      <header className="settings-section-head">
        <div><h3 id="relay-key-alerts-title">{t("relay.v3.alertsTitle")}</h3></div>
      </header>
      <ul className="relay-key-alerts">
        {alerts.map((alert) => (
          <li key={`${alert.kind}-${alert.kid}`} role="alert" className="form-error">
            {alert.kind === "new_device"
              ? t("relay.v3.alertNewDevice", { label: alert.label || alert.kid })
              : t("relay.v3.alertLost", { label: alert.label || alert.kid })}
          </li>
        ))}
      </ul>
    </section>
  );
}

export const ROTATION_CHOICES = [0, 30, 60, 90, 180, 365];

/** Owner setting: scheduled key rotation (V3.2). */
export function RelayRotationSection({ status, busy, onChange }: {
  status: RelayStatusInfo;
  busy: string;
  onChange: (days: number) => void;
}) {
  const days = status.rotateEveryDays ?? 0;
  const choices = ROTATION_CHOICES.includes(days) ? ROTATION_CHOICES : [...ROTATION_CHOICES, days].sort((a, b) => a - b);
  return (
    <section className="panel settings-section" aria-labelledby="relay-rotation-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-rotation-title">{t("relay.v3.rotationTitle")}</h3>
          <p>{t("relay.v3.rotationHelp")}</p>
        </div>
      </header>
      <label className="field pm-control">
        <span className="control-label">{t("relay.v3.rotationLabel")}</span>
        <Select value={String(days)} disabled={busy !== ""} onChange={(e) => onChange(Number(e.target.value))}>
          {choices.map((choice) => (
            <option key={choice} value={String(choice)}>
              {choice === 0 ? t("relay.v3.rotationNever") : t("relay.v3.rotationEvery", { days: choice })}
            </option>
          ))}
        </Select>
      </label>
      {status.epochSince ? <p className="muted">{t("relay.v3.rotationSince", { epoch: status.epoch, date: formatTime(status.epochSince) })}</p> : null}
    </section>
  );
}

/** Minutes left before an expiry (ms), at least 0. */
export function minutesLeft(expiresAt: number, now: number): number {
  return Math.max(0, Math.ceil((expiresAt - now) / 60000));
}

/** « Mode test e2e » (V3.3): local, 60 minutes, coordinators chosen here. */
export function RelayTestModeSection({ status, members, busy, onChange }: {
  status: RelayStatusInfo;
  members: RelayMember[];
  busy: string;
  onChange: (on: boolean, coordinators: string[]) => void;
}) {
  const candidates = members.filter((member) => !member.isSelf && member.status === "active");
  const owner = candidates.find((member) => member.role === "owner");
  const [coordinator, setCoordinator] = useState("");
  const chosen = coordinator || owner?.kid || candidates[0]?.kid || "";
  // Remaining time from the expiry, on the local clock (no status polling).
  const [now, setNow] = useState(() => Date.now());
  const on = Boolean(status.testMode && status.testModeExpiresAt && status.testModeExpiresAt > now);
  useEffect(() => {
    if (!status.testMode) return;
    const timer = window.setInterval(() => setNow(Date.now()), 30000);
    return () => window.clearInterval(timer);
  }, [status.testMode]);
  const labelOf = (kid: string) => members.find((member) => member.kid === kid)?.label || kid.slice(0, 12);
  return (
    <section className="panel settings-section" aria-labelledby="relay-testmode-title">
      <header className="settings-section-head">
        <div>
          <h3 id="relay-testmode-title">{t("relay.v3.testTitle")}</h3>
          <p>{t("relay.v3.testHelp")}</p>
        </div>
        {on && <span className="badge warning" role="status">{t("relay.v3.testRemaining", { minutes: minutesLeft(status.testModeExpiresAt ?? 0, now) })}</span>}
      </header>
      {on ? (
        <>
          <p>{t("relay.v3.testCoordinators", { names: (status.testCoordinators ?? []).map(labelOf).join(", ") })}</p>
          <div className="settings-actions">
            <button type="button" className="button danger" disabled={busy !== ""} onClick={() => onChange(false, [])}>
              {t("relay.v3.testOff")}
            </button>
          </div>
        </>
      ) : candidates.length === 0 ? (
        <p className="muted">{t("relay.v3.testNoCoordinator")}</p>
      ) : (
        <>
          <label className="field pm-control">
            <span className="control-label">{t("relay.v3.testCoordinator")}</span>
            <Select value={chosen} disabled={busy !== ""} onChange={(e) => setCoordinator(e.target.value)}>
              {candidates.map((member) => (
                <option key={member.kid} value={member.kid}>
                  {member.label || member.kid.slice(0, 12)}{member.role === "owner" ? ` — ${relayRoleLabel.owner}` : ""}
                </option>
              ))}
            </Select>
          </label>
          <div className="settings-actions">
            <button type="button" className="button primary" disabled={busy !== "" || !chosen} onClick={() => onChange(true, [chosen])}>
              {t("relay.v3.testOn")}
            </button>
          </div>
        </>
      )}
    </section>
  );
}
