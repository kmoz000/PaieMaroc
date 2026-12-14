import { useState } from "react";
import { GenerateSiteSyncToken, VerifySiteSyncToken } from "../wailsjs/go/main/App";
import { copyText, mailtoHref, openExternal, validateSiteTokenFormat, validEmail } from "./sync-tokens";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";

export type SiteTokenInfo = {
  id: string;
  name: string;
  syncEndpoint: string;
  hasSyncToken?: boolean;
  tokenCheckedAt?: string;
  tokenCheckStatus?: string;
};

type Tone = "success" | "danger" | "warning" | "neutral";

// Status codes returned by VerifySiteSyncToken (app_site_token.go).
const statusLabels: Record<string, [string, Tone]> = {
  valide: ["Jeton valide", "success"],
  refuse: ["Jeton refusé", "danger"],
  injoignable: ["Site injoignable", "warning"],
  format_invalide: ["Format invalide", "danger"],
  aucun_jeton: ["Aucun jeton enregistré", "warning"],
  transport_refuse: ["Transport refusé (http public)", "danger"],
  adresse_manquante: ["Adresse de synchro manquante", "warning"],
  verification_absente: ["Vérification non proposée par le site", "warning"],
  reponse_inattendue: ["Réponse inattendue", "warning"],
};

export function siteTokenStatusLabel(status: string | undefined): [string, Tone] {
  if (!status) return ["Jamais vérifié", "neutral"];
  return statusLabels[status] ?? [status, "neutral"];
}

function errorText(reason: unknown): string {
  return reason ? translateError(reason) : t("common.operationFailed");
}

function displayTime(value: string | undefined): string {
  if (!value) return "";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString("fr-MA");
}

export function siteTokenEmail(site: SiteTokenInfo, token: string) {
  return {
    subject: t("sst.jetonDeSynchronisationSite", { name: site.name }),
    body: [
      "Bonjour,",
      "",
      t("sst.voiciLeJetonDeSynchronisation", { name: site.name, id: site.id }),
      "",
      t("sst.adresseDeSynchronisation", { syncEndpoint: site.syncEndpoint || t("hr.nonRenseignee") }),
      `Jeton : ${token}`,
      "",
      "Saisissez-le dans la configuration de synchronisation du site distant.",
      "Important : supprimez cet e-mail (et la corbeille) dès que le jeton est enregistré. Quiconque le possède peut se faire passer pour ce site.",
    ].join("\n"),
  };
}

export function SiteSyncToken({ site, isAdmin, onChanged }: {
  site: SiteTokenInfo;
  isAdmin: boolean;
  onChanged?: () => void | Promise<void>;
}) {
  const [busy, setBusy] = useState<"" | "generate" | "verify" | "verify-typed">("");
  const [confirmReplace, setConfirmReplace] = useState(false);
  const [revealed, setRevealed] = useState("");
  const [error, setError] = useState("");
  const [result, setResult] = useState<{ status: string; message: string; checkedAt: string } | null>(null);
  const [typed, setTyped] = useState("");
  const [typedError, setTypedError] = useState("");
  if (!isAdmin) return null;

  const lastLabel = siteTokenStatusLabel(site.tokenCheckStatus);
  const shown = result ?? (site.tokenCheckStatus
    ? { status: site.tokenCheckStatus, message: "", checkedAt: site.tokenCheckedAt || "" }
    : null);

  async function generate() {
    setConfirmReplace(false);
    setBusy("generate");
    setError("");
    try {
      const token = await GenerateSiteSyncToken(site.id);
      setRevealed(token);
      setResult(null);
      await onChanged?.();
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy("");
    }
  }

  async function verify(token: string) {
    setBusy(token ? "verify-typed" : "verify");
    setError("");
    try {
      const check = await VerifySiteSyncToken(site.id, token);
      setResult(check);
      if (!token) await onChanged?.();
    } catch (reason) {
      setError(errorText(reason));
    } finally {
      setBusy("");
    }
  }

  return (
    <div className="site-sync-token" aria-label={t("sst.jetonDeSynchronisationDe", { name: site.name })}>
      <div className="site-sync-token-line">
        <small>
          Jeton : {site.hasSyncToken ? t("sst.enregistre") : "aucun"}
          {shown && (
            <>
              {" · "}
              <span className={`badge ${siteTokenStatusLabel(shown.status)[1]}`}>{siteTokenStatusLabel(shown.status)[0]}</span>
              {shown.checkedAt && <> le {displayTime(shown.checkedAt)}</>}
            </>
          )}
          {!shown && <> · {lastLabel[0]}</>}
        </small>
        <button type="button" className="button secondary small" disabled={busy !== ""}
          onClick={() => (site.hasSyncToken ? setConfirmReplace(true) : void generate())}>
          {busy === "generate" ? t("hr.generation") : t("relay.genererUnJeton")}
        </button>
        <button type="button" className="button secondary small" disabled={busy !== "" || !site.hasSyncToken}
          onClick={() => void verify("")}>
          {busy === "verify" ? t("sst.verification") : t("sst.verifierLeJeton")}
        </button>
      </div>
      {result?.message && (
        <p className={`site-sync-token-result ${siteTokenStatusLabel(result.status)[1]}`} role="status">{result.message}</p>
      )}
      {error && <p className="form-error" role="alert">{error}</p>}
      {confirmReplace && (
        <div className="settings-confirm" role="alertdialog" aria-label={t("sst.remplacerLeJeton")}>
          <p>Un jeton existe déjà pour {site.name}. Le remplacer coupera la synchronisation jusqu'à ce que le nouveau jeton soit saisi sur le site distant.</p>
          <div className="settings-actions">
            <button type="button" className="button danger" onClick={() => void generate()}>{t("sst.remplacerLeJeton")}</button>
            <button type="button" className="button secondary" onClick={() => setConfirmReplace(false)}>{t("common.cancel")}</button>
          </div>
        </div>
      )}
      <details className="site-sync-token-typed">
        <summary>{t("sst.verifierUnJetonRecuAvant")}</summary>
        <div className="site-sync-token-line">
          <label className="field pm-control">
            <span className="control-label">{t("sst.jetonAVerifierNonEnregistre")}</span>
            <span className="control-shell">
              <input type="password" value={typed} autoComplete="off" spellCheck={false}
                onChange={(e) => { setTyped(e.target.value); setTypedError(""); }} />
            </span>
          </label>
          <button type="button" className="button secondary small" disabled={busy !== "" || !typed}
            onClick={() => {
              const issue = validateSiteTokenFormat(typed);
              if (issue) {
                setTypedError(issue);
                return;
              }
              void verify(typed);
            }}>
            {busy === "verify-typed" ? t("sst.verification") : t("sst.verifierCeJeton")}
          </button>
        </div>
        {typedError && <p className="form-error" role="alert">{typedError}</p>}
      </details>
      {revealed && <RevealedTokenDialog site={site} token={revealed} close={() => setRevealed("")} />}
    </div>
  );
}

function RevealedTokenDialog({ site, token, close }: { site: SiteTokenInfo; token: string; close: () => void }) {
  const [copied, setCopied] = useState<"" | "ok" | "fail">("");
  const [recipient, setRecipient] = useState("");
  const [mailError, setMailError] = useState("");
  return (
    <div className="backdrop" role="dialog" aria-modal="true" aria-label={t("sst.nouveauJetonPour", { name: site.name })} onMouseDown={close}>
      <div className="dialog compact site-token-dialog" onMouseDown={(event) => event.stopPropagation()}>
        <div className="dialog-head">
          <div>
            <span className="eyebrow">Synchronisation · {site.name}</span>
            <h2>{t("sst.nouveauJetonDeSynchronisation")}</h2>
          </div>
          <button type="button" onClick={close} aria-label={t("common.closeWindow")} data-dialog-close>×</button>
        </div>
        <p className="site-token-warning">{t("sst.ceJetonNEstAffiche")}</p>
        <code className="relay-token" data-testid="site-token-value">{token}</code>
        <div className="dialog-actions split">
          <button type="button" className="button secondary" onClick={async () => setCopied((await copyText(token)) ? "ok" : "fail")}>
            {t("priv.copier")}
          </button>
          {copied === "ok" && <span className="site-token-copied" role="status">{t("relay.jetonCopieDansLePresse")}</span>}
          {copied === "fail" && <span className="form-error" role="alert">{t("relay.copieImpossibleSelectionnezLeJeton")}</span>}
        </div>
        <label className="field pm-control">
          <span className="control-label">{t("relay.eMailDuDestinataire")}</span>
          <span className="control-shell">
            <input type="email" value={recipient} placeholder={t("relay.responsableSiteMa")}
              onChange={(e) => { setRecipient(e.target.value); setMailError(""); }} />
          </span>
        </label>
        {mailError && <p className="form-error" role="alert">{mailError}</p>}
        <div className="dialog-actions">
          <button type="button" className="button secondary" onClick={() => {
            if (!validEmail(recipient)) {
              setMailError("Saisissez une adresse e-mail valide (ex. nom@domaine.ma).");
              return;
            }
            openExternal(mailtoHref({ to: recipient.trim(), ...siteTokenEmail(site, token) }));
          }}>
            {t("relay.envoyerParEMail")}
          </button>
          <button type="button" className="button primary" onClick={close}>{t("sst.termine")}</button>
        </div>
      </div>
    </div>
  );
}
