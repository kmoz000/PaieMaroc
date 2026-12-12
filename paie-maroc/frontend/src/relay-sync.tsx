import { useCallback, useEffect, useState } from "react";
import {
  RelayCreateGroup,
  RelayIssueJoinToken,
  RelayJoin,
  RelayMembers,
  RelayRevokeMember,
  RelaySetEnabled,
  RelayStatus,
} from "../wailsjs/go/main/App";
import { BrowserOpenURL, ClipboardSetText } from "../wailsjs/runtime/runtime";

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
  defaultRelayUrl: string;
  contactEmail: string;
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
  const subject = encodeURIComponent("Déployer notre propre relais PaieMaroc");
  return `mailto:${email}?subject=${subject}`;
}

const formatTime = (ms: number) => (ms ? new Date(ms).toLocaleString("fr-MA") : "—");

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
      {message && <p className="settings-message" role="status">{message}</p>}
    </div>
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

function RelaySetupSection({ status, busy, run }: {
  status: RelayStatusInfo;
  busy: string;
  run: (name: string, action: () => Promise<string | void>) => Promise<void>;
}) {
  const [relayUrl, setRelayUrl] = useState(status.defaultRelayUrl);
  const [groupLabel, setGroupLabel] = useState("");
  const [instanceLabel, setInstanceLabel] = useState("Siège");
  const [token, setToken] = useState("");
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
          <span className="control-shell"><textarea rows={3} value={token} spellCheck={false} onChange={(e) => setToken(e.target.value)} /></span>
        </label>
        <div className="settings-actions">
          <label className="field pm-control">
            <span className="control-label">Nom de ce poste</span>
            <span className="control-shell"><input value={joinLabel} maxLength={80} placeholder="Site de Tanger" onChange={(e) => setJoinLabel(e.target.value)} /></span>
          </label>
          <button type="button" className="button primary" disabled={busy !== "" || !token.trim()}
            onClick={() => run("join", async () => {
              await RelayJoin({ token, instanceLabel: joinLabel });
              setToken("");
              return "Demande envoyée au groupe.";
            })}>
            {busy === "join" ? "Connexion…" : "Rejoindre"}
          </button>
        </div>
      </section>
    </>
  );
}

function RelayInviteSection({ status }: { status: RelayStatusInfo }) {
  const [role, setRole] = useState("paie");
  const [sites, setSites] = useState(status.sites === "*" ? "" : status.sites);
  const usesCap = status.tokenMaxUses > 0 ? status.tokenMaxUses : 3;
  const [maxUses, setMaxUses] = useState(usesCap);
  const [ttlHours, setTtlHours] = useState(72);
  const [issued, setIssued] = useState<{ token: string; expiresAt: number; maxUses: number } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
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
            <button type="button" className="button secondary" onClick={() => void ClipboardSetText(issued.token)}>Copier</button>
            <button type="button" className="button secondary" onClick={() => setIssued(null)}>Masquer</button>
          </div>
        </div>
      )}
    </section>
  );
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
