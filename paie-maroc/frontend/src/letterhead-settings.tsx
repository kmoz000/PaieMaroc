// En-tête des documents (logo, coordonnées, pied de page légal) — section of
// Paramètres société. Stored apart from the company settings (GetLetterhead /
// SaveLetterhead), included in backups.
import { useState } from "react";
import type { ChangeEvent } from "react";
import { Input, Select, Toggle } from "./form-controls";
import { checkEmail, maLimits } from "./ma-validation";
import "./document-output.css";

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
};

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
};

export function normalizeLetterhead(raw: unknown): Letterhead {
  const value = (raw ?? {}) as Partial<Letterhead>;
  return { ...blankLetterhead, ...value, logoPosition: value.logoPosition || "left" };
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
    formattedCapital && `au capital de ${formattedCapital}`,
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
  notify,
}: {
  value: Letterhead;
  set: (next: Letterhead) => void;
  company: CompanyIdentity;
  readOnly: boolean;
  normalizeLogo: (dataURL: string) => Promise<string>;
  notify: (message: string) => void;
}) {
  const [loadingLogo, setLoadingLogo] = useState(false);
  const field = <K extends keyof Letterhead>(key: K) => (next: Letterhead[K]) => set({ ...value, [key]: next });

  async function pickLogo(event: ChangeEvent<HTMLInputElement>) {
    const file = event.target.files?.[0];
    event.target.value = "";
    if (!file) return;
    if (file.size > MAX_LOGO_BYTES) return notify("Logo trop volumineux (2 Mo maximum).");
    if (!/^image\/(png|jpeg|svg\+xml)$/.test(file.type)) return notify("Format accepté : PNG, JPEG ou SVG.");
    setLoadingLogo(true);
    try {
      const dataURL = file.type === "image/svg+xml" ? await svgToPNG(file) : await readDataURL(file);
      set({ ...value, logoPng: await normalizeLogo(dataURL) });
      notify("Logo prêt · pensez à enregistrer");
    } catch (error) {
      notify(String(error).replace(/^Error:\s*/, ""));
    } finally {
      setLoadingLogo(false);
    }
  }

  const footer = footerLine(company, value);
  const contacts = [value.phone && `Tél. ${value.phone}`, value.email, value.website].filter(Boolean).join(" · ");
  return (
    <section className="panel settings-section">
      <header>
        <h2>En-tête des documents</h2>
        <p>Logo, coordonnées et pied de page légal imprimés sur les attestations, certificats et reçus (et, en option, sur les bulletins).</p>
      </header>
      <div className="settings-body letterhead-settings">
        <fieldset disabled={readOnly} className="settings-grid">
          <div className="letterhead-logo-field">
            <span className="letterhead-label">Logo</span>
            <div className="letterhead-logo-row">
              {value.logoPng ? (
                <img className="letterhead-logo-thumb" alt="Logo de la société" src={`data:image/png;base64,${value.logoPng}`} />
              ) : (
                <span className="letterhead-logo-empty">Aucun logo</span>
              )}
              <label className="button secondary letterhead-upload">
                {loadingLogo ? "Traitement…" : value.logoPng ? "Remplacer…" : "Choisir un logo…"}
                <input type="file" accept="image/png,image/jpeg,image/svg+xml" onChange={pickLogo} hidden aria-label="Fichier du logo" />
              </label>
              {value.logoPng && (
                <button type="button" className="button secondary" onClick={() => set({ ...value, logoPng: "" })}>
                  Retirer
                </button>
              )}
            </div>
            <small className="field-hint">PNG, JPEG ou SVG · 2 Mo maximum · redimensionné à 600 px.</small>
          </div>
          <Select label="Position du logo" value={value.logoPosition} set={field("logoPosition")}>
            <option value="left">À gauche du nom</option>
            <option value="center">Centré au-dessus du nom</option>
          </Select>
          <Input label="Slogan / activité" value={value.tagline} set={field("tagline")} placeholder="ex. Hôtellerie & restauration" />
          <Input label="Forme juridique" value={value.legalForm} set={field("legalForm")} placeholder="SARL, SA, SARL AU…" />
          <Input label="Capital social" hint="en dirhams" value={value.capital} set={field("capital")} inputMode="numeric" />
          <Input label="Téléphone" value={value.phone} set={field("phone")} maxLength={120} />
          <Input label="E-mail" type="email" inputMode="email" value={value.email} set={field("email")} maxLength={maLimits.email} error={checkEmail(value.email).error || undefined} />
          <Input label="Site web" value={value.website} set={field("website")} />
          <Input label="Pied de page personnalisé" hint="vide = ligne légale automatique" value={value.footerLine} set={field("footerLine")} />
          <Toggle label="Afficher le pied de page légal" checked={!value.hideFooter} set={(on) => set({ ...value, hideFooter: !on })} />
          <Toggle label="En-tête sur les bulletins de paie" checked={value.onPayslips} set={field("onPayslips")} />
        </fieldset>
        <figure className="letterhead-preview" aria-label="Aperçu de l’en-tête">
          <div className={`letterhead-sheet ${value.logoPosition === "center" ? "is-center" : ""}`}>
            {value.logoPng && <img alt="" src={`data:image/png;base64,${value.logoPng}`} />}
            <div>
              <strong>{company.name || "Raison sociale"}</strong>
              {value.tagline && <em>{value.tagline}</em>}
              <span>{[company.address, company.city].filter(Boolean).join(" — ")}</span>
              {contacts && <span>{contacts}</span>}
            </div>
          </div>
          {!value.hideFooter && <footer className="letterhead-sheet-foot">{footer}</footer>}
          <figcaption>Aperçu (le PDF utilise Helvetica, 14 pt pour la raison sociale, 7,5 pt pour le pied de page).</figcaption>
        </figure>
      </div>
    </section>
  );
}
