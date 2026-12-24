import { SAGE_DISCLAIMER } from "../../../../config/site.mjs";
import { breadcrumb, h } from "../../../templates/helpers.mjs";

// Rows: [topic, what Radex Paie & RH does (facts from the app), what to check in your current tool].
const ROWS = [
  ["Prix de la licence", "Gratuit, sans limite de salariés ni de postes.", "Le coût de votre licence et de sa maintenance annuelle."],
  ["Paie marocaine 2027", "CNSS 4,48 % / 8,98 % (plafond 6 000 MAD), AMO 2,26 % / 4,11 %, AF 6,40 %, TFP 1,60 %, IR au barème 2027 (LF 2027), règles versionnées par date d’effet.", "La version des barèmes installée et la date de sa dernière mise à jour."],
  ["Calcul net → brut", "Oui : saisie d’un net cible, brut recalculé.", "Disponibilité du calcul inverse."],
  ["Ancienneté, heures supplémentaires", "Prime art. 350 automatique (5 à 25 %), heures 25 / 50 / 100 % sur 191 h.", "Le paramétrage des rubriques correspondantes."],
  ["Déclaration CNSS", "e-BDS B00–B06 générée depuis le seul préétabli Damancom, entrants B04 et contrôles intégrés.", "Le nombre de fichiers à préparer et les contrôles faits avant dépôt."],
  ["Virements de salaires", "SIMT 500 (découpage à 99 999 opérations), ISO 20022 pain.001.001.03, CSV.", "Les formats acceptés par votre banque."],
  ["Comptabilité", "OD de paie pour Sage 100 Comptabilité i7, selon votre plan de comptes.", "Votre circuit actuel paie → comptabilité."],
  ["Présence et pointeuses", "État navette, congés, jours fériés, pointeuses ZKTeco (Standalone, PUSH/ADMS, MB10-VL).", "Le lien entre vos pointeuses et la paie."],
  ["Documents RH", "Attestations, certificat de travail, solde de tout compte ; éditeur de modèles façon Word, import .docx.", "La personnalisation de vos modèles."],
  ["Multi-sites", "Synchronisation siège / établissements chiffrée de bout en bout, droits par site.", "Le partage des données entre vos sites."],
  ["Systèmes", "Windows 10 / 11, macOS 12+, Linux (Ubuntu 24.04+, Debian 13+).", "Les systèmes pris en charge par votre version."],
  ["Données", "Base PostgreSQL 17 locale, diagnostics désactivés par défaut, sauvegarde avant chaque mise à jour.", "L’emplacement et la sauvegarde de vos données."],
];

export default function sage() {
  const crumb = breadcrumb([["/alternative-sage-100-paie/", "Alternative à Sage 100 Paie"]]);
  const faqLd = {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: [
      ["Radex Paie & RH est-il vraiment gratuit ?", "Oui. Le logiciel est gratuit, sans limite de salariés ni de postes. Des services optionnels (hébergement du relais de synchronisation, sauvegardes chiffrées, accompagnement) sont proposés sur demande."],
      ["Peut-on garder Sage 100 Comptabilité ?", "Oui. Radex Paie & RH exporte l’OD de paie au format d’import de Sage 100 Comptabilité i7, selon votre plan de comptes."],
      ["Comment reprendre les salariés depuis Sage Paie ?", "Exportez la liste du personnel en CSV depuis votre outil actuel, puis importez-la dans Radex Paie & RH : lots de 5 000 lignes, clés CNSS contrôlées."],
    ].map(([q, a]) => ({ "@type": "Question", name: q, acceptedAnswer: { "@type": "Answer", text: a } })),
  };
  const body = `
<header class="page-head page-head--zellige">
  <div class="wrap">
    ${crumb.html}
    <p class="eyebrow">Alternative gratuite</p>
    <h1>Radex Paie &amp; RH, l’alternative gratuite à Sage 100 Paie &amp; RH</h1>
    <p class="lead">Pour les entreprises marocaines qui veulent une paie conforme 2027, la déclaration e-BDS et les virements de masse, sans coût de licence et sans renoncer à Sage 100 Comptabilité.</p>
  </div>
</header>

<section class="section" aria-labelledby="comparatif">
  <div class="wrap">
    <div class="section__head">
      <h2 id="comparatif">Ce que fait Radex Paie &amp; RH, point par point</h2>
      <p class="lead">Nous décrivons uniquement notre logiciel. La colonne de droite liste ce qu’il vaut la peine de vérifier dans votre solution actuelle avant de choisir.</p>
    </div>
    <div class="arch-table">
      <div class="table-scroll"><table class="compare">
        <caption class="visually-hidden">Comparaison : Radex Paie &amp; RH et points à vérifier dans votre outil actuel</caption>
        <thead><tr><th scope="col">Sujet</th><th scope="col" class="compare__us">Radex Paie &amp; RH</th><th scope="col">À vérifier dans votre outil actuel (par ex. Sage 100 Paie &amp; RH)</th></tr></thead>
        <tbody>
          ${ROWS.map(([t, us, them]) => `<tr><th scope="row">${h(t)}</th><td class="compare__us">${h(us)}</td><td>${h(them)}</td></tr>`).join("\n          ")}
        </tbody>
      </table></div>
    </div>
    <p class="small muted">${h(SAGE_DISCLAIMER)} Les noms sont cités uniquement pour décrire la compatibilité et l’usage.</p>
  </div>
</section>

<section class="section section--plaster" aria-labelledby="migration" id="migration">
  <div class="wrap split">
    <div>
      <p class="eyebrow">Plan de migration</p>
      <h2 id="migration-t">Passer de Sage Paie ou d’Excel à Radex Paie &amp; RH</h2>
      <p class="lead">Une migration sûre se fait en parallèle, sur un mois complet, avant d’abandonner l’ancien outil.</p>
      <p>Le guide détaillé : <a href="/articles/migrer-depuis-sage-ou-excel/">Migrer sa paie depuis Sage ou Excel</a>.</p>
    </div>
    <ol class="steps steps--ornate">
      <li><strong>Exporter</strong> la liste du personnel (identité, CIN, n° CNSS, contrat, salaire, RIB) en CSV depuis votre outil actuel.</li>
      <li><strong>Importer</strong> dans Radex Paie &amp; RH : lots de 5 000 lignes, clés CNSS invalides refusées, erreurs signalées ligne par ligne.</li>
      <li><strong>Paramétrer</strong> la société (ICE, IF, RC, n° CNSS, RIB) et le plan de comptes Sage pour l’OD de paie.</li>
      <li><strong>Comparer</strong> un mois complet en parallèle : bruts, cotisations, IR et nets.</li>
      <li><strong>Valider</strong> la première e-BDS sur Damancom et le premier fichier de virement avec votre banque.</li>
      <li><strong>Comptabiliser</strong> : importez l’OD de paie dans Sage 100 Comptabilité i7, comme avant.</li>
    </ol>
  </div>
</section>

<section class="section" aria-labelledby="qr">
  <div class="narrow">
    <h2 id="qr">Questions fréquentes</h2>
    <details class="faq"><summary>Radex Paie &amp; RH est-il vraiment gratuit&nbsp;?</summary><div class="faq__body"><p>Oui. Le logiciel est gratuit, sans limite de salariés ni de postes. Des services optionnels (hébergement du relais de synchronisation, sauvegardes chiffrées, accompagnement) sont proposés sur demande : <a href="/contact/">contactez-nous</a>.</p></div></details>
    <details class="faq"><summary>Peut-on garder Sage 100 Comptabilité&nbsp;?</summary><div class="faq__body"><p>Oui. Radex Paie &amp; RH exporte l’OD de paie au format d’import de Sage 100 Comptabilité i7, selon votre plan de comptes.</p></div></details>
    <details class="faq"><summary>Comment reprendre les salariés depuis Sage Paie&nbsp;?</summary><div class="faq__body"><p>Exportez la liste du personnel en CSV depuis votre outil actuel, puis importez-la : lots de 5 000 lignes, clés CNSS contrôlées.</p></div></details>
    <p class="mt-2"><a class="btn btn--primary" href="/telecharger/">Télécharger gratuitement</a> <a class="btn btn--ghost" href="/contact/">Être accompagné</a></p>
  </div>
</section>`;
  return {
    path: "/alternative-sage-100-paie/",
    title: "Alternative gratuite à Sage 100 Paie & RH au Maroc",
    description:
      "Alternative gratuite à Sage 100 Paie & RH : paie 2027, e-BDS CNSS, virements SIMT / ISO 20022, export OD Sage 100 Comptabilité i7 et plan de migration.",
    ogTitle: "L’alternative gratuite à Sage 100 Paie & RH",
    body,
    jsonLd: [crumb.ld, faqLd],
    priority: "0.9",
  };
}
