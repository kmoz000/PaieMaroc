import { DOWNLOADS, LEGAL, ORG_ADDRESS, SAGE_DISCLAIMER, SITE, downloadUrl, isSet } from "../../../../config/site.mjs";
import { band, h, icon, mosaic, riad, seal, soukPath, themedPicture } from "../../../templates/helpers.mjs";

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
      "Logiciel de paie et RH gratuit pour les entreprises marocaines : CNSS, AMO et IR 2026, bulletins, e-BDS Damancom, virements SIMT 500 et ISO 20022, export Sage 100 Comptabilité i7, pointeuses ZKTeco.",
    offers: { "@type": "Offer", price: "0", priceCurrency: "MAD", availability: "https://schema.org/InStock", url: SITE.origin + "/telecharger/" },
    publisher: { "@id": SITE.origin + "/#organization" },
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

  const body = `
<section class="hero">
  <div class="hero__pattern" aria-hidden="true"></div>
  <div class="wrap hero__grid">
    <div class="hero__copy">
      <p class="eyebrow eyebrow--lime">Logiciel gratuit · Paie &amp; RH · Maroc</p>
      <h1>L’alternative gratuite à <span class="nowrap">Sage 100</span> Paie &amp; RH pour les entreprises <em>marocaines</em></h1>
      <p class="lead">Calcul CNSS, AMO et IR 2026, bulletins, déclaration e-BDS, virements de masse et export vers Sage 100 Comptabilité i7 — dans une application de bureau rapide, en français, avec vos données sur vos postes.</p>
      <div class="hero__actions">
        <a class="btn btn--lime" href="/telecharger/">${icon("update")} Télécharger gratuitement</a>
        <a class="btn btn--outline-light" href="/alternative-sage-100-paie/">Comparer avec Sage 100 Paie</a>
      </div>
      <p class="small hero__meta">Windows · macOS · Linux — version ${h(ctx.latestVersion)} · <a href="/changelog/">Nouveautés</a></p>
    </div>
    <div class="hero__window">
      <div class="arch-window">${themedPicture("overview", { eager: true, sizes: "(min-width: 1100px) 600px, (min-width: 900px) 50vw, 92vw" })}</div>
    </div>
  </div>
  <ul class="wrap hero__facts" aria-label="En bref">
    <li><strong>Gratuit</strong><span>Sans abonnement, sans limite de salariés</span></li>
    <li><strong>Local</strong><span>PostgreSQL 17 embarqué, fonctionne hors ligne</span></li>
    <li><strong>Au centime près</strong><span>Montants en centimes entiers, jamais en virgule flottante</span></li>
    <li><strong>Signé et chiffré</strong><span>Mises à jour signées, multi-sites chiffré de bout en bout</span></li>
  </ul>
</section>

<section class="section section--plaster" aria-labelledby="riad-titre">
  <div class="wrap">
    <div class="section__head section__head--center">
      <p class="eyebrow">Visite guidée</p>
      <h2 id="riad-titre">Entrez dans l’application</h2>
      <p class="lead">Choisissez un espace : chaque capture est annotée. Survolez ou touchez les repères numérotés, ou agrandissez l’écran.</p>
    </div>
    ${riad({ prefix: "h-" })}
  </div>
</section>

${band()}

<section class="section" aria-labelledby="souk-titre">
  <div class="wrap">
    <div class="section__head">
      <p class="eyebrow">Le mois de paie</p>
      <h2 id="souk-titre">Du pointage à la comptabilité, un seul chemin</h2>
      <p class="lead">Chaque étape alimente la suivante : rien n’est ressaisi, tout est contrôlé.</p>
    </div>
    ${soukPath(
      [
        ["Navette et pointage", "Pointeuses ZKTeco, congés, jours fériés : les jours travaillés du mois sont établis.", "/fonctionnalites/#f-navette"],
        ["Paie", "Le mois reprend le précédent ; primes, heures supplémentaires et ancienneté sont calculées.", "/fonctionnalites/#f-paie"],
        ["Bulletins", "Bulletins détaillés avec cumuls annuels, livre de paie, impression A4 ou PDF.", "/fonctionnalites/#f-bulletins"],
        ["Déclaration CNSS", "e-BDS générée depuis le préétabli Damancom, avec entrants et contrôles.", "/articles/declaration-cnss-e-bds-damancom/"],
        ["Virements", "Remise SIMT 500 ou ISO 20022 prête pour votre banque.", "/articles/virements-salaires-simt-iso-20022/"],
        ["Comptabilité Sage", "OD de paie pour Sage 100 Comptabilité i7, selon votre plan de comptes.", "/alternative-sage-100-paie/#migration"],
      ],
      "Les étapes du mois de paie",
    )}
  </div>
</section>

<section class="section section--zellige" aria-labelledby="conformite">
  <div class="wrap">
    <div class="section__head section__head--center">
      <p class="eyebrow">Conformité 2026</p>
      <h2 id="conformite">Les règles marocaines, scellées dans le moteur de calcul</h2>
      <p class="lead">Taux et barèmes versionnés (paramètres MA-2026.2) et couverts par des tests automatisés.</p>
    </div>
    <div class="seals" role="list">
      <div role="listitem">${seal("CNSS", "4,48 %<br>8,98 %", "plafond 6 000 MAD")}</div>
      <div role="listitem">${seal("AMO", "2,26 %<br>4,11 %", "sans plafond")}</div>
      <div role="listitem">${seal("IR", "Barème<br>2026", "0 % à 37 %")}</div>
      <div role="listitem">${seal("AF · TFP", "6,40 %<br>1,60 %", "part patronale")}</div>
      <div role="listitem">${seal("Ancienneté", "5 à 25 %", "art. 350")}</div>
    </div>
    <div class="ledger">
      <div class="table-scroll"><table class="rates">
        <caption>Barème annuel de l’IR 2026 (CGI, art. 73)</caption>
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
      <p class="small muted">Frais professionnels 35 % (25 % au-delà de 78 000 MAD de brut annuel), plafonnés à 35 000 MAD par an ; réduction pour charges de famille de 600 MAD par an et par personne (6 au plus). Détail dans <a href="/articles/calcul-ir-2026-bareme-maroc/">Calcul de l’IR 2026</a>. Outil d’aide : faites valider votre première déclaration par la CNSS et votre premier fichier par votre banque.</p>
    </div>
  </div>
</section>

<section class="section" aria-labelledby="securite">
  <div class="wrap">
    <div class="section__head">
      <p class="eyebrow">Sécurité et confidentialité</p>
      <h2 id="securite">Vos données de paie restent chez vous</h2>
      <p class="lead">Chaque carreau de cette mosaïque cache une garantie : survolez-le, touchez-le ou sélectionnez-le au clavier.</p>
    </div>
    ${mosaic(
      [
        ["Base locale", "PostgreSQL 17 embarqué en service local, accessible depuis le poste seulement. Tout fonctionne hors ligne."],
        ["Diagnostics sur accord", "Rapports de plantage et statistiques anonymes désactivés par défaut : rien n’est envoyé sans l’accord d’un administrateur."],
        ["Chiffrement de bout en bout", "Synchronisation et sauvegardes distantes chiffrées (AES-256-GCM, X25519 + ML-KEM-768) : le relais ne peut pas lire."],
        ["Comptes et rôles", "Administrateur local, rôles séparés, droits par site, mots de passe Argon2id."],
        ["Mises à jour signées", "Manifeste Ed25519, empreintes SHA-256, sauvegarde préalable et retour arrière automatique."],
        ["Biométrie exclue", "Les pointeuses sont lues en lecture seule ; aucun gabarit de visage ou d’empreinte n’est conservé."],
        ["Exports contrôlés", "Longueurs, totaux et sommes de contrôle vérifiés ; CSV protégés contre l’injection de formules."],
        ["Clôture tracée", "Un mois clôturé fige ses données ; corrections de pointage journalisées."],
      ],
      { id: "sec" },
    )}
    <p class="mt-2"><a href="/securite/">Sécurité en détail</a> · <a href="/confidentialite/">Politique de confidentialité</a></p>
  </div>
</section>

<section class="section section--plaster" aria-labelledby="sage">
  <div class="wrap split">
    <div>
      <p class="eyebrow">Alternative à Sage 100 Paie</p>
      <h2 id="sage">Passer à Radex Paie &amp; RH, sans quitter Sage 100 Comptabilité</h2>
      <p class="lead">Importez votre personnel en CSV, faites un mois en parallèle, puis continuez d’alimenter Sage 100 Comptabilité i7 avec l’OD de paie exportée par Radex Paie &amp; RH.</p>
      <p><a class="btn btn--primary" href="/alternative-sage-100-paie/">Voir la comparaison et le plan de migration</a></p>
      <p class="small muted">${h(SAGE_DISCLAIMER)}</p>
    </div>
    <ol class="steps steps--ornate">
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
    <div class="section__head"><p class="eyebrow">Articles</p><h2 id="articles">Comprendre la paie marocaine</h2></div>
    <ul class="article-list" role="list">
      ${latest.map((a) => `<li class="article-card"><p class="article-card__cat">${h(a.category)}</p><h3><a href="${a.path}">${h(a.title)}</a></h3><p>${h(a.description)}</p></li>`).join("\n      ")}
    </ul>
    <p class="mt-2"><a href="/articles/">Tous les articles</a></p>
  </div>
</section>`
    : ""
}

<section class="section section--flush-top" aria-labelledby="cta">
  <div class="wrap">
    <div class="cta-arch">
      <div class="cta-arch__inner">
        <h2 id="cta">Votre prochaine paie, avec Radex Paie &amp; RH</h2>
        <p>Gratuit, pour Windows, macOS et Linux. Besoin d’aide pour démarrer ou reprendre vos données ? Parlons-en.</p>
        <div class="hero__actions hero__actions--center">
          <a class="btn btn--lime" href="/telecharger/">Télécharger gratuitement</a>
          <a class="btn btn--outline-light" href="/contact/">Nous contacter</a>
        </div>
      </div>
    </div>
  </div>
</section>`;

  return {
    path: "/",
    title: "Radex Paie & RH — l’alternative gratuite à Sage 100 Paie & RH au Maroc",
    description:
      "Logiciel de paie marocain gratuit : CNSS, AMO, IR 2026, bulletins, e-BDS Damancom, virements SIMT 500 / ISO 20022, export Sage 100 Comptabilité i7, pointeuses ZKTeco.",
    ogTitle: "L’alternative gratuite à Sage 100 Paie & RH",
    body,
    lightbox: true,
    jsonLd: [organizationLd(), softwareLd(ctx.latestVersion), websiteLd],
    priority: "1.0",
    images: ["overview", "payroll"],
  };
}

export { DOWNLOADS };
