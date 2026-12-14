// Command palette strings: French source + translatable keys (same scheme as
// rules/legal-catalog.ts: add `en` / `ar` objects to PALETTE_MESSAGES;
// missing keys fall back to French). Placeholders: {name}.
import { getLocale, type Locale } from "../i18n";

export const paletteFr = {
  "palette.trigger": "Rechercher…",
  "palette.triggerAria": "Recherche globale et commandes ({shortcut})",
  "palette.dialogAria": "Recherche globale",
  "palette.inputAria": "Rechercher un collaborateur, une page, une action",
  "palette.placeholder": "Collaborateur, matricule, CIN, page, action…",
  "palette.close": "Fermer",
  "palette.empty": "Aucun résultat pour « {query} ».",
  "palette.searching": "Recherche des collaborateurs…",
  "palette.searchError": "Recherche des collaborateurs indisponible : {error}",
  "palette.more": "Afficher plus de collaborateurs",
  "palette.hint": "↑ ↓ pour choisir · Entrée pour ouvrir · Échap pour fermer",
  "palette.resultCount": "{count} résultat(s)",

  "palette.group.recent": "Récents",
  "palette.group.employee": "Collaborateurs",
  "palette.group.action": "Actions",
  "palette.group.page": "Pages",
  "palette.group.period": "Mois de paie",
  "palette.group.site": "Sites",
  "palette.group.document": "Documents",
  "palette.group.setting": "Paramètres",
  "palette.group.guide": "Guide",

  "palette.action.newEmployee": "Nouveau collaborateur",
  "palette.action.preparePayroll": "Préparer la paie {ofMonth}",
  "palette.action.newPeriod": "Créer un nouveau mois de paie",
  "palette.action.exportCnss": "Exporter CNSS (déclaration e-BDS)",
  "palette.action.bankTransfer": "Exporter les virements de salaires",
  "palette.action.darkMode": "Basculer en mode sombre",
  "palette.action.lightMode": "Basculer en mode clair",
  "palette.action.openEmployee": "Ouvrir la fiche de {name}",
  "palette.action.tour": "Visite guidée : {page}",

  "palette.detail.page": "Page",
  "palette.detail.siteSelect": "Filtrer l’application sur ce site",
  "palette.detail.periodOpen": "Ouvrir ce mois",
  "palette.detail.closed": "clôturé",
  "palette.detail.draft": "brouillon",
  "palette.detail.helpArticle": "Article du centre d’aide",

  "palette.doc.attestationTravail": "Attestation de travail",
  "palette.doc.attestationSalaire": "Attestation de salaire",
  "palette.doc.certificatTravail": "Certificat de travail",
  "palette.doc.soldeToutCompte": "Reçu pour solde de tout compte",
  "palette.doc.payslips": "Bulletins de paie",
  "palette.doc.livre": "Livre de paie",
  "palette.doc.bds": "Déclaration CNSS e-BDS",
  "palette.doc.signature": "Signature électronique de documents",
} as const;

export type PaletteKey = keyof typeof paletteFr;

export const PALETTE_MESSAGES: Partial<Record<Locale, Partial<Record<PaletteKey, string>>>> = { fr: paletteFr };

export function pt(key: PaletteKey, params?: Record<string, string | number>): string {
  const text = PALETTE_MESSAGES[getLocale()]?.[key] ?? paletteFr[key];
  if (!params) return text;
  return text.replace(/\{(\w+)\}/g, (match, name: string) => (name in params ? String(params[name]) : match));
}
