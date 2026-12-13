// Contextual help texts (« ? » popovers). Figures are those of the
// calculation core, quoted from paie-maroc/internal/payroll (rules MA-2026.2),
// internal/hrdocs/stc.go and internal/exporter; keep them in sync with it.
export type HelpTopic =
  | "cnss"
  | "ir"
  | "overtime"
  | "netToGross"
  | "seniority"
  | "stc"
  | "sage"
  | "bankFormats"
  | "navette"
  | "relayToken";

export const HELP_TEXTS: Record<HelpTopic, { title: string; body: string[] }> = {
  cnss: {
    title: "Plafonds CNSS et AMO",
    body: [
      "CNSS (prestations sociales) : 4,48 % salarié et 8,98 % employeur, sur le salaire imposable plafonné à 6 000 MAD par mois.",
      "AMO : 2,26 % salarié et 4,11 % employeur (2,26 % + 1,85 % de participation), sur tout le salaire imposable, sans plafond.",
      "À la charge de l’employeur seul, sans plafond : allocations familiales 6,40 % et taxe de formation professionnelle 1,60 %.",
    ],
  },
  ir: {
    title: "Barème de l’IR",
    body: [
      "Barème annuel en vigueur depuis la LF 2025 : 0 % jusqu’à 40 000 MAD ; 10 % jusqu’à 60 000 ; 20 % jusqu’à 80 000 ; 30 % jusqu’à 100 000 ; 34 % jusqu’à 180 000 ; 37 % au-delà. Les mois jusqu’à 2024 utilisent l’ancien barème.",
      "Le net imposable déduit les cotisations salariales et les frais professionnels (35 % si le brut annuel ne dépasse pas 78 000 MAD, sinon 25 %, plafonnés à 35 000 MAD par an).",
      "Réduction pour charges de famille (CGI art. 74) : 600 MAD par an et par personne à charge à partir de 2026 (500 MAD en 2025), 6 personnes au plus.",
    ],
  },
  overtime: {
    title: "Heures supplémentaires",
    body: [
      "Taux horaire = salaire de base ÷ 191 h. Majorations de 25 %, 50 % ou 100 % selon le moment où les heures sont effectuées (Code du travail, art. 201) : de jour ou de nuit, jour ouvrable ou jour de repos hebdomadaire.",
      "Saisissez les heures dans la colonne de majoration correspondante ; la prime d’ancienneté s’applique aussi aux heures supplémentaires.",
    ],
  },
  netToGross: {
    title: "Net → brut",
    body: [
      "Indiquez le net contractuel : le salaire de base est recherché pour que le net avant avances et autres retenues atteigne ce montant.",
      "Le net cible s’entend pour un mois complet (26 jours) sans heures supplémentaires ; absences et heures supplémentaires s’appliquent ensuite à la base trouvée.",
    ],
  },
  seniority: {
    title: "Prime d’ancienneté",
    body: [
      "Code du travail, art. 350 : 5 % après 2 ans de service, 10 % après 5 ans, 15 % après 12 ans, 20 % après 20 ans, 25 % après 25 ans.",
      "Le taux s’applique au salaire de base et aux heures supplémentaires ; l’ancienneté est calculée à partir de la date d’embauche et du mois de paie.",
    ],
  },
  stc: {
    title: "Solde de tout compte",
    body: [
      "L’indemnité de licenciement est due après 6 mois de service, sauf faute grave (art. 52-53) : 96 h de salaire par année de service de la 1re à la 5e année, 144 h de la 6e à la 10e, 192 h de la 11e à la 15e, 240 h au-delà. Les fractions d’année comptent au prorata des mois.",
      "Le salaire de référence est la moyenne mensuelle brute des 52 dernières semaines. S’y ajoutent le préavis non effectué payé, les congés non pris et les autres sommes dues.",
    ],
  },
  sage: {
    title: "Comptes Sage 100",
    body: [
      "L’export produit l’OD de paie équilibrée (plan CGNC) au format paramétrable de Sage 100 Comptabilité i7, champs séparés par « ; ».",
      "Chaque ligne (brut, charges patronales, net à payer, CNSS, AMO, CIMR, IR…) porte le compte général et, si besoin, un compte tiers. Longueur 0 : comptes exportés tels que saisis ; sinon complétés à 4 – 13 caractères.",
    ],
  },
  bankFormats: {
    title: "SIMT 500 et ISO 20022",
    body: [
      "SIMT 500 : fichier texte à positions fixes des virements de salaires du système interbancaire marocain ; l’export massif découpe en ZIP par tranches de 99 999 opérations.",
      "ISO 20022 : ordre de virement XML (pain.001) ; la banque de chaque salarié est identifiée par le code banque de son RIB. Les RIB (24 chiffres) sont contrôlés avant l’export.",
    ],
  },
  navette: {
    title: "Codes de la navette",
    body: [
      "P présent · REPO repos hebdomadaire · RCP récupération · CGE congé · JF jour férié · CGS congé sans solde · MAL maladie · ABS absence · MAT maternité · CN congé de naissance.",
      "Au clavier : P, R, K, C, J, S, M, A, T, N. Vous pouvez coller une plage depuis un tableur ; les valeurs inconnues sont signalées.",
    ],
  },
  relayToken: {
    title: "Jetons de synchronisation",
    body: [
      "Un jeton de site est un secret aléatoire (256 bits) partagé entre deux installations ; il ne transite qu’en HTTPS, ou en HTTP sur un réseau local ou le tunnel WireGuard.",
      "Un jeton d’invitation du relais n’accepte qu’un nombre limité d’utilisations ; révoquez un membre pour lui retirer l’accès.",
    ],
  },
};
