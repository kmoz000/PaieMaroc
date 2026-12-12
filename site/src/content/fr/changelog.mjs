// Release history (from the git tags v0.1.0 … v0.4.1 and the project README),
// rewritten for users. Newest first. Add an entry for each release.

export const CHANGELOG = [
  {
    version: "next",
    upcoming: true,
    notes: [
      "PaieMaroc devient <strong>Radex Paie &amp; RH</strong> : nouveau nom, nouvelle icône, fichiers <code>RadexPaieRH-*</code>.",
      "Migration automatique et sans perte des données, de la base et du service au premier démarrage validé.",
    ],
  },
  {
    version: "0.4.1",
    date: "2026-12-12",
    notes: ["Démarrage plus rapide : la structure de la base n’est plus revérifiée à chaque lancement.", "Nouvelle tentative automatique en cas de conflit de verrou sur la base."],
  },
  {
    version: "0.4.0",
    date: "2026-12-12",
    notes: [
      "<strong>Synchronisation multi-sites</strong> chiffrée de bout en bout par relais : sites, salariés, mois, clôtures, navette, congés et pointages.",
      "Sauvegardes chiffrées sur le relais (offre premium), avec envoi quotidien optionnel.",
      "<strong>Mises à jour automatiques signées</strong> avec correctifs différentiels, sauvegarde préalable et retour arrière.",
      "Paquet <strong>MSIX</strong> pour Windows et déploiement silencieux en parc (Intune, PowerShell, stratégie de registre).",
      "Import CSV : rejet des numéros CNSS à clé invalide ; protection contre la suppression d’un site utilisé.",
    ],
  },
  {
    version: "0.3.1",
    date: "2026-12-11",
    notes: ["Bulletin ajusté à l’écran et au format A4.", "Centre de paramètres, modèles de documents et autorisations par utilisateur.", "Renforcement des calculs de paie après recette."],
  },
  {
    version: "0.3.0",
    date: "2026-12-11",
    notes: [
      "Paie détaillée par rubriques (primes, indemnités, retenues, mutuelle, CIMR).",
      "Export de l’OD de paie pour <strong>Sage 100 Comptabilité i7</strong>.",
      "Documents RH : attestations, certificat de travail, solde de tout compte.",
      "Tableau de bord RH et paie.",
    ],
  },
  {
    version: "0.2.3",
    date: "2026-11-03",
    notes: ["Impression améliorée sous Windows.", "Fiabilisation de la fabrication des paquets macOS (0.2.1, 0.2.2)."],
  },
  {
    version: "0.2.0",
    date: "2026-11-03",
    notes: ["Studio de signature de documents, avec impression."],
  },
  {
    version: "0.1.13",
    date: "2026-10-11",
    notes: ["Connectivité sécurisée des pointeuses : accès distant par WireGuard, résolution des noms d’hôte, diagnostic de connexion."],
  },
  {
    version: "0.1.12",
    date: "2026-10-10",
    notes: ["Dates de paie personnalisées.", "Import en flux des pointages ZKTeco.", "Journal de pointage auditable et primes de repos hebdomadaire clarifiées (0.1.10, 0.1.11)."],
  },
  {
    version: "0.1.0",
    date: "2026-10-10",
    notes: [
      "Première version publique (préversions auto-signées, 0.1.0 à 0.1.9).",
      "Paie marocaine, périodes sécurisées, génération de l’e-BDS CNSS depuis la période active.",
      "Configuration des pointeuses ZKTeco.",
    ],
  },
];

export const LATEST_VERSION = CHANGELOG.find((r) => !r.upcoming).version;
