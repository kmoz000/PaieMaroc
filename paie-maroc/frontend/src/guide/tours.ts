// Every page tour of the in-app guide, in one place. Targets are CSS
// selectors, preferably `[data-tour="…"]` attributes placed on stable
// elements; tours.test.tsx renders each page and fails when a target is gone.
import type { TourStep } from "./tour-engine";

/** Page ids: the Workspace routes (also the module ids of user permissions). */
export type GuidePage =
  | "overview"
  | "employees"
  | "payroll"
  | "periods"
  | "cnss"
  | "exports"
  | "attendance"
  | "devices"
  | "signature"
  | "hrdocs"
  | "settings"
  | "sites"
  | "access";

export type Tour = { title: string; steps: TourStep[] };

const header: TourStep[] = [
  {
    target: '[data-tour="nav"]',
    title: "Navigation",
    body: "Chaque écran de l’application est accessible depuis ce menu. Les écrans affichés dépendent de vos droits.",
  },
  {
    target: '[data-tour="period-select"]',
    title: "Période active",
    body: "La période (mois de paie) choisie ici est celle sur laquelle travaillent la paie, la CNSS et les exports.",
  },
];

const guideButton: TourStep = {
  target: '[data-tour="guide-button"]',
  title: "Revoir ce guide",
  body: "Le bouton « Guide » relance la visite de l’écran affiché. Le Centre d’aide complet est dans Paramètres › Aide.",
};

export const TOURS: Record<GuidePage, Tour> = {
  overview: {
    title: "Vue d’ensemble",
    steps: [
      {
        target: ".dash .page-title",
        title: "Tableau de bord",
        body: "Effectif, masse salariale et coût employeur des derniers mois, calculés à partir des paies enregistrées.",
      },
      {
        target: ".dash-range",
        title: "Période d’analyse",
        body: "Choisissez la profondeur d’historique : 6, 12 ou 24 mois.",
      },
      ...header,
      {
        target: '[data-tour="new-month"]',
        title: "Nouveau mois",
        body: "Créez le mois de paie suivant, vide ou copié du mois précédent (salariés et valeurs habituelles).",
      },
      guideButton,
    ],
  },
  employees: {
    title: "Collaborateurs",
    steps: [
      {
        target: '[data-tour="payroll-table"]',
        title: "Fiches salariés",
        body: "Chaque salarié a une fiche unique (CIN, CNSS, RIB, contrat), quel que soit le mois. « Modifier » ouvre la fiche, le nom ouvre l’historique.",
      },
      {
        target: '[data-tour="payroll-add"]',
        title: "Créer ou importer",
        body: "Créez les fiches ici (à la main ou par CSV). Si un mois est en brouillon, la nouvelle fiche y est ajoutée ; sinon « Préparer la paie » la propose.",
      },
      header[1],
    ],
  },
  payroll: {
    title: "Préparer la paie",
    steps: [
      {
        target: '[data-tour="payroll-table"]',
        title: "Valeurs du mois",
        body: "Jours travaillés, heures supplémentaires, primes et avances sont propres à ce mois : bouton « Variables » de chaque ligne.",
      },
      {
        target: '[data-tour="payroll-add"]',
        title: "Collaborateurs du mois",
        body: "« Ajouter des collaborateurs » choisit des fiches existantes (recherche, site, département). Les fiches se créent dans Collaborateurs.",
      },
      {
        target: '[data-tour="payroll-actions"]',
        title: "Contrôler puis clôturer",
        body: "« Contrôler » vérifie CIN, CNSS et RIB avant les exports. La clôture fige le mois ; une réouverture reste possible.",
      },
      {
        target: '[data-tour="payroll-metrics"]',
        title: "Charges employeur",
        body: "CNSS, AMO, allocations familiales et taxe de formation professionnelle sont calculées selon le barème en vigueur.",
      },
      ...header.slice(1),
    ],
  },
  periods: {
    title: "Mois & clôtures",
    steps: [
      {
        target: ".period-list",
        title: "Historique",
        body: "Tous les mois de paie, brouillons et clôturés, avec leur effectif et leur masse salariale.",
      },
      {
        target: ".period-detail",
        title: "Détail du mois",
        body: "Rouvrez un mois clôturé pour une correction ou supprimez un brouillon créé par erreur.",
      },
    ],
  },
  cnss: {
    title: "Déclaration CNSS",
    steps: [
      {
        target: '[data-testid="cnss-workbench"]',
        title: "Contrôler avant de remettre",
        body: "Les contrôles signalent les salariés sans n° CNSS ou avec une clé invalide avant de générer le fichier e-BDS.",
      },
      {
        target: '[data-tour="payroll-metrics"]',
        title: "Montants déclarés",
        body: "La CNSS est plafonnée ; l’AMO est calculée sur tout le salaire imposable. Le détail est dans le Centre d’aide.",
      },
      header[1],
    ],
  },
  exports: {
    title: "Exports bancaires",
    steps: [
      {
        target: '[data-tour="export-formats"]',
        title: "Remise bancaire",
        body: "Choisissez le format attendu par votre banque (SIMT 500, ISO 20022…) ou l’écriture Sage 100, puis exportez.",
      },
      {
        target: ".export-panel .export-actions",
        title: "Contrôler et exporter",
        body: "Le fichier est contrôlé (RIB, montants) avant d’être enregistré. Le livre de paie du mois est aussi exportable en PDF.",
      },
      header[1],
    ],
  },
  attendance: {
    title: "Journal de pointage",
    steps: [
      {
        target: ".attendance-flow",
        title: "De la pointeuse à la paie",
        body: "Les pointages bruts sont collectés, contrôlés, corrigés avec un motif puis reportés sur la paie.",
      },
      {
        target: ".attendance-tabs",
        title: "Journal, navette, congés",
        body: "L’onglet « État Navette » saisit la présence du mois par codes (P, REPO, CGE, MAL…) et l’applique à la paie.",
      },
    ],
  },
  devices: {
    title: "Pointeuses ZKTeco",
    steps: [
      {
        target: ".device-list",
        title: "Pointeuses",
        body: "Les pointeuses déclarées, leur état et la dernière collecte.",
      },
      {
        target: ".device-form",
        title: "Ajouter une pointeuse",
        body: "Indiquez l’adresse, le port et le protocole (local, ADMS ou BioTime), en LAN ou via WireGuard.",
      },
    ],
  },
  signature: {
    title: "Signer un document",
    steps: [
      {
        target: ".signature-toolbar",
        title: "Ouvrir un document",
        body: "Ouvrez un PDF, placez votre signature puis enregistrez ou imprimez le document signé.",
      },
    ],
  },
  hrdocs: {
    title: "Documents RH",
    steps: [
      {
        target: ".hrdocs-form",
        title: "Choisir le document",
        body: "Attestation de travail, certificat de travail, solde de tout compte… Choisissez le salarié et le modèle.",
      },
      {
        target: ".hrdocs-preview",
        title: "Aperçu",
        body: "Le document est rendu avec l’en-tête de la société ; imprimez-le ou enregistrez-le en PDF.",
      },
    ],
  },
  settings: {
    title: "Paramètres",
    steps: [
      {
        target: '[data-tour="settings-tabs"]',
        title: "Rubriques",
        body: "Société & comptabilité (identité, en-tête, Sage), modèles, autorisations, sauvegardes, synchronisation et aide.",
      },
      {
        target: ".theme-switcher",
        title: "Thème",
        body: "Clair, sombre ou selon le système ; ce choix est enregistré sur cet ordinateur.",
      },
    ],
  },
  sites: {
    title: "Multi-Sites & Synchro",
    steps: [
      {
        target: ".site-row",
        title: "Établissements",
        body: "Chaque site a sa couleur, son n° d’affiliation CNSS et son RIB. « Terminer la configuration » liste ce qui manque.",
      },
      {
        target: ".pm-side-form",
        title: "Ajouter ou modifier un site",
        body: "Code, nom, affiliation CNSS, point de synchronisation et couleur du site.",
      },
    ],
  },
  access: {
    title: "Accès & utilisateurs",
    steps: [
      {
        target: ".users-panel",
        title: "Utilisateurs",
        body: "Activez, mettez en pause ou restreignez chaque compte à certains écrans et sites.",
      },
      {
        target: ".pm-side-form",
        title: "Créer un compte",
        body: "Un gestionnaire ne voit que les écrans et sites autorisés ; le serveur vérifie chaque accès.",
      },
    ],
  },
};

export const GUIDE_PAGES = Object.keys(TOURS) as GuidePage[];

export function isGuidePage(value: string): value is GuidePage {
  return Object.prototype.hasOwnProperty.call(TOURS, value);
}
