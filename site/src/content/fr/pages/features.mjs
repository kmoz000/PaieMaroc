import { SHOTS } from "../../../../config/shots.mjs";
import { icon, shot } from "../../../templates/helpers.mjs";

const block = (id, iconName, title, intro, items, flip) => `
<section class="feature-row${flip ? " feature-row--flip" : ""}" aria-labelledby="f-${id}">
  <div>
    <span class="icon-wrap-inline">${icon(iconName)}</span>
    <h2 id="f-${id}" class="feature-title">${title}</h2>
    <p class="lead">${intro}</p>
    <ul class="checks">${items.map((i) => `<li>${i}</li>`).join("")}</ul>
  </div>
  ${shot(SHOTS, id)}
</section>`;

export default function features() {
  const body = `
<header class="page-head">
  <div class="wrap">
    <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › Fonctionnalités</nav>
    <h1>Fonctionnalités</h1>
    <p class="lead">Paie, déclarations, virements, présence, documents RH et multi-sites : tout ce dont un service RH marocain a besoin, dans une application de bureau rapide et hors ligne.</p>
  </div>
</header>
<div class="section"><div class="wrap">
${block("overview", "chart", "Tableau de bord", "Suivez l’effectif, la masse salariale, le coût employeur, le net versé et l’IR du mois, avec leur évolution sur 6, 12 ou 24 mois et la répartition du coût.", [
    "Filtre par site ou vue consolidée de tous les établissements",
    "Comparaison avec le mois précédent, salaire moyen et médian",
    "Données issues des mois clôturés et du mois en cours",
  ])}
${block("payroll", "calc", "Préparation de la paie", "Une fiche salarié unique et un historique mensuel : chaque nouveau mois peut reprendre le précédent, puis être clôturé, rouvert ou supprimé par un administrateur.", [
    "Brut saisi, salaire de base au prorata sur 26 jours ou <strong>net cible</strong> (calcul net → brut)",
    "Heures supplémentaires 25 / 50 / 100 % sur 191 h, prime d’ancienneté automatique (art. 350)",
    "Primes imposables, indemnités exonérées, retenues, avances, mutuelle salariale et patronale, CIMR",
    "Montants calculés en centimes entiers ; import CSV par lots de 5 000 lignes",
    "Clôture : un mois clôturé fige ses données (instantané), la réouverture les rétablit",
  ], true)}
${block("payslip", "doc", "Bulletins et livre de paie", "Des bulletins au format habituel des logiciels de paie marocains, avec cumuls annuels, et un livre de paie mensuel (rubriques × salariés).", [
    "Part salariale et patronale détaillées : CNSS, AMO, allocations familiales, TFP",
    "IR au barème annuel 2026, frais professionnels et réduction pour charges de famille",
    "Impression ou export PDF en A4, mise en page adaptée à l’écran",
  ])}
${block("cnss", "shield", "Déclaration CNSS e-BDS", "Le moteur transforme le préétabli CNSS (A00–A03) en déclaration B00–B06 : 260 caractères par ligne, contrôles d’ordre, de plafonds, de jours, d’identifiants et de totaux.", [
    "Un seul fichier à fournir : le préétabli du mois, rapproché de la paie enregistrée",
    "Entrants détectés automatiquement (B04), y compris sans immatriculation",
    "Situations SO, DE, IT, IL, AT, CS, MS, MP et main-d’œuvre occasionnelle",
    "Traitement en flux, sans charger toute la paie en mémoire",
  ], true)}
${block("exports", "bank", "Virements de masse et exports comptables", "Préparez vos remises bancaires et vos écritures comptables sans ressaisie.", [
    "<strong>SIMT 500</strong> : enregistrements de 500 caractères, archive ZIP découpée à 99 999 opérations",
    "<strong>ISO 20022</strong> <code>pain.001.001.03</code>, à faire valider par votre banque",
    "<strong>CSV</strong> UTF-8 avec BOM, séparateur point-virgule, protégé contre l’injection tableur",
    "<strong>Sage 100 Comptabilité i7</strong> : OD de paie selon votre plan de comptes",
    "Bordereau CNSS, état annuel et livre de paie",
  ])}
${block("navette", "clock", "Présence, navette et pointeuses ZKTeco", "Un journal de pointage auditable, l’état navette mensuel, les congés, le calendrier des jours fériés et les règles de travail.", [
    "Pointeuses ZKTeco multiples : Standalone (lecture TCP sur le LAN), PUSH/ADMS, profil prioritaire MB10-VL",
    "Accès distant aux pointeuses par WireGuard en espace utilisateur, sans interface ni route système",
    "Corrections de pointage tracées ; aucun gabarit de visage ou d’empreinte n’est conservé",
    "Fêtes nationales automatiques ; fêtes religieuses confirmées par l’administrateur",
  ], true)}
${block("templates", "doc", "Documents RH et signature", "Attestation de travail, attestation de salaire, certificat de travail, reçu pour solde de tout compte : générés depuis vos modèles, à votre en-tête.", [
    "Éditeur de modèles en texte riche, façon traitement de texte, avec champs de fusion",
    "Solde de tout compte : indemnité de licenciement (art. 53), congés non pris, préavis",
    "Studio de signature de documents (PDF ou image) avec modèles de signature",
  ])}
${block("sites", "sync", "Multi-sites et synchronisation", "Reliez le siège, les établissements et des postes jumeaux. Les modifications circulent par un relais qui ne voit jamais le contenu : tout est chiffré de bout en bout et signé.", [
    "Paramètres société, sites, salariés, mois, clôtures, navette, congés et pointages synchronisés",
    "Admission des postes par le propriétaire ou les administrateurs, règle « propriétaire seul » signée",
    "Sauvegardes chiffrées sur le relais (offre premium), restauration avec copie de sécurité locale",
    "Rôles et droits par site : propriétaire, administrateur, paie, lecteur",
  ], true)}
</div></div>

<section class="section section--soft" aria-labelledby="plus">
  <div class="wrap">
    <h2 id="plus">Et aussi</h2>
    <div class="grid grid--3">
      <article class="card card--feature"><span class="icon-wrap">${icon("users")}</span><h3>Comptes et autorisations</h3><p>Premier administrateur local obligatoire, rôles séparés, modules activables par utilisateur, mots de passe Argon2id.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("db")}</span><h3>PostgreSQL 17 embarqué</h3><p>Installé et géré automatiquement en service local. Pagination par curseur pour de très gros effectifs.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("update")}</span><h3>Mises à jour automatiques</h3><p>Correctifs différentiels signés, installation au redémarrage, sauvegarde préalable et retour arrière.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("windows")}</span><h3>Déploiement IT</h3><p>MSIX avec mises à jour silencieuses, installateur sans droits administrateur, stratégie de registre, Intune.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("wifi")}</span><h3>Hors ligne</h3><p>Tout fonctionne sans Internet. La connexion ne sert qu’aux mises à jour et à la synchronisation optionnelle.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("check")}</span><h3>Paramètres société</h3><p>Raison sociale, ICE, IF, RC, n° CNSS, RIB, plan de comptes Sage, modèles et thème clair / sombre.</p></article>
    </div>
    <p class="center mt-3"><a class="btn btn--primary" href="/telecharger/">Télécharger Radex Paie &amp; RH</a></p>
  </div>
</section>`;
  return {
    path: "/fonctionnalites/",
    title: "Fonctionnalités : paie, CNSS, virements, pointage, documents RH",
    description:
      "Toutes les fonctionnalités de Radex Paie & RH : paie marocaine 2026, bulletins, e-BDS CNSS, SIMT 500, ISO 20022, Sage 100 i7, pointeuses ZKTeco, documents RH, multi-sites chiffré.",
    body,
    priority: "0.9",
  };
}
