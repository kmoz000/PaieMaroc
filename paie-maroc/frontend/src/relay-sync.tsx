import { useCallback, useEffect, useState } from "react";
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
const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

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
      Déployer votre propre relais
    </button>
  );
}

export function RelaySyncPanel({ isAdmin }: { isAdmin: boolean }) {
  const [status, setStatus] = useState<RelayStatusInfo | null>(null);
  const [members, setMembers] = useState<RelayMember[]>([]);
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState("");

  const refresh = useCallback(async (withMembers = false) => {
    if (!isNative() || !isAdmin) return;
    try {
      const next = (await RelayStatus()) as unknown as RelayStatusInfo;
      setStatus(next);
      if (withMembers && next.configured && next.state !== "pending") {
        setMembers((await RelayMembers()) as unknown as RelayMember[]);
      }
    } catch (reason) {
      setMessage(errorText(reason));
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
        <p className="muted">Réservé aux administrateurs.</p>
      </section>
    );
  }
  if (!isNative()) {
    return (
      <section className="panel settings-section">
        <p className="muted">Disponible dans l'application de bureau.</p>
      </section>
    );
  }
  if (!status) return <section className="panel settings-section"><p className="muted">Chargement…</p></section>;

  return (
    <div className="settings-stack">
      {status.configured ? (
        <RelayStatusSection status={status} busy={busy} onToggle={() => run("toggle", async () => {
          await RelaySetEnabled(!status.enabled);
          return status.enabled ? "Synchronisation suspendue sur ce poste." : "Synchronisation reprise.";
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
              ? "Seul le propriétaire admet désormais les nouvelles instances."
              : "Les administrateurs peuvent de nouveau admettre les nouvelles instances.";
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
            return `${member.label || member.kid} a été révoqué ; la clé du groupe a été renouvelée.`;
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
          <h3 id="relay-admission-title">Admission des nouvelles instances</h3>
          <p>
            Par défaut, le propriétaire et les administrateurs admettent les nouveaux postes, ce qui permet d'ajouter un jumeau quand le poste principal est éteint.
            Activée, cette règle est signée par le propriétaire et appliquée par le relais et par chaque instance.
          </p>
        </div>
      </header>
      {status.isOwner ? (
        <label className="pm-check">
          <input type="checkbox" checked={on} disabled={busy !== ""} onChange={(e) => onChange(e.target.checked)} />
          <span>Seul le propriétaire peut admettre de nouvelles instances</span>
        </label>
      ) : (
        <p className="muted" role="status">
          {on
            ? "Seul le propriétaire admet les nouvelles instances : les demandes restent en attente jusqu'à sa prochaine connexion."
            : "Les administrateurs peuvent admettre les nouvelles instances. Seul le propriétaire peut changer cette règle."}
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
            <h3 id="relay-backup-title">Sauvegardes chiffrées sur le relais</h3>
            <p>Service premium non activé pour ce groupe. Une fois activé par l'opérateur du relais, une sauvegarde complète peut être déposée sur le relais, chiffrée avec la clé du groupe (illisible par le relais), puis restaurée sur n'importe quel poste du groupe.</p>
          </div>
          <span className="badge neutral">Non activé</span>
        </header>
        <div className="settings-actions">
          <button type="button" className="button secondary" onClick={() => BrowserOpenURL(`mailto:${status.contactEmail || "karim@radex.ma"}?subject=${encodeURIComponent("Activer les sauvegardes chiffrées Radex Paie & RH")}`)}>
            Demander l'activation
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
          <h3 id="relay-backup-title">Sauvegardes chiffrées sur le relais</h3>
          <p>Sauvegarde complète de la base, chiffrée avec la clé du groupe : le relais ne peut pas la lire. La restauration remplace toutes les données de ce poste après une copie de sécurité locale.</p>
        </div>
        <span className="badge success">Activé</span>
      </header>
      <dl className="settings-facts">
        <dt>Espace utilisé</dt><dd>{formatBytes(used)} / {formatBytes(quota)}</dd>
        <dt>Dernier envoi depuis ce poste</dt><dd>{status.lastBackupAt ? new Date(status.lastBackupAt).toLocaleString("fr-MA") : "—"}</dd>
      </dl>
      {manage ? (
        <>
          <label className="pm-check">
            <input type="checkbox" checked={Boolean(status.dailyBackup)} disabled={busy !== ""} onChange={(e) => onDaily(e.target.checked)} />
            <span>Envoyer automatiquement une sauvegarde chaque jour depuis ce poste (les 7 dernières sont conservées)</span>
          </label>
          <div className="settings-actions">
            <button type="button" className="button primary" disabled={busy !== ""} onClick={onUpload}>
              {busy === "upload" ? "Envoi…" : "Sauvegarder maintenant"}
            </button>
          </div>
        </>
      ) : (
        <p className="muted">L'envoi et la suppression sont réservés au propriétaire et aux administrateurs de tous les sites.</p>
      )}
      {error && <p className="form-error" role="alert">{error}</p>}
      <div className="table-scroll">
        <table>
          <thead>
            <tr><th>Sauvegarde</th><th>Date</th><th>Taille</th><th /></tr>
          </thead>
          <tbody>
            {(list?.backups ?? []).map((backup) => (
              <tr key={backup.name}>
                <td><code>{backup.name}</code>{backup.automatic && " (automatique)"}</td>
                <td>{formatTime(backup.createdAt)}</td>
                <td>{formatBytes(backup.size)}</td>
                <td className="settings-actions">
                  <button type="button" className="button secondary" disabled={busy !== ""} onClick={() => setConfirm({ action: "restore", backup })}>Restaurer</button>
                  {manage && <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm({ action: "delete", backup })}>Supprimer</button>}
                </td>
              </tr>
            ))}
            {list && list.backups.length === 0 && <tr><td colSpan={4} className="muted">Aucune sauvegarde sur le relais.</td></tr>}
            {!list && <tr><td colSpan={4} className="muted">Chargement…</td></tr>}
          </tbody>
        </table>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label={confirm.action === "restore" ? "Confirmer la restauration" : "Confirmer la suppression"}>
          <p>
            {confirm.action === "restore"
              ? `Restaurer « ${confirm.backup.name} » ? Toutes les données de ce poste seront remplacées (une copie de sécurité est écrite d'abord) et vous devrez vous reconnecter.`
              : `Supprimer définitivement « ${confirm.backup.name} » du relais ?`}
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(null)}>Annuler</button>
            <button type="button" className="button danger" onClick={() => {
              if (confirm.action === "restore") onRestore(confirm.backup);
              else onDelete(confirm.backup);
              setConfirm(null);
            }}>
              {confirm.action === "restore" ? "Restaurer" : "Supprimer"}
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
        return `Sauvegarde ${item.name} envoyée (${formatBytes(item.size)}).`;
      })}
      onRestore={(backup) => void act("restore", async () => {
        const result = await RelayBackupRestore(backup.name);
        window.setTimeout(() => window.location.reload(), 2500);
        return `Données restaurées depuis ${backup.name}. Copie de sécurité des données précédentes : ${result.safetyPath}. Reconnexion…`;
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
          <h3 id="relay-reset-title">Quitter / réinitialiser la synchronisation</h3>
          <p>
            {status.state === "revoked"
              ? "Ce poste a été retiré du groupe. Réinitialisez la synchronisation pour pouvoir le rejoindre avec un nouveau jeton (il y sera un nouveau membre)."
              : "Efface l'identité de synchronisation de ce poste (clés, appartenance au groupe) et l'état local de la chaîne. Les données de paie restent sur ce poste."}
          </p>
        </div>
      </header>
      <div className="settings-actions">
        <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm(true)}>
          Quitter / réinitialiser la synchronisation
        </button>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label="Confirmer la réinitialisation">
          <p>
            Réinitialiser la synchronisation sur ce poste ? Les {status.pending} modification(s) pas encore envoyée(s) seront perdues pour le groupe.
            {status.isOwner && " Ce poste est le propriétaire du groupe : sans lui, plus personne ne pourra nommer d'administrateur ni changer les règles du groupe."}
            {status.state !== "revoked" && " L'ancienne identité reste listée dans le groupe tant qu'un administrateur ne l'a pas révoquée."}
          </p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(false)}>Annuler</button>
            <button type="button" className="button danger" onClick={() => { setConfirm(false); onReset(); }}>Réinitialiser</button>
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
          <h3 id="relay-status-title">Synchronisation multi-sites</h3>
          <p>Les modifications de paie, salariés, navette et paramètres sont chiffrées de bout en bout et partagées en temps réel entre les instances du groupe.</p>
        </div>
        <span className={`badge ${tone}`}>{label}</span>
      </header>
      <dl className="settings-facts">
        <dt>Groupe</dt><dd>{status.roomLabel || "—"} <code>{status.room}</code></dd>
        <dt>Cette instance</dt><dd>{status.label} — {relayRoleLabel[status.role] ?? (status.role || "en attente")} · {sitesLabel(status.sites)}</dd>
        <dt>Relais</dt><dd><code>{status.relayUrl}</code></dd>
        <dt>Chaîne</dt><dd>événement {status.lastSeq} / {status.headSeq} · clé n° {status.epoch || 1}</dd>
        <dt>En attente d'envoi</dt><dd>{status.pending} modification(s)</dd>
        {status.skipped > 0 && <><dt>Ignorés</dt><dd>{status.skipped} événement(s) refusé(s) à la vérification</dd></>}
        <dt>Dernière synchronisation</dt><dd>{status.lastSyncAt ? new Date(status.lastSyncAt).toLocaleString("fr-MA") : "—"}</dd>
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
            {status.enabled ? "Suspendre la synchronisation" : "Reprendre la synchronisation"}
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
            <h3 id="relay-create-title">Créer un groupe de synchronisation</h3>
            <p>Ce poste devient l'instance principale : il génère ses clés (post-quantiques hybrides), réserve le groupe sur le relais puis y publie les données actuelles. Le relais ne voit jamais les salaires ni les RIB.</p>
          </div>
        </header>
        <div className="settings-actions">
          <label className="field pm-control">
            <span className="control-label">Adresse du relais</span>
            <span className="control-shell"><input value={relayUrl} onChange={(e) => setRelayUrl(e.target.value)} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">Nom du groupe</span>
            <span className="control-shell"><input value={groupLabel} maxLength={80} placeholder="Ma société" onChange={(e) => setGroupLabel(e.target.value)} /></span>
          </label>
          <label className="field pm-control">
            <span className="control-label">Nom de ce poste</span>
            <span className="control-shell"><input value={instanceLabel} maxLength={80} onChange={(e) => setInstanceLabel(e.target.value)} /></span>
          </label>
        </div>
        <div className="settings-actions">
          <button type="button" className="button primary" disabled={busy !== ""}
            onClick={() => run("create", async () => {
              await RelayCreateGroup({ relayUrl, groupLabel, instanceLabel });
              return "Groupe créé. Les données actuelles sont en cours de publication.";
            })}>
            {busy === "create" ? "Création…" : "Créer le groupe"}
          </button>
          <DeployOwnRelayButton email={status.contactEmail} />
        </div>
      </section>
      <section className="panel settings-section" aria-labelledby="relay-join-title">
        <header className="settings-section-head">
          <div>
            <h3 id="relay-join-title">Rejoindre un groupe existant</h3>
            <p>Collez le jeton d'invitation fourni par un administrateur de l'instance principale. Ce poste recevra ensuite toutes les données du groupe.</p>
          </div>
        </header>
        <label className="field pm-control">
          <span className="control-label">Jeton d'invitation</span>
          <span className="control-shell"><textarea rows={3} value={token} spellCheck={false} aria-invalid={tokenError ? true : undefined}
            onChange={(e) => { setToken(e.target.value); setTokenError(""); }} /></span>
        </label>
        {tokenError && <p className="form-error" role="alert">{tokenError}</p>}
        <div className="settings-actions">
          <label className="field pm-control">
            <span className="control-label">Nom de ce poste</span>
            <span className="control-shell"><input value={joinLabel} maxLength={80} placeholder="Site de Tanger" onChange={(e) => setJoinLabel(e.target.value)} /></span>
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
            {busy === "join" ? "Connexion…" : "Rejoindre"}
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
          <h3 id="relay-invite-title">Ajouter une instance jumelle</h3>
          <p>Génère un jeton à usage limité ({usesCap} utilisations au plus pour ce groupe) à saisir sur l'autre poste. Il n'est affiché qu'une seule fois.</p>
        </div>
      </header>
      <div className="settings-actions">
        <label className="field pm-control">
          <span className="control-label">Rôle</span>
          <span className="control-shell">
            <select value={role} onChange={(e) => setRole(e.target.value)}>
              {status.role === "owner" && <option value="admin">{relayRoleLabel.admin}</option>}
              <option value="paie">{relayRoleLabel.paie}</option>
              <option value="lecteur">{relayRoleLabel.lecteur}</option>
            </select>
          </span>
        </label>
        <label className="field pm-control">
          <span className="control-label">Sites (vide = tous)</span>
          <span className="control-shell"><input value={sites} placeholder="SITE-02" onChange={(e) => setSites(e.target.value)} /></span>
        </label>
        <label className="field pm-control compact-control">
          <span className="control-label">Utilisations</span>
          <span className="control-shell"><input type="number" min={1} max={usesCap} value={maxUses} onChange={(e) => setMaxUses(Math.max(1, Math.min(usesCap, Number(e.target.value) || 1)))} /></span>
        </label>
        <label className="field pm-control compact-control">
          <span className="control-label">Validité (heures)</span>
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
          {busy ? "Génération…" : "Générer un jeton"}
        </button>
      </div>
      {error && <p className="form-error" role="alert">{error}</p>}
      {issued && (
        <div className="settings-confirm" role="status">
          <p>Jeton valable jusqu'au {formatTime(issued.expiresAt)}, {issued.maxUses} utilisation(s). Copiez-le maintenant : il ne sera plus affiché.</p>
          <code className="relay-token">{issued.token}</code>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={async () => setCopied((await copyText(issued.token)) ? "ok" : "fail")}>Copier</button>
            <button type="button" className="button secondary" onClick={() => setIssued(null)}>Masquer</button>
          </div>
          {copied === "ok" && <p role="status">Jeton copié dans le presse-papiers.</p>}
          {copied === "fail" && <p className="form-error" role="alert">Copie impossible : sélectionnez le jeton et copiez-le manuellement.</p>}
          <div className="settings-actions">
            <label className="field pm-control">
              <span className="control-label">E-mail du destinataire</span>
              <span className="control-shell"><input type="email" value={recipient} placeholder="responsable@site.ma"
                onChange={(e) => { setRecipient(e.target.value); setMailError(""); }} /></span>
            </label>
            <button type="button" className="button secondary" onClick={() => {
              if (!validEmail(recipient)) {
                setMailError("Saisissez une adresse e-mail valide (ex. nom@domaine.ma).");
                return;
              }
              openExternal(mailtoHref({ to: recipient.trim(), ...joinTokenEmail(status.roomLabel, issued) }));
            }}>Envoyer par e-mail</button>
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
    subject: `Invitation au groupe de synchronisation « ${label} »`,
    body: [
      "Bonjour,",
      "",
      `Voici le jeton d'invitation pour rejoindre le groupe de synchronisation « ${label} » dans Radex Paie & RH (Paramètres › Synchronisation › Rejoindre un groupe existant).`,
      "",
      `Jeton : ${invite.token}`,
      "",
      `Il fonctionne pour ${invite.maxUses} utilisation(s) au plus et expire le ${formatTime(invite.expiresAt)}.`,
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
          <h3 id="relay-members-title">Instances du groupe</h3>
          <p>Postes et sites partageant les données. Révoquer un poste renouvelle la clé du groupe : il ne pourra plus rien lire de nouveau.</p>
        </div>
      </header>
      <div className="table-scroll">
        <table>
          <thead>
            <tr><th>Poste</th><th>Rôle</th><th>Sites</th><th>État</th><th>Vu</th><th /></tr>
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
                    <button type="button" className="button danger" disabled={busy !== ""} onClick={() => setConfirm(member)}>Révoquer</button>
                  )}
                </td>
              </tr>
            ))}
            {members.length === 0 && <tr><td colSpan={6} className="muted">Aucune autre instance.</td></tr>}
          </tbody>
        </table>
      </div>
      {confirm && (
        <div className="settings-confirm" role="alertdialog" aria-label="Confirmer la révocation">
          <p>Révoquer « {confirm.label || confirm.kid} » ? Ce poste ne recevra plus aucune modification du groupe.</p>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={() => setConfirm(null)}>Annuler</button>
            <button type="button" className="button danger" onClick={() => { onRevoke(confirm); setConfirm(null); }}>Révoquer</button>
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
