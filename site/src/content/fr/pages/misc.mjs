// FAQ, contact (+ result pages), security, changelog and 404.

import { LEGAL, SITE, isSet } from "../../../../config/site.mjs";
import { h } from "../../../templates/helpers.mjs";
import { CHANGELOG } from "../changelog.mjs";
import { FAQ, faqText } from "../faq.mjs";

const optional = (label, value, html = h(value)) => (isSet(value) ? `${label} : ${html}<br>` : "");
const tel = (v) => `<a href="tel:${v.replace(/[^+\d]/g, "")}">${h(v)}</a>`;

const head = (crumb, title, lead) => `
<header class="page-head">
  <div class="wrap">
    <nav class="breadcrumb" aria-label="Fil d’Ariane"><a href="/">Accueil</a> › ${crumb}</nav>
    <h1>${title}</h1>
    ${lead ? `<p class="lead">${lead}</p>` : ""}
  </div>
</header>`;

export function faq() {
  const groups = FAQ.map(
    (g) => `<section class="faq-group" aria-labelledby="${g.id}">
  <h2 id="${g.id}">${h(g.title)}</h2>
  ${g.items.map((it) => `<details class="faq"><summary>${h(it.q).replace(/ ([?!:;])/g, "&nbsp;$1")}</summary><div class="faq__body">${it.a}</div></details>`).join("\n  ")}
</section>`,
  ).join("\n");
  const count = FAQ.reduce((n, g) => n + g.items.length, 0);
  const ld = {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: FAQ.flatMap((g) =>
      g.items.map((it) => ({ "@type": "Question", name: it.q, acceptedAnswer: { "@type": "Answer", text: faqText(it.a) } })),
    ),
  };
  const body = `${head("FAQ", "Questions fréquentes", `${count} réponses sur l’installation, les données, la conformité, le multi-sites et l’offre.`)}
<div class="section section--tight"><div class="wrap aside-layout">
  <nav class="toc toc--side" aria-label="Rubriques"><ul>${FAQ.map((g) => `<li><a href="#${g.id}">${h(g.title)}</a></li>`).join("")}</ul></nav>
  <div>
  ${groups}
  <p class="muted">Pas de réponse ? <a href="/contact/">Contactez-nous</a> ou consultez la page <a href="/support/">Support</a>.</p>
  </div>
</div></div>`;
  return {
    path: "/faq/",
    title: "Questions fréquentes (FAQ)",
    description: "Installation, avertissements SmartScreen et Gatekeeper, certificat, emplacement des données, sauvegardes, CNSS, banques, multi-sites, mises à jour et licence.",
    body,
    jsonLd: [ld],
    priority: "0.8",
  };
}

export function contact() {
  const subjects = [
    ["commercial", "Demande commerciale / devis"],
    ["demo", "Demande de démonstration"],
    ["support", "Support technique"],
    ["partenariat", "Partenariat / intégrateur"],
    ["securite", "Sécurité"],
    ["autre", "Autre"],
  ];
  const body = `${head("Contact", "Nous contacter", "Démonstration, devis, reprise de données ou question technique : écrivez-nous, nous répondons par e-mail.")}
<section class="section"><div class="wrap grid grid--2 grid--split">
  <div>
    <form id="contact-form" class="form" action="/api/contact" method="post" novalidate>
      <div class="field--row">
        <div class="field"><label for="c-name">Nom et prénom <span class="req" aria-hidden="true">*</span></label>
          <input id="c-name" name="name" autocomplete="name" required minlength="2" maxlength="100"></div>
        <div class="field"><label for="c-email">E-mail professionnel <span class="req" aria-hidden="true">*</span></label>
          <input id="c-email" name="email" type="email" autocomplete="email" required maxlength="254"></div>
      </div>
      <div class="field--row">
        <div class="field"><label for="c-company">Société</label>
          <input id="c-company" name="company" autocomplete="organization" maxlength="150"></div>
        <div class="field"><label for="c-subject">Objet <span class="req" aria-hidden="true">*</span></label>
          <select id="c-subject" name="subject" required>${subjects.map(([v, l]) => `<option value="${v}">${l}</option>`).join("")}</select></div>
      </div>
      <div class="field"><label for="c-message">Message <span class="req" aria-hidden="true">*</span></label>
        <textarea id="c-message" name="message" required minlength="10" maxlength="5000" aria-describedby="c-message-hint"></textarea>
        <span id="c-message-hint" class="hint">10 à 5 000 caractères. N’indiquez pas de données de paie (salaires, CIN, RIB).</span></div>
      <div class="hp" aria-hidden="true"><label for="c-website">Ne pas remplir</label><input id="c-website" name="website" tabindex="-1" autocomplete="off"></div>
      <label class="check"><input type="checkbox" name="consent" required> <span>J’accepte que Radex utilise ces informations pour répondre à ma demande, conformément à la <a href="/confidentialite/#contact">politique de confidentialité</a>. <span class="req" aria-hidden="true">*</span></span></label>
      <div class="cf-turnstile" data-turnstile data-language="fr" data-theme="auto"></div>
      <div id="form-status" class="form-status" role="status" aria-live="polite" tabindex="-1"></div>
      <div><button class="btn btn--primary" type="submit">Envoyer le message</button></div>
      <p class="small muted">Les champs marqués <span class="req">*</span> sont obligatoires. Ce formulaire est protégé par Cloudflare Turnstile.</p>
    </form>
  </div>
  <aside class="card" aria-labelledby="direct">
    <h2 id="direct" class="feature-title">Contact direct</h2>
    <p>E-mail : <a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a></p>
    <p>Sécurité : <a href="/securite/">signalement de vulnérabilité</a></p>
    <p class="muted small">${optional("Adresse", LEGAL.address)}${isSet(LEGAL.phone) ? optional("Téléphone", LEGAL.phone, tel(LEGAL.phone)) : ""}</p>
    <hr>
    <p class="small muted">Les données de ce formulaire sont transmises par e-mail à l’équipe Radex et ne sont utilisées que pour vous répondre. Elles ne sont ni stockées sur ce site ni cédées à des tiers.</p>
  </aside>
</div></section>`;
  return {
    path: "/contact/",
    title: "Contact",
    description: "Contactez Radex pour une démonstration, un devis, une reprise de données ou une question technique sur Radex Paie & RH.",
    body,
    scripts: ["contact", "https://challenges.cloudflare.com/turnstile/v0/api.js"],
    priority: "0.6",
  };
}

export function contactResult(ok) {
  const body = ok
    ? `${head('<a href="/contact/">Contact</a> › Message envoyé', "Merci !", "Votre message a bien été envoyé. Nous vous répondrons par e-mail.")}
<div class="section"><div class="narrow"><p><a class="btn btn--ghost" href="/">Retour à l’accueil</a></p></div></div>`
    : `${head('<a href="/contact/">Contact</a> › Échec', "Le message n’a pas pu être envoyé", "")}
<div class="section"><div class="narrow">
  <p>Vérifiez les champs du formulaire et réessayez, ou écrivez-nous directement à <a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a>.</p>
  <p><a class="btn btn--primary" href="/contact/">Revenir au formulaire</a></p>
</div></div>`;
  return {
    path: ok ? "/contact/merci/" : "/contact/erreur/",
    title: ok ? "Message envoyé" : "Échec de l’envoi",
    description: ok ? "Votre message a été envoyé." : "Le message n’a pas pu être envoyé.",
    body,
    noindex: true,
    sitemap: false,
  };
}

export function security() {
  const body = `${head("Sécurité", "Sécurité", "Comment Radex Paie &amp; RH protège vos données de paie, et comment nous signaler une vulnérabilité.")}
<div class="prose"><div class="narrow">
  <h2 id="architecture">Une architecture locale</h2>
  <ul>
    <li><strong>Données sur vos postes</strong> : base PostgreSQL 17 embarquée, démarrée en service local et accessible uniquement depuis le poste (<code>localhost</code>).</li>
    <li><strong>Comptes</strong> : un administrateur local est créé au premier lancement ; rôles séparés et droits par site ; mots de passe hachés avec Argon2id.</li>
    <li><strong>Calculs</strong> : montants en centimes entiers ; exports contrôlés (longueurs, totaux, sommes de contrôle) ; CSV protégés contre l’injection de formules.</li>
    <li><strong>Pointeuses</strong> : lecture seule des pointages ; aucun gabarit biométrique conservé ; accès distant par WireGuard en espace utilisateur, sans route système.</li>
    <li><strong>Diagnostics facultatifs, désactivés par défaut</strong> : rapports de plantage et statistiques d’utilisation anonymes ne sont envoyés que si un administrateur les active ; ils ne contiennent aucun texte libre, seulement des types d’erreur techniques et des emplacements dans le code, et peuvent être bloqués par stratégie (<code>TelemetryDisabled</code>).</li>
  </ul>
  <h2 id="synchronisation">Synchronisation et sauvegardes chiffrées</h2>
  <p>La synchronisation multi-sites est optionnelle. Chaque modification est signée par son auteur (Ed25519) et chiffrée (AES-256-GCM) avec une clé de groupe distribuée par chiffrement hybride X25519 + ML-KEM-768 (résistant aux ordinateurs quantiques). Le relais ne peut ni lire, ni modifier, ni réordonner les modifications sans que les postes le détectent. Il voit uniquement des métadonnées : identifiants de groupe et de membres, clés publiques, libellés, rôles et sites, tailles, horodatages, adresses IP de connexion (comptées sous forme de hachage salé pour la limitation d’abus).</p>
  <p>Les sauvegardes déposées sur le relais (offre premium) sont chiffrées avec la clé du groupe avant l’envoi ; le relais ne peut pas les ouvrir.</p>
  <h2 id="mises-a-jour">Mises à jour signées</h2>
  <ul>
    <li>Manifeste signé Ed25519 et daté (refus des manifestes périmés ou rejoués), empreintes SHA-256 vérifiées avant installation.</li>
    <li>Sauvegarde de la base avant la première ouverture par une nouvelle version, retour automatique à l’ancienne version en cas d’échec au démarrage.</li>
    <li>Fichier <code>SHA256SUMS.txt</code> publié avec chaque version sur <code>paie-dl.radex.ma</code> ; installateurs Windows et MSIX signés <code>CN=Radex</code>, application macOS signée ad hoc (voir <a href="/telecharger/#verifier">vérifier un téléchargement</a>).</li>
    <li>Préversions signées avec un certificat auto-signé de Radex (voir <a href="/telecharger/#certificat">import du certificat</a>).</li>
  </ul>
  <h2 id="site">Ce site</h2>
  <p>Servi en HTTPS uniquement (HSTS), avec une politique de sécurité du contenu stricte, sans cookie, sans traceur et sans ressource tierce, à l’exception de Cloudflare Turnstile sur la page de contact.</p>
  <h2 id="signalement">Signaler une vulnérabilité</h2>
  <p>Écrivez à <a href="mailto:${SITE.securityEmail}">${SITE.securityEmail}</a> avec l’objet « Sécurité », en décrivant la vulnérabilité, la version concernée et les étapes pour la reproduire. Merci de :</p>
  <ul>
    <li>ne pas divulguer publiquement la vulnérabilité avant sa correction (délai cible : 90 jours) ;</li>
    <li>ne pas accéder aux données d’autrui, ne pas dégrader les services (relais, serveurs de mises à jour, ce site) ;</li>
    <li>ne pas mener de test de déni de service, d’ingénierie sociale ou d’attaque physique.</li>
  </ul>
  <p>Nous accusons réception sous 3 jours ouvrés, vous tenons informé de la correction et, si vous le souhaitez, vous remercions publiquement. Nous ne poursuivrons pas une recherche menée de bonne foi dans ce cadre.</p>
  <p>Fichier <a href="/.well-known/security.txt"><code>/.well-known/security.txt</code></a> (RFC 9116).</p>
</div></div>`;
  return {
    path: "/securite/",
    title: "Sécurité et divulgation responsable",
    description: "Données locales, chiffrement de bout en bout, mises à jour signées, et politique de divulgation responsable des vulnérabilités de Radex Paie & RH.",
    body,
    priority: "0.6",
  };
}

export function changelog() {
  const items = CHANGELOG.map(
    (r) => `<article class="release" aria-labelledby="v-${r.version.replace(/\./g, "-")}">
  <h2 id="v-${r.version.replace(/\./g, "-")}">${r.upcoming ? "À venir" : `Version ${h(r.version)}`}</h2>
  ${r.date ? `<time datetime="${r.date}">${new Date(r.date + "T12:00:00Z").toLocaleDateString("fr-FR", { day: "numeric", month: "long", year: "numeric" })}</time>` : ""}
  <ul>${r.notes.map((n) => `<li>${n}</li>`).join("")}</ul>
</article>`,
  ).join("\n");
  const body = `${head("Nouveautés", "Nouveautés", `Historique des versions de Radex Paie &amp; RH. Téléchargez la dernière version sur la page <a href="/telecharger/">Télécharger</a>.`)}
<div class="section"><div class="narrow">${items}</div></div>`;
  return {
    path: "/changelog/",
    title: "Nouveautés et historique des versions",
    description: "Historique des versions de Radex Paie & RH : nouvelles fonctionnalités, corrections et améliorations.",
    body,
    priority: "0.5",
  };
}

export function notFound() {
  const body = `<section class="notfound"><div class="wrap notfound__grid">
  <div class="notfound__copy">
    <p class="label">Erreur 404</p>
    <h1>Page introuvable</h1>
    <p class="lead">Cette page n’existe pas ou a été déplacée. Comme un bulletin sans salarié : l’en-tête est imprimé, le reste est vide.</p>
    <p class="actions"><a class="btn btn--primary" href="/">Accueil</a><a class="btn btn--ghost" href="/faq/">FAQ</a><a class="btn btn--ghost" href="/contact/">Contact</a></p>
  </div>
  <div class="blank" aria-hidden="true">
    <div class="blank__half blank__half--top">
      <div class="blank__row"><p class="blank__co">Radex Paie &amp; RH</p><p class="blank__box"><b>BULLETIN DE PAIE</b>Période : introuvable</p></div>
      <p class="blank__name"><span>Salarié : aucun</span><span>Matricule 404</span></p>
      <p class="blank__empty">Aucune ligne à imprimer.</p>
    </div>
    <div class="blank__cut"></div>
    <div class="blank__half blank__half--bottom"></div>
  </div>
</div></section>`;
  return { path: "/404.html", title: "Page introuvable", description: "Cette page n’existe pas.", body, noindex: true, sitemap: false, file: "404.html" };
}
