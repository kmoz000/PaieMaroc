import { breadcrumb, riad } from "../../../templates/helpers.mjs";

const DETAILS = [
  ["paie", "Préparation de la paie", "Une fiche salarié unique et un historique mensuel : chaque nouveau mois peut reprendre le précédent, puis être clôturé, rouvert ou supprimé par un administrateur.", [
    "Brut saisi, salaire de base au prorata sur 26 jours ou <strong>net cible</strong> (calcul net → brut)",
    "Heures supplémentaires 25 / 50 / 100 % sur la base de 191 h, prime d’ancienneté automatique (art. 350)",
    "Primes imposables, indemnités exonérées, retenues, avances, mutuelle salariale et patronale, CIMR (part patronale ×1,3)",
    "Montants calculés en centimes entiers ; import CSV par lots de 5 000 lignes avec contrôle des clés CNSS",
    "Clôture : un mois clôturé fige ses données (instantané), la réouverture les rétablit",
    "Paie à l’heure",
  ]],
  ["bulletins", "Bulletins et livre de paie", "Des bulletins au format habituel des logiciels de paie marocains, avec cumuls annuels, et un livre de paie mensuel (rubriques × salariés).", [
    "Parts salariale et patronale : CNSS, AMO, allocations familiales, TFP, CIMR, mutuelle",
    "IR au barème annuel 2027 (LF 2027) : frais professionnels 45 % plafonnés à 35 000 MAD, réduction de 700 MAD par personne à charge (plafond 4 200 MAD) ; les paies de 2026 gardent le barème 2026",
    "Bulletins intégrés imprimés deux par feuille A4, avec un pointillé de découpe",
    "Livre de paie mensuel",
    "Impression ou export PDF en A4, mise en page adaptée à l’écran",
  ]],
  ["navette", "Présence, navette et pointeuses ZKTeco", "Un journal de pointage auditable, l’état navette mensuel, les congés, le calendrier des jours fériés et les règles de travail.", [
    "Pointeuses ZKTeco multiples : Standalone (lecture TCP sur le LAN), PUSH/ADMS, profil prioritaire MB10-VL",
    "Accès distant aux pointeuses par WireGuard en espace utilisateur, sans interface ni route système",
    "Corrections de pointage tracées ; aucun gabarit de visage ou d’empreinte n’est conservé",
    "Fêtes nationales automatiques ; fêtes religieuses confirmées par l’administrateur",
    "Demi-journées dans l’état navette",
  ]],
  ["exports", "Déclarations, virements et comptabilité", "Préparez la déclaration CNSS, vos remises bancaires et vos écritures comptables sans ressaisie.", [
    "<strong>e-BDS CNSS</strong> : préétabli A00–A03 transformé en déclaration B00–B06 de 260 caractères par ligne, entrants B04, situations SO, DE, IT, IL, AT, CS, MS, MP",
    "<strong>SIMT 500</strong> : enregistrements de 500 caractères, archive ZIP découpée à 99 999 opérations",
    "<strong>ISO 20022</strong> <code>pain.001.001.03</code> et <strong>CSV</strong> UTF-8 protégé contre l’injection tableur",
    "<strong>Sage 100 Comptabilité i7</strong> : OD de paie selon votre plan de comptes",
    "Bordereau CNSS, état annuel et livre de paie",
  ]],
  ["documents", "Documents RH et signature", "Attestation de travail, attestation de salaire, certificat de travail, reçu pour solde de tout compte : générés depuis vos modèles, à votre en-tête.", [
    "Éditeur de modèles en texte riche, façon traitement de texte, avec champs de fusion et import .docx",
    "Solde de tout compte : indemnité de licenciement (art. 53), congés non pris, préavis",
    "Studio de signature de documents (PDF ou image) avec modèles de signature",
    "Images de cachet et de signature sur les documents",
  ]],
  ["tableau", "Tableau de bord", "Suivez l’effectif, la masse salariale, le coût employeur, le net versé et l’IR, avec leur évolution sur 6, 12 ou 24 mois.", [
    "Filtre par site ou vue consolidée de tous les établissements",
    "Comparaison avec le mois précédent, salaire moyen et médian, répartition du coût",
  ]],
  ["sync", "Multi-sites et synchronisation", "Reliez le siège, les établissements et des postes jumeaux. Les modifications circulent par un relais qui ne voit jamais le contenu.", [
    "Paramètres société, sites, salariés, mois, clôtures, navette, congés et pointages synchronisés",
    "Ajout d’un poste par son identifiant machine, sans code d’invitation, autorisé par le propriétaire ou un administrateur ; règle « propriétaire seul » signée",
    "Sauvegardes chiffrées sur le relais (service optionnel), restauration avec copie de sécurité locale",
    "Rôles et droits par site : propriétaire, administrateur, paie, lecteur",
  ]],
];

export default function features() {
  const crumb = breadcrumb([["/fonctionnalites/", "Fonctionnalités"]]);
  const body = `
<header class="page-head">
  <div class="wrap">
    ${crumb.html}
    <h1>Fonctionnalités</h1>
    <p class="lead">Paie, déclarations, virements, présence, documents RH et multi-sites : tout ce dont un service RH marocain a besoin, gratuitement, dans une application de bureau rapide et hors ligne.</p>
  </div>
</header>
<section class="section section--tight" aria-label="Visite guidée de l’application">
  <div class="wrap">${riad({ prefix: "f-" })}</div>
</section>
<div class="section">
  <div class="wrap rows">
    ${DETAILS.map(
      ([id, title, intro, items]) => `<section class="row" id="f-${id}" aria-labelledby="f-${id}-t">
      <div class="row__title reveal"><h2 id="f-${id}-t">${title}</h2></div>
      <div class="row__body"><p class="lead">${intro}</p>
      <ul class="ticks">${items.map((t) => `<li>${t}</li>`).join("")}</ul></div>
    </section>`,
    ).join("\n    ")}
  </div>
</div>
<section class="section section--band" aria-labelledby="plus">
  <div class="wrap">
    <div class="section__head reveal"><h2 id="plus">Les détails qui comptent</h2></div>
    <dl class="terms">
      ${[
        ["Comptes et autorisations", "Premier administrateur local obligatoire, rôles séparés, modules activables par utilisateur, mots de passe Argon2id."],
        ["PostgreSQL 17 embarqué", "Installé et géré automatiquement en service local. Pagination par curseur pour de très gros effectifs."],
        ["Mises à jour automatiques", "Correctifs différentiels signés, installation au redémarrage, sauvegarde préalable et retour arrière."],
        ["Déploiement IT", "MSIX avec mises à jour silencieuses, installateur sans droits administrateur, stratégie de registre, Intune."],
        ["Hors ligne", "Tout fonctionne sans Internet. La connexion ne sert qu’aux mises à jour et à la synchronisation optionnelle."],
        ["Paramètres société", "Raison sociale, ICE, IF, RC, n° CNSS, RIB, plan de comptes Sage, modèles, thème clair ou sombre."],
        ["Congés", "18 jours ouvrables par an, plus 1,5 jour par période de 5 ans d’ancienneté, plafonnés à 30 jours."],
        ["Jours fériés", "Calendrier embarqué ; majorations proposées et contrôlables, jamais appliquées en silence."],
      ].map(([k, v]) => `<div><dt>${k}</dt><dd>${v}</dd></div>`).join("\n      ")}
    </dl>
    <p class="actions mt-3"><a class="btn btn--primary" href="/telecharger/">Télécharger gratuitement</a></p>
  </div>
</section>`;
  return {
    path: "/fonctionnalites/",
    title: "Fonctionnalités : paie, CNSS, virements, pointage, documents RH",
    description:
      "Visite guidée : paie marocaine 2027, bulletins, e-BDS CNSS, SIMT 500, ISO 20022, export Sage 100 i7, pointeuses ZKTeco, documents RH, multi-sites chiffré.",
    ogTitle: "Toutes les fonctionnalités",
    body,
    lightbox: true,
    jsonLd: [crumb.ld],
    priority: "0.9",
    images: ["payroll", "payslip", "navette", "exports", "cnss", "templates", "overview", "sites"],
  };
}
