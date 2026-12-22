// Cross-site user administration (app_user_admin.go) and the forced change of
// a temporary password.
//
// The main administrator (sync group owner) manages the accounts of the other
// sites; orders travel as signed, encrypted relay changes and are applied when
// the site syncs (also after being offline). A temporary password is shown
// here once: only its hash is sent.
import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import { ChangeOwnPassword, RelayUserCommand, RelayUserDirectory } from "../wailsjs/go/main/App";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import { Select } from "./ds-select";
import { BusyButton } from "./form-controls";
import { useFormValidation } from "./form-validation";
import { confirmDialog } from "./ui-dialogs";

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

export type DirectoryUser = {
  username: string;
  displayName: string;
  role: string;
  enabled: boolean;
  paused: boolean;
  allowedModules: string[];
  siteIds: string[];
  managedByMain: boolean;
  mustChangePassword: boolean;
  lastLoginAt: string;
};

export type RemoteUserSite = {
  kid: string;
  label: string;
  role: string;
  sites: string;
  status: string;
  published: boolean;
  publishedAt: string;
  users: DirectoryUser[];
};

export type AuditEntry = {
  commandId: string;
  origin: "issued" | "applied";
  targetLabel: string;
  authorLabel: string;
  op: string;
  username: string;
  status: string;
  detail: string;
  createdAt: string;
};

export type RemoteUsersView = { isMain: boolean; reason?: string; sites: RemoteUserSite[]; audit: AuditEntry[] };

type Op = "create" | "update" | "reset" | "delete" | "release";

export type RemoteUserInput = {
  targetKid: string;
  op: Op;
  username: string;
  displayName: string;
  role: string;
  enabled: boolean;
  paused: boolean;
  allowedModules: string[];
  siteIds: string[];
};

const errorText = (reason: unknown) => (reason ? translateError(reason) : t("common.operationFailed"));

export function auditStatusLabel(entry: Pick<AuditEntry, "status" | "origin">): string {
  if (entry.status === "sent") return "En attente de synchronisation du site";
  if (entry.status === "applied") return entry.origin === "issued" ? "Appliqué sur le site" : "Appliqué ici";
  if (entry.status === "refused") return "Refusé";
  return entry.status;
}

const opLabels: Record<string, string> = {
  upsert: "création / modification",
  reset: "nouveau mot de passe temporaire",
  delete: "suppression",
  release: "rendu à l’administrateur local",
};

const siteRoleKeys: Record<string, Parameters<typeof t>[0]> = {
  owner: "ru.siteRole.owner",
  admin: "ru.siteRole.admin",
  paie: "ru.siteRole.paie",
  lecteur: "ru.siteRole.lecteur",
};

/** Relay role of a site, translated (unknown roles: generic « membre »). */
export function siteRoleLabel(role: string): string {
  return t(siteRoleKeys[role] ?? "ru.siteRole.member");
}

/** Comma list → array ("" or "*" = all). */
export function parseList(value: string): string[] {
  const items = value.split(/[,\s]+/).map((item) => item.trim()).filter(Boolean);
  return items.length ? items : ["*"];
}

/** Panel shown in « Accès & utilisateurs » on the main instance only. */
export function RemoteUsersPanel({ notify }: { notify: (message: string) => void }) {
  const [view, setView] = useState<RemoteUsersView | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [secret, setSecret] = useState<{ username: string; site: string; password: string } | null>(null),
    [editing, setEditing] = useState<{ site: RemoteUserSite; input: RemoteUserInput; modules: string; siteIds: string } | null>(null);
  const editorForm = useFormValidation();
  const load = useCallback(async () => {
    if (!isNative()) return;
    try {
      setView((await RelayUserDirectory()) as RemoteUsersView);
      setError("");
    } catch (reason) {
      setError(errorText(reason));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);
  // Only other sites are listed (Go drops this installation and its clones):
  // with none, the block is not shown at all.
  if (!isNative() || !view?.isMain || view.sites.length === 0) return null;

  async function send(site: RemoteUserSite, input: RemoteUserInput, confirmText?: string) {
    // In-app dialog: window.confirm is not reliable in the desktop webview.
    if (confirmText && !(await confirmDialog({ message: confirmText, danger: input.op === "delete" }))) return;
    setBusy(true);
    try {
      const result = (await RelayUserCommand(input)) as { commandId: string; temporaryPassword?: string };
      if (result.temporaryPassword) setSecret({ username: input.username, site: site.label, password: result.temporaryPassword });
      notify(t("ru.commandeEnvoyeeAAppliqueeA", { siteLabel: site.label }));
      setEditing(null);
      await load();
    } catch (reason) {
      notify(errorText(reason));
    } finally {
      setBusy(false);
    }
  }
  function base(site: RemoteUserSite, user?: DirectoryUser): RemoteUserInput {
    return {
      targetKid: site.kid,
      op: user ? "update" : "create",
      username: user?.username ?? "",
      displayName: user?.displayName ?? "",
      role: user?.role ?? "manager",
      enabled: user?.enabled ?? true,
      paused: user?.paused ?? false,
      allowedModules: user?.allowedModules ?? ["*"],
      siteIds: user?.siteIds ?? ["*"],
    };
  }
  function openEditor(site: RemoteUserSite, user?: DirectoryUser) {
    const input = base(site, user);
    setEditing({ site, input, modules: input.allowedModules.join(", "), siteIds: input.siteIds.join(", ") });
  }
  function submitEditor(event: FormEvent) {
    event.preventDefault();
    if (!editing || !editorForm.validate()) return;
    void send(editing.site, { ...editing.input, allowedModules: parseList(editing.modules), siteIds: parseList(editing.siteIds) });
  }

  return (
    <section className="panel remote-users" aria-labelledby="remote-users-title">
      <div className="panel-head">
        <div>
          <h2 id="remote-users-title">{t("ru.comptesDesAutresSites")}</h2>
          <p>
            {t("ru.lead")}
          </p>
        </div>
        <button type="button" className="button secondary small" onClick={() => void load()} disabled={busy}>
          {t("ru.actualiser")}
        </button>
      </div>
      {error && <p className="form-error" role="alert">{error}</p>}
      {secret && (
        <div className="banner brand" role="alert">
          <div>
            <strong>Mot de passe temporaire de {secret.username} ({secret.site})</strong>
            <small>
              Communiquez-le hors de l’application ; il ne sera plus affiché. Il sera demandé de le changer à la première connexion.
            </small>
            <code className="remote-secret">{secret.password}</code>
          </div>
          <button type="button" className="button secondary small" onClick={() => setSecret(null)}>
            {t("ru.jaiNote")}
          </button>
        </div>
      )}
      {view.sites.map((site) => (
        <article key={site.kid} className="remote-site">
          <header>
            <strong>{site.label}</strong>
            <small>
              {!site.sites || site.sites === "*" ? t("app.tousLesSites") : site.sites} · {siteRoleLabel(site.role)}
              {site.published ? t("ru.comptesPubliesLe", { replace: site.publishedAt.slice(0, 16).replace("T", " ") }) : t("ru.comptesPasEncorePublies")}
            </small>
            <button type="button" className="button secondary small" disabled={busy || !site.published} onClick={() => openEditor(site)}>
              {t("ru.nouveauCompte")}
            </button>
          </header>
          {!site.published && (
            <p className="muted">{t("ru.ceSitePublieraSesComptes")}</p>
          )}
          <ul>
            {site.users.map((user) => (
              <li key={user.username} className="user-row">
                <span>
                  <strong>{user.displayName}</strong>
                  <small>
                    @{user.username} · {user.role === "admin" ? t("role.admin") : t("ru.gestionnaire")}
                    {user.managedByMain ? t("ru.gereParVous") : ""}
                    {user.mustChangePassword ? t("ru.motDePasseTemporaire2") : ""}
                  </small>
                </span>
                <div className="pm-row-actions">
                  <em className={`badge ${user.enabled && !user.paused ? "success" : "neutral"}`}>
                    {!user.enabled ? t("app.desactive2") : user.paused ? t("app.enPause") : t("app.actif")}
                  </em>
                  <button type="button" className="button secondary small" disabled={busy} onClick={() => openEditor(site, user)}>
                    {t("common.edit")}
                  </button>
                  <button
                    type="button"
                    className="button secondary small"
                    disabled={busy}
                    onClick={() => void send(site, { ...base(site, user), op: "reset" }, t("ru.donnerUnNouveauMotDe", { username: user.username, siteLabel: site.label }))}
                  >
                    {t("auth.password")}
                  </button>
                  <button
                    type="button"
                    className="button secondary small remote-toggle"
                    disabled={busy}
                    onClick={() => void send(site, { ...base(site, user), enabled: !user.enabled })}
                  >
                    {user.enabled ? t("app.desactiver") : t("app.reactiver")}
                  </button>
                  {user.managedByMain && (
                    <button
                      type="button"
                      className="button secondary small"
                      disabled={busy}
                      onClick={() => void send(site, { ...base(site, user), op: "release" }, t("ru.rendreALadministrateurDe", { username: user.username, siteLabel: site.label }))}
                    >
                      {t("ru.rendreAuSite")}
                    </button>
                  )}
                  <button
                    type="button"
                    className="button danger small"
                    disabled={busy}
                    onClick={() => void send(site, { ...base(site, user), op: "delete" }, t("ru.supprimerLeCompteDe", { username: user.username, siteLabel: site.label }))}
                  >
                    {t("common.delete")}
                  </button>
                </div>
              </li>
            ))}
          </ul>
        </article>
      ))}
      {editing && (
        <form ref={editorForm.ref} className="remote-user-form" noValidate onSubmit={submitEditor} aria-label={t("ru.compteSur", { siteLabel: editing.site.label })}>
          <h3>
            {editing.input.op === "create" ? t("ru.nouveauCompte") : `Modifier ${editing.input.username}`} · {editing.site.label}
          </h3>
          <label>
            {t("auth.username")}
            <input
              value={editing.input.username}
              readOnly={editing.input.op !== "create"}
              onChange={(e) => setEditing({ ...editing, input: { ...editing.input, username: e.target.value } })}
              required
              name="username"
              aria-invalid={Boolean(editorForm.errors.username)}
            />
            {editorForm.errors.username && <small className="field-error">{editorForm.errors.username}</small>}
          </label>
          <label>
            {t("ru.nomAffiche")}
            <input name="displayName" value={editing.input.displayName} onChange={(e) => setEditing({ ...editing, input: { ...editing.input, displayName: e.target.value } })} required aria-invalid={Boolean(editorForm.errors.displayName)} />
            {editorForm.errors.displayName && <small className="field-error">{editorForm.errors.displayName}</small>}
          </label>
          <label>
            {t("app.role")}
            <Select value={editing.input.role} onChange={(e) => setEditing({ ...editing, input: { ...editing.input, role: e.target.value } })}>
              <option value="manager">{t("role.payroll")}</option>
              <option value="admin">{t("role.admin")}</option>
            </Select>
          </label>
          <label>
            Modules (séparés par des virgules, * = tous)
            <input value={editing.modules} onChange={(e) => setEditing({ ...editing, modules: e.target.value })} />
          </label>
          <label>
            Sites (ex. SITE-02, * = tous)
            <input value={editing.siteIds} onChange={(e) => setEditing({ ...editing, siteIds: e.target.value })} />
          </label>
          <label className="checkbox">
            <input type="checkbox" checked={editing.input.enabled} onChange={(e) => setEditing({ ...editing, input: { ...editing.input, enabled: e.target.checked } })} /> Actif
          </label>
          <label className="checkbox">
            <input type="checkbox" checked={editing.input.paused} onChange={(e) => setEditing({ ...editing, input: { ...editing.input, paused: e.target.checked } })} /> En pause
          </label>
          {editing.input.op === "create" && <p className="muted">{t("ru.unMotDePasseTemporaire")}</p>}
          <div className="dialog-actions">
            <button type="button" className="button secondary" onClick={() => setEditing(null)}>
              {t("common.cancel")}
            </button>
            <button className="button primary" disabled={busy}>
              {t("ru.envoyerAuSite")}
            </button>
          </div>
        </form>
      )}
      {view.audit.length > 0 && (
        <details className="remote-audit">
          <summary>Journal des commandes ({view.audit.length})</summary>
          <ul>
            {view.audit.map((entry) => (
              <li key={`${entry.origin}-${entry.commandId}`}>
                {entry.createdAt.slice(0, 16)} · {entry.origin === "issued" ? `→ ${entry.targetLabel}` : `← ${entry.authorLabel}`} ·{" "}
                {opLabels[entry.op] ?? entry.op} @{entry.username} · <strong>{auditStatusLabel(entry)}</strong>
                {entry.detail ? ` (${entry.detail})` : ""}
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  );
}

/** Full-screen step after a login with a temporary password. */
export function ChangePasswordScreen<T>({
  displayName,
  onChanged,
  onLogout,
}: {
  displayName: string;
  onChanged: (state: T) => void;
  onLogout: () => void;
}) {
  const [current, setCurrent] = useState(""),
    [next, setNext] = useState(""),
    [again, setAgain] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false);
  const form = useFormValidation();
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!form.validate()) return;
    if (next !== again) {
      setError(t("ru.lesDeuxNouveauxMotsDe"));
      return;
    }
    if (next.length < 12) {
      setError(t("wizard.err.passwordShort"));
      return;
    }
    setBusy(true);
    setError("");
    try {
      onChanged((await ChangeOwnPassword(current, next)) as T);
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="rx-auth">
    <main className="rx-auth-main">
      <form ref={form.ref} className="rx-auth-card" noValidate onSubmit={submit} aria-label={t("ru.choisirUnNouveauMotDe")}>
        <span className="eyebrow">{t("ru.motDePasseTemporaire")}</span>
        <h1>Bonjour {displayName}</h1>
        <p>{t("ru.votreAdministrateurVousADonne")}</p>
        <label className="field">
          <span className="control-label">{t("app.motDePasseTemporaire")}</span>
          <input name="current" type="password" value={current} onChange={(e) => setCurrent(e.target.value)} autoComplete="current-password" required aria-invalid={Boolean(form.errors.current)} />
          {form.errors.current && <small className="field-error">{form.errors.current}</small>}
        </label>
        <label className="field">
          <span className="control-label">{t("ru.nouveauMotDePasse12")}</span>
          <input name="next" type="password" value={next} onChange={(e) => setNext(e.target.value)} autoComplete="new-password" required aria-invalid={Boolean(form.errors.next)} />
          {form.errors.next && <small className="field-error">{form.errors.next}</small>}
        </label>
        <label className="field">
          <span className="control-label">{t("ru.confirmerLeNouveauMotDe")}</span>
          <input name="again" type="password" value={again} onChange={(e) => setAgain(e.target.value)} autoComplete="new-password" required aria-invalid={Boolean(form.errors.again)} />
          {form.errors.again && <small className="field-error">{form.errors.again}</small>}
        </label>
        {error && <p className="form-error" role="alert">{error}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={onLogout}>
            {t("shell.logout")}
          </button>
          <BusyButton busy={busy} busyText={t("common.saving")} className="button primary" disabled={busy}>
            {t("ru.enregistrerEtContinuer")}
          </BusyButton>
        </div>
      </form>
    </main>
    </div>
  );
}
