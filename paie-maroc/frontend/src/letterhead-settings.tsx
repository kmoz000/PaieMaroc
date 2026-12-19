// En-tête des documents (logo, coordonnées, pied de page légal) — section of
// Paramètres société. Stored apart from the company settings (GetLetterhead /
// SaveLetterhead), included in backups.
import { Suspense, lazy, useState } from "react";
import type { ChangeEvent } from "react";
import type { Frames } from "./template-editor/frames";
import { Input, Select, Toggle } from "./form-controls";
import { checkEmail, maLimits } from "./ma-validation";
import "./document-output.css";
import { t } from "./i18n";
import { translateError } from "./i18n/errors";
import { DocumentAssets, type NormalizeAsset } from "./letterhead-assets";

export type Letterhead = {
  logoPng: string;
  logoPosition: string;
  tagline: string;
  legalForm: string;
  capital: string;
  phone: string;
  email: string;
  website: string;
  footerLine: string;
  hideFooter: boolean;
  onPayslips: boolean;
  /** Designed header/footer (« En-tête et pied de page » editor); replaces the classic one when enabled. */
  layout?: Frames | null;
  /** Company stamp (« cachet »), base64 PNG with a transparent background. */
  stampPng?: string;
  /** Authorised signatures; the first one is the default signatory. */
  signatories?: Signatory[];
};

export type Signatory = { id: string; name: string; title: string; imagePng: string };

const HeaderFooterEditor = lazy(() => import("./template-editor/header-footer-editor"));

export const blankLetterhead: Letterhead = {
  logoPng: "",
  logoPosition: "left",
  tagline: "",
  legalForm: "",
  capital: "",
  phone: "",
  email: "",
  website: "",
  footerLine: "",
  hideFooter: false,
  onPayslips: false,
  stampPng: "",
  signatories: [],
};

export function normalizeLetterhead(raw: unknown): Letterhead {
  const value = (raw ?? {}) as Partial<Letterhead>;
  return {
    ...blankLetterhead,
    ...value,
    logoPosition: value.logoPosition || "left",
    stampPng: value.stampPng || "",
    signatories: Array.isArray(value.signatories) ? value.signatories : [],
  };
}

export const MAX_LOGO_BYTES = 2 * 1024 * 1024;

type CompanyIdentity = { name: string; address: string; city: string; ice: string; if: string; rc: string; patente: string; affiliateCnss: string };

/** Legal footer, same order as the backend (hrdocs.FooterLine). */
export function footerLine(company: CompanyIdentity, letterhead: Letterhead): string {
  if (letterhead.footerLine.trim()) return letterhead.footerLine.trim();
  const capital = letterhead.capital.trim();
  const formattedCapital = /^\d[\d\s]*$/.test(capital)
    ? `${Number(capital.replace(/\s/g, "")).toLocaleString("fr-FR").replace(/[  ]/g, " ")} MAD`
    : capital;
  const address = [company.address.trim(), company.city.trim()].filter(Boolean).join(", ");
  return [
    company.name,
    letterhead.legalForm,
    formattedCapital && t("lh.auCapitalDe", { formattedCapital }),
    company.rc && `RC ${company.rc}`,
    company.if && `IF ${company.if}`,
    company.ice && `ICE ${company.ice}`,
    company.affiliateCnss && `CNSS ${company.affiliateCnss}`,
    company.patente && `Patente ${company.patente}`,
    address,
  ]
    .map((part) => (part || "").trim())
    .filter(Boolean)
    .join(" · ");
}

/** Rasterises an SVG file to a PNG data URL (max 600 px) in the browser. */
async function svgToPNG(file: File): Promise<string> {
  const url = URL.createObjectURL(file);
  try {
    const image = new Image();
    await new Promise<void>((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error("SVG illisible"));
      image.src = url;
    });
    const width = image.naturalWidth || 600;
    const height = image.naturalHeight || 300;
    const scale = 600 / Math.max(width, height);
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(width * scale));
    canvas.height = Math.max(1, Math.round(height * scale));
    const context = canvas.getContext("2d");
    if (!context) throw new Error("Canvas indisponible");
    context.drawImage(image, 0, 0, canvas.width, canvas.height);
    return canvas.toDataURL("image/png");
  } finally {
    URL.revokeObjectURL(url);
  }
}

function readDataURL(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error("Lecture du fichier impossible"));
    reader.readAsDataURL(file);
  });
}

export function LetterheadSection({
  value,
  set,
  company,
  readOnly,
  normalizeLogo,
  normalizeAsset,
  notify,
}: {
  value: Letterhead;
  set: (next: Letterhead) => void;
  company: CompanyIdentity;
  readOnly: boolean;
  normalizeLogo: (dataURL: string) => Promise<string>;
  normalizeAsset: NormalizeAsset;
  notify: (message: string) => void;
}) {
  const [loadingLogo, setLoadingLogo] = useState(false);
  const [designing, setDesigning] = useState(false);
  const field = <K extends keyof Letterhead>(key: K) => (next: Letterhead[K]) => set({ ...value, [key]: next });

  async function pickLogo(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    if (file.size > MAX_LOGO_BYTES) return notify(t("lh.logoTropVolumineux2Mo"));
    if (!/^image\/(png|jpeg|svg\+xml)$/.test(file.type)) return notify(t("lh.formatAcceptePngJpegOu"));
    setLoadingLogo(true);
    try {
      const dataURL = file.type === "image/svg+xml" ? await svgToPNG(file) : await readDataURL(file);
      set({ ...value, logoPng: await normalizeLogo(dataURL) });
      notify(t("lh.logoPretPensezAEnregistrer"));
    } catch (error) {
      // The previous logo stays; never an empty message.
      notify(translateError(error));
    } finally {
      setLoadingLogo(false);
    }
  }

  const footer = footerLine(company, value);
  const contacts = [value.phone && `Tél. ${value.phone}`, value.email, value.website].filter(Boolean).join(" · ");
  return (
    <section className="panel settings-section settings-wide">
      <header>
        <h2>{t("lh.enTeteDesDocuments")}</h2>
        <p>{t("lh.logoCoordonneesEtPiedDe")}</p>
      </header>
      <div className="settings-body letterhead-settings">
        <fieldset disabled={readOnly} className="settings-grid">
          <div className="letterhead-logo-field">
            <span className="letterhead-label">{t("lh.logo")}</span>
            <div className="letterhead-logo-row">
              {value.logoPng ? (
                <img className="letterhead-logo-thumb" alt="Logo de la société" src={`data:image/png;base64,${value.logoPng}`} />
              ) : (
                <span className="letterhead-logo-empty">{t("lh.aucunLogo")}</span>
              )}
              <label className={`button secondary letterhead-upload${loadingLogo ? " is-busy" : ""}`} aria-busy={loadingLogo || undefined}>
                <span className="busy-content" aria-hidden={loadingLogo || undefined}>
                  {value.logoPng ? t("lh.remplacer") : t("lh.choisirUnLogo")}
                </span>
                {loadingLogo && <span className="visually-hidden" role="status">{t("lh.traitement")}</span>}
                <input type="file" accept="image/png,image/jpeg,image/svg+xml" onChange={pickLogo} hidden aria-label={t("lh.fichierDuLogo")} />
              </label>
              {value.logoPng && (
                <button type="button" className="button secondary" onClick={() => set({ ...value, logoPng: "" })}>
                  {t("lh.retirer")}
                </button>
              )}
            </div>
            <small className="field-hint">{t("lh.pngJpegOuSvg2")}</small>
          </div>
          <Select label={t("lh.positionDuLogo")} value={value.logoPosition} set={field("logoPosition")}>
            <option value="left">{t("lh.aGaucheDuNom")}</option>
            <option value="center">{t("lh.centreAuDessusDuNom")}</option>
          </Select>
          <Input label={t("lh.sloganActivite")} value={value.tagline} set={field("tagline")} placeholder={t("lh.exHotellerieRestauration")} />
          <Input label={t("lh.formeJuridique")} value={value.legalForm} set={field("legalForm")} placeholder={t("lh.sarlSaSarlAu")} />
          <Input label={t("lh.capitalSocial")} hint={t("lh.enDirhams")} value={value.capital} set={field("capital")} inputMode="numeric" />
          <Input label={t("field.phone")} value={value.phone} set={field("phone")} maxLength={120} />
          <Input label={t("field.email")} type="email" inputMode="email" value={value.email} set={field("email")} maxLength={maLimits.email} error={checkEmail(value.email).error || undefined} />
          <Input label={t("lh.siteWeb")} value={value.website} set={field("website")} />
          <Input label={t("lh.piedDePagePersonnalise")} hint="vide = ligne légale automatique" value={value.footerLine} set={field("footerLine")} />
          <Toggle label={t("lh.afficherLePiedDePage")} checked={!value.hideFooter} set={(on) => set({ ...value, hideFooter: !on })} />
          <Toggle label={t("lh.enTeteSurLesBulletins")} checked={value.onPayslips} set={field("onPayslips")} />
        </fieldset>
        <figure className="letterhead-preview" aria-label={t("lh.apercuDeLenTete")}>
          <div className={`letterhead-sheet ${value.logoPosition === "center" ? "is-center" : ""}`}>
            {value.logoPng && <img alt="" src={`data:image/png;base64,${value.logoPng}`} />}
            <div>
              <strong>{company.name || t("wizard.companyName")}</strong>
              {value.tagline && <em>{value.tagline}</em>}
              <span>{[company.address, company.city].filter(Boolean).join(" — ")}</span>
              {contacts && <span>{contacts}</span>}
            </div>
          </div>
          {!value.hideFooter && <footer className="letterhead-sheet-foot">{footer}</footer>}
          <figcaption>{t("lh.apercuLePdfUtiliseHelvetica")}</figcaption>
        </figure>
      </div>
      <DocumentAssets value={value} set={set} readOnly={readOnly} normalizeAsset={normalizeAsset} notify={notify} />
      <div className="letterhead-designer">
        <div>
          <strong>{t("lh.enTeteEtPiedDe")}</strong>
          <p>
            {t("lh.editorNote")}
          </p>
        </div>
        <div className="letterhead-designer-actions">
          <span className={`status${value.layout?.enabled ? " on" : ""}`}>{value.layout?.enabled ? "Activé" : value.layout ? "Désactivé" : "Non configuré"}</span>
          <button type="button" className="button secondary" disabled={readOnly} onClick={() => setDesigning(true)}>
            {t("lh.ouvrirLediteur")}
          </button>
        </div>
      </div>
      {designing && (
        <Suspense fallback={null}>
          <HeaderFooterEditor
            letterhead={value}
            company={company}
            legalLine={footerLine(company, value)}
            close={() => setDesigning(false)}
            saved={(next) => {
              set(normalizeLetterhead(next));
              notify(t("lh.enTeteEtPiedDe2"));
            }}
          />
        </Suspense>
      )}
    </section>
  );
}
