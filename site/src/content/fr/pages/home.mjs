import { DOWNLOADS, LEGAL, ORG_ADDRESS, SITE, downloadUrl, isSet } from "../../../../config/site.mjs";
import { SCREENS } from "../../../../config/screens.mjs";
import { h, sheet, themedPicture } from "../../../templates/helpers.mjs";

export function organizationLd() {
  return {
    "@context": "https://schema.org",
    "@type": "Organization",
    "@id": SITE.origin + "/#organization",
    name: SITE.publisher,
    ...(isSet(LEGAL.companyName) ? { legalName: LEGAL.companyName } : {}),
    url: SITE.origin + "/",
    logo: SITE.origin + "/assets/brand/icon-512.png",
    email: SITE.contactEmail,
    ...(isSet(LEGAL.phone) ? { telephone: LEGAL.phone.replace(/\s+/g, "") } : {}),
    address: { "@type": "PostalAddress", ...ORG_ADDRESS },
    contactPoint: [
      {
        "@type": "ContactPoint",
        contactType: "customer support",
        email: SITE.contactEmail,
        ...(isSet(LEGAL.phone) ? { telephone: LEGAL.phone.replace(/\s+/g, "") } : {}),
        areaServed: "MA",
        availableLanguage: ["fr", "ar"],
      },
    ],
  };
}

export function softwareLd(version) {
  return {
    "@context": "https://schema.org",
    "@type": "SoftwareApplication",
    "@id": SITE.origin + "/#software",
    name: SITE.name,
    applicationCategory: "BusinessApplication",
    applicationSubCategory: "Logiciel de paie",
    operatingSystem: "Windows 10, Windows 11, macOS 12+, Linux (Ubuntu 24.04+, Debian 13+)",
    inLanguage: "fr",
    url: SITE.origin + "/",
    downloadUrl: [downloadUrl("appinstaller"), downloadUrl("windowsSetup"), downloadUrl("macDmg"), downloadUrl("linuxDeb")],
    installUrl: SITE.origin + "/telecharger/",
    softwareVersion: version,
    image: SITE.origin + "/assets/brand/icon-512.png",
    screenshot: SITE.origin + "/assets/img/shots/overview-light-1366.png",
    description:
      "Logiciel de paie et RH gratuit pour les entreprises marocaines : CNSS, AMO et IR 2027, bulletins, e-BDS Damancom, virements SIMT 500 et ISO 20022, export Sage 100 Comptabilité i7, pointeuses ZKTeco.",
    offers: { "@type": "Offer", price: "0", priceCurrency: "MAD", availability: "https://schema.org/InStock", url: SITE.origin + "/telecharger/" },
    publisher: { "@id": SITE.origin + "/#organization" },
    featureList: [
      "Calcul de la paie CNSS, AMO, IR (barème 2027, LF 2027)",
      "Bulletins de paie et livre de paie",
      "Déclaration CNSS e-BDS (Damancom)",
      "Virements de masse SIMT 500 et ISO 20022",
      "Export comptable Sage 100 Comptabilité i7",
      "Pointeuses ZKTeco et état navette",
      "Documents RH avec éditeur de modèles",
      "Synchronisation multi-sites chiffrée de bout en bout",
    ],
  };
}

export default function home(ctx) {
  const websiteLd = {
    "@context": "https://schema.org",
    "@type": "WebSite",
    "@id": SITE.origin + "/#website",
    url: SITE.origin + "/",
    name: SITE.name,
    inLanguage: "fr-MA",
    publisher: { "@id": SITE.origin + "/#organization" },
  };
  const latest = (ctx.articles ?? []).slice(0, 3);

  const step = (n, id, title, text, links) => `<li class="tour__step">
      <div class="tour__text">
        <span class="tour__no"><b>${n}</b>Étape ${n} sur 5</span>
        <h3>${title}</h3>
        <p>${text}</p>
        <p class="actions">${links.map(([href, label]) => `<a class="run" href="${href}">${label}</a>`).join("")}</p>
      </div>
      <figure class="tour__fig"><div class="frame">${themedPicture(id, { sizes: "(min-width: 1100px) 760px, (min-width: 900px) 62vw, 92vw" })}</div><figcaption>${h(SCREENS[id].caption)}</figcaption></figure>
    </li>`;

  const body = `
<section class="hero" aria-labelledby="hero-titre">
  <div class="wrap">
    <div class="hero__grid">
      <div class="hero__copy">
        <h1 id="hero-titre">L’alternative gratuite à <span class="nowrap">Sage 100</span> Paie &amp; RH pour les entreprises marocaines</h1>
        <p class="lead">Calcul CNSS, AMO et IR 2027, bulletins, déclaration e-BDS, virements de masse et export vers Sage 100 Comptabilité i7, dans une application de bureau rapide, en français, avec vos données sur vos postes.</p>
        <div class="actions">
          <a class="btn btn--primary" href="/telecharger/">Télécharger gratuitement</a>
          <a class="btn btn--ghost" href="/alternative-sage-100-paie/">Comparer avec Sage 100</a>
        </div>
        <p class="hero__meta">Pour Windows, macOS et Linux. Version ${h(ctx.latestVersion)}, voir les <a href="/changelog/">nouveautés</a>.</p>
      </div>
      ${sheet({ caption: "Deux bulletins par feuille A4, séparés par un pointillé de découpe : la page telle que l’application l’imprime (données de démonstration)." })}
    </div>
    <dl class="cumuls" aria-label="En bref">
      <div><dt>Licence</dt><dd><strong>Gratuit</strong><span>Sans abonnement, sans limite de salariés</span></dd></div>
      <div><dt>Données</dt><dd><strong>Sur vos postes</strong><span>PostgreSQL 17 embarqué, fonctionne hors ligne</span></dd></div>
      <div><dt>Calcul</dt><dd><strong>Au centime près</strong><span>Montants en centimes entiers, jamais en virgule flottante</span></dd></div>
      <div><dt>Mises à jour</dt><dd><strong>Signées et chiffrées</strong><span>Mises à jour signées, multi-sites chiffré de bout en bout</span></dd></div>
    </dl>
  </div>
</section>

<section class="section" aria-labelledby="mois-titre">
  <div class="wrap">
    <div class="section__head reveal">
      <h2 id="mois-titre">Du pointage à la comptabilité, un seul chemin</h2>
      <p class="lead">Le mois de paie en cinq étapes, avec les écrans de l’application. Chaque étape alimente la suivante : rien n’est ressaisi, tout est contrôlé.</p>
    </div>
    <ol class="tour">
    ${step(1, "navette", "Navette et pointage", "Pointeuses ZKTeco, congés, jours fériés : les jours travaillés du mois sont établis.", [["/fonctionnalites/#f-navette", 'En savoir plus<span class="visually-hidden"> : navette et pointage</span>']])}
    ${step(2, "payroll", "Paie", "Le mois reprend le précédent ; primes, heures supplémentaires et ancienneté sont calculées.", [["/fonctionnalites/#f-paie", 'En savoir plus<span class="visually-hidden"> : paie</span>']])}
    ${step(3, "payslip", "Bulletins", "Bulletins détaillés avec cumuls annuels et livre de paie, en PDF ou imprimés deux par feuille A4.", [["/fonctionnalites/#f-bulletins", 'En savoir plus<span class="visually-hidden"> : bulletins</span>']])}
    ${step(4, "cnss", "Déclaration CNSS", "e-BDS générée depuis le préétabli Damancom, avec entrants et contrôles.", [["/articles/declaration-cnss-e-bds-damancom/", 'Le guide e-BDS']])}
    ${step(5, "exports", "Virements et comptabilité", "Remise SIMT 500 ou ISO 20022 prête pour votre banque, puis OD de paie pour Sage 100 Comptabilité i7, selon votre plan de comptes.", [["/articles/virements-salaires-simt-iso-20022/", "Les virements"], ["/alternative-sage-100-paie/#migration", "Garder Sage 100 Comptabilité"]])}
    </ol>
  </div>
</section>

<section class="section section--band" aria-labelledby="conformite">
  <div class="wrap ledger">
    <div class="ledger__head reveal">
      <h2 id="conformite">Les règles marocaines, dans le moteur de calcul</h2>
      <p class="lead">Taux et barèmes versionnés par date d’effet (règles MA-2027-01-01 pour 2027) et couverts par des tests automatisés.</p>
      <p class="small muted">Outil d’aide : faites valider votre première déclaration par la CNSS et votre premier fichier par votre banque.</p>
    </div>
    <div class="ledger__body">
      <div class="table-scroll"><table>
        <caption>Cotisations sociales 2026 et 2027</caption>
        <thead><tr><th scope="col">Rubrique</th><th scope="col">Part salariale</th><th scope="col">Part patronale</th><th scope="col">Base</th></tr></thead>
        <tbody>
          <tr><th scope="row">CNSS, prestations sociales</th><td>4,48 %</td><td>8,98 %</td><td>plafond 6 000 MAD</td></tr>
          <tr><th scope="row">AMO</th><td>2,26 %</td><td>4,11 %</td><td>sans plafond</td></tr>
          <tr><th scope="row">Allocations familiales</th><td>aucune</td><td>6,40 %</td><td>sans plafond</td></tr>
          <tr><th scope="row">Taxe de formation professionnelle</th><td>aucune</td><td>1,60 %</td><td>sans plafond</td></tr>
        </tbody>
        <tfoot><tr><th scope="row">Prime d’ancienneté (art. 350)</th><td colspan="3">5 à 25 % du salaire de base</td></tr></tfoot>
      </table></div>
      <div>
        <div class="table-scroll"><table>
          <caption>Barème annuel de l’IR 2027 (LF 2027, loi n° 60.26)</caption>
          <thead><tr><th scope="col">Revenu net imposable annuel</th><th scope="col">Taux</th><th scope="col">Somme à déduire</th></tr></thead>
          <tbody>
            <tr><th scope="row">0 à 60 000 MAD</th><td>0 %</td><td>0</td></tr>
            <tr><th scope="row">60 001 à 80 000 MAD</th><td>10 %</td><td>6 000</td></tr>
            <tr><th scope="row">80 001 à 100 000 MAD</th><td>20 %</td><td>14 000</td></tr>
            <tr><th scope="row">100 001 à 180 000 MAD</th><td>34 %</td><td>28 000</td></tr>
            <tr><th scope="row">Au-delà de 180 000 MAD</th><td>37 %</td><td>33 400</td></tr>
          </tbody>
        </table></div>
        <p class="small muted">Barème transitoire de la loi de finances 2027 (BO n° 7568 bis du 11/12/2026) ; la loi ne publie pas les sommes à déduire, calculées ici par continuité. Frais professionnels 45 %, plafonnés à 35 000 MAD par an ; réduction pour charges de famille de 700 MAD par personne à charge, plafonnée à 4 200 MAD par an.</p>
      </div>
      <div>
        <div class="table-scroll"><table>
          <caption>Pour comparaison : barème annuel de l’IR 2026 (CGI, art. 73)</caption>
          <thead><tr><th scope="col">Revenu net imposable annuel</th><th scope="col">Taux</th><th scope="col">Somme à déduire</th></tr></thead>
          <tbody>
            <tr><th scope="row">0 à 40 000 MAD</th><td>0 %</td><td>0</td></tr>
            <tr><th scope="row">40 001 à 60 000 MAD</th><td>10 %</td><td>4 000</td></tr>
            <tr><th scope="row">60 001 à 80 000 MAD</th><td>20 %</td><td>10 000</td></tr>
            <tr><th scope="row">80 001 à 100 000 MAD</th><td>30 %</td><td>18 000</td></tr>
            <tr><th scope="row">100 001 à 180 000 MAD</th><td>34 %</td><td>22 000</td></tr>
            <tr><th scope="row">Au-delà de 180 000 MAD</th><td>37 %</td><td>27 400</td></tr>
          </tbody>
        </table></div>
        <p class="small muted">Les paies de 2026 restent calculées avec ce barème : frais professionnels 35 % (25 % au-delà de 78 000 MAD de brut annuel), plafonnés à 35 000 MAD par an ; 600 MAD par an et par personne à charge (6 au plus). Détail dans <a href="/articles/calcul-ir-2026-bareme-maroc/">Calcul de l’IR 2026</a>.</p>
      </div>
    </div>
  </div>
</section>

<section class="section" aria-labelledby="securite">
  <div class="wrap">
    <div class="section__head reveal">
      <h2 id="securite">Vos données de paie restent chez vous</h2>
      <p class="lead">Ce que l’application garantit, sans configuration particulière.</p>
    </div>
    <dl class="terms">
      ${[
        ["Base locale", "PostgreSQL 17 embarqué en service local, accessible depuis le poste seulement. Tout fonctionne hors ligne."],
        ["Diagnostics sur accord", "Rapports de plantage et statistiques anonymes désactivés par défaut : rien n’est envoyé sans l’accord d’un administrateur."],
        ["Chiffrement de bout en bout", "Synchronisation et sauvegardes distantes chiffrées (AES-256-GCM, X25519 + ML-KEM-768) : le relais ne peut pas lire."],
        ["Comptes et rôles", "Administrateur local, rôles séparés, droits par site, mots de passe Argon2id."],
        ["Mises à jour signées", "Manifeste Ed25519, empreintes SHA-256, sauvegarde préalable et retour arrière automatique."],
        ["Biométrie exclue", "Les pointeuses sont lues en lecture seule ; aucun gabarit de visage ou d’empreinte n’est conservé."],
        ["Exports contrôlés", "Longueurs, totaux et sommes de contrôle vérifiés ; CSV protégés contre l’injection de formules."],
        ["Clôture tracée", "Un mois clôturé fige ses données ; corrections de pointage journalisées."],
      ].map(([k, v]) => `<div><dt>${k}</dt><dd>${v}</dd></div>`).join("\n      ")}
    </dl>
    <p class="actions mt-2"><a class="run" href="/securite/">Sécurité en détail</a><a class="run" href="/confidentialite/">Politique de confidentialité</a></p>
  </div>
</section>

<section class="section section--band" aria-labelledby="sage">
  <div class="wrap split">
    <div class="reveal">
      <h2 id="sage">Passer à Radex Paie &amp; RH, sans quitter Sage 100 Comptabilité</h2>
      <p class="lead">Importez votre personnel en CSV, faites un mois en parallèle, puis continuez d’alimenter Sage 100 Comptabilité i7 avec l’OD de paie exportée par Radex Paie &amp; RH.</p>
      <p class="actions"><a class="btn btn--primary" href="/alternative-sage-100-paie/">Voir le plan de migration</a></p>
    </div>
    <ol class="steps">
      <li><strong>Exportez</strong> la liste du personnel de votre outil actuel en CSV.</li>
      <li><strong>Importez</strong> : clés CNSS contrôlées, lots de 5 000 lignes.</li>
      <li><strong>Comparez</strong> un mois complet en parallèle.</li>
      <li><strong>Déclarez et payez</strong> : e-BDS, virements, OD Sage i7.</li>
    </ol>
  </div>
</section>

${
  latest.length
    ? `<section class="section" aria-labelledby="articles">
  <div class="wrap">
    <div class="section__head reveal"><h2 id="articles">Comprendre la paie marocaine</h2></div>
    <ul class="index" role="list">
      ${latest.map((a) => `<li><p class="index__cat">${h(a.category)}</p><h3><a href="${a.path}">${h(a.title)}</a></h3><p class="index__meta">${a.readingMinutes} min</p><p>${h(a.description)}</p></li>`).join("\n      ")}
    </ul>
    <p class="mt-2"><a class="run" href="/articles/">Tous les articles</a></p>
  </div>
</section>`
    : ""
}

<section class="finale" aria-labelledby="cta">
  <div class="wrap finale__grid">
    <div class="finale__copy">
      <h2 id="cta">Votre prochaine paie, avec Radex Paie &amp; RH</h2>
      <p>Gratuit, pour Windows, macOS et Linux. Besoin d’aide pour démarrer ou reprendre vos données ? Parlons-en.</p>
      <div class="actions">
        <a class="btn btn--primary" href="/telecharger/">Télécharger gratuitement</a>
        <a class="btn btn--ghost" href="/contact/">Nous contacter</a>
      </div>
    </div>
    <div class="total">
      <p class="total__k"><span>Licence Radex Paie &amp; RH</span><b>NET À PAYER</b></p>
      <p class="total__v">0,00<small>MAD</small></p>
      <p class="total__s">Sans abonnement ni limite de salariés. Relais de synchronisation, sauvegardes chiffrées et accompagnement : services optionnels, sur demande.</p>
    </div>
  </div>
</section>`;

  return {
    path: "/",
    title: "Radex Paie & RH — l’alternative gratuite à Sage 100 Paie & RH au Maroc",
    description:
      "Logiciel de paie marocain gratuit : CNSS, AMO, IR 2027, bulletins, e-BDS Damancom, virements SIMT 500 / ISO 20022, export Sage 100 Comptabilité i7, pointeuses ZKTeco.",
    ogTitle: "L’alternative gratuite à Sage 100 Paie & RH",
    body,
    jsonLd: [organizationLd(), softwareLd(ctx.latestVersion), websiteLd],
    priority: "1.0",
    images: ["navette", "payroll", "payslip", "cnss", "exports"],
  };
}

export { DOWNLOADS };
