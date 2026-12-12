// Screenshot manifest. `source` is the capture name (without the
// --<size>-<theme>.png suffix) in the screenshot folder given to
// scripts/images.mjs (default: $TMPDIR/design-review/after). Re-run
// `npm run images` after new captures (e.g. once the app shows the new name)
// to regenerate the site images and the Microsoft Store screenshots.

export const SHOTS = {
  overview: {
    source: "01-overview",
    alt: "Tableau de bord : effectif, masse salariale, coût employeur, net versé et IR du mois, avec graphique d’évolution.",
    caption: "Vue d’ensemble : masse salariale, coût employeur, IR et évolution sur 12 mois.",
    store: { fr: "Tableau de bord RH et paie", en: "HR & payroll dashboard" },
  },
  payroll: {
    source: "03-payroll",
    alt: "Écran « Préparer la paie » : liste des collaborateurs du mois avec jours, brut, retenues et net.",
    caption: "Préparer la paie : saisie mensuelle, contrôles et net à payer par collaborateur.",
    store: { fr: "Préparation de la paie mensuelle", en: "Monthly payroll preparation" },
  },
  payslip: {
    source: "02d-payslip-dialog",
    alt: "Bulletin de paie détaillé : salaire de base, cotisations CNSS et AMO, IR, cumuls annuels et net à payer.",
    caption: "Bulletin de paie complet avec part salariale, part patronale et cumuls annuels.",
    store: { fr: "Bulletin de paie détaillé", en: "Detailed payslip" },
  },
  cnss: {
    source: "05-cnss",
    alt: "Assistant de déclaration CNSS e-BDS : période, préétabli, contrôles, entrants détectés et blocages.",
    caption: "Déclaration CNSS e-BDS générée depuis le préétabli, avec contrôles avant remise.",
    store: { fr: "Déclaration CNSS e-BDS contrôlée", en: "Validated CNSS e-BDS filing" },
  },
  exports: {
    source: "06-exports",
    alt: "Exports bancaires : remise SIMT 500, CSV universel, ISO 20022, bordereau CNSS, Sage 100 i7 et livre de paie.",
    caption: "Virements de masse SIMT 500 et ISO 20022, OD Sage 100 i7 et livre de paie.",
    store: { fr: "Virements bancaires et exports comptables", en: "Bank transfers & accounting exports" },
  },
  navette: {
    source: "07b-navette",
    alt: "État navette mensuel : grille de présence par collaborateur et par jour avec codes d’absence.",
    caption: "État navette et journal de pointage, alimentés par vos pointeuses ZKTeco.",
    store: { fr: "Navette et pointage ZKTeco", en: "Attendance sheet & ZKTeco time clocks" },
  },
  templates: {
    // Word-like editor capture only exists at 1366x768, light theme.
    dir: "after2",
    source: "13-templates",
    sizes: [1366],
    themes: ["light"],
    alt: "Éditeur de modèles de documents RH façon traitement de texte, avec champs de fusion.",
    caption: "Éditeur de modèles façon Word : attestations, certificats, reçus pour solde de tout compte.",
    store: { fr: "Documents RH et éditeur de modèles", en: "HR documents & template editor" },
  },
  sites: {
    source: "09-sites",
    alt: "Écran Multi-sites et synchronisation : établissements, codes de site et réglages du tunnel.",
    caption: "Multi-sites : siège et établissements synchronisés par un relais chiffré de bout en bout.",
    store: { fr: "Multi-sites et synchronisation chiffrée", en: "Multi-site encrypted sync" },
  },
};

// Defaults: captures at 1366x768 and 1920x1080, light and dark, in "after".
export const shotWidths = (s) => [800, ...(s.sizes ?? [1366, 1920])];
export const shotThemes = (s) => s.themes ?? ["light", "dark"];

// Order used for the Microsoft Store screenshots (max 10).
export const STORE_ORDER = ["overview", "payroll", "payslip", "cnss", "exports", "navette", "templates", "sites"];
