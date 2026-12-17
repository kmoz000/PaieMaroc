// Paramètres › Confidentialité (opt-in crash reports and anonymous usage
// statistics), Paramètres › Diagnostic (local crash log) and the one-time
// question shown to administrators of installations updated from a version
// without telemetry. Both switches are off until an administrator accepts.
import { useCallback, useEffect, useState } from "react";
import {
  ClearCrashReports,
  GetTelemetrySettings,
  ListCrashReports,
  PreviewCrashReport,
  ResetTelemetryID,
  SaveTelemetrySettings,
  SendCrashReport,
} from "../wailsjs/go/main/App";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import { BusyButton } from "./form-controls";

export type TelemetrySettings = {
  crashReports: boolean;
  usageStats: boolean;
  decided: boolean;
  policy: string;
  installId: string;
  canEdit: boolean;
  available: boolean;
};
export type TelemetryChoice = { crashReports: boolean; usageStats: boolean };
export type LocalCrash = {
  id: string;
  report: { kind: string; occurredAt: string; component: string; errorType: string; message: string; stack: string; app: { version: string } };
  /** Scrubbed original message: kept on this PC, never sent. */
  detail?: string;
};

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);
const errorText = (reason: unknown) => (reason ? translateError(reason) : t("common.operationFailed"));

export const CRASH_LABEL = "Envoyer les rapports de plantage";
export const USAGE_LABEL = "Statistiques d’utilisation anonymes";

export const CRASH_HELP =
  "En cas d’erreur : version, système, type d’installation, type d’erreur et emplacement dans le code. Aucun texte libre : ni noms, ni montants, ni données saisies.";
export const USAGE_HELP =
  "Une fois par jour : pages et fonctions utilisées (nombres), durées (démarrage, calcul de paie, PDF, exports), tailles par tranches (ex. 10–49 salariés). Identifiant aléatoire, sans nom de société.";

export const KIND_LABELS: Record<string, string> = {
  go_panic: "Erreur interne",
  go_fatal: "Arrêt inattendu",
  js_error: "Erreur de l’interface",
  react_render: "Erreur d’affichage",
  pg_start: "Démarrage de la base",
  updater: "Mise à jour",
  error: "Erreur",
};

/** The two opt-in checkboxes, shared by the wizard, the banner and the settings page. */
export function PrivacyChoices({
  value,
  onChange,
  disabled,
}: {
  value: TelemetryChoice;
  onChange: (next: TelemetryChoice) => void;
  disabled?: boolean;
}) {
  return (
    <fieldset className="privacy-choices">
      <legend>{t("priv.aidezNousAAmeliorerRadex")}</legend>
      <label className="pm-toggle">
        <input type="checkbox" checked={value.crashReports} disabled={disabled}
          onChange={(event) => onChange({ ...value, crashReports: event.target.checked })} />
        <span>
          {CRASH_LABEL}
          <small>{CRASH_HELP}</small>
        </span>
      </label>
      <label className="pm-toggle">
        <input type="checkbox" checked={value.usageStats} disabled={disabled}
          onChange={(event) => onChange({ ...value, usageStats: event.target.checked })} />
        <span>
          {USAGE_LABEL}
          <small>{USAGE_HELP}</small>
        </span>
      </label>
      <small className="rx-hint">
        {t("priv.lead")}
      </small>
    </fieldset>
  );
}

function useTelemetrySettings() {
  const [settings, setSettings] = useState<TelemetrySettings | null>(null);
  const [error, setError] = useState("");
  const reload = useCallback(async () => {
    if (!isNative()) return;
    try {
      setSettings((await GetTelemetrySettings()) as TelemetrySettings);
      setError("");
    } catch (reason) {
      setError(errorText(reason));
    }
  }, []);
  useEffect(() => {
    void reload();
  }, [reload]);
  return { settings, setSettings, error, setError };
}

/** Paramètres › Confidentialité. */
export function PrivacyPanel() {
  const { settings, setSettings, error, setError } = useTelemetrySettings();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");

  async function run(action: () => Promise<unknown>, done: string) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      setSettings((await action()) as TelemetrySettings);
      setMessage(done);
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  const locked = !settings?.canEdit || Boolean(settings?.policy) || busy;
  return (
    <section className="panel settings-section" aria-labelledby="privacy-title">
      <header className="settings-section-head">
        <div>
          <h3 id="privacy-title">{t("settings.tab.privacy")}</h3>
          <p>
            Rapports de plantage et statistiques anonymes, envoyés à Radex (service hébergé par Cloudflare) uniquement si un
            administrateur l’accepte. Vos données de paie ne quittent jamais ce poste.
          </p>
        </div>
      </header>
      {settings?.policy && (
        <p className="settings-message" role="status">
          Désactivé par votre service informatique ({settings.policy}) : rien n’est envoyé.
        </p>
      )}
      {settings && !settings.canEdit && <p className="settings-message">{t("priv.seulUnAdministrateurPeutModifier")}</p>}
      <PrivacyChoices
        value={{ crashReports: Boolean(settings?.crashReports), usageStats: Boolean(settings?.usageStats) }}
        disabled={locked || !settings}
        onChange={(next) =>
          void run(
            () => SaveTelemetrySettings(next as never),
            next.crashReports || next.usageStats ? t("priv.choixEnregistreMerci") : t("priv.choixEnregistreRienNestEnvoye"),
          )
        }
      />
      <dl className="privacy-details">
        <dt>{t("priv.conservation")}</dt>
        <dd>{t("priv.rapportsDePlantage90Jours")}</dd>
        <dt>{t("priv.identifiantDinstallation")}</dt>
        <dd>
          <code>{settings?.installId || "—"}</code>{" "}
          <button type="button" className="button secondary" disabled={!settings?.canEdit || busy}
            onClick={() => void run(() => ResetTelemetryID(), "Nouvel identifiant aléatoire généré.")}>
            {t("priv.reinitialiserLidentifiant")}
          </button>
        </dd>
        <dt>{t("priv.pourLeServiceInformatique")}</dt>
        <dd>
          Stratégie <code>{t("priv.hklmSoftwarePoliciesRadexpaierh")}</code> <code>{t("priv.telemetrydisabled")}</code> = 1 (DWORD), ou variable
          d’environnement <code>RADEXPAIERH_TELEMETRY=0</code>.
        </dd>
      </dl>
      {message && <p className="settings-message" role="status">{message}</p>}
      {error && <p className="settings-message" role="alert">{error}</p>}
    </section>
  );
}

function formatDate(iso: string) {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? iso : date.toLocaleString("fr-MA");
}

/** Paramètres › Diagnostic: the local crash log, always kept, never sent without consent. */
export function DiagnosticPanel({ isAdmin }: { isAdmin: boolean }) {
  const [crashes, setCrashes] = useState<LocalCrash[]>([]);
  const [selected, setSelected] = useState<string>("");
  const [preview, setPreview] = useState<{ id: string; body: string } | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");

  const reload = useCallback(async () => {
    if (!isNative() || !isAdmin) return;
    try {
      setCrashes(((await ListCrashReports()) ?? []) as LocalCrash[]);
    } catch (reason) {
      setError(errorText(reason));
    }
  }, [isAdmin]);
  useEffect(() => {
    void reload();
  }, [reload]);

  const current = crashes.find((crash) => crash.id === selected) ?? crashes[0];

  async function copy(crash: LocalCrash) {
    setError("");
    try {
      await navigator.clipboard.writeText(await PreviewCrashReport(crash.id));
      setMessage(t("priv.rapportCopieDansLePresse"));
    } catch (reason) {
      setError(errorText(reason));
    }
  }

  async function askSend(crash: LocalCrash) {
    setError("");
    setMessage("");
    try {
      setPreview({ id: crash.id, body: await PreviewCrashReport(crash.id) });
    } catch (reason) {
      setError(errorText(reason));
    }
  }

  async function send() {
    if (!preview) return;
    setBusy(true);
    try {
      await SendCrashReport(preview.id);
      setPreview(null);
      setMessage(t("priv.rapportEnvoyeAuSupportMerci"));
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel settings-section" aria-labelledby="diagnostic-title">
      <header className="settings-section-head">
        <div>
          <h3 id="diagnostic-title">{t("settings.tab.diagnostic")}</h3>
          <p>
            Les {20} derniers incidents sont conservés sur ce poste, déjà nettoyés (aucun nom, CIN, CNSS, RIB, montant ni chemin
            personnel). Rien n’est envoyé sans votre accord.
          </p>
        </div>
      </header>
      {!isAdmin ? (
        <p className="settings-message">{t("priv.reserveAuxAdministrateurs")}</p>
      ) : crashes.length === 0 ? (
        <p className="settings-message">{t("priv.aucunIncidentEnregistre")}</p>
      ) : (
        <div className="diagnostic-log">
          <ul className="diagnostic-list" aria-label={t("priv.incidents")}>
            {crashes.map((crash) => (
              <li key={crash.id}>
                <button type="button" className={crash === current ? "active" : ""} aria-pressed={crash === current} onClick={() => setSelected(crash.id)}>
                  <strong>{KIND_LABELS[crash.report.kind] ?? crash.report.kind}</strong>
                  <small>
                    {formatDate(crash.report.occurredAt)} · version {crash.report.app?.version}
                  </small>
                </button>
              </li>
            ))}
          </ul>
          {current && (
            <div className="diagnostic-detail">
              <p>
                <strong>{current.report.errorType}</strong> {current.report.message}
              </p>
              {current.detail && current.detail !== current.report.message && (
                <p className="rx-note">Détail conservé sur ce poste (jamais transmis) : {current.detail}</p>
              )}
              {current.report.stack && <pre>{current.report.stack}</pre>}
              <div className="settings-actions">
                <button type="button" className="button secondary" onClick={() => void copy(current)}>{t("priv.copier")}</button>
                <button type="button" className="button primary" disabled={busy} onClick={() => void askSend(current)}>
                  {t("priv.envoyerAuSupport")}
                </button>
                <button type="button" className="button secondary" disabled={busy}
                  onClick={() => void ClearCrashReports().then(() => { setCrashes([]); setMessage(t("priv.journalVide")); }).catch((r) => setError(errorText(r)))}>
                  {t("priv.viderLeJournal")}
                </button>
              </div>
            </div>
          )}
        </div>
      )}
      {preview && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("priv.confirmerLenvoiAuSupport")}>
          <p>
            <strong>{t("priv.envoyerCeRapportAuSupport")}</strong> Voici exactement ce qui sera transmis à paie-telemetry.radex.ma
            (service hébergé par Cloudflare), conservé 90 jours. Aucun texte libre n’est transmis : seuls le type d’erreur,
            les emplacements dans le code et des codes techniques générés par l’application le sont ; tout autre texte
            apparaît comme « [texte retiré] ».
          </p>
          <pre className="diagnostic-payload" tabIndex={0}>{preview.body}</pre>
          <div className="settings-actions">
            <button type="button" className="button secondary" disabled={busy} onClick={() => setPreview(null)}>{t("common.cancel")}</button>
            <BusyButton busy={busy} busyText={t("priv.envoi")} type="button" className="button primary" disabled={busy} onClick={() => void send()}>
              {t("priv.envoyer")}
            </BusyButton>
          </div>
        </div>
      )}
      {message && <p className="settings-message" role="status">{message}</p>}
      {error && <p className="settings-message" role="alert">{error}</p>}
    </section>
  );
}

/** Asked once to administrators of installations that never answered (non-blocking). */
export function TelemetryConsentBanner({ isAdmin }: { isAdmin: boolean }) {
  const [settings, setSettings] = useState<TelemetrySettings | null>(null);
  const [choice, setChoice] = useState<TelemetryChoice>({ crashReports: false, usageStats: false });
  const [hidden, setHidden] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!isNative() || !isAdmin) return;
    let active = true;
    GetTelemetrySettings()
      .then((value) => active && setSettings(value as TelemetrySettings))
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [isAdmin]);
  if (!isAdmin || hidden || !settings || settings.decided || settings.policy || !settings.available) return null;

  async function save(next: TelemetryChoice) {
    try {
      await SaveTelemetrySettings(next as never);
      setHidden(true);
    } catch (reason) {
      setError(errorText(reason));
    }
  }

  return (
    <div className="banner update-banner telemetry-banner" role="region" aria-label={t("priv.diagnosticsFacultatifs")}>
      <div>
        {/* The choices' own legend is the banner title (one heading, not two). */}
        <PrivacyChoices value={choice} onChange={setChoice} />
        {error && <small role="alert">{error}</small>}
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={() => void save({ crashReports: false, usageStats: false })}>
          {t("priv.nonMerci")}
        </button>
        <button type="button" className="button primary" onClick={() => void save(choice)}>
          {t("priv.enregistrerMonChoix")}
        </button>
      </div>
    </div>
  );
}
