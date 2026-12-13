// Login screen (Radex branding). The server stays authoritative: this screen
// only maps its French errors (store.Authenticate, usererr) to clearer advice.
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent, KeyboardEvent, ReactNode } from "react";
import { GetUpdateStatus, Login } from "../wailsjs/go/main/App";
import { friendlyError } from "./document-output";
import radexLogo from "./assets/radex-logo.svg";

export type AuthResult = { setupRequired: boolean; authenticated: boolean; user?: unknown };

/** localStorage key of the last username (never the password). */
export const LAST_USERNAME_KEY = "radex.lastUsername";

export type LoginErrorKind = "credentials" | "paused" | "unavailable" | "other";

/** Classifies a Login error from its server message (auth.ErrInvalidCredentials,
 * « compte mis en pause », usererr.Unavailable / « base locale n'est pas prête »). */
export function classifyLoginError(error: unknown): { kind: LoginErrorKind; message: string } {
  const text = friendlyError(error);
  if (/identifiant ou mot de passe incorrect/i.test(text))
    return {
      kind: "credentials",
      message: "Identifiant ou mot de passe incorrect. Vérifiez la saisie (majuscules comprises) puis réessayez.",
    };
  if (/mis en pause/i.test(text))
    return {
      kind: "paused",
      message: "Ce compte est mis en pause par l’administrateur. Demandez-lui de le réactiver dans Accès & utilisateurs.",
    };
  if (/indisponible|pas prête|connection refused|ECONNREFUSED/i.test(text))
    return {
      kind: "unavailable",
      message: `Base de données indisponible : la connexion n’a pas pu être vérifiée. ${
        /indisponible/i.test(text) ? text : "Réessayez dans quelques secondes."
      }`,
    };
  return { kind: "other", message: text };
}

export function readLastUsername(): string {
  try {
    return window.localStorage.getItem(LAST_USERNAME_KEY) ?? "";
  } catch {
    return "";
  }
}

function rememberUsername(username: string) {
  try {
    window.localStorage.setItem(LAST_USERNAME_KEY, username);
  } catch {
    // Storage unavailable: nothing to remember.
  }
}

/** Installed version for the footer ("" when unknown, e.g. outside the desktop app). */
export function useAppVersion(): string {
  const [version, setVersion] = useState("");
  useEffect(() => {
    let live = true;
    Promise.resolve()
      .then(() => GetUpdateStatus())
      .then((status) => live && setVersion(status?.currentVersion ?? ""))
      .catch(() => undefined);
    return () => {
      live = false;
    };
  }, []);
  return version;
}

/** Password input with a show/hide toggle and a Caps Lock warning. */
export function PasswordField({
  label,
  value,
  onChange,
  autoComplete,
  autoFocus,
  invalid,
  describedBy,
  inputRef,
  children,
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  autoComplete: string;
  autoFocus?: boolean;
  invalid?: boolean;
  describedBy?: string;
  inputRef?: React.Ref<HTMLInputElement>;
  children?: ReactNode;
}) {
  const id = useId();
  const [visible, setVisible] = useState(false);
  const [capsLock, setCapsLock] = useState(false);
  const capsId = `${id}-caps`;
  const watchCaps = (event: KeyboardEvent<HTMLInputElement>) => {
    if (typeof event.getModifierState === "function") setCapsLock(event.getModifierState("CapsLock"));
  };
  const described = [describedBy, capsLock ? capsId : ""].filter(Boolean).join(" ") || undefined;
  return (
    <div className={`rx-field ${invalid ? "invalid" : ""}`}>
      <label htmlFor={id}>{label}</label>
      <div className="rx-password">
        <input
          id={id}
          ref={inputRef}
          type={visible ? "text" : "password"}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={watchCaps}
          onKeyUp={watchCaps}
          onBlur={() => setCapsLock(false)}
          autoComplete={autoComplete}
          autoFocus={autoFocus}
          spellCheck={false}
          autoCapitalize="off"
          aria-invalid={invalid || undefined}
          aria-describedby={described}
        />
        <button
          type="button"
          className="rx-reveal"
          aria-pressed={visible}
          aria-controls={id}
          aria-label={`Afficher le ${label.toLowerCase()}`}
          onClick={() => setVisible((shown) => !shown)}
        >
          {visible ? "Masquer" : "Afficher"}
        </button>
      </div>
      {capsLock && (
        <p id={capsId} className="rx-caps" role="status">
          Verr. Maj est activé : le mot de passe distingue majuscules et minuscules.
        </p>
      )}
      {children}
    </div>
  );
}

export function AuthBrand({ subtitle }: { subtitle: string }) {
  return (
    <header className="rx-brand">
      <img src={radexLogo} alt="" width={56} height={56} />
      <div>
        <h1>Radex Paie & RH</h1>
        <p>{subtitle}</p>
      </div>
    </header>
  );
}

export function AuthFooter() {
  const version = useAppVersion();
  return (
    <footer className="rx-auth-footer">
      {version && <span>Version {version}</span>}
      <span>© Radex</span>
    </footer>
  );
}

export function LoginScreen({ onSuccess }: { onSuccess: (state: AuthResult) => void }) {
  const [remembered] = useState(readLastUsername);
  const [username, setUsername] = useState(remembered),
    [password, setPassword] = useState(""),
    [busy, setBusy] = useState(false),
    [error, setError] = useState<{ kind: LoginErrorKind; message: string } | null>(null),
    [forgotOpen, setForgotOpen] = useState(false);
  const passwordRef = useRef<HTMLInputElement>(null);
  const errorId = useId();

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const name = username.trim().toLowerCase();
    if (!name || !password) {
      setError({ kind: "other", message: "Saisissez votre identifiant et votre mot de passe." });
      return;
    }
    setError(null);
    setBusy(true);
    try {
      const next = (await Login(name, password)) as AuthResult;
      rememberUsername(name);
      onSuccess(next);
    } catch (reason) {
      const classified = classifyLoginError(reason);
      setError(classified);
      if (classified.kind === "credentials") {
        setPassword("");
        passwordRef.current?.focus();
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="rx-auth">
      <main className="rx-auth-main">
        <AuthBrand subtitle="Paie marocaine et ressources humaines" />
        <form className="rx-auth-card" onSubmit={submit} noValidate aria-labelledby="rx-login-title">
          <h2 id="rx-login-title">Se connecter</h2>
          <p className="rx-auth-lead">Utilisez le compte créé par votre administrateur.</p>
          <div className={`rx-field ${error?.kind === "credentials" ? "invalid" : ""}`}>
            <label htmlFor="rx-login-username">Identifiant</label>
            <input
              id="rx-login-username"
              value={username}
              onChange={(event) => setUsername(event.target.value)}
              autoComplete="username"
              autoCapitalize="off"
              spellCheck={false}
              autoFocus={!remembered}
              placeholder="admin.paie"
              aria-invalid={error?.kind === "credentials" || undefined}
              aria-describedby={error ? errorId : undefined}
            />
          </div>
          <PasswordField
            label="Mot de passe"
            value={password}
            onChange={setPassword}
            autoComplete="current-password"
            autoFocus={Boolean(remembered)}
            invalid={error?.kind === "credentials"}
            describedBy={error ? errorId : undefined}
            inputRef={passwordRef}
          />
          <div id={errorId} aria-live="assertive" className="rx-live">
            {error && (
              <p className={`rx-alert ${error.kind}`} role="alert" data-kind={error.kind}>
                {error.message}
              </p>
            )}
          </div>
          <button type="submit" className="button primary wide" disabled={busy} aria-busy={busy || undefined}>
            {busy ? "Connexion…" : "Continuer"}
          </button>
          <button
            type="button"
            className="rx-link"
            aria-expanded={forgotOpen}
            aria-controls="rx-forgot"
            onClick={() => setForgotOpen((open) => !open)}
          >
            Mot de passe oublié ?
          </button>
          {forgotOpen && (
            <p id="rx-forgot" className="rx-note">
              Les mots de passe ne sont jamais envoyés par e-mail. Un administrateur de Radex Paie & RH peut
              réinitialiser le vôtre depuis <strong>Accès & utilisateurs</strong> ; vous choisirez ensuite un nouveau
              mot de passe.
            </p>
          )}
        </form>
        <AuthFooter />
      </main>
    </div>
  );
}
