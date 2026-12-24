// FAQ content: used by /faq/ and its FAQPage structured data.
// Answers are trusted HTML (authored here); `text` is derived for JSON-LD.

import { DOWNLOADS, SITE } from "../../../config/site.mjs";

const f = DOWNLOADS.files;

export const FAQ = [
  {
    id: "installation",
    title: "Installation",
    items: [
      {
        q: "Sur quels systèmes Radex Paie & RH fonctionne-t-il ?",
        a: `<p>Windows 10 (version 1903 ou plus) et Windows 11 en x64, macOS 12 ou plus (Apple Silicon et Intel), Ubuntu 24.04 / Debian 13 ou plus récent en x64. Sous Windows 10, installez le WebView2 Runtime de Microsoft s’il est absent. Détails sur la page <a href="/telecharger/#config">Télécharger</a>.</p>`,
      },
      {
        q: "Quelle version Windows choisir : MSIX ou installateur .exe ?",
        a: `<p>Le <strong>MSIX</strong> (via <code>${f.appinstaller}</code>) est recommandé : Windows installe les mises à jour tout seul et le déploiement en parc (Intune, PowerShell) est simple. Il demande d’importer une fois le certificat. L’<strong>installateur .exe</strong> s’installe pour l’utilisateur courant sans droits administrateur et se met à jour par l’updater intégré. N’installez pas les deux sur le même poste.</p>`,
      },
      {
        q: "Windows SmartScreen affiche « Windows a protégé votre ordinateur ». Est-ce normal ?",
        a: `<p>Oui, pour les préversions : les paquets sont signés avec le certificat de Radex, qui n’est pas encore émis par une autorité de certification reconnue. Vérifiez d’abord l’empreinte SHA-256 du fichier dans <code>${f.checksums}</code>, puis cliquez sur <em>Informations complémentaires</em> › <em>Exécuter quand même</em>. Pour le MSIX, importez le certificat (question suivante).</p>`,
      },
      {
        q: "Comment importer le certificat RadexPaieRH.cer ?",
        a: `<p>Une fois par poste, en administrateur : double-cliquez sur <code>${f.certificate}</code> › <em>Installer le certificat</em> › <em>Ordinateur local</em> › magasin <strong>Personnes autorisées</strong> (Trusted People). En ligne de commande : <code>certutil -addstore TrustedPeople ${f.certificate}</code>. Le sujet attendu est <code>${DOWNLOADS.certificateSubject}</code>. <a href="/telecharger/#certificat">Pas à pas illustré</a>.</p>`,
      },
      {
        q: "macOS indique qu’il ne peut pas vérifier le développeur. Que faire ?",
        a: `<p>L’application n’est pas encore notariée par Apple. Après avoir vérifié l’empreinte du DMG, ouvrez une première fois l’application, puis <strong>Réglages Système › Confidentialité et sécurité › Ouvrir quand même</strong>. Sur les macOS plus anciens : Contrôle-clic sur l’application › <em>Ouvrir</em>.</p>`,
      },
      {
        q: "Pourquoi une demande d’autorisation administrateur (UAC) au premier démarrage sous Windows ?",
        a: `<p>L’application enregistre une seule fois le service local de base de données PostgreSQL (<code>${DOWNLOADS.windowsService}</code>). Ce service n’écoute que sur le poste lui-même.</p>`,
      },
      {
        q: "Peut-on déployer l’application sur tout un parc, sans intervention de l’utilisateur ?",
        a: `<p>Oui : <code>Add-AppxProvisionedPackage</code> ou <code>Add-AppxPackage -AppInstallerFile</code> pour le MSIX, <code>/S</code> pour l’installateur .exe, une stratégie de registre <code>SilentUpdates</code> pour les mises à jour sans invite, et Intune en application métier. Toutes les commandes sont sur la page <a href="/telecharger/#it">Télécharger</a>.</p>`,
      },
    ],
  },
  {
    id: "donnees",
    title: "Données, sauvegardes et confidentialité",
    items: [
      {
        q: "Où sont stockées mes données ?",
        a: `<p>Sur votre poste, dans une base PostgreSQL 17 embarquée qui n’écoute que sur <code>localhost</code>. Dossier de données : <code>%APPDATA%\\RadexPaieRH</code> sous Windows (base dans <code>%ProgramData%\\RadexPaieRH\\postgres</code>), <code>~/Library/Application Support/RadexPaieRH</code> sous macOS, <code>~/.config/RadexPaieRH</code> sous Linux. Aucune donnée de paie n’est envoyée à Radex en clair ; si vous activez la synchronisation, seules des copies chiffrées de bout en bout transitent par le relais.</p>`,
      },
      {
        q: "Comment sauvegarder et restaurer ?",
        a: `<p>Dans <strong>Paramètres › Sauvegarde &amp; données</strong>, créez une sauvegarde <code>.paiebak</code> et copiez-la sur un support externe. La restauration crée d’abord une copie de sécurité des données actuelles. L’application sauvegarde aussi automatiquement la base avant chaque nouvelle version (dossier <code>sauvegardes-mises-a-jour</code>). Avec la synchronisation multi-sites, des sauvegardes chiffrées peuvent être déposées sur le relais (offre premium).</p>`,
      },
      {
        q: "Radex a-t-il accès à mes données de paie ?",
        a: `<p>Non. Vos données de paie restent sur vos postes. Les rapports de plantage et les statistiques d’utilisation anonymes sont <strong>désactivés par défaut</strong> : ils ne sont envoyés que si un administrateur les active, ne contiennent jamais de donnée de paie ni de donnée personnelle, ni aucun texte libre (seulement des types d’erreur techniques et des emplacements dans le code), et peuvent être coupés à tout moment (Paramètres › Confidentialité). La synchronisation multi-sites et les sauvegardes distantes, si vous les activez, sont chiffrées de bout en bout : le relais ne voit que des métadonnées techniques (identifiants de groupe, tailles, horodatages, adresses IP de connexion). Voir la <a href="/confidentialite/">politique de confidentialité</a>.</p>`,
      },
      {
        q: "L’application fonctionne-t-elle sans Internet ?",
        a: `<p>Oui, entièrement. Internet sert uniquement à vérifier les mises à jour et à la synchronisation multi-sites optionnelle. Les pointeuses ZKTeco sont lues sur le réseau local.</p>`,
      },
      {
        q: "Que se passe-t-il lors du changement de nom de l’application ?",
        a: `<p>Rien à faire : au premier démarrage validé de la nouvelle version, le dossier de données, la base et le service sont renommés sans perte, avec retour à l’ancien état en cas d’échec. En MSIX, installez une fois <code>${f.appinstaller}</code> (les données sont reprises), puis retirez l’ancien paquet.</p>`,
      },
    ],
  },
  {
    id: "conformite",
    title: "Paie, CNSS et conformité",
    items: [
      {
        q: "Les calculs sont-ils à jour pour 2027 ?",
        a: `<p>Oui : IR 2027 selon la loi de finances 2027 (loi n° 60.26, BO n° 7568 bis) : barème transitoire avec tranche exonérée jusqu’à 60 000 MAD et taux marginal 37 %, frais professionnels de 45 % plafonnés à 35 000 MAD, réduction de 700 MAD par personne à charge plafonnée à 4 200 MAD. Les paies de 2026 restent calculées avec le barème 2026. CNSS 4,48 % / 8,98 % plafonnée à 6 000 MAD, AMO 2,26 % / 4,11 %, allocations familiales 6,40 %, TFP 1,60 %. Les sources (CGI, LF 2027, décret 2-01-2723, ACAPS, Code du travail) sont listées dans la documentation du projet.</p>`,
      },
      {
        q: "Quels formats CNSS sont pris en charge ?",
        a: `<p>L’e-BDS : le préétabli CNSS du mois (enregistrements A00–A03) est transformé en déclaration B00–B06 de 260 caractères par ligne, prête à déposer sur Damancom, avec entrants (B04), situations particulières et contrôles. Faites valider votre première déclaration par la CNSS.</p>`,
      },
      {
        q: "Quels formats bancaires sont générés ?",
        a: `<p>SIMT 500 (archive ZIP découpée à 99 999 opérations), ISO 20022 <code>pain.001.001.03</code> et CSV. Les variantes dépendent du contrat de télétransmission de chaque banque : faites valider un fichier d’essai avant la première remise réelle.</p>`,
      },
      {
        q: "Peut-on reprendre nos données depuis Excel ou Sage Paie ?",
        a: `<p>Oui. Les salariés et les éléments variables s’importent en CSV (lots de 5 000 lignes, contrôles de clés CNSS). Depuis Excel, enregistrez votre tableau au format CSV avec les colonnes attendues par l’import ; depuis Sage ou un autre logiciel, exportez la liste du personnel en CSV. Nous pouvons réaliser la reprise pour vous : <a href="/contact/">contactez-nous</a>.</p>`,
      },
      {
        q: "Peut-on alimenter Sage 100 Comptabilité ?",
        a: `<p>Oui : l’application génère l’OD de paie pour Sage 100 Comptabilité i7 selon le plan de comptes paramétré dans la fiche société, à importer dans Sage.</p>`,
      },
      {
        q: "Quelles pointeuses sont compatibles ?",
        a: `<p>Les pointeuses ZKTeco en mode Standalone (lecture TCP sur le réseau local), PUSH/ADMS, avec le MB10-VL comme profil prioritaire. Un accès distant par WireGuard est possible pour les sites éloignés. La compatibilité dépend du firmware : faites une recette sur votre matériel. Aucun gabarit biométrique n’est conservé.</p>`,
      },
    ],
  },
  {
    id: "multisite",
    title: "Multi-sites et mises à jour",
    items: [
      {
        q: "Comment fonctionne la synchronisation multi-sites ?",
        a: `<p>Les postes d’un même groupe (siège, établissements, postes jumeaux) échangent leurs modifications par un relais. Chaque modification est signée (Ed25519) et chiffrée (AES-256-GCM, clés protégées par X25519 + ML-KEM-768) : le relais transmet sans pouvoir lire. Un nouveau poste est ajouté par son identifiant machine, autorisé par le propriétaire ou un administrateur, sans code d’invitation. Tous les postes doivent utiliser la même version.</p>`,
      },
      {
        q: "Comment sont installées les mises à jour ?",
        a: `<p>L’application vérifie au démarrage puis toutes les 6 heures un manifeste signé. La mise à jour est téléchargée, vérifiée (signature Ed25519 et SHA-256), puis installée au redémarrage, après une sauvegarde de la base ; en cas d’échec, l’ancienne version est restaurée. En MSIX, c’est Windows qui installe les nouvelles versions. Sous Linux, l’application vous prévient simplement.</p>`,
      },
      {
        q: "Quelles informations la vérification des mises à jour envoie-t-elle ?",
        a: `<p>Une simple requête de lecture du manifeste, avec un en-tête User-Agent <code>RadexPaieRH/&lt;version&gt;</code>. Aucun identifiant, aucune donnée d’utilisation.</p>`,
      },
    ],
  },
  {
    id: "offre",
    title: "Offre et licence",
    items: [
      {
        q: "Combien coûte Radex Paie & RH ?",
        a: `<p>Rien : Radex Paie &amp; RH est <strong>gratuit</strong>, sans limite de salariés ni de postes. Des services optionnels sont proposés sur demande : hébergement du relais de synchronisation multi-sites, sauvegardes chiffrées et accompagnement (reprise de données, paramétrage, formation). <a href="/contact/">Contactez-nous</a>.</p>`,
      },
      {
        q: "Le code est-il open source ?",
        a: `<p>Non. Radex Paie &amp; RH est un logiciel propriétaire de Radex, utilisé dans le cadre du <a href="/conditions/#licence">contrat de licence</a> ; son code source n’est pas public. Il intègre des composants open source (PostgreSQL, React, Wails, etc.) qui restent soumis à leur propre licence : voir les <a href="/licences-tiers/">licences tierces</a>.</p>`,
      },
      {
        q: "Radex Paie & RH peut-il remplacer Sage 100 Paie & RH ?",
        a: `<p>Pour la paie marocaine, oui : calcul 2027, bulletins, e-BDS, virements et documents RH. Et vous pouvez garder Sage 100 Comptabilité i7, alimentée par l’OD de paie exportée. Voir la <a href="/alternative-sage-100-paie/">comparaison et le plan de migration</a>. Sage et Sage 100 sont des marques de The Sage Group plc ; Radex n’est pas affilié à Sage.</p>`,
      },
      {
        q: "Qui contacter pour une démonstration ou une aide au démarrage ?",
        a: `<p>Utilisez le <a href="/contact/">formulaire de contact</a> ou écrivez à <a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a>.</p>`,
      },
    ],
  },
];

export const faqText = (html) =>
  html
    .replace(/<[^>]+>/g, "")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&amp;/g, "&")
    .replace(/\s+/g, " ")
    .trim();
