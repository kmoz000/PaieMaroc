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
const errorText = (reason: unknown) =>
  typeof reason === "string" ? reason : reason instanceof Error ? reason.message : "Opération impossible.";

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
      <legend>Aidez-nous à améliorer Radex Paie & RH (facultatif)</legend>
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
        Aucune donnée de paie ni donnée personnelle n’est envoyée. Choix valable pour tous les utilisateurs de ce poste, modifiable à
        tout moment dans Paramètres › Confidentialité.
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
          <h3 id="privacy-title">Confidentialité</h3>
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
      {settings && !settings.canEdit && <p className="settings-message">Seul un administrateur peut modifier ce choix.</p>}
      <PrivacyChoices
        value={{ crashReports: Boolean(settings?.crashReports), usageStats: Boolean(settings?.usageStats) }}
        disabled={locked || !settings}
        onChange={(next) =>
          void run(
            () => SaveTelemetrySettings(next as never),
            next.crashReports || next.usageStats ? "Choix enregistré. Merci !" : "Choix enregistré : rien n’est envoyé et la file d’attente a été vidée.",
          )
        }
      />
      <dl className="privacy-details">
        <dt>Conservation</dt>
        <dd>Rapports de plantage : 90 jours. Statistiques agrégées : 12 mois. Aucune adresse IP n’est conservée.</dd>
        <dt>Identifiant d’installation</dt>
        <dd>
          <code>{settings?.installId || "—"}</code>{" "}
          <button type="button" className="button secondary" disabled={!settings?.canEdit || busy}
            onClick={() => void run(() => ResetTelemetryID(), "Nouvel identifiant aléatoire généré.")}>
            Réinitialiser l’identifiant
          </button>
        </dd>
        <dt>Pour le service informatique</dt>
        <dd>
          Stratégie <code>HKLM\Software\Policies\RadexPaieRH</code> <code>TelemetryDisabled</code> = 1 (DWORD), ou variable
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
      setMessage("Rapport copié dans le presse-papiers.");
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
      setMessage("Rapport envoyé au support. Merci !");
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
          <h3 id="diagnostic-title">Diagnostic</h3>
          <p>
            Les {20} derniers incidents sont conservés sur ce poste, déjà nettoyés (aucun nom, CIN, CNSS, RIB, montant ni chemin
            personnel). Rien n’est envoyé sans votre accord.
          </p>
        </div>
      </header>
      {!isAdmin ? (
        <p className="settings-message">Réservé aux administrateurs.</p>
      ) : crashes.length === 0 ? (
        <p className="settings-message">Aucun incident enregistré.</p>
      ) : (
        <div className="diagnostic-log">
          <ul className="diagnostic-list" aria-label="Incidents">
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
                <button type="button" className="button secondary" onClick={() => void copy(current)}>Copier</button>
                <button type="button" className="button primary" disabled={busy} onClick={() => void askSend(current)}>
                  Envoyer au support…
                </button>
                <button type="button" className="button secondary" disabled={busy}
                  onClick={() => void ClearCrashReports().then(() => { setCrashes([]); setMessage("Journal vidé."); }).catch((r) => setError(errorText(r)))}>
                  Vider le journal
                </button>
              </div>
            </div>
          )}
        </div>
      )}
      {preview && (
        <div className="settings-confirm" role="alertdialog" aria-label="Confirmer l’envoi au support">
          <p>
            <strong>Envoyer ce rapport au support Radex ?</strong> Voici exactement ce qui sera transmis à paie-telemetry.radex.ma
            (service hébergé par Cloudflare), conservé 90 jours. Aucun texte libre n’est transmis : seuls le type d’erreur,
            les emplacements dans le code et des codes techniques générés par l’application le sont ; tout autre texte
            apparaît comme « [texte retiré] ».
          </p>
          <pre className="diagnostic-payload" tabIndex={0}>{preview.body}</pre>
          <div className="settings-actions">
            <button type="button" className="button secondary" disabled={busy} onClick={() => setPreview(null)}>Annuler</button>
            <button type="button" className="button primary" disabled={busy} onClick={() => void send()}>
              {busy ? "Envoi…" : "Envoyer"}
            </button>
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
    <div className="banner update-banner telemetry-banner" role="region" aria-label="Diagnostics facultatifs">
      <div>
        <strong>Nouveau : aidez-nous à corriger les erreurs plus vite (facultatif)</strong>
        <PrivacyChoices value={choice} onChange={setChoice} />
        {error && <small role="alert">{error}</small>}
      </div>
      <div className="update-banner-actions">
        <button type="button" className="button secondary" onClick={() => void save({ crashReports: false, usageStats: false })}>
          Non merci
        </button>
        <button type="button" className="button primary" onClick={() => void save(choice)}>
          Enregistrer mon choix
        </button>
      </div>
    </div>
  );
}
