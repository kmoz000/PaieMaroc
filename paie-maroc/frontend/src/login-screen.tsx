// Login screen (Radex branding). The server stays authoritative: this screen
// only maps its French errors (store.Authenticate, usererr) to clearer advice.
import { useEffect, useId, useRef, useState } from "react";
import type { FormEvent, KeyboardEvent, ReactNode } from "react";
import { GetUpdateStatus, LoginRemember } from "../wailsjs/go/main/App";
import { friendlyError } from "./document-output";
import radexLogo from "./assets/radex-logo.svg";
import { t } from "./i18n";
import { rawErrorText } from "./i18n/errors";
import { LanguageSwitcher } from "./i18n/language-switcher";
import { BusyButton } from "./form-controls";
import "./login-screen.css";

export type AuthResult = { setupRequired: boolean; authenticated: boolean; user?: unknown };

/** localStorage key of the last username (never the password). */
export const LAST_USERNAME_KEY = "radex.lastUsername";

export type LoginErrorKind = "credentials" | "locked" | "paused" | "unavailable" | "session" | "other";

/** Seconds of a server wait « réessayez dans 2 min 05 s » (auth.FormatWait); 0 when absent. */
export function parseLockWait(text: string): number {
  const match = /réessayez dans\s+(?:(\d+)\s*min)?\s*(?:(\d+)\s*s)?/i.exec(text);
  if (!match) return 0;
  return Number(match[1] ?? 0) * 60 + Number(match[2] ?? 0);
}

/** « 45 s », « 2 min 05 s » — the same form as the server (auth.FormatWait),
 * bidi-isolated (FSI…PDI) so it reads left to right inside Arabic text. */
export function formatLockWait(seconds: number): string {
  const s = Math.max(1, Math.ceil(seconds));
  const text = s < 60 ? `${s} s` : s % 60 === 0 ? `${s / 60} min` : `${Math.floor(s / 60)} min ${String(s % 60).padStart(2, "0")} s`;
  return `\u2068${text}\u2069`;
}

/** Classifies a Login error from its server message (auth.ErrInvalidCredentials,
 * auth.LockedError « trop de tentatives », « compte mis en pause »,
 * usererr.Unavailable / « base locale n'est pas prête »). */
export function classifyLoginError(error: unknown): { kind: LoginErrorKind; message: string; waitSeconds?: number } {
  // Classified on the server's French text; the message shown is translated.
  const text = rawErrorText(error);
  if (/identifiant ou mot de passe incorrect/i.test(text))
    return { kind: "credentials", message: t("auth.error.credentials") };
  if (/trop de tentatives/i.test(text)) {
    const waitSeconds = parseLockWait(text);
    return { kind: "locked", message: t("auth.error.locked", { wait: formatLockWait(waitSeconds) }), waitSeconds };
  }
  if (/mis en pause/i.test(text)) return { kind: "paused", message: t("auth.error.paused") };
  if (/indisponible|pas prête|connection refused|ECONNREFUSED/i.test(text))
    return {
      kind: "unavailable",
      message: t("auth.error.unavailable", {
        detail: /indisponible/i.test(text) ? friendlyError(error) : t("auth.error.retrySoon"),
      }),
    };
  return { kind: "other", message: friendlyError(error) };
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

/** Eye (password hidden: show it) or crossed eye (shown: hide it), 16 px line icon. */
function RevealIcon({ visible }: { visible: boolean }) {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
      <path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z" />
      <circle cx="12" cy="12" r="3" />
      {visible && <path d="M4 4l16 16" />}
    </svg>
  );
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
  readOnly,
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
  readOnly?: boolean;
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
  const revealLabel = t("auth.showPassword", { label: label.toLowerCase() });
  return (
    <div className={`rx-field ${invalid ? "invalid" : ""}`}>
      <label htmlFor={id}>{label}</label>
      <div className={`rx-password ${capsLock ? "caps" : ""}`}>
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
          readOnly={readOnly}
          spellCheck={false}
          autoCapitalize="off"
          aria-invalid={invalid || undefined}
          aria-describedby={described}
        />
        {/* Caps Lock: a short tag inside the field (no row appears, nothing
            moves); the full sentence is read by screen readers. */}
        {capsLock && (
          <span id={capsId} className="rx-caps-tag" role="status">
            <span aria-hidden="true">{t("auth.capsLockShort")}</span>
            <span className="visually-hidden">{t("auth.capsLock")}</span>
          </span>
        )}
        <button
          type="button"
          className="rx-reveal"
          aria-pressed={visible}
          aria-controls={id}
          aria-label={revealLabel}
          title={revealLabel}
          onClick={() => setVisible((shown) => !shown)}
        >
          <RevealIcon visible={visible} />
        </button>
      </div>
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
      {version && <span>{t("common.version", { version })}</span>}
      <span>© Radex</span>
      <LanguageSwitcher compact />
    </footer>
  );
}

export function LoginScreen({ onSuccess, notice = "" }: { onSuccess: (state: AuthResult) => void; notice?: string }) {
  const [remembered] = useState(readLastUsername);
  const [username, setUsername] = useState(remembered),
    [password, setPassword] = useState(""),
    [busy, setBusy] = useState(false),
    // A session ended elsewhere (« Session ouverte sur un autre poste ») shows in the message slot.
    [error, setError] = useState<{ kind: LoginErrorKind; message: string } | null>(notice ? { kind: "session", message: notice } : null),
    [forgotOpen, setForgotOpen] = useState(false),
    [stay, setStay] = useState(false),
    [lockedUntil, setLockedUntil] = useState(0),
    [now, setNow] = useState(() => Date.now());
  const passwordRef = useRef<HTMLInputElement>(null);
  const errorId = useId();
  const lockLeft = Math.max(0, Math.ceil((lockedUntil - now) / 1000));

  // Lockout countdown: one tick per second while locked; only the text changes.
  useEffect(() => {
    if (!lockedUntil) return;
    const timer = window.setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (current >= lockedUntil) window.clearInterval(timer);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [lockedUntil]);

  const message =
    error?.kind === "locked" && lockedUntil
      ? lockLeft > 0
        ? t("auth.error.locked", { wait: formatLockWait(lockLeft) })
        : t("auth.error.lockedOver")
      : error?.message;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (busy) return;
    const name = username.trim().toLowerCase();
    if (!name || !password) {
      setError({ kind: "other", message: t("auth.missing") });
      return;
    }
    setError(null);
    setBusy(true);
    try {
      // « Rester connecté »: the token stays in Go (data folder), never here.
      const next = (await LoginRemember(name, password, stay)) as AuthResult;
      setPassword(""); // the password never outlives the attempt
      rememberUsername(name);
      onSuccess(next);
    } catch (reason) {
      const classified = classifyLoginError(reason);
      setError(classified);
      setLockedUntil(classified.kind === "locked" && classified.waitSeconds ? Date.now() + classified.waitSeconds * 1000 : 0);
      setNow(Date.now());
      setPassword("");
      passwordRef.current?.focus();
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="rx-auth rx-login">
      <main className="rx-login-main">
        <div className="rx-login-panel">
          <header className="rx-login-brand">
            <img src={radexLogo} alt="" width={44} height={44} />
            <div>
              <h1>Radex Paie & RH</h1>
              <p>{t("auth.subtitle")}</p>
            </div>
          </header>
          <form className="rx-login-form" onSubmit={submit} noValidate aria-labelledby="rx-login-title">
            <h2 id="rx-login-title">{t("auth.signIn")}</h2>
            {/* One fixed slot: the lead, replaced by the error in place — the
                fields and the button never move when a message appears. */}
            <div id={errorId} className="rx-login-message">
              {error ? (
                <p className={`rx-alert ${error.kind}`} role="alert" data-kind={error.kind}>
                  {message}
                </p>
              ) : (
                <p className="rx-auth-lead">{t("auth.lead")}</p>
              )}
            </div>
            <div className={`rx-field ${error?.kind === "credentials" ? "invalid" : ""}`}>
              <label htmlFor="rx-login-username">{t("auth.username")}</label>
              <input
                id="rx-login-username"
                value={username}
                onChange={(event) => setUsername(event.target.value)}
                autoComplete="username"
                autoCapitalize="off"
                spellCheck={false}
                autoFocus={!remembered}
                readOnly={busy}
                aria-invalid={error?.kind === "credentials" || undefined}
                aria-describedby={error ? errorId : undefined}
              />
            </div>
            <PasswordField
              label={t("auth.password")}
              value={password}
              onChange={setPassword}
              autoComplete="current-password"
              autoFocus={Boolean(remembered)}
              invalid={error?.kind === "credentials"}
              describedBy={error ? errorId : undefined}
              inputRef={passwordRef}
              readOnly={busy}
            />
            <label className="rx-check">
              <input type="checkbox" checked={stay} onChange={(event) => setStay(event.target.checked)} />
              {t("auth.staySignedIn")}
            </label>
            <BusyButton busy={busy} busyText={t("auth.signingIn")} type="submit" className="button primary wide" disabled={busy}>
              {t("common.continue")}
            </BusyButton>
            <button
              type="button"
              className="rx-link"
              aria-expanded={forgotOpen}
              aria-controls="rx-forgot"
              onClick={() => setForgotOpen((open) => !open)}
            >
              {t("auth.forgot")}
            </button>
            {forgotOpen && (
              <p id="rx-forgot" className="rx-note">
                {t("auth.forgotBefore")} <strong>{t("nav.access")}</strong> {t("auth.forgotAfter")}
              </p>
            )}
          </form>
        </div>
        <AuthFooter />
      </main>
    </div>
  );
}
