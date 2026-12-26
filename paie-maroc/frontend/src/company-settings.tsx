import { useEffect, useMemo, useState } from "react";
import type { FormEvent } from "react";
import {
  DefaultSageConfig,
  GetCompanySettings,
  GetLetterhead,
  NormalizeDocumentAsset,
  NormalizeLogo,
  SaveCompanySettingsEdit,
  SaveLetterheadEdit,
  SaveSageConfigKit,
} from "../wailsjs/go/main/App";
import { BusyButton, Input, Select, Toggle } from "./form-controls";
import { Combobox } from "./combobox";
import {
  checkCNSSAffiliate,
  checkEmail,
  checkICE,
  checkIF,
  checkRC,
  checkRIB,
  checkTaxePro,
  checkText,
  maInputMax,
  maLimits,
} from "./ma-validation";
import { LetterheadSection, blankLetterhead, normalizeLetterhead } from "./letterhead-settings";
import type { Letterhead } from "./letterhead-settings";
import { LegalTip } from "./rules/legal-tip";
import { t } from "./i18n";
import { useHourlyGate } from "./hourly-gate";
import { isCancelled } from "./document-output";
import { useUnsavedGuard } from "./unsaved-changes";

export type SageAccount = { account: string; tiers: string };
export type SageConfig = {
  journalCode: string;
  accountLength: number;
  decimalComma: boolean;
  includeHeader: boolean;
  utf8: boolean;
  netPerEmployee: boolean;
  /** Analytic section = the employee's centre de coût (else the site). */
  sectionByCostCenter?: boolean;
  gross: SageAccount;
  employerSocial: SageAccount;
  netPay: SageAccount;
  advances: SageAccount;
  cnss: SageAccount;
  amo: SageAccount;
  cimr: SageAccount;
  mutuelle: SageAccount;
  incomeTax: SageAccount;
  otherDeductions: SageAccount;
  /** Compte d'attente: receives the difference of an OD that does not balance. */
  suspense: SageAccount;
};
export type CompanySettings = {
  name: string;
  address: string;
  city: string;
  ice: string;
  if: string;
  rc: string;
  patente: string;
  affiliateCnss: string;
  rib: string;
  bankName: string;
  participant: string;
  sage: SageConfig;
  /** Version of the Sage defaults the settings were saved under (kept as loaded). */
  sageDefaults?: number;
  /** Prime d'ancienneté (art. 350) not applied by default; absent = applied (fiches may choose). */
  seniorityBonusOff?: boolean;
};

type AccountKey =
  | "gross"
  | "employerSocial"
  | "netPay"
  | "advances"
  | "cnss"
  | "amo"
  | "cimr"
  | "mutuelle"
  | "incomeTax"
  | "otherDeductions"
  | "suspense";

export const sageAccountRows: { key: AccountKey; label: string; side: string }[] = [
  { key: "gross", label: "Rémunérations brutes", side: "Débit" },
  { key: "employerSocial", label: "Charges sociales patronales", side: "Débit" },
  { key: "netPay", label: "Net à payer (personnel)", side: "Crédit" },
  { key: "advances", label: "Avances et acomptes", side: "Crédit" },
  { key: "cnss", label: "CNSS (salarial + patronal)", side: "Crédit" },
  { key: "amo", label: "AMO", side: "Crédit" },
  { key: "cimr", label: "CIMR", side: "Crédit" },
  { key: "mutuelle", label: "Mutuelle", side: "Crédit" },
  { key: "incomeTax", label: "État – IR retenu à la source", side: "Crédit" },
  { key: "otherDeductions", label: "Autres retenues", side: "Crédit" },
  { key: "suspense", label: "Compte d’attente (écart de l’OD)", side: "Débit / Crédit" },
];

const blankAccount: SageAccount = { account: "", tiers: "" };
const blankSage: SageConfig = {
  journalCode: "OD",
  accountLength: 8,
  decimalComma: true,
  includeHeader: false,
  utf8: false,
  netPerEmployee: false,
  gross: blankAccount,
  employerSocial: blankAccount,
  netPay: blankAccount,
  advances: blankAccount,
  cnss: blankAccount,
  amo: blankAccount,
  cimr: blankAccount,
  mutuelle: blankAccount,
  incomeTax: blankAccount,
  otherDeductions: blankAccount,
  suspense: blankAccount,
};
export const blankCompany: CompanySettings = {
  name: "",
  address: "",
  city: "",
  ice: "",
  if: "",
  rc: "",
  patente: "",
  affiliateCnss: "",
  rib: "",
  bankName: "",
  participant: "",
  sage: blankSage,
};

const companyChecks = {
  ice: checkICE,
  if: checkIF,
  rc: checkRC,
  patente: checkTaxePro,
  affiliateCnss: checkCNSSAffiliate,
  rib: checkRIB,
} as const;
const companyIdentifierFields = Object.keys(companyChecks) as (keyof typeof companyChecks)[];

/** Identifiers compacted as the server stores them (invalid ones left trimmed). */
export function normalizeCompanyIdentifiers<T extends Pick<CompanySettings, keyof typeof companyChecks>>(settings: T): T {
  const next = { ...settings };
  for (const field of companyIdentifierFields) {
    const result = companyChecks[field](next[field]);
    next[field] = result.error ? next[field].trim() : result.value;
  }
  return next;
}

/** Returns field → message for invalid identity / Sage values (empty fields are allowed). */
export function validateCompanySettings(settings: CompanySettings): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {};
  // Identifier formats (moroccan-data-formats skill; Go: CompanySettings.Validate).
  for (const field of companyIdentifierFields) {
    const error = companyChecks[field](settings[field]).error;
    if (error) errors[field] = error;
  }
  for (const [field, max] of [["name", 120], ["address", maLimits.address], ["city", maLimits.name], ["bankName", maLimits.name]] as const) {
    const error = checkText(settings[field], max).error;
    if (error) errors[field] = error;
  }
  const journal = settings.sage.journalCode.trim();
  if (!journal) errors.journalCode = "Code journal requis.";
  else if (journal.length > 6) errors.journalCode = "6 caractères maximum.";
  const len = settings.sage.accountLength;
  // 0 = accounts exported as typed (Go DefaultSageConfig, demo data); otherwise padded to 4–13 characters.
  if (!Number.isInteger(len) || len < 0 || len > 13 || (len > 0 && len < 4)) {
    errors.accountLength = "0 (comptes tels que saisis) ou entre 4 et 13 caractères.";
  }
  for (const row of sageAccountRows) {
    const account = settings.sage[row.key]?.account?.trim() ?? "";
    if (account && !/^[0-9A-Za-z]+$/.test(account)) errors[`acc-${row.key}`] = "Lettres et chiffres uniquement.";
    else if (account && Number.isInteger(len) && len > 0 && account.length > len) errors[`acc-${row.key}`] = t("cs.plusLongQueCaracteres", { len });
  }
  return errors;
}

const isNative = () => Boolean((window as unknown as { go?: unknown }).go);

function normalize(raw: unknown): CompanySettings {
  const value = (raw ?? {}) as Partial<CompanySettings>;
  const sage = { ...blankSage, ...(value.sage ?? {}) } as SageConfig;
  for (const row of sageAccountRows) sage[row.key] = { ...blankAccount, ...(sage[row.key] ?? {}) };
  return { ...blankCompany, ...value, sage };
}

/** The settings as they are sent to SaveCompanySettings (and compared with the saved ones). */
export function companyPayload(settings: CompanySettings): CompanySettings {
  return {
    ...normalizeCompanyIdentifiers(settings),
    sage: { ...settings.sage, journalCode: settings.sage.journalCode.trim().toUpperCase() },
  };
}

/**
 * Whether the form differs from the last SAVED value. It is compared with what
 * was saved, never with the defaults: setting an account back to its CGNC
 * default is a change like any other and must be saved.
 */
export function companySettingsDirty(current: CompanySettings, saved: CompanySettings): boolean {
  return JSON.stringify(companyPayload(current)) !== JSON.stringify(companyPayload(saved));
}

export default function CompanySettingsPage({
  isAdmin,
  notify,
}: {
  isAdmin: boolean;
  notify: (message: string) => void;
}) {
  const [settings, setSettings] = useState<CompanySettings>(blankCompany);
  // Last value read from or written to the database: the baseline of « Enregistrer ».
  const [saved, setSaved] = useState<CompanySettings>(blankCompany);
  const gate = useHourlyGate();
  const [savedLetterhead, setSavedLetterhead] = useState<Letterhead>(blankLetterhead);
  const [loading, setLoading] = useState(isNative());
  const [saving, setSaving] = useState(false);
  const [savingKit, setSavingKit] = useState(false);
  const [letterhead, setLetterhead] = useState<Letterhead>(blankLetterhead);
  // Never overwrite the stored letterhead (logo) when it could not be read.
  const [letterheadLoaded, setLetterheadLoaded] = useState(false);
  const errors = validateCompanySettings(settings);
  // The letterhead is saved with the company: its e-mail blocks the save too.
  const letterheadError = letterheadLoaded ? checkEmail(letterhead.email).error : "";
  const errorCount = Object.keys(errors).length + (letterheadError ? 1 : 0);
  const hasErrors = errorCount > 0;
  const letterheadDirty = useMemo(
    () => letterheadLoaded && letterhead !== savedLetterhead && JSON.stringify(letterhead) !== JSON.stringify(savedLetterhead),
    [letterhead, savedLetterhead, letterheadLoaded],
  );
  const dirty = companySettingsDirty(settings, saved) || letterheadDirty;
  useUnsavedGuard("company-settings", t("nav.settings"), isAdmin && dirty);
  const saveState = saving
    ? t("common.saving")
    : !dirty
      ? t("cs.saveStateSaved")
      : hasErrors
        ? t("cs.saveStateErrors", { count: errorCount })
        : t("cs.saveStateDirty");

  useEffect(() => {
    if (!isNative()) return;
    GetCompanySettings()
      .then((value) => {
        const loaded = normalize(value);
        setSettings(loaded);
        setSaved(loaded);
      })
      .catch((error) => notify(String(error).replace(/^Error:\s*/, "")))
      .finally(() => setLoading(false));
    GetLetterhead()
      .then((value) => {
        const loaded = normalizeLetterhead(value);
        setLetterhead(loaded);
        setSavedLetterhead(loaded);
        setLetterheadLoaded(true);
      })
      .catch((error) => notify(t("cs.enTeteDesDocuments", { s: String(error).replace(/^Error:\s*/, "") })));
  }, [notify]);

  const set = <K extends keyof CompanySettings>(key: K) => (value: CompanySettings[K]) =>
    setSettings((current) => ({ ...current, [key]: value }));
  // Blur: compact a valid identifier ("007 780 …" → "007780…"); errors stay inline.
  const normalizeOnBlur = (key: keyof typeof companyChecks) => () =>
    setSettings((current) => {
      const result = companyChecks[key](current[key]);
      return result.error || result.value === current[key] ? current : { ...current, [key]: result.value };
    });
  const setSage = <K extends keyof SageConfig>(key: K, value: SageConfig[K]) =>
    setSettings((current) => ({ ...current, sage: { ...current.sage, [key]: value } }));
  const setAccount = (key: AccountKey, field: keyof SageAccount, value: string) =>
    setSettings((current) => ({
      ...current,
      sage: { ...current.sage, [key]: { ...current.sage[key], [field]: value } },
    }));

  async function resetAccounts() {
    if (!isNative()) return;
    try {
      const defaults = normalize({ sage: await DefaultSageConfig() }).sage;
      setSettings((current) => {
        const sage = { ...current.sage };
        for (const row of sageAccountRows) sage[row.key] = defaults[row.key];
        // An older, shorter « longueur des comptes » (e.g. 6) would reject the 8-digit defaults.
        if (sage.accountLength > 0 && sage.accountLength < defaults.accountLength) sage.accountLength = defaults.accountLength;
        return { ...current, sage };
      });
      notify(t("cs.comptesCgncParDefautRetablis"));
    } catch (error) {
      notify(String(error).replace(/^Error:\s*/, ""));
    }
  }

  /** Sage configuration kit: chart from the accounts shown in the form (saved or not) + format guide. */
  async function saveSageKit() {
    if (!isNative()) return;
    setSavingKit(true);
    try {
      const saved = await SaveSageConfigKit({ ...settings.sage, journalCode: settings.sage.journalCode.trim().toUpperCase() } as never);
      notify(`${t("cs.kitEnregistre")} : ${saved.path}`);
    } catch (error) {
      if (!isCancelled(error)) notify(String(error).replace(/^Error:\s*/, ""));
    } finally {
      setSavingKit(false);
    }
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!isAdmin) return;
    if (hasErrors) {
      // Never silent: say why nothing was saved (the fields are marked inline).
      notify(t("cs.saveStateErrors", { count: errorCount }));
      return;
    }
    setSaving(true);
    try {
      const payload = companyPayload(settings);
      if (isNative()) {
        // Only the fields changed since the form loaded go over the stored
        // settings (a change received meanwhile from another poste is kept).
        const stored = normalize(await SaveCompanySettingsEdit(companyPayload(saved) as never, payload as never));
        setSettings(stored);
        setSaved(stored);
        if (letterheadLoaded) {
          const storedLetterhead = normalizeLetterhead(await SaveLetterheadEdit(savedLetterhead as never, letterhead as never));
          setLetterhead(storedLetterhead);
          setSavedLetterhead(storedLetterhead);
        }
      } else {
        setSaved(payload);
        setSavedLetterhead(letterhead);
      }
      notify(t("cs.parametresSocieteEnregistres"));
    } catch (error) {
      notify(String(error).replace(/^Error:\s*/, ""));
    } finally {
      setSaving(false);
    }
  }

  if (loading)
    return (
      <div className="panel loading">
        <span className="spinner" />
        {t("cs.chargementDesParametres")}
      </div>
    );

  const ro = !isAdmin;
  // Turning the bonus off waits for every poste of the sync group on a
  // version that knows it (app_daily_gate.go); turning it back on never does.
  const seniorityLocked = gate.dailyBlocked === true && !saved.seniorityBonusOff && !settings.seniorityBonusOff;
  const gatePostes = gate.unread ? t("pie.hourlyPostesUnread") : (gate.dailyPostes ?? []).join(", ");
  return (
    <form className="settings-page" onSubmit={save} noValidate>
      <div className="page-title">
        <div>
          <span className="eyebrow">{t("app.configuration")}</span>
          <h1>{t("nav.settings")}</h1>
          <p>{t("cs.identiteLegaleRepriseSurLes")}</p>
        </div>
        <div className="settings-save">
          {/* Enabled whenever the form differs from the saved value (a default
              value included); with invalid fields it says why instead of saving. */}
          <BusyButton busy={saving} busyText={t("common.saving")} className="button primary" type="submit" disabled={ro || saving || !dirty}>
            {t("common.save")}
          </BusyButton>
          {!ro && (
            <small className={`settings-save-state${dirty ? " is-dirty" : ""}`} role="status" data-testid="settings-save-state">
              {saveState}
            </small>
          )}
        </div>
      </div>
      {ro && (
        <div className="banner" role="note">
          <div>
            <strong>{t("cs.lectureSeule")}</strong>
            <small>{t("cs.seulUnAdministrateurPeutModifier")}</small>
          </div>
        </div>
      )}

      <section className="panel settings-section">
        <header>
          <h2>{t("cs.identiteDeLentreprise")}</h2>
          <p>{t("cs.raisonSocialeIdentifiantsFiscauxEt")}</p>
        </header>
        <div className="settings-body">
          <fieldset disabled={ro} className="settings-grid">
            <Input label={t("wizard.companyName")} name="name" value={settings.name} set={set("name")} maxLength={120} error={errors.name} />
            <Input label={t("wizard.address")} name="address" value={settings.address} set={set("address")} maxLength={maLimits.address} error={errors.address} />
            <Input label={t("wizard.city")} name="city" value={settings.city} set={set("city")} maxLength={maLimits.name} error={errors.city} />
            <Input label="ICE" hint={t("wizard.iceHint")} name="ice" rule="ice" value={settings.ice} set={set("ice")} inputMode="numeric" maxLength={maInputMax.ice} error={errors.ice} onBlur={normalizeOnBlur("ice")} />
            <Input label={t("wizard.if")} hint="chiffres" name="if" rule="if" value={settings.if} set={set("if")} inputMode="numeric" maxLength={maInputMax.if} error={errors.if} onBlur={normalizeOnBlur("if")} />
            <Input label={t("wizard.rc")} hint={t("cs.nTribunal")} name="rc" rule="rc" value={settings.rc} set={set("rc")} maxLength={maLimits.rc} error={errors.rc} onBlur={normalizeOnBlur("rc")} />
            <Input label={t("cs.patenteTaxeProfessionnelle")} hint="chiffres" name="patente" rule="taxePro" value={settings.patente} set={set("patente")} inputMode="numeric" maxLength={maInputMax.taxePro} error={errors.patente} onBlur={normalizeOnBlur("patente")} />
            <Input label={t("cs.nAffiliationCnss")} hint={t("wizard.cnssHint")} name="affiliateCnss" rule="cnssAffiliate" value={settings.affiliateCnss} set={set("affiliateCnss")} inputMode="numeric" maxLength={maInputMax.cnssAffiliate} error={errors.affiliateCnss} onBlur={normalizeOnBlur("affiliateCnss")} />
            <Input label={t("wizard.rib")} hint={t("app.24Chiffres")} name="rib" rule="rib" value={settings.rib} set={set("rib")} inputMode="numeric" maxLength={maInputMax.rib} error={errors.rib} onBlur={normalizeOnBlur("rib")} />
            <Combobox kind="bankName" label={t("wizard.bank")} value={settings.bankName} set={set("bankName")} maxLength={maLimits.name} error={errors.bankName} />
            <Input label={t("cs.codeParticipantSimt")} value={settings.participant} set={set("participant")} />
          </fieldset>
        </div>
      </section>

      <section className="panel settings-section">
        <header>
          <h2>{t("cs.payrollRules")}</h2>
          <p>{t("cs.payrollRulesHint")}</p>
          <LegalTip rule="seniority" />
        </header>
        <div className="settings-body">
          <fieldset disabled={ro} className="settings-grid">
            <Toggle
              label={t("cs.seniorityDefault")}
              hint={t("cs.seniorityDefaultHint")}
              checked={!settings.seniorityBonusOff}
              disabled={seniorityLocked}
              set={(on) => setSettings((current) => ({ ...current, seniorityBonusOff: on ? undefined : true }))}
            />
          </fieldset>
          {gate.dailyBlocked && !saved.seniorityBonusOff && (
            <p className="form-warning" role="note" data-testid="seniority-default-blocked">
              {t("cs.seniorityDefaultBlocked", { postes: gatePostes })}
            </p>
          )}
          {settings.seniorityBonusOff && (
            <p className="form-warning" role="note" data-testid="seniority-default-off">
              {t("cs.seniorityDefaultOff")}
            </p>
          )}
        </div>
      </section>

      <LetterheadSection
        value={letterhead}
        set={setLetterhead}
        company={settings}
        readOnly={ro || !letterheadLoaded}
        normalizeLogo={(dataURL) => NormalizeLogo(dataURL)}
        normalizeAsset={(kind, dataURL) => NormalizeDocumentAsset(kind, dataURL)}
        notify={notify}
      />

      <section className="panel settings-section settings-wide">
        <header>
          <h2>{t("cs.comptabiliteSage100I7")}</h2>
          <p>{t("cs.parametresDeLecritureDePaie")}</p>
          <LegalTip rule="exportSage" />
        </header>
        <div className="settings-body">
          <fieldset disabled={ro} className="settings-grid">
            <Input
              label={t("cs.codeJournal")}
              value={settings.sage.journalCode}
              set={(v) => setSage("journalCode", v)}
              maxLength={6}
              error={errors.journalCode}
            />
            <Input
              label={t("cs.longueurDesComptes")}
              hint="caractères · 0 = tels que saisis"
              type="number"
              value={String(settings.sage.accountLength)}
              set={(v) => setSage("accountLength", Number(v))}
              error={errors.accountLength}
            />
            <Select label={t("cs.encodage")} value={settings.sage.utf8 ? "utf8" : "ansi"} set={(v) => setSage("utf8", v === "utf8")}>
              <option value="ansi">{t("cs.ansiWindows1252Recommande")}</option>
              <option value="utf8">UTF-8</option>
            </Select>
            <Toggle label={t("cs.virguleDecimale")} hint={t("cs.123456AuLieuDe")} checked={settings.sage.decimalComma} set={(v) => setSage("decimalComma", v)} />
            <Toggle label={t("cs.ligneDenTete")} hint={t("cs.nomsDeColonnesEn1re")} checked={settings.sage.includeHeader} set={(v) => setSage("includeHeader", v)} />
            <Toggle label={t("cs.netAPayerParSalarie")} hint={t("cs.uneLigneDeCreditPar")} checked={settings.sage.netPerEmployee} set={(v) => setSage("netPerEmployee", v)} />
            <Toggle label={t("cs.sectionByCostCenter")} hint={t("cs.sectionByCostCenterHint")} checked={Boolean(settings.sage.sectionByCostCenter)} set={(v) => setSage("sectionByCostCenter", v)} />
          </fieldset>

          <div className="table-scroll">
            <table className="settings-accounts">
              <thead>
                <tr>
                  <th scope="col">{t("cs.rubrique")}</th>
                  <th scope="col">{t("app.sens")}</th>
                  <th scope="col">{t("cs.compteGeneral")}</th>
                  <th scope="col">{t("cs.compteTiers")}</th>
                </tr>
              </thead>
              <tbody>
                {sageAccountRows.map((row) => (
                  <tr key={row.key}>
                    <th scope="row">{row.label}</th>
                    <td>{row.side}</td>
                    <td>
                      <input
                        aria-label={t("cs.compteGeneral2", { rowLabel: row.label })}
                        value={settings.sage[row.key].account}
                        onChange={(e) => setAccount(row.key, "account", e.target.value)}
                        disabled={ro}
                        aria-invalid={Boolean(errors[`acc-${row.key}`])}
                        title={errors[`acc-${row.key}`]}
                      />
                      {errors[`acc-${row.key}`] && <small className="field-error">{errors[`acc-${row.key}`]}</small>}
                    </td>
                    <td>
                      <input
                        aria-label={t("cs.compteTiers2", { rowLabel: row.label })}
                        value={settings.sage[row.key].tiers}
                        onChange={(e) => setAccount(row.key, "tiers", e.target.value)}
                        disabled={ro}
                      />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="settings-actions">
            <button type="button" className="button secondary" onClick={resetAccounts} disabled={ro}>
              {t("cs.retablirLesComptesCgncPar")}
            </button>
          </div>

          <aside className="settings-help" aria-label={t("cs.importerDansSage100Comptabilite")}>
            <h3>{t("cs.importerLecritureDansSage100")}</h3>
            <ol>
              <li>
                Dans Sage : <b>{t("cs.fichierImportFormatParametrable")}</b>.
              </li>
              <li>
                Créez une fois un format <code>{t("cs.ema")}</code> {t("cs.type")} <i>{t("cs.delimite")}</i>{t("cs.delimiteurDeChamp")} <code>;</code>{t("cs.jeuDeCaracteres")} <b>ANSI</b>
                {settings.sage.includeHeader ? t("cs.enIgnorantLa1reLigne") : ""}.
              </li>
              <li>
                Colonnes dans cet ordre :{" "}
                <code>Journal;Date(JJMMAA);Pièce;Compte;Tiers;Section;Libellé;Sens;Montant;Débit;Crédit</code>
              </li>
              <li>
                Exportez la paie depuis <b>{t("cs.exportsBancairesSage100Compta")}</b>, puis sélectionnez ce format et le fichier produit.
              </li>
              <li>Contrôlez l’équilibre du journal {settings.sage.journalCode || "OD"} avant validation.</li>
            </ol>
            <p>{t("cs.kitAide")}</p>
            <div className="settings-actions">
              <button type="button" className="button secondary" onClick={saveSageKit} disabled={savingKit || !isNative()}>
                {t("cs.telechargerLeKit")}
              </button>
            </div>
          </aside>
        </div>
      </section>
    </form>
  );
}
