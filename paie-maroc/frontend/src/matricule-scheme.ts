// Matricule numbering scheme: mirror of internal/store/matricule.go for the
// live example in Paramètres. The server allocates the real number.

export type MatriculeScheme = {
  mode: "auto" | "manual" | string;
  prefix: string;
  separator: string;
  siteSegment: boolean;
  siteCodes: Record<string, string>;
  installationCode: string;
  yearSegment: boolean;
  width: number;
  start: number;
  allowEdit: boolean;
};

export const defaultMatriculeScheme: MatriculeScheme = {
  mode: "auto",
  prefix: "EMP",
  separator: "-",
  siteSegment: false,
  siteCodes: {},
  installationCode: "",
  yearSegment: false,
  width: 4,
  start: 1,
  allowEdit: true,
};

export const matriculeSeparators: [string, string][] = [
  ["-", "Tiret ( - )"],
  ["/", "Barre ( / )"],
  [".", "Point ( . )"],
  ["_", "Soulignement ( _ )"],
  ["", "Aucun"],
];

export function normalizeMatriculeScheme(raw: unknown): MatriculeScheme {
  const value = (raw ?? {}) as Partial<MatriculeScheme>;
  return {
    ...defaultMatriculeScheme,
    ...value,
    siteCodes: { ...(value.siteCodes ?? {}) },
    prefix: value.prefix ?? defaultMatriculeScheme.prefix,
    separator: value.separator ?? defaultMatriculeScheme.separator,
    installationCode: value.installationCode ?? "",
  };
}

/** Everything before the number, separator included. */
export function renderMatriculePrefix(scheme: MatriculeScheme, siteId: string, year: number): string {
  const site = (siteId || "SITE-01").trim().toUpperCase();
  const segments: string[] = [];
  if (scheme.prefix.trim()) segments.push(scheme.prefix.trim().toUpperCase());
  if (scheme.siteSegment) segments.push((scheme.siteCodes[site] || site).toUpperCase());
  if (scheme.installationCode.trim()) segments.push(scheme.installationCode.trim().toUpperCase());
  if (scheme.yearSegment) segments.push(String(year));
  return segments.length ? segments.join(scheme.separator) + scheme.separator : "";
}

export function renderMatricule(scheme: MatriculeScheme, siteId: string, year: number, n: number): string {
  const width = Math.min(9, Math.max(1, Math.trunc(scheme.width) || 1));
  return renderMatriculePrefix(scheme, siteId, year) + String(Math.max(0, Math.trunc(n))).padStart(width, "0");
}

const prefixPattern = /^(?:[A-Z0-9][A-Z0-9._/-]{0,11})?$/;
const sitePattern = /^[A-Z0-9][A-Z0-9._/-]{0,11}$/;
const idPattern = /^[A-Za-z0-9][A-Za-z0-9._/-]{0,31}$/;

/** Field → message, same rules as MatriculeScheme.Validate (Go). */
export function validateMatriculeScheme(scheme: MatriculeScheme, siteIds: string[] = []): Partial<Record<string, string>> {
  const errors: Partial<Record<string, string>> = {};
  if (!prefixPattern.test(scheme.prefix.trim().toUpperCase()))
    errors.prefix = "12 caractères au plus (A–Z, 0–9, . _ / -), en commençant par une lettre ou un chiffre.";
  if (!/^[A-Z0-9]{0,6}$/.test(scheme.installationCode.trim().toUpperCase()))
    errors.installationCode = "6 lettres ou chiffres au plus.";
  for (const [site, code] of Object.entries(scheme.siteCodes))
    if (code.trim() && !sitePattern.test(code.trim().toUpperCase())) errors[`site:${site}`] = "12 caractères au plus : A–Z, 0–9, . _ / -";
  if (!Number.isInteger(scheme.width) || scheme.width < 1 || scheme.width > 9) errors.width = "Entre 1 et 9 chiffres.";
  if (!Number.isInteger(scheme.start) || scheme.start < 1 || scheme.start > 999_999_999) errors.start = "Entre 1 et 999 999 999.";
  if (scheme.mode === "auto" && !errors.prefix && !errors.installationCode) {
    const year = new Date().getFullYear();
    for (const site of siteIds.length ? siteIds : ["SITE-01"]) {
      const sample = renderMatricule(scheme, site, year, Math.max(scheme.start, 1));
      if (!idPattern.test(sample)) {
        errors.preview = `« ${sample} » dépasse 32 caractères ou commence par un séparateur : raccourcissez le préfixe ou le code site.`;
        break;
      }
    }
  }
  return errors;
}
