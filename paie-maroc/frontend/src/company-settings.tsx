import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import {
  DefaultSageConfig,
  GetCompanySettings,
  GetLetterhead,
  NormalizeLogo,
  SaveCompanySettings,
  SaveLetterhead,
} from "../wailsjs/go/main/App";
import { Input, Select, Toggle } from "./form-controls";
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
import { HelpTip } from "./guide/help-tip";

export type SageAccount = { account: string; tiers: string };
export type SageConfig = {
  journalCode: string;
  accountLength: number;
  decimalComma: boolean;
  includeHeader: boolean;
  utf8: boolean;
  netPerEmployee: boolean;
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
  | "otherDeductions";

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
    else if (account && Number.isInteger(len) && len > 0 && account.length > len) errors[`acc-${row.key}`] = `Plus long que ${len} caractères.`;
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

export default function CompanySettingsPage({
  isAdmin,
  notify,
}: {
  isAdmin: boolean;
  notify: (message: string) => void;
}) {
  const [settings, setSettings] = useState<CompanySettings>(blankCompany);
  const [loading, setLoading] = useState(isNative());
  const [saving, setSaving] = useState(false);
  const [letterhead, setLetterhead] = useState<Letterhead>(blankLetterhead);
  // Never overwrite the stored letterhead (logo) when it could not be read.
  const [letterheadLoaded, setLetterheadLoaded] = useState(false);
  const errors = validateCompanySettings(settings);
  // The letterhead is saved with the company: its e-mail blocks the save too.
  const hasErrors = Object.keys(errors).length > 0 || (letterheadLoaded && checkEmail(letterhead.email).error !== "");

  useEffect(() => {
    if (!isNative()) return;
    GetCompanySettings()
      .then((value) => setSettings(normalize(value)))
      .catch((error) => notify(String(error).replace(/^Error:\s*/, "")))
      .finally(() => setLoading(false));
    GetLetterhead()
      .then((value) => {
        setLetterhead(normalizeLetterhead(value));
        setLetterheadLoaded(true);
      })
      .catch((error) => notify(`En-tête des documents : ${String(error).replace(/^Error:\s*/, "")}`));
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
        return { ...current, sage };
      });
      notify("Comptes CGNC par défaut rétablis · pensez à enregistrer");
    } catch (error) {
      notify(String(error).replace(/^Error:\s*/, ""));
    }
  }

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!isAdmin || hasErrors) return;
    setSaving(true);
    try {
      const payload = {
        ...normalizeCompanyIdentifiers(settings),
        sage: { ...settings.sage, journalCode: settings.sage.journalCode.trim().toUpperCase() },
      };
      if (isNative()) {
        setSettings(normalize(await SaveCompanySettings(payload as never)));
        if (letterheadLoaded) setLetterhead(normalizeLetterhead(await SaveLetterhead(letterhead as never)));
      }
      notify("Paramètres société enregistrés");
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
        Chargement des paramètres…
      </div>
    );

  const ro = !isAdmin;
  return (
    <form className="settings-page" onSubmit={save} noValidate>
      <div className="page-title">
        <div>
          <span className="eyebrow">CONFIGURATION</span>
          <h1>Paramètres société</h1>
          <p>Identité légale reprise sur les bulletins, attestations, déclarations et exports comptables.</p>
        </div>
        <div>
          <button className="button primary" type="submit" disabled={ro || saving || hasErrors}>
            {saving ? "Enregistrement…" : "Enregistrer"}
          </button>
        </div>
      </div>
      {ro && (
        <div className="banner" role="note">
          <div>
            <strong>Lecture seule</strong>
            <small>Seul un administrateur peut modifier les paramètres société.</small>
          </div>
        </div>
      )}

      <section className="panel settings-section">
        <header>
          <h2>Identité de l’entreprise</h2>
          <p>Raison sociale, identifiants fiscaux et coordonnées bancaires.</p>
        </header>
        <div className="settings-body">
          <fieldset disabled={ro} className="settings-grid">
            <Input label="Raison sociale" value={settings.name} set={set("name")} maxLength={120} error={errors.name} />
            <Input label="Adresse" value={settings.address} set={set("address")} maxLength={maLimits.address} error={errors.address} />
            <Input label="Ville" value={settings.city} set={set("city")} maxLength={maLimits.name} error={errors.city} />
            <Input label="ICE" hint="15 chiffres" value={settings.ice} set={set("ice")} inputMode="numeric" maxLength={maInputMax.ice} error={errors.ice} onBlur={normalizeOnBlur("ice")} />
            <Input label="Identifiant fiscal (IF)" hint="chiffres" value={settings.if} set={set("if")} inputMode="numeric" maxLength={maInputMax.if} error={errors.if} onBlur={normalizeOnBlur("if")} />
            <Input label="Registre de commerce (RC)" hint="n° + tribunal" value={settings.rc} set={set("rc")} maxLength={maLimits.rc} error={errors.rc} onBlur={normalizeOnBlur("rc")} />
            <Input label="Patente / Taxe professionnelle" hint="chiffres" value={settings.patente} set={set("patente")} inputMode="numeric" maxLength={maInputMax.taxePro} error={errors.patente} onBlur={normalizeOnBlur("patente")} />
            <Input label="N° affiliation CNSS" hint="7 chiffres" value={settings.affiliateCnss} set={set("affiliateCnss")} inputMode="numeric" maxLength={maInputMax.cnssAffiliate} error={errors.affiliateCnss} onBlur={normalizeOnBlur("affiliateCnss")} />
            <Input label="RIB émetteur" hint="24 chiffres" value={settings.rib} set={set("rib")} inputMode="numeric" maxLength={maInputMax.rib} error={errors.rib} onBlur={normalizeOnBlur("rib")} />
            <Input label="Banque" value={settings.bankName} set={set("bankName")} maxLength={maLimits.name} error={errors.bankName} />
            <Input label="Code participant (SIMT)" value={settings.participant} set={set("participant")} />
          </fieldset>
        </div>
      </section>

      <LetterheadSection
        value={letterhead}
        set={setLetterhead}
        company={settings}
        readOnly={ro || !letterheadLoaded}
        normalizeLogo={(dataURL) => NormalizeLogo(dataURL)}
        notify={notify}
      />

      <section className="panel settings-section">
        <header>
          <h2>Comptabilité Sage 100 i7</h2>
          <p>Paramètres de l’écriture de paie exportée (journal OD de salaires).</p>
          <HelpTip topic="sage" />
        </header>
        <div className="settings-body">
          <fieldset disabled={ro} className="settings-grid">
            <Input
              label="Code journal"
              value={settings.sage.journalCode}
              set={(v) => setSage("journalCode", v)}
              maxLength={6}
              error={errors.journalCode}
            />
            <Input
              label="Longueur des comptes"
              hint="caractères · 0 = tels que saisis"
              type="number"
              value={String(settings.sage.accountLength)}
              set={(v) => setSage("accountLength", Number(v))}
              error={errors.accountLength}
            />
            <Select label="Encodage" value={settings.sage.utf8 ? "utf8" : "ansi"} set={(v) => setSage("utf8", v === "utf8")}>
              <option value="ansi">ANSI / Windows-1252 (recommandé)</option>
              <option value="utf8">UTF-8</option>
            </Select>
            <Toggle label="Virgule décimale" hint="1234,56 au lieu de 1234.56" checked={settings.sage.decimalComma} set={(v) => setSage("decimalComma", v)} />
            <Toggle label="Ligne d’en-tête" hint="Noms de colonnes en 1ʳᵉ ligne" checked={settings.sage.includeHeader} set={(v) => setSage("includeHeader", v)} />
            <Toggle label="Net à payer par salarié" hint="Une ligne de crédit par collaborateur" checked={settings.sage.netPerEmployee} set={(v) => setSage("netPerEmployee", v)} />
          </fieldset>

          <div className="table-scroll">
            <table className="settings-accounts">
              <thead>
                <tr>
                  <th scope="col">Rubrique</th>
                  <th scope="col">Sens</th>
                  <th scope="col">Compte général</th>
                  <th scope="col">Compte tiers</th>
                </tr>
              </thead>
              <tbody>
                {sageAccountRows.map((row) => (
                  <tr key={row.key}>
                    <th scope="row">{row.label}</th>
                    <td>{row.side}</td>
                    <td>
                      <input
                        aria-label={`Compte général · ${row.label}`}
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
                        aria-label={`Compte tiers · ${row.label}`}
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
              Rétablir les comptes CGNC par défaut
            </button>
          </div>

          <aside className="settings-help" aria-label="Importer dans Sage 100 Comptabilité i7">
            <h3>Importer l’écriture dans Sage 100 Comptabilité i7</h3>
            <ol>
              <li>
                Dans Sage : <b>Fichier ▸ Import ▸ Format paramétrable</b>.
              </li>
              <li>
                Créez une fois un format <code>.ema</code> : type <i>Délimité</i>, délimiteur de champ <code>;</code>, jeu de caractères <b>ANSI</b>
                {settings.sage.includeHeader ? ", en ignorant la 1ʳᵉ ligne (en-tête)" : ""}.
              </li>
              <li>
                Colonnes dans cet ordre :{" "}
                <code>Journal;Date(JJMMAA);Pièce;Compte;Tiers;Section;Libellé;Sens;Montant;Débit;Crédit</code>
              </li>
              <li>
                Exportez la paie depuis <b>Exports bancaires ▸ Sage 100 Compta i7</b>, puis sélectionnez ce format et le fichier produit.
              </li>
              <li>Contrôlez l’équilibre du journal {settings.sage.journalCode || "OD"} avant validation.</li>
            </ol>
          </aside>
        </div>
      </section>
    </form>
  );
}
