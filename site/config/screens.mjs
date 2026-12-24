// Screens manifest — the ONLY file to edit when new app captures arrive.
//
// Each screen: capture `source` name in the capture folder given to
// scripts/images.mjs (default $TMPDIR/design-review/<dir ?? "after">/), named
// <source>--<W>x<H>-<theme>.png; available `sizes` (default 1366 and 1920) and
// `themes` (default light + dark); alt text, caption, Store captions, and
// `hotspots`: numbered markers at x/y in % of the image (0–100, origin top-left)
// with a short title and explanation. After changing captures run
// `npm run images`, then `npm run build`.
//
// TABS drives the interactive feature explorer (home and /fonctionnalites/).

export const SCREENS = {
  overview: {
    source: "01-overview",
    alt: "Tableau de bord : effectif, masse salariale, coût employeur, net versé et IR du mois, avec graphique d’évolution.",
    caption: "Vue d’ensemble : masse salariale, coût employeur, IR et évolution sur 12 mois.",
    store: { fr: "Tableau de bord RH et paie", en: "HR & payroll dashboard" },
    hotspots: [
      { x: 64, y: 7, title: "Filtre par site", text: "Consolidez tous les établissements ou isolez un site en un clic." },
      { x: 31, y: 27, title: "Indicateurs du mois", text: "Effectif payé, masse salariale brute, net versé, IR et salaire moyen / médian." },
      { x: 85, y: 32, title: "Coût employeur", text: "Coût total avec le détail des charges patronales (CNSS, AMO, allocations familiales, TFP)." },
      { x: 88, y: 20, title: "Période d’analyse", text: "Évolution sur 6, 12 ou 24 mois, à partir des mois clôturés." },
      { x: 45, y: 68, title: "Évolution du coût", text: "Net, IR, cotisations salariales et patronales, mois par mois." },
      { x: 84, y: 64, title: "Répartition du coût", text: "Part du net, de l’IR et des cotisations dans le coût employeur." },
    ],
  },
  payroll: {
    source: "03-payroll",
    alt: "Écran « Préparer la paie » : liste des collaborateurs du mois avec jours, brut, retenues et net.",
    caption: "Préparer la paie : saisie mensuelle, contrôles et net à payer par collaborateur.",
    store: { fr: "Préparation de la paie mensuelle", en: "Monthly payroll preparation" },
    hotspots: [
      { x: 78, y: 7, title: "Mois en cours", text: "Chaque mois reprend le précédent ; il reste en brouillon jusqu’à sa clôture." },
      { x: 28, y: 27, title: "Totaux en direct", text: "Net à payer, masse salariale et charges employeur recalculés à chaque saisie." },
      { x: 83, y: 43, title: "Import CSV", text: "Import par lots de 5 000 lignes, clés CNSS contrôlées." },
      { x: 85, y: 55, title: "Contrôle par salarié", text: "Chaque ligne est validée avant d’être marquée « Prêt »." },
      { x: 92, y: 55, title: "Bulletin", text: "Le bulletin détaillé du salarié, imprimable en A4." },
      { x: 92, y: 19, title: "Clôture réversible", text: "Clôturer fige le mois (instantané) ; un administrateur peut le rouvrir." },
    ],
  },
  payslip: {
    source: "02d-payslip-dialog",
    alt: "Bulletin de paie détaillé : salaire de base, prime d’ancienneté, cotisations CNSS et AMO, IR avec deux personnes à charge.",
    caption: "Bulletin de paie complet avec part salariale, part patronale et cumuls annuels.",
    store: { fr: "Bulletin de paie détaillé", en: "Detailed payslip" },
    hotspots: [
      { x: 22, y: 21, title: "En-tête société", text: "Raison sociale, adresse, n° CNSS et ICE issus des paramètres société." },
      { x: 50, y: 38, title: "Fiche salarié", text: "CNSS, CIN, contrat, banque, situation familiale et personnes à charge." },
      { x: 20, y: 57, title: "Prime d’ancienneté", text: "Taux selon les années de service (5 % à 25 %), appliqué automatiquement." },
      { x: 60, y: 72, title: "Cotisations", text: "CNSS 4,48 % / 8,98 % plafonnée à 6 000 MAD, AMO 2,26 % / 4,11 %, AF 6,40 %, TFP 1,60 %." },
      { x: 45, y: 87, title: "IR 2026", text: "Frais professionnels, net imposable, barème annuel et réduction pour charges de famille." },
      { x: 88, y: 93, title: "PDF ou impression", text: "Bulletin A4 avec cumuls annuels et net à payer, calculé en centimes entiers." },
    ],
  },
  cnss: {
    source: "05-cnss",
    alt: "Assistant de déclaration CNSS e-BDS : période, préétabli, contrôles, entrants détectés et blocages.",
    caption: "Déclaration CNSS e-BDS générée depuis le préétabli, avec contrôles avant remise.",
    store: { fr: "Déclaration CNSS e-BDS contrôlée", en: "Validated CNSS e-BDS filing" },
    hotspots: [
      { x: 91, y: 49, title: "État du contrôle", text: "La déclaration n’est générée que si tous les contrôles passent." },
      { x: 28, y: 64, title: "Période enregistrée", text: "Les jours et salaires viennent directement du mois actif." },
      { x: 28, y: 78, title: "Préétabli CNSS", text: "Un seul fichier à fournir : le préétabli Damancom du mois (A00–A03)." },
      { x: 71, y: 65, title: "Salariés et entrants", text: "Les nouveaux salariés absents du préétabli deviennent des entrants B04." },
      { x: 56, y: 76, title: "Alertes", text: "Entrants sans immatriculation, période modifiable, salariés manquants : tout est signalé." },
      { x: 28, y: 93, title: "Fichier BDS", text: "Fichier B00–B06 de 260 caractères par ligne, prêt pour Damancom." },
    ],
  },
  exports: {
    source: "06-exports",
    alt: "Exports bancaires : remise SIMT 500, CSV universel, ISO 20022, bordereau CNSS, Sage 100 i7 et livre de paie.",
    caption: "Virements de masse SIMT 500 et ISO 20022, OD Sage 100 i7 et livre de paie.",
    store: { fr: "Virements bancaires et exports comptables", en: "Bank transfers & accounting exports" },
    hotspots: [
      { x: 33, y: 56, title: "SIMT 500", text: "Enregistrements de 500 caractères, archive ZIP découpée à 99 999 opérations." },
      { x: 84, y: 56, title: "ISO 20022", text: "Virement pain.001.001.03, à faire valider par votre banque." },
      { x: 33, y: 65, title: "Bordereau CNSS", text: "Récapitulatif de contrôle des cotisations du mois." },
      { x: 59, y: 65, title: "Sage 100 Comptabilité i7", text: "OD de paie selon votre plan de comptes, à importer dans Sage." },
      { x: 84, y: 65, title: "Livre de paie", text: "Rubriques × salariés pour le mois, conforme à l’art. 370." },
      { x: 33, y: 75, title: "Contrôler et exporter", text: "Totaux et RIB vérifiés avant l’écriture du fichier." },
    ],
  },
  navette: {
    source: "07b-navette",
    alt: "État navette mensuel : grille de présence par collaborateur et par jour avec codes d’absence.",
    caption: "État navette et journal de pointage, alimentés par vos pointeuses ZKTeco.",
    store: { fr: "Navette et pointage ZKTeco", en: "Attendance sheet & ZKTeco time clocks" },
    hotspots: [
      { x: 92, y: 17, title: "Pointeuses ZKTeco", text: "Synchronisation des pointages (Standalone, PUSH/ADMS, MB10-VL)." },
      { x: 55, y: 26, title: "Collecte → Paie", text: "Pointages bruts, contrôle, validation, puis report dans la paie." },
      { x: 44, y: 51, title: "Appliquer à la paie", text: "Les jours de la navette alimentent directement le mois en cours." },
      { x: 40, y: 57, title: "Codes de présence", text: "Présent, repos, récupération, congé, férié, maladie, absence…" },
      { x: 43, y: 74, title: "Saisie rapide", text: "Glisser pour sélectionner, une lettre pour saisir, copier-coller depuis Excel." },
    ],
  },
  templates: {
    source: "13-templates",
    alt: "Éditeur de modèles de documents RH façon traitement de texte, avec champs de fusion.",
    caption: "Éditeur de modèles façon Word : attestations, certificats, reçus pour solde de tout compte.",
    store: { fr: "Documents RH et éditeur de modèles", en: "HR documents & template editor" },
    hotspots: [
      { x: 25, y: 38, title: "Modèles", text: "Attestation de travail, de salaire, certificat de travail, solde de tout compte." },
      { x: 50, y: 43, title: "Mise en forme", text: "Polices, styles, alignements et interlignes, comme dans un traitement de texte." },
      { x: 52, y: 75, title: "Champs de fusion", text: "Les données du salarié et de la société sont insérées automatiquement." },
      { x: 88, y: 75, title: "Liste des champs", text: "CIN, CNSS, poste, date d’embauche, salaire, ancienneté…" },
      { x: 79, y: 25, title: "Import .docx et aperçu", text: "Reprenez vos modèles Word et prévisualisez-les avec un vrai salarié." },
    ],
  },
  sites: {
    source: "09-sites",
    alt: "Écran Multi-sites et synchronisation : quatre établissements avec leur couleur, codes de site et formulaire de nouveau site.",
    caption: "Multi-sites : siège et établissements synchronisés par un relais chiffré de bout en bout.",
    store: { fr: "Multi-sites et synchronisation chiffrée", en: "Multi-site encrypted sync" },
    hotspots: [
      { x: 26, y: 30, title: "Établissements", text: "Siège, sites et postes jumeaux d’un même groupe, chacun avec sa couleur." },
      { x: 34, y: 39, title: "Statut par site", text: "Local ou synchronisé, avec le n° CNSS de l’établissement." },
      { x: 86, y: 33, title: "Nouveau site", text: "Code, nom, adresse et n° d’affilié CNSS propres à chaque site." },
      { x: 85, y: 80, title: "Pointeuses distantes", text: "Accès par tunnel WireGuard en espace utilisateur, sans route système." },
    ],
  },
};

// Feature explorer tabs: label, short intro, and the screens shown in the tab.
export const TABS = [
  { id: "paie", label: "Paie", title: "Préparer la paie du mois", intro: "Reprise du mois précédent, saisie rapide, contrôles et clôture réversible.", screens: ["payroll"] },
  { id: "bulletins", label: "Bulletins", title: "Des bulletins complets et justes", intro: "Parts salariale et patronale, IR au barème de l’année, cumuls annuels, deux bulletins par feuille A4 ou PDF.", screens: ["payslip"] },
  { id: "navette", label: "Navette", title: "Présence et pointeuses", intro: "État navette, congés, jours fériés et pointeuses ZKTeco, reportés dans la paie.", screens: ["navette"] },
  { id: "exports", label: "Exports CNSS · banque · Sage", title: "Déclarer et payer sans ressaisie", intro: "e-BDS Damancom, virements SIMT 500 / ISO 20022 et OD de paie Sage 100 Comptabilité i7.", screens: ["exports", "cnss"] },
  { id: "documents", label: "Documents RH", title: "Documents RH à votre en-tête", intro: "Éditeur de modèles façon Word, champs de fusion et signature de documents.", screens: ["templates"] },
  { id: "tableau", label: "Tableau de bord", title: "Piloter la masse salariale", intro: "Coût employeur, net, IR et évolution, par site ou consolidé.", screens: ["overview"] },
  { id: "sync", label: "Synchronisation", title: "Multi-sites chiffré de bout en bout", intro: "Siège et établissements reliés par un relais qui ne peut pas lire vos données.", screens: ["sites"] },
];

// Defaults: captures at 1366x768 and 1920x1080, light and dark.
export const screenWidths = (s) => [800, ...(s.sizes ?? [1366, 1920])];
export const screenThemes = (s) => s.themes ?? ["light", "dark"];
export const largestWidth = (s) => Math.max(...(s.sizes ?? [1366, 1920]));

// Order used for the Microsoft Store screenshots (max 10).
export const STORE_ORDER = ["overview", "payroll", "payslip", "cnss", "exports", "navette", "templates", "sites"];
