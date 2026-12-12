import { SITE } from "../../../../config/site.mjs";
import { SHOTS } from "../../../../config/shots.mjs";
import { icon, shot } from "../../../templates/helpers.mjs";

export default function home(ctx) {
  const softwareLd = {
    "@context": "https://schema.org",
    "@type": "SoftwareApplication",
    name: SITE.name,
    alternateName: SITE.formerName,
    applicationCategory: "BusinessApplication",
    applicationSubCategory: "Payroll",
    operatingSystem: "Windows 10 (1903+), Windows 11, macOS 12+, Ubuntu 24.04+/Debian 13+ x64",
    inLanguage: "fr",
    url: SITE.origin + "/",
    downloadUrl: SITE.origin + "/telecharger/",
    softwareVersion: ctx.latestVersion,
    image: SITE.origin + "/assets/img/og-image.png",
    screenshot: SITE.origin + "/assets/img/shots/overview-light-1366.png",
    description:
      "Logiciel de paie et RH pour les entreprises marocaines : calcul CNSS, AMO et IR 2026, bulletins, e-BDS CNSS, virements SIMT 500 et ISO 20022, export Sage 100 i7, pointeuses ZKTeco.",
    publisher: { "@type": "Organization", name: SITE.publisher, email: SITE.contactEmail, url: SITE.origin },
    featureList: [
      "Calcul de la paie CNSS, AMO, IR (barème 2026)",
      "Bulletins de paie et livre de paie",
      "Déclaration CNSS e-BDS (Damancom)",
      "Virements de masse SIMT 500 et ISO 20022",
      "Export comptable Sage 100 Comptabilité i7",
      "Pointeuses ZKTeco et état navette",
      "Documents RH avec éditeur de modèles",
      "Synchronisation multi-sites chiffrée de bout en bout",
    ],
  };
  const orgLd = {
    "@context": "https://schema.org",
    "@type": "Organization",
    name: SITE.publisher,
    url: SITE.origin,
    logo: SITE.origin + "/assets/brand/icon-512.png",
    email: SITE.contactEmail,
  };

  const feature = (id, eyebrow, title, text, bullets, flip = false) => `
<div class="feature-row${flip ? " feature-row--flip" : ""}">
  <div>
    <span class="eyebrow">${eyebrow}</span>
    <h3 class="feature-title">${title}</h3>
    <p class="lead">${text}</p>
    <ul class="checks">${bullets.map((b) => `<li>${b}</li>`).join("")}</ul>
  </div>
  ${shot(SHOTS, id)}
</div>`;

  const body = `
<section class="hero">
  <div class="wrap hero__grid">
    <div>
      <span class="eyebrow eyebrow--lime">Paie &amp; RH · Maroc · Barème 2026</span>
      <h1>La paie marocaine, <em>calculée, contrôlée et déclarée.</em></h1>
      <p class="lead">Radex Paie &amp; RH prépare vos bulletins, vos déclarations CNSS e-BDS et vos virements de masse — sur vos postes, avec vos données, sans abonnement cloud obligatoire.</p>
      <div class="hero__actions">
        <a class="btn btn--lime" href="/telecharger/">${icon("update")} Télécharger gratuitement</a>
        <a class="btn btn--outline-light" href="/contact/">Demander une démo</a>
      </div>
      <p class="small">Windows, macOS et Linux · Version ${ctx.latestVersion} · <a href="/changelog/">Nouveautés</a></p>
      <ul class="hero__badges" aria-label="Points clés">
        <li>CNSS · AMO · IR 2026</li><li>e-BDS Damancom</li><li>SIMT 500 · ISO 20022</li><li>Sage 100 i7</li><li>ZKTeco</li>
      </ul>
    </div>
    ${shot(SHOTS, "overview", { eager: true, sizes: "(min-width: 1100px) 620px, (min-width: 900px) 52vw, 92vw" })}
  </div>
  <div class="wrap strip" aria-label="En bref">
    <div><strong>100 % local</strong><span>PostgreSQL 17 embarqué, données de paie jamais en clair dans le cloud</span></div>
    <div><strong>Au centime près</strong><span>Montants en centimes entiers, jamais en virgule flottante</span></div>
    <div><strong>Chiffré de bout en bout</strong><span>Synchronisation multi-sites optionnelle via relais</span></div>
    <div><strong>Mises à jour signées</strong><span>Ed25519, SHA-256 et retour arrière automatique</span></div>
  </div>
</section>

<section class="section" aria-labelledby="valeur">
  <div class="wrap">
    <div class="section__head section__head--center">
      <span class="eyebrow">Pourquoi Radex Paie &amp; RH</span>
      <h2 id="valeur">Toute la chaîne paie, du pointage au virement</h2>
      <p class="lead">Un seul logiciel, en français, pensé pour les obligations marocaines : vous saisissez une fois, l’application contrôle à chaque étape.</p>
    </div>
    <div class="grid grid--3">
      <article class="card card--feature"><span class="icon-wrap">${icon("calc")}</span><h3>Paie conforme 2026</h3><p>CNSS, AMO, allocations familiales, TFP, CIMR, IR au barème annuel 2026 avec frais professionnels et charges de famille. Calcul net → brut inclus.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("shield")}</span><h3>Déclarations CNSS</h3><p>Génération de l’e-BDS depuis le préétabli Damancom, détection des entrants, contrôles de longueur, totaux et sommes de contrôle avant remise.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("bank")}</span><h3>Virements et comptabilité</h3><p>Remises SIMT 500 et ISO 20022 (pain.001), CSV, OD de paie pour Sage 100 Comptabilité i7, livre de paie mensuel.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("clock")}</span><h3>Présence et pointeuses</h3><p>État navette mensuel, congés, journal de pointage auditable et pointeuses ZKTeco (Standalone, PUSH/ADMS, profil MB10-VL).</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("doc")}</span><h3>Documents RH</h3><p>Attestations de travail et de salaire, certificat de travail, solde de tout compte — avec un éditeur de modèles façon Word et la signature de documents.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("sync")}</span><h3>Multi-sites</h3><p>Siège, établissements et postes jumeaux synchronisés par un relais chiffré de bout en bout ; droits par site et par rôle.</p></article>
    </div>
  </div>
</section>

<section class="section section--soft" aria-labelledby="fonctions">
  <div class="wrap">
    <div class="section__head">
      <span class="eyebrow">En images</span>
      <h2 id="fonctions">Conçu pour le quotidien des services RH</h2>
      <p class="lead">Captures réalisées avec des données de démonstration.</p>
    </div>
    ${feature("payroll", "Préparer la paie", "Chaque mois, repartez du précédent", "Les collaborateurs, jours, primes et avances sont repris automatiquement. Vous ajustez, l’application recalcule et signale les anomalies avant la clôture.", ["Salaire de base au prorata, heures supplémentaires 25/50/100 %, prime d’ancienneté", "Rubriques variables : primes imposables, indemnités exonérées, retenues", "Clôture réversible : un mois clôturé fige ses données"])}
    ${feature("cnss", "CNSS", "Une e-BDS contrôlée, à partir du seul préétabli", "Importez le préétabli du mois : Radex Paie &amp; RH le rapproche de votre paie, ajoute les entrants et produit la déclaration B00–B06 prête pour Damancom.", ["Cas SO, DE, IT, IL, AT, CS, MS, MP et main-d’œuvre occasionnelle", "Blocage si un salarié du préétabli manque", "Contrôles des plafonds, des jours et des totaux"], true)}
    ${feature("exports", "Sorties", "Banque et comptabilité sans ressaisie", "Générez la remise de virements, le bordereau CNSS, le livre de paie et l’écriture de paie pour Sage 100 i7 depuis le même écran.", ["SIMT 500 découpé par 99 999 opérations, ISO 20022 pain.001.001.03", "CSV UTF-8 protégé contre l’injection tableur", "OD de paie Sage 100 Comptabilité i7 avec votre plan de comptes"])}
    ${feature("templates", "Documents RH", "Vos modèles, à votre en-tête", "Personnalisez attestations, certificats et reçus dans un éditeur de texte riche ; les champs du salarié et de la société sont remplis automatiquement.", ["Champs de fusion : CIN, CNSS, poste, ancienneté, salaire…", "Indemnité de licenciement (art. 53), congés non pris, préavis", "Impression ou PDF en A4"], true)}
    <p class="center mt-3"><a class="btn btn--ghost" href="/fonctionnalites/">Voir toutes les fonctionnalités</a></p>
  </div>
</section>

<section class="section" aria-labelledby="conformite">
  <div class="wrap">
    <div class="grid grid--2 grid--split">
      <div>
        <span class="eyebrow">Conformité</span>
        <h2 id="conformite">Les règles marocaines, versionnées et testées</h2>
        <p class="lead">Les taux et barèmes sont intégrés au moteur de calcul et couverts par des tests automatisés. Chaque changement réglementaire fait l’objet d’une nouvelle version.</p>
        <ul class="checks">
          <li><strong>IR</strong> : barème annuel 2026 (CGI, art. 73), frais professionnels 35 % / 25 % plafonnés à 35 000 MAD par an, réduction pour charges de famille.</li>
          <li><strong>CNSS</strong> : prestations sociales plafonnées à 6 000 MAD, allocations familiales, TFP.</li>
          <li><strong>AMO</strong> : cotisation salariale et patronale, avec la participation patronale complémentaire.</li>
          <li><strong>Code du travail</strong> : heures supplémentaires (art. 196–201), jours fériés payés (art. 217–227), ancienneté (art. 350), indemnité de licenciement (art. 53).</li>
        </ul>
        <p class="small muted">Radex Paie &amp; RH est un outil d’aide : faites valider votre premier fichier par votre banque et votre première déclaration par la CNSS. Voir aussi les <a href="/faq/#conformite">questions sur la conformité</a>.</p>
      </div>
      <div class="card">
        <h3 class="mt-0">Taux 2026 appliqués</h3>
        <div class="table-scroll"><table class="rates">
          <caption class="visually-hidden">Taux de cotisations appliqués en 2026</caption>
          <thead><tr><th scope="col">Cotisation</th><th scope="col">Salarié</th><th scope="col">Employeur</th></tr></thead>
          <tbody>
            <tr><td>CNSS prestations sociales (plafond 6 000 MAD)</td><td>4,48 %</td><td>8,98 %</td></tr>
            <tr><td>AMO</td><td>2,26 %</td><td>4,11 %</td></tr>
            <tr><td>Allocations familiales</td><td>—</td><td>6,40 %</td></tr>
            <tr><td>Taxe de formation professionnelle</td><td>—</td><td>1,60 %</td></tr>
          </tbody>
        </table></div>
        <h3>Barème IR annuel 2026</h3>
        <div class="table-scroll"><table class="rates">
          <caption class="visually-hidden">Barème annuel de l’impôt sur le revenu 2026</caption>
          <thead><tr><th scope="col">Revenu net imposable annuel</th><th scope="col">Taux</th><th scope="col">Somme à déduire</th></tr></thead>
          <tbody>
            <tr><td>0 à 40 000 MAD</td><td>0 %</td><td>0</td></tr>
            <tr><td>40 001 à 60 000 MAD</td><td>10 %</td><td>4 000</td></tr>
            <tr><td>60 001 à 80 000 MAD</td><td>20 %</td><td>10 000</td></tr>
            <tr><td>80 001 à 100 000 MAD</td><td>30 %</td><td>18 000</td></tr>
            <tr><td>100 001 à 180 000 MAD</td><td>34 %</td><td>22 000</td></tr>
            <tr><td>Au-delà de 180 000 MAD</td><td>37 %</td><td>27 400</td></tr>
          </tbody>
        </table></div>
      </div>
    </div>
  </div>
</section>

<section class="section section--soft" aria-labelledby="securite">
  <div class="wrap">
    <div class="section__head">
      <span class="eyebrow">Sécurité et confidentialité</span>
      <h2 id="securite">Vos données de paie restent chez vous</h2>
      <p class="lead">Salaires, CIN, RIB et pointages sont stockés dans une base PostgreSQL locale qui n’écoute que sur votre poste. Aucune télémétrie.</p>
    </div>
    <div class="grid grid--4">
      <article class="card card--feature"><span class="icon-wrap">${icon("db")}</span><h3>Base locale</h3><p>PostgreSQL 17 embarqué, service local, accès limité à <code>localhost</code>. Fonctionne hors ligne.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("lock")}</span><h3>Chiffrement de bout en bout</h3><p>La synchronisation multi-sites et les sauvegardes distantes sont chiffrées (AES-256-GCM, X25519 + ML-KEM-768) : le relais ne peut pas les lire.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("key")}</span><h3>Comptes et rôles</h3><p>Administrateur local obligatoire, rôles séparés, droits par site, mots de passe hachés avec Argon2id.</p></article>
      <article class="card card--feature"><span class="icon-wrap">${icon("update")}</span><h3>Mises à jour signées</h3><p>Manifeste signé Ed25519, empreintes SHA-256, sauvegarde de la base avant chaque mise à jour et retour arrière automatique.</p></article>
    </div>
    <p class="mt-2"><a href="/securite/">En savoir plus sur la sécurité</a> · <a href="/confidentialite/">Politique de confidentialité</a></p>
  </div>
</section>

<section class="section" aria-labelledby="temoignages">
  <div class="wrap">
    <div class="section__head section__head--center">
      <span class="eyebrow">Ils nous font confiance</span>
      <h2 id="temoignages">Témoignages</h2>
      <p><span class="tag">Emplacement réservé</span></p>
      <p class="muted">Les témoignages clients seront publiés ici avec l’accord écrit de leurs auteurs.</p>
    </div>
    <div class="grid grid--3">
      ${[1, 2, 3]
        .map(
          (n) => `<figure class="card quote"><blockquote><p class="muted">[À COMPLÉTER : témoignage client n° ${n}]</p></blockquote><figcaption>[Nom, fonction — entreprise, ville]</figcaption></figure>`,
        )
        .join("")}
    </div>
  </div>
</section>

<section class="section section--flush-top" aria-labelledby="cta">
  <div class="wrap">
    <div class="cta">
      <div>
        <h2 id="cta">Prêt à préparer votre prochaine paie ?</h2>
        <p>Téléchargez Radex Paie &amp; RH pour Windows, macOS ou Linux, ou contactez-nous pour une démonstration et une reprise de vos données.</p>
      </div>
      <div class="hero__actions">
        <a class="btn btn--lime" href="/telecharger/">Télécharger</a>
        <a class="btn btn--outline-light" href="/contact/">Nous contacter</a>
      </div>
    </div>
  </div>
</section>`;

  return {
    path: "/",
    title: `${SITE.name} — Logiciel de paie et RH pour le Maroc (CNSS, AMO, IR 2026)`,
    description:
      "Logiciel de paie marocain : CNSS, AMO, IR 2026, bulletins, e-BDS Damancom, virements SIMT 500 / ISO 20022, Sage 100 i7, pointeuses ZKTeco. Données stockées localement.",
    body,
    jsonLd: [softwareLd, orgLd],
    priority: "1.0",
  };
}

