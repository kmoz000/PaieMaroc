// Release history (from the git tags v0.1.0 … v0.4.1, then v0.5.33 to v0.5.35, and the project README),
// rewritten for users. Newest first. Add an entry for each release.

export const CHANGELOG = [
  {
    version: "0.5.35",
    date: "2026-12-26",
    notes: [
      "Paie à la journée : taux journalier × jours payés de l’état navette (une demi-journée paie la moitié), jusqu’à tous les jours du mois, avec un avertissement si le repos hebdomadaire n’est pas pris.",
      "Jour de repos « Aucun » (par défaut pour les nouveaux collaborateurs) : aucun repos posé automatiquement, vous le saisissez dans l’état navette ou il vient de la pointeuse.",
      "Prime d’ancienneté désactivable pour la société ou par collaborateur, avec un avertissement quand la prime légale n’est pas appliquée.",
      "Jours déclarés à la CNSS : chaque jour de présence compte, demi-journée comprise, au moins un jour dès qu’il y a un salaire.",
      "Choix de fichiers (logo, cachet, signature, photo, documents) par la fenêtre du système sur Mac et Windows ; enregistrements, liens et copier-coller par les fonctions natives.",
      "Fenêtres, listes et tableaux toujours dans l’écran, quelle que soit la taille de la fenêtre ou le zoom.",
      "Synchronisation plus sûre entre postes de versions différentes ; serveur MCP local compatible avec plus de clients HTTPS.",
    ],
  },
  {
    version: "0.5.34",
    date: "2026-12-25",
    notes: [
      "Fiche collaborateur en trois onglets : historique, journal de pointage et documents.",
      "Journal de pointage du salarié : calendrier du mois modifiable sur place, avec l’état navette à côté.",
      "Documents du salarié (contrat, CIN, attestations) : PDF ou image jusqu’à 5 Mo, synchronisés uniquement avec les postes de son site.",
      "Mises à jour plus sûres : chaque version est vérifiée sur les données des versions précédentes et avec des postes pas encore mis à jour.",
    ],
  },
  {
    version: "0.5.33",
    date: "2026-12-24",
    notes: [
      "Bulletins intégrés imprimés deux par feuille A4, séparés par un pointillé de découpe.",
      "Livre de paie mensuel.",
      "Synchronisation multi-postes par identifiant machine, sans code d’invitation.",
      "Demi-journées dans l’état navette.",
      "Paie à l’heure.",
      "Images de cachet et de signature sur les documents.",
      "Calcul de l’IR 2027 selon la loi de finances 2027 (loi n° 60.26, BO n° 7568 bis) : barème transitoire, frais professionnels 45 % plafonnés à 35 000 MAD, 700 MAD par personne à charge (plafond 4 200 MAD).",
      "PaieMaroc est devenu <strong>Radex Paie &amp; RH</strong> : nouveau nom, nouvelle icône, fichiers <code>RadexPaieRH-*</code>, avec migration automatique et sans perte des données, de la base et du service.",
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
