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
  RelayDeviceInfo,
  RelayDeviceRequest,
  RelayKeyBackupRestore,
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
import { PrivacyChoices } from "./privacy-settings";
import type { TelemetryChoice } from "./privacy-settings";
import { t, type MessageKey } from "./i18n";
import { translateKnown } from "./i18n/errors";
import { relayErrorText } from "./relay-sync";
import type { RuleId } from "./rules/legal-catalog";
import { LegalTip } from "./rules/legal-tip";
import { EmptyBaseSnapshotOffer } from "./snapshot-recovery";
import { BusyButton } from "./form-controls";
import "./relay-device.css";

export type StartPath = "new" | "restore" | "join" | "recover";
type StepId = "welcome" | "company" | "site" | "admin" | "join" | "summary" | "restore" | "recover";

// i18n keys, resolved at render.
const STEP_LABELS: Record<StepId, MessageKey> = {
  welcome: "wizard.step.welcome",
  company: "wizard.step.company",
  site: "wizard.step.site",
  admin: "wizard.step.admin",
  join: "wizard.step.join",
  summary: "wizard.step.summary",
  restore: "wizard.step.restore",
  recover: "wizard.step.recover",
};

export const STEPS: Record<StartPath, StepId[]> = {
  new: ["welcome", "company", "site", "admin", "summary"],
  restore: ["welcome", "admin", "restore"],
  join: ["welcome", "join", "admin", "summary"],
  // Owner restore (protocol v2 key backup): like join, the admin is created first.
  recover: ["welcome", "recover", "admin", "summary"],
};

/** Hosted relay (Go DefaultRelayURL); RelayStatus needs an admin session, unavailable here. */
export const DEFAULT_RELAY_URL = "https://paie-relay.radex.ma";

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
  if ([...name].length < 2 || [...name].length > 100) errors.displayName = t("wizard.err.displayName");
  if (!usernamePattern.test(admin.username.trim().toLowerCase()))
    errors.username = t("wizard.err.username");
  if ([...admin.password].length < 12) errors.password = t("wizard.err.passwordShort");
  else if (new TextEncoder().encode(admin.password).length > 128) errors.password = t("wizard.err.passwordLong");
  if (!errors.password && admin.confirmation !== admin.password) errors.confirmation = t("wizard.err.mismatch");
  return errors;
}

/** 0–4 indicative strength; never blocks a password the server accepts. */
export function passwordStrength(password: string): { score: number; label: string } {
  const length = [...password].length;
  if (length === 0) return { score: 0, label: "" };
  if (length < 12) return { score: 1, label: t("wizard.strength.short") };
  const classes = [/[a-z]/, /[A-Z]/, /\d/, /[^A-Za-z0-9]/].filter((re) => re.test(password)).length;
  let score = 2;
  if (length >= 16 || classes >= 3) score++;
  if (length >= 16 && classes >= 3) score++;
  return { score, label: ["", t("wizard.strength.short"), t("wizard.strength.fair"), t("wizard.strength.good"), t("wizard.strength.excellent")][score] };
}

function validateCompany(company: Company): Errors {
  const errors: Errors = {};
  if (!company.name.trim()) errors.name = t("wizard.err.companyName");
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
  rule,
  ...rest
}: {
  label: string;
  value: string;
  onChange: (value: string) => void;
  error?: string;
  hint?: string;
  optional?: boolean;
  /** Legal tooltip (« ? ») of the identifier's format. */
  rule?: RuleId;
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
        {optional && <small> {t("common.optional")}</small>}
      </label>
      {rule && <LegalTip rule={rule} />}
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
          {translateKnown(error)}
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
    // Stored data, not interface text: the default site name stays French.
    [siteName, setSiteName] = useState("Siège principal"), // i18n-ignore
    [siteColor, setSiteColor] = useState(() => defaultSiteColor([])),
    [admin, setAdmin] = useState<Admin>({ displayName: "", username: "", password: "", confirmation: "" }),
    [deviceId, setDeviceId] = useState(""),
    [deviceCode, setDeviceCode] = useState(""),
    [instanceLabel, setInstanceLabel] = useState(""),
    [recovery, setRecovery] = useState({ relayUrl: DEFAULT_RELAY_URL, room: "", passphrase: "" }),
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

  // The device ID shown on the « join » path (read out to the main site).
  useEffect(() => {
    if (path !== "join" || deviceId) return;
    RelayDeviceInfo()
      .then((value) => {
        const info = value as unknown as { deviceId: string; fingerprint?: string };
        setDeviceId(info.deviceId);
        setDeviceCode(info.fingerprint ?? "");
      })
      .catch(() => undefined);
  }, [path, deviceId]);

  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    headingRef.current?.focus();
  }, [index, path]);

  function validate(id: StepId): Errors {
    if (id === "company") return validateCompany(company);
    if (id === "site") return siteName.trim() ? {} : { siteName: t("wizard.err.siteName") };
    if (id === "admin") return validateAdmin(admin);
    if (id === "recover") {
      const found: Errors = {};
      if (!/^[0-9a-f]{32}$/i.test(recovery.room.trim())) found.room = t("wizard.err.recoverRoom");
      if (recovery.passphrase.length < 12) found.passphrase = t("wizard.err.recoverPassphrase");
      return found;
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
  async function once(key: string, label: string, action: () => Promise<unknown>, describe: (reason: unknown) => string = friendlyError): Promise<string> {
    if (done.current.has(key)) return "";
    try {
      await action();
      done.current.add(key);
      return "";
    } catch (reason) {
      return `${label} : ${describe(reason)}`;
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
          await once("company", t("wizard.task.company"), async () => {
            const current = await GetCompanySettings();
            await SaveCompanySettings({ ...current, ...trimmed(company) } as never);
          }),
        );
        failures.push(
          await once("site", t("wizard.task.site"), async () => {
            const sites = (await ListSites()) ?? [];
            const main = sites.find((site) => site.id === MAIN_SITE);
            const base = main ?? { id: MAIN_SITE, address: "", cnssAffiliate: "", rib: "", isLocal: true, syncEndpoint: "", useWireGuard: false, enabled: true };
            // The first site is the company's own establishment: it takes its address, CNSS and RIB.
            await SaveSite({ ...base, ...firstSiteDetails(trimmed(company), base), id: MAIN_SITE, name: siteName.trim(), color: siteColor } as never);
          }),
        );
        failures.push(await savePrivacy());
        if (demo) failures.push(await once("demo", t("wizard.task.demo"), () => LoadDemoData(DEMO_EMPLOYEES)));
        const messages = failures.filter(Boolean);
        if (messages.length) setOutcome({ kind: "partial", messages });
        else onSuccess(state);
        return;
      }
      if (path === "recover") {
        const privacyFailure = await savePrivacy();
        const failure = await once(
          "recover",
          t("wizard.task.recover"),
          () => RelayKeyBackupRestore({ relayUrl: recovery.relayUrl.trim(), room: recovery.room.trim().toLowerCase(), passphrase: recovery.passphrase }),
          relayErrorText,
        );
        setOutcome(
          failure || privacyFailure
            ? { kind: "partial", messages: [failure, failure && t("wizard.recoverLater"), privacyFailure].filter(Boolean) }
            : { kind: "joined", messages: [t("wizard.recoverDone")] },
        );
        return;
      }
      if (path === "join") {
        const privacyFailure = await savePrivacy();
        const failure = await once("join", t("wizard.task.join"), () =>
          RelayDeviceRequest({ token: "", instanceLabel: instanceLabel.trim(), mode: "", targetSiteId: "", targetSiteName: "" } as never),
        );
        setOutcome(
          failure || privacyFailure
            ? { kind: "partial", messages: [failure, privacyFailure].filter(Boolean) }
            : {
                kind: "joined",
                messages: [
                  t("relay.device.waiting", { id: deviceId }),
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
    return once("privacy", t("wizard.task.privacy"), () => SaveTelemetrySettings(privacy as never));
  }

  async function chooseBackup() {
    setBusy(true);
    setError("");
    try {
      await ensureAdmin();
      setCandidate((await ChooseBackupToRestore()) as never);
    } catch (reason) {
      const text = friendlyError(reason);
      if (!/annul/i.test(String(reason))) setError(text);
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
          {outcome.kind === "partial" && <strong>{t("wizard.partial")}</strong>}
          {outcome.messages.map((message) => (
            <p key={message}>{message}</p>
          ))}
          {outcome.kind === "partial" && <p>{t("wizard.partialRetry")}</p>}
        </div>
        <div className="rx-wizard-actions">
          {outcome.kind === "partial" && (
            <button type="button" className="button secondary" disabled={busy} onClick={() => { setOutcome(null); void finish(); }}>
              {t("common.retry")}
            </button>
          )}
          <button type="button" className="button primary" onClick={enterApp}>
            {t("wizard.enterApp")}
          </button>
        </div>
      </>
    );
  } else if (step === "welcome") {
    body = (
      <fieldset className="rx-choices">
        <legend>{t("wizard.howStart")}</legend>
        {(
          [
            ["new", t("wizard.path.new"), t("wizard.path.newText")],
            ["restore", t("wizard.path.restore"), t("wizard.path.restoreText")],
            ["join", t("wizard.path.join"), t("wizard.path.joinText")],
            ["recover", t("wizard.path.recover"), t("wizard.path.recoverText")],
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
        <p className="rx-note">{t("wizard.companyNote")}</p>
        <fieldset className="rx-section">
          <legend>{t("wizard.identity")}</legend>
          <div className="rx-grid">
            <Field label={t("wizard.companyName")} value={company.name} onChange={set("name")} error={errors.name} autoComplete="organization" maxLength={120} />
            <Field label={t("wizard.address")} optional value={company.address} onChange={set("address")} error={errors.address} autoComplete="street-address" maxLength={maLimits.address} />
            <Field label={t("wizard.city")} optional value={company.city} onChange={set("city")} error={errors.city} autoComplete="address-level2" maxLength={maLimits.name} />
          </div>
        </fieldset>
        <fieldset className="rx-section">
          <legend>{t("wizard.legalIds")}</legend>
          <div className="rx-grid plain">
            <Field rule="ice" label={t("wizard.ice")} optional value={company.ice} onChange={set("ice")} error={errors.ice} inputMode="numeric" hint={t("wizard.iceHint")} maxLength={maInputMax.ice} />
            <Field rule="if" label={t("wizard.if")} optional value={company.if} onChange={set("if")} error={errors.if} inputMode="numeric" hint={t("wizard.digitsOnly")} maxLength={maInputMax.if} />
            <Field rule="rc" label={t("wizard.rc")} optional value={company.rc} onChange={set("rc")} error={errors.rc} hint={t("wizard.rcHint")} maxLength={maLimits.rc} />
            <Field rule="cnssAffiliate" label={t("wizard.cnss")} optional value={company.affiliateCnss} onChange={set("affiliateCnss")} error={errors.affiliateCnss} inputMode="numeric" hint={t("wizard.cnssHint")} maxLength={maInputMax.cnssAffiliate} />
          </div>
        </fieldset>
        <fieldset className="rx-section">
          <legend>{t("wizard.bank")}</legend>
          <Field rule="rib" label={t("wizard.rib")} optional value={company.rib} onChange={set("rib")} error={errors.rib} inputMode="numeric" hint={t("wizard.ribHint")} maxLength={maInputMax.rib} />
        </fieldset>
      </>
    );
  } else if (step === "site") {
    body = (
      <>
        <Field label={t("wizard.siteName")} value={siteName} onChange={setSiteName} error={errors.siteName} hint={t("wizard.siteNameHint")} />
        <SiteColorPicker value={siteColor} onChange={setSiteColor} legend={t("wizard.siteColor")} />
        <p className="rx-note">
          {t("wizard.siteInherits")}{[company.address, company.city].map((v) => v.trim()).filter(Boolean).join(", ") || t("wizard.addressToComplete")}
          {" · CNSS "}<bdi>{company.affiliateCnss.trim() || t("common.toComplete")}</bdi>
          {" · RIB "}{company.rib.trim() ? t("common.filled") : t("common.toComplete")}.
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
              ? t("wizard.adminRestoreNote")
              : path === "recover"
                ? t("wizard.adminRecoverNote")
                : t("wizard.adminJoinNote")}
          </p>
        )}
        <Field label={t("wizard.fullName")} value={admin.displayName} onChange={set("displayName")} error={errors.displayName} autoComplete="name" />
        <Field label={t("auth.username")} value={admin.username} onChange={set("username")} error={errors.username} autoComplete="username" />
        <PasswordField label={t("auth.password")} value={admin.password} onChange={set("password")} autoComplete="new-password" invalid={Boolean(errors.password)} describedBy="rx-strength">
          <div id="rx-strength" className="rx-strength" data-score={strength.score}>
            <meter min={0} max={4} value={strength.score} aria-label={t("wizard.strength.aria")} />
            <small>
              {strength.label ? t("wizard.strength.label", { label: strength.label }) : ""}{t("wizard.strength.rule")}
            </small>
          </div>
          {errors.password && <small className="rx-field-error">{errors.password}</small>}
        </PasswordField>
        <PasswordField label={t("wizard.confirmPassword")} value={admin.confirmation} onChange={set("confirmation")} autoComplete="new-password" invalid={Boolean(errors.confirmation)}>
          {errors.confirmation && <small className="rx-field-error">{errors.confirmation}</small>}
        </PasswordField>
      </>
    );
  } else if (step === "join") {
    body = (
      <>
        <p className="rx-note">{t("wizard.joinNote")}</p>
        <dl className="relay-device-id">
          <div>
            <dt>{t("relay.device.idLabel")}</dt>
            <dd><code data-testid="device-id">{deviceId || "…"}</code></dd>
          </div>
          <div>
            <dt>{t("relay.device.fingerprintLabel")}</dt>
            <dd><code data-testid="device-fingerprint">{deviceCode || "…"}</code></dd>
          </div>
        </dl>
        <p className="rx-note">{t("relay.device.fingerprintHelp")}</p>
        <Field label={t("wizard.instanceName")} optional value={instanceLabel} onChange={setInstanceLabel} />
      </>
    );
  } else if (step === "recover") {
    const set = (key: keyof typeof recovery) => (value: string) => setRecovery((r) => ({ ...r, [key]: value }));
    body = (
      <>
        <p className="rx-note">{t("wizard.recoverNote")}</p>
        <Field label={t("wizard.recoverRelay")} value={recovery.relayUrl} onChange={set("relayUrl")} autoComplete="url" />
        <Field label={t("wizard.recoverRoom")} value={recovery.room} onChange={set("room")} error={errors.room} maxLength={32} hint={t("wizard.recoverRoomHint")} />
        <PasswordField label={t("wizard.recoverPassphrase")} value={recovery.passphrase} onChange={set("passphrase")} autoComplete="off" invalid={Boolean(errors.passphrase)}>
          {errors.passphrase && <small className="rx-field-error">{errors.passphrase}</small>}
        </PasswordField>
        <p className="rx-alert warning" role="note">{t("wizard.recoverWarning")}</p>
      </>
    );
  } else if (step === "summary") {
    body = (
      <>
        <dl className="rx-summary">
          {path === "new" ? (
            <>
              <dt>{t("wizard.sum.company")}</dt>
              <dd>{[company.name, company.city].filter(Boolean).join(" · ")}{company.ice && <> — ICE <bdi>{company.ice}</bdi></>}</dd>
              <dt>{t("wizard.sum.site")}</dt>
              <dd>{siteName} ({siteColorName(siteColor)})</dd>
            </>
          ) : path === "recover" ? (
            <>
              <dt>{t("wizard.sum.group")}</dt>
              <dd>{t("wizard.sum.recover")} <code>{recovery.room.trim().toLowerCase()}</code></dd>
            </>
          ) : (
            <>
              <dt>{t("wizard.sum.group")}</dt>
              <dd>{t("wizard.sum.joinRequest")}{instanceLabel.trim() && t("wizard.sum.joinFor", { name: instanceLabel.trim() })}</dd>
            </>
          )}
          <dt>{t("wizard.sum.admin")}</dt>
          <dd>{admin.displayName} ({admin.username.trim().toLowerCase()})</dd>
        </dl>
        {path === "new" && (
          <label className="rx-check">
            <input type="checkbox" checked={demo} onChange={(e) => setDemo(e.target.checked)} />
            <span>
              {t("wizard.demo")}
              <small>{t("wizard.demoText", { count: DEMO_EMPLOYEES })}</small>
            </span>
          </label>
        )}
        <PrivacyChoices value={privacy} onChange={setPrivacy} />
      </>
    );
  } else if (step === "restore") {
    body = candidate ? (
      <div className="rx-alert warning" role="alertdialog" aria-label={t("wizard.restoreConfirmAria")}>
        <p>
          <strong>{t("wizard.restoreQuestion")}</strong>{" "}
          {t("wizard.restoreDetail", { employees: candidate.info.employees, periods: candidate.info.periods, last: candidate.info.lastMonth || "—" })}
        </p>
        <div className="rx-wizard-actions">
          <button type="button" className="button secondary" disabled={busy} onClick={() => setCandidate(null)}>{t("common.cancel")}</button>
          <BusyButton busy={busy} busyText={t("wizard.restoring")} type="button" className="button primary" disabled={busy} onClick={() => void restore()}>
            {t("wizard.restore")}
          </BusyButton>
        </div>
      </div>
    ) : (
      <>
        <p className="rx-note">
          {t("wizard.restoreNote")}
        </p>
        <BusyButton busy={busy} busyText={t("common.opening")} type="button" className="button primary" disabled={busy} onClick={() => void chooseBackup()}>
          {t("wizard.chooseBackup")}
        </BusyButton>
        {created.current && (
          <button type="button" className="rx-link" onClick={enterApp}>
            {t("wizard.skipRestore")}
          </button>
        )}
      </>
    );
  }

  const last = index === steps.length - 1;
  return (
    <div className="rx-auth">
      <main className="rx-auth-main wide">
        <AuthBrand subtitle={t("wizard.subtitle")} />
        <EmptyBaseSnapshotOffer onRestored={() => void GetAuthState().then((state) => onSuccess(state as AuthResult))} />
        <section className="rx-auth-card rx-wizard" aria-labelledby="rx-step-title">
          <ol className="rx-steps" aria-label={t("wizard.steps")}>
            {steps.map((id, i) => (
              <li key={id} aria-current={i === index ? "step" : undefined} className={i < index ? "done" : ""}>
                <span aria-hidden="true">{i + 1}</span>
                {t(STEP_LABELS[id])}
              </li>
            ))}
          </ol>
          <h2 id="rx-step-title" ref={headingRef} tabIndex={-1}>
            {step === "welcome" ? t("wizard.welcomeTitle") : t(STEP_LABELS[step])}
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
                    {t("common.previous")}
                  </button>
                )}
                {step !== "restore" && (
                  <BusyButton busy={busy} busyText={t("wizard.creating")} type="submit" className="button primary" disabled={busy}>
                    {last ? (path === "join" ? t("wizard.createAndJoin") : path === "recover" ? t("wizard.createAndRecover") : t("wizard.createSpace")) : t("common.next")}
                  </BusyButton>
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
