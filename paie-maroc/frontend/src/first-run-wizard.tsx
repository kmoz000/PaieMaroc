// First-run wizard (setupRequired). Nothing is saved before the last step; the
// server keeps every rule (auth.ValidateCreateInput, CompanySettings.Validate).
// Restore and join need an administrator session (requireAdmin), so those paths
// create the administrator first, then run the existing restore / join bindings.
import { useEffect, useId, useRef, useState } from "react";
import type { ReactNode } from "react";
import {
  ChooseBackupToRestore,
  CreateInitialAdmin,
  GetAuthState,
  GetCompanySettings,
  ListSites,
  LoadDemoData,
  RelayJoin,
  RestoreDatabase,
  SaveCompanySettings,
  SaveSite,
  SaveTelemetrySettings,
} from "../wailsjs/go/main/App";
import { blankCompany, normalizeCompanyIdentifiers, validateCompanySettings } from "./company-settings";
import { maInputMax, maLimits } from "./ma-validation";
import { friendlyError } from "./document-output";
import { AuthBrand, AuthFooter, PasswordField } from "./login-screen";
import type { AuthResult } from "./login-screen";
import { defaultSiteColor, siteColorName } from "./site-colors";
import { SiteColorPicker } from "./site-ui";
import { validateJoinToken } from "./sync-tokens";
import { PrivacyChoices } from "./privacy-settings";
import type { TelemetryChoice } from "./privacy-settings";

export type StartPath = "new" | "restore" | "join";
type StepId = "welcome" | "company" | "site" | "admin" | "join" | "summary" | "restore";

const STEP_LABELS: Record<StepId, string> = {
  welcome: "Bienvenue",
  company: "Société",
  site: "Premier site",
  admin: "Compte administrateur",
  join: "Groupe",
  summary: "Récapitulatif",
  restore: "Restauration",
};

export const STEPS: Record<StartPath, StepId[]> = {
  new: ["welcome", "company", "site", "admin", "summary"],
  restore: ["welcome", "admin", "restore"],
  join: ["welcome", "join", "admin", "summary"],
};

/** Demo company size, as the Paramètres › Données de démonstration default. */
export const DEMO_EMPLOYEES = 60;
const MAIN_SITE = "SITE-01";

type Company = { name: string; ice: string; if: string; rc: string; affiliateCnss: string; rib: string; address: string; city: string };
type Admin = { displayName: string; username: string; password: string; confirmation: string };
type Errors = Record<string, string>;

const usernamePattern = /^[a-z0-9][a-z0-9._-]{2,49}$/;

/** Mirrors auth.ValidateCreateInput / ValidatePassword (hints only: the server decides). */
export function validateAdmin(admin: Admin): Errors {
  const errors: Errors = {};
  const name = admin.displayName.trim();
  if ([...name].length < 2 || [...name].length > 100) errors.displayName = "Le nom affiché doit contenir entre 2 et 100 caractères.";
  if (!usernamePattern.test(admin.username.trim().toLowerCase()))
    errors.username = "3 à 50 caractères : lettres minuscules, chiffres, point, tiret ou soulignement.";
  if ([...admin.password].length < 12) errors.password = "Le mot de passe doit contenir au moins 12 caractères.";
  else if (new TextEncoder().encode(admin.password).length > 128) errors.password = "Le mot de passe ne doit pas dépasser 128 octets.";
  if (!errors.password && admin.confirmation !== admin.password) errors.confirmation = "Les deux mots de passe ne correspondent pas.";
  return errors;
}

/** 0–4 indicative strength; never blocks a password the server accepts. */
export function passwordStrength(password: string): { score: number; label: string } {
  const length = [...password].length;
  if (length === 0) return { score: 0, label: "" };
  if (length < 12) return { score: 1, label: "Trop court" };
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((re) => re.test(password)).length;
  let score = 2;
  if (length >= 16 || classes >= 3) score++;
  if (length >= 16 && classes >= 3) score++;
  return { score, label: ["", "Trop court", "Correct", "Bon", "Excellent"][score] };
}

function validateCompany(company: Company): Errors {
  const errors: Errors = {};
  if (!company.name.trim()) errors.name = "Indiquez la raison sociale.";
  const server = validateCompanySettings({ ...blankCompany, ...company });
  for (const key of ["name", "address", "city", "ice", "if", "rc", "affiliateCnss", "rib"] as const)
    if (server[key] && !errors[key]) errors[key] = server[key] as string;
  return errors;
}

function Field({
  label,
  value,
  onChange,
  error,
  hint,
  optional,
  ...rest
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  error?: string;
  hint?: string;
  optional?: boolean;
  autoComplete?: string;
  inputMode?: "numeric" | "text";
  placeholder?: string;
  maxLength?: number;
}) {
  const id = useId();
  const described = [error ? `${id}-error` : "", hint ? `${id}-hint` : ""].filter(Boolean).join(" ") || undefined;
  return (
    <div className={`rx-field ${error ? "invalid" : ""}`}>
      <label htmlFor={id}>
        {label}
        {optional && <small> (facultatif)</small>}
      </label>
      <input
        id={id}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        aria-invalid={error ? true : undefined}
        aria-describedby={described}
        {...rest}
      />
      {hint && (
        <small id={`${id}-hint`} className="rx-hint">
          {hint}
        </small>
      )}
      {error && (
        <small id={`${id}-error`} className="rx-field-error">
          {error}
        </small>
      )}
    </div>
  );
}

type Outcome = { kind: "partial" | "joined"; messages: string[] };

export function FirstRunWizard({ onSuccess }: { onSuccess: (state: AuthResult) => void }) {
  const [path, setPath] = useState<StartPath>("new"),
    [index, setIndex] = useState(0),
    [company, setCompany] = useState<Company>({ name: "", ice: "", if: "", rc: "", affiliateCnss: "", rib: "", address: "", city: "" }),
    [siteName, setSiteName] = useState("Siège principal"),
    [siteColor, setSiteColor] = useState(() => defaultSiteColor([])),
    [admin, setAdmin] = useState<Admin>({ displayName: "", username: "", password: "", confirmation: "" }),
    [token, setToken] = useState(""),
    [instanceLabel, setInstanceLabel] = useState(""),
    [demo, setDemo] = useState(false),
    // Opt-in diagnostics: both off until the administrator ticks them.
    [privacy, setPrivacy] = useState<TelemetryChoice>({ crashReports: false, usageStats: false }),
    [errors, setErrors] = useState<Errors>({}),
    [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [outcome, setOutcome] = useState<Outcome | null>(null),
    [candidate, setCandidate] = useState<{ path: string; info: { employees: number; periods: number; lastMonth: string } } | null>(null);
  // Kept across retries so the administrator is never created twice.
  const created = useRef<AuthResult | null>(null);
  const done = useRef(new Set<string>());
  const headingRef = useRef<HTMLHeadingElement>(null);
  const steps = STEPS[path];
  const step = steps[index];
  const first = useRef(true);

  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    headingRef.current?.focus();
  }, [index, path]);

  function validate(id: StepId): Errors {
    if (id === "company") return validateCompany(company);
    if (id === "site") return siteName.trim() ? {} : { siteName: "Indiquez le nom du site." };
    if (id === "admin") return validateAdmin(admin);
    if (id === "join") {
      const problem = validateJoinToken(token);
      return problem ? { token: problem } : {};
    }
    return {};
  }

  function next() {
    const found = validate(step);
    setErrors(found);
    if (Object.keys(found).length > 0) return;
    setError("");
    setIndex((i) => Math.min(i + 1, steps.length - 1));
  }

  function previous() {
    setErrors({});
    setError("");
    setIndex((i) => Math.max(i - 1, 0));
  }

  async function ensureAdmin(): Promise<AuthResult> {
    if (created.current) return created.current;
    const state = (await CreateInitialAdmin({
      displayName: admin.displayName.trim(),
      username: admin.username.trim().toLowerCase(),
      password: admin.password,
      role: "admin",
    } as never)) as AuthResult;
    created.current = state;
    return state;
  }

  /** Runs a post-creation step once; returns its error message (or ""). */
  async function once(key: string, label: string, action: () => Promise<unknown>): Promise<string> {
    if (done.current.has(key)) return "";
    try {
      await action();
      done.current.add(key);
      return "";
    } catch (reason) {
      return `${label} : ${friendlyError(reason)}`;
    }
  }

  async function finish() {
    setBusy(true);
    setError("");
    try {
      const state = await ensureAdmin();
      const failures: string[] = [];
      if (path === "new") {
        failures.push(
          await once("company", "Paramètres de la société", async () => {
            const current = await GetCompanySettings();
            await SaveCompanySettings({ ...current, ...trimmed(company) } as never);
          }),
        );
        failures.push(
          await once("site", "Premier site", async () => {
            const sites = (await ListSites()) ?? [];
            const main = sites.find((site) => site.id === MAIN_SITE);
            const base = main ?? { id: MAIN_SITE, address: "", cnssAffiliate: "", rib: "", isLocal: true, syncEndpoint: "", useWireGuard: false, enabled: true };
            // The first site is the company's own establishment: it takes its address, CNSS and RIB.
            await SaveSite({ ...base, ...firstSiteDetails(trimmed(company), base), id: MAIN_SITE, name: siteName.trim(), color: siteColor } as never);
          }),
        );
        failures.push(await savePrivacy());
        if (demo) failures.push(await once("demo", "Données de démonstration", () => LoadDemoData(DEMO_EMPLOYEES)));
        const messages = failures.filter(Boolean);
        if (messages.length) setOutcome({ kind: "partial", messages });
        else onSuccess(state);
        return;
      }
      if (path === "join") {
        const privacyFailure = await savePrivacy();
        const failure = await once("join", "Rejoindre le groupe", () =>
          RelayJoin({ token: token.replace(/\s+/g, ""), instanceLabel: instanceLabel.trim() } as never),
        );
        setOutcome(
          failure || privacyFailure
            ? { kind: "partial", messages: [failure, privacyFailure].filter(Boolean) }
            : {
                kind: "joined",
                messages: [
                  "Demande envoyée au groupe. Un administrateur du groupe doit l’accepter ; les données arriveront ensuite automatiquement.",
                ],
              },
        );
      }
    } catch (reason) {
      // CreateInitialAdmin itself failed: nothing was created, stay on the wizard.
      setError(friendlyError(reason));
    } finally {
      setBusy(false);
    }
  }

  /** Records the answer (even « both off »), so the question is not asked again. */
  function savePrivacy(): Promise<string> {
    return once("privacy", "Choix de confidentialité", () => SaveTelemetrySettings(privacy as never));
  }

  async function chooseBackup() {
    setBusy(true);
    setError("");
    try {
      await ensureAdmin();
      setCandidate((await ChooseBackupToRestore()) as never);
    } catch (reason) {
      const text = friendlyError(reason);
      if (!/annul/i.test(text)) setError(text);
    } finally {
      setBusy(false);
    }
  }

  async function restore() {
    if (!candidate) return;
    setBusy(true);
    setError("");
    try {
      await RestoreDatabase(candidate.path);
      // The restored base has its own users: the session is reset (login screen).
      onSuccess((await GetAuthState()) as AuthResult);
    } catch (reason) {
      setError(friendlyError(reason));
      setBusy(false);
    }
  }

  const enterApp = () => created.current && onSuccess(created.current);

  let body: ReactNode = null;
  if (outcome) {
    body = (
      <>
        <div className={`rx-alert ${outcome.kind === "joined" ? "success" : "warning"}`} role={outcome.kind === "joined" ? "status" : "alert"}>
          {outcome.kind === "partial" && <strong>Votre compte administrateur est créé, mais une étape n’a pas abouti.</strong>}
          {outcome.messages.map((message) => (
            <p key={message}>{message}</p>
          ))}
          {outcome.kind === "partial" && <p>Vous pourrez la refaire depuis les Paramètres.</p>}
        </div>
        <div className="rx-wizard-actions">
          {outcome.kind === "partial" && (
            <button type="button" className="button secondary" disabled={busy} onClick={() => { setOutcome(null); void finish(); }}>
              Réessayer
            </button>
          )}
          <button type="button" className="button primary" onClick={enterApp}>
            Continuer vers l’application
          </button>
        </div>
      </>
    );
  } else if (step === "welcome") {
    body = (
      <fieldset className="rx-choices">
        <legend>Comment souhaitez-vous démarrer ?</legend>
        {(
          [
            ["new", "Nouvelle entreprise", "Saisissez votre société, votre premier site et le compte administrateur."],
            ["restore", "Restaurer une sauvegarde", "Reprenez une base existante (.paiebak ou ancienne .db)."],
            ["join", "Rejoindre un groupe existant", "Ce poste rejoint un groupe synchronisé grâce à un jeton d’invitation."],
          ] as const
        ).map(([value, title, text]) => (
          <label key={value} className={`rx-choice ${path === value ? "selected" : ""}`}>
            <input type="radio" name="start-path" value={value} checked={path === value} onChange={() => setPath(value)} />
            <span>
              <strong>{title}</strong>
              <small>{text}</small>
            </span>
          </label>
        ))}
      </fieldset>
    );
  } else if (step === "company") {
    const set = (key: keyof Company) => (value: string) => setCompany((c) => ({ ...c, [key]: value }));
    body = (
      <>
        <p className="rx-note">Ces coordonnées sont celles de votre premier site ; elles figurent sur les bulletins et déclarations. Seule la raison sociale est obligatoire, le reste peut être complété plus tard dans Paramètres.</p>
        <fieldset className="rx-section">
          <legend>Identité</legend>
          <div className="rx-grid">
            <Field label="Raison sociale" value={company.name} onChange={set("name")} error={errors.name} autoComplete="organization" maxLength={120} />
            <Field label="Adresse" optional value={company.address} onChange={set("address")} error={errors.address} autoComplete="street-address" maxLength={maLimits.address} />
            <Field label="Ville" optional value={company.city} onChange={set("city")} error={errors.city} autoComplete="address-level2" maxLength={maLimits.name} />
          </div>
        </fieldset>
        <fieldset className="rx-section">
          <legend>Identifiants légaux</legend>
          <div className="rx-grid plain">
            <Field label="ICE" optional value={company.ice} onChange={set("ice")} error={errors.ice} inputMode="numeric" hint="15 chiffres" maxLength={maInputMax.ice} />
            <Field label="Identifiant fiscal (IF)" optional value={company.if} onChange={set("if")} error={errors.if} inputMode="numeric" hint="Chiffres uniquement" maxLength={maInputMax.if} />
            <Field label="Registre de commerce (RC)" optional value={company.rc} onChange={set("rc")} error={errors.rc} hint="N° + tribunal" maxLength={maLimits.rc} />
            <Field label="N° d’affiliation CNSS" optional value={company.affiliateCnss} onChange={set("affiliateCnss")} error={errors.affiliateCnss} inputMode="numeric" hint="7 chiffres" maxLength={maInputMax.cnssAffiliate} />
          </div>
        </fieldset>
        <fieldset className="rx-section">
          <legend>Banque</legend>
          <Field label="RIB émetteur" optional value={company.rib} onChange={set("rib")} error={errors.rib} inputMode="numeric" hint="24 chiffres, pour les virements de salaires" maxLength={maInputMax.rib} />
        </fieldset>
      </>
    );
  } else if (step === "site") {
    body = (
      <>
        <Field label="Nom du site" value={siteName} onChange={setSiteName} error={errors.siteName} hint="Vous pourrez ajouter d’autres sites ensuite." />
        <SiteColorPicker value={siteColor} onChange={setSiteColor} legend="Couleur du site" />
        <p className="rx-note">
          Ce site reprend les coordonnées de la société : {[company.address, company.city].map((v) => v.trim()).filter(Boolean).join(", ") || "adresse à compléter"}
          {" · CNSS "}{company.affiliateCnss.trim() || "à compléter"}
          {" · RIB "}{company.rib.trim() ? "renseigné" : "à compléter"}.
        </p>
      </>
    );
  } else if (step === "admin") {
    const set = (key: keyof Admin) => (value: string) => setAdmin((a) => ({ ...a, [key]: value }));
    const strength = passwordStrength(admin.password);
    body = (
      <>
        {path !== "new" && (
          <p className="rx-note">
            {path === "restore"
              ? "La restauration est réservée à un administrateur : ce compte provisoire est créé d’abord, puis remplacé par les comptes contenus dans la sauvegarde."
              : "Rejoindre un groupe est réservé à un administrateur : ce compte est créé sur ce poste, puis la demande est envoyée au groupe."}
          </p>
        )}
        <Field label="Nom complet" value={admin.displayName} onChange={set("displayName")} error={errors.displayName} autoComplete="name" placeholder="Karim Benali" />
        <Field label="Identifiant" value={admin.username} onChange={set("username")} error={errors.username} autoComplete="username" placeholder="admin.paie" />
        <PasswordField label="Mot de passe" value={admin.password} onChange={set("password")} autoComplete="new-password" invalid={Boolean(errors.password)} describedBy="rx-strength">
          <div id="rx-strength" className="rx-strength" data-score={strength.score}>
            <meter min={0} max={4} value={strength.score} aria-label="Robustesse du mot de passe" />
            <small>
              {strength.label ? `Robustesse : ${strength.label}. ` : ""}12 caractères minimum ; une phrase de passe est idéale.
            </small>
          </div>
          {errors.password && <small className="rx-field-error">{errors.password}</small>}
        </PasswordField>
        <PasswordField label="Confirmer le mot de passe" value={admin.confirmation} onChange={set("confirmation")} autoComplete="new-password" invalid={Boolean(errors.confirmation)}>
          {errors.confirmation && <small className="rx-field-error">{errors.confirmation}</small>}
        </PasswordField>
      </>
    );
  } else if (step === "join") {
    body = (
      <>
        <p className="rx-note">Collez le jeton d’invitation reçu de l’administrateur du groupe (Paramètres › Synchronisation sur le poste principal).</p>
        <div className={`rx-field ${errors.token ? "invalid" : ""}`}>
          <label htmlFor="rx-join-token">Jeton d’invitation</label>
          <textarea id="rx-join-token" rows={3} value={token} onChange={(e) => setToken(e.target.value)} spellCheck={false}
            aria-invalid={errors.token ? true : undefined} aria-describedby={errors.token ? "rx-join-error" : undefined} />
          {errors.token && <small id="rx-join-error" className="rx-field-error">{errors.token}</small>}
        </div>
        <Field label="Nom de ce poste" optional value={instanceLabel} onChange={setInstanceLabel} placeholder="Agence Agadir" />
      </>
    );
  } else if (step === "summary") {
    body = (
      <>
        <dl className="rx-summary">
          {path === "new" ? (
            <>
              <dt>Société</dt>
              <dd>{[company.name, company.city].filter(Boolean).join(" · ")}{company.ice && ` — ICE ${company.ice}`}</dd>
              <dt>Premier site</dt>
              <dd>{siteName} ({siteColorName(siteColor)})</dd>
            </>
          ) : (
            <>
              <dt>Groupe</dt>
              <dd>Demande d’adhésion{instanceLabel.trim() && ` pour « ${instanceLabel.trim()} »`}</dd>
            </>
          )}
          <dt>Administrateur</dt>
          <dd>{admin.displayName} ({admin.username.trim().toLowerCase()})</dd>
        </dl>
        {path === "new" && (
          <label className="rx-check">
            <input type="checkbox" checked={demo} onChange={(e) => setDemo(e.target.checked)} />
            <span>
              Charger des données de démonstration
              <small>Société fictive de {DEMO_EMPLOYEES} salariés, 3 sites et 3 mois de paie ; elle remplace la société et le site saisis.</small>
            </span>
          </label>
        )}
        <PrivacyChoices value={privacy} onChange={setPrivacy} />
      </>
    );
  } else if (step === "restore") {
    body = candidate ? (
      <div className="rx-alert warning" role="alertdialog" aria-label="Confirmer la restauration">
        <p>
          <strong>Restaurer cette sauvegarde ?</strong> Elle contient {candidate.info.employees} salarié(s) et {candidate.info.periods} mois
          (dernier : {candidate.info.lastMonth || "—"}). Vous vous connecterez ensuite avec un compte de la sauvegarde.
        </p>
        <div className="rx-wizard-actions">
          <button type="button" className="button secondary" disabled={busy} onClick={() => setCandidate(null)}>Annuler</button>
          <button type="button" className="button primary" disabled={busy} onClick={() => void restore()}>
            {busy ? "Restauration…" : "Restaurer"}
          </button>
        </div>
      </div>
    ) : (
      <>
        <p className="rx-note">
          Choisissez le fichier de sauvegarde (.paiebak ou .db). Le compte administrateur provisoire est créé à ce moment, puis
          remplacé par les comptes de la sauvegarde.
        </p>
        <button type="button" className="button primary" disabled={busy} onClick={() => void chooseBackup()}>
          {busy ? "Ouverture…" : "Choisir la sauvegarde…"}
        </button>
        {created.current && (
          <button type="button" className="rx-link" onClick={enterApp}>
            Continuer sans restaurer
          </button>
        )}
      </>
    );
  }

  const last = index === steps.length - 1;
  return (
    <div className="rx-auth">
      <main className="rx-auth-main wide">
        <AuthBrand subtitle="Première configuration de ce poste" />
        <section className="rx-auth-card rx-wizard" aria-labelledby="rx-step-title">
          <ol className="rx-steps" aria-label="Étapes">
            {steps.map((id, i) => (
              <li key={id} aria-current={i === index ? "step" : undefined} className={i < index ? "done" : ""}>
                <span aria-hidden="true">{i + 1}</span>
                {STEP_LABELS[id]}
              </li>
            ))}
          </ol>
          <h2 id="rx-step-title" ref={headingRef} tabIndex={-1}>
            {step === "welcome" ? "Bienvenue dans Radex Paie & RH" : STEP_LABELS[step]}
          </h2>
          <form
            noValidate
            onSubmit={(event) => {
              event.preventDefault();
              if (outcome || busy || step === "restore") return;
              if (last) void finish();
              else next();
            }}
          >
            {body}
            <div aria-live="assertive" className="rx-live">
              {error && <p className="rx-alert danger" role="alert">{error}</p>}
            </div>
            {!outcome && (
              <div className="rx-wizard-actions">
                {index > 0 && !created.current && (
                  <button type="button" className="button secondary" onClick={previous} disabled={busy}>
                    Précédent
                  </button>
                )}
                {step !== "restore" && (
                  <button type="submit" className="button primary" disabled={busy} aria-busy={busy || undefined}>
                    {last ? (busy ? "Création…" : path === "join" ? "Créer le compte et rejoindre" : "Créer mon espace") : "Suivant"}
                  </button>
                )}
              </div>
            )}
          </form>
        </section>
        <AuthFooter />
      </main>
    </div>
  );
}

function trimmed(company: Company): Company {
  const identifiers = normalizeCompanyIdentifiers({ ...company, patente: "" });
  return {
    name: company.name.trim(),
    ice: identifiers.ice,
    if: identifiers.if,
    rc: identifiers.rc,
    affiliateCnss: identifiers.affiliateCnss,
    rib: identifiers.rib,
    address: company.address.trim(),
    city: company.city.trim(),
  };
}

/** Address, CNSS and RIB of the first site, from the company; values already on the site win. */
export function firstSiteDetails(company: Pick<Company, "address" | "city" | "affiliateCnss" | "rib">, site: { address?: string; cnssAffiliate?: string; rib?: string }) {
  const address = [company.address, company.city].map((v) => v.trim()).filter(Boolean).join(", ");
  return {
    address: site.address?.trim() || address,
    cnssAffiliate: site.cnssAffiliate?.trim() || company.affiliateCnss,
    rib: site.rib?.trim() || company.rib,
  };
}
