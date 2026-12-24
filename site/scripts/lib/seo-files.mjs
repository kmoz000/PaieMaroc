// Machine-readable files: sitemaps, RSS/Atom feeds, product feed, robots.txt,
// bots.txt, llms.txt and llms-full.txt. All generated from the page list.

import { BOTS, PRIVATE_PATHS } from "../../config/bots.mjs";
import { SCREENS, largestWidth } from "../../config/screens.mjs";
import { DOWNLOADS, SITE, downloadUrl } from "../../config/site.mjs";

const x = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&apos;" })[c]);
const abs = (p) => SITE.origin + p;
const rfc822 = (iso) => new Date(iso + "T08:00:00Z").toUTCString();
const iso = (d) => new Date(d + "T08:00:00Z").toISOString();

/** Plain text from HTML (for llms-full.txt). */
export function textOf(html) {
  return html
    .replace(/<(script|style|nav|svg|button|dialog)[\s\S]*?<\/\1>/g, " ")
    .replace(/<(br|\/p|\/li|\/h[1-6]|\/tr|\/div|\/section|\/header)>/g, "\n")
    .replace(/<li[^>]*>/g, "- ")
    .replace(/<[^>]+>/g, "")
    .replace(/&nbsp;/g, " ")
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'")
    .replace(/[ \t]+/g, " ")
    .replace(/\n\s*\n+/g, "\n\n")
    .trim();
}

export function sitemaps({ pages, articles, today }) {
  const url = (p, lastmod) =>
    `  <url><loc>${x(abs(p.path))}</loc><lastmod>${lastmod}</lastmod><priority>${p.priority ?? "0.5"}</priority></url>`;
  const indexed = pages.filter((p) => p.sitemap !== false && !p.noindex && !p.path.startsWith("/articles/"));
  const pagesXml = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${indexed.map((p) => url(p, p.lastmod ?? today)).join("\n")}
</urlset>
`;
  const articlePages = pages.filter((p) => p.path.startsWith("/articles/"));
  const articlesXml = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${articlePages.map((p) => url(p, p.lastmod ?? articles[0]?.updated ?? today)).join("\n")}
</urlset>
`;
  const withImages = pages.filter((p) => p.images?.length);
  const imagesXml = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">
${withImages
  .map(
    (p) => `  <url>
    <loc>${x(abs(p.path))}</loc>
${p.images.map((id) => `    <image:image><image:loc>${x(abs(`/assets/img/shots/${id}-light-${largestWidth(SCREENS[id])}.png`))}</image:loc></image:image>`).join("\n")}
  </url>`,
  )
  .join("\n")}
</urlset>
`;
  const index = `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${["sitemap-pages.xml", "sitemap-articles.xml", "sitemap-images.xml"].map((f) => `  <sitemap><loc>${abs("/" + f)}</loc><lastmod>${today}</lastmod></sitemap>`).join("\n")}
</sitemapindex>
`;
  return { "sitemap.xml": index, "sitemap-pages.xml": pagesXml, "sitemap-articles.xml": articlesXml, "sitemap-images.xml": imagesXml };
}

export function feeds(articles) {
  const updated = articles.reduce((m, a) => (a.updated > m ? a.updated : m), "1970-01-01");
  const rss = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
<channel>
  <title>${x(SITE.name)} — Articles paie et RH</title>
  <link>${abs("/articles/")}</link>
  <description>Guides pratiques sur la paie marocaine : IR, CNSS, AMO, e-BDS, virements.</description>
  <language>fr-MA</language>
  <lastBuildDate>${rfc822(updated)}</lastBuildDate>
  <atom:link href="${abs("/articles/feed.xml")}" rel="self" type="application/rss+xml"/>
${articles
  .map(
    (a) => `  <item>
    <title>${x(a.title)}</title>
    <link>${abs(a.path)}</link>
    <guid isPermaLink="true">${abs(a.path)}</guid>
    <pubDate>${rfc822(a.date)}</pubDate>
    <category>${x(a.category)}</category>
    <description>${x(a.description)}</description>
  </item>`,
  )
  .join("\n")}
</channel>
</rss>
`;
  const atom = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom" xml:lang="fr-MA">
  <title>${x(SITE.name)} — Articles paie et RH</title>
  <id>${abs("/articles/")}</id>
  <link rel="alternate" type="text/html" href="${abs("/articles/")}"/>
  <link rel="self" type="application/atom+xml" href="${abs("/articles/atom.xml")}"/>
  <updated>${iso(updated)}</updated>
  <author><name>${x(SITE.publisher)}</name><uri>${abs("/")}</uri></author>
${articles
  .map(
    (a) => `  <entry>
    <title>${x(a.title)}</title>
    <id>${abs(a.path)}</id>
    <link rel="alternate" type="text/html" href="${abs(a.path)}"/>
    <published>${iso(a.date)}</published>
    <updated>${iso(a.updated)}</updated>
    <category term="${x(a.category)}"/>
    <summary>${x(a.description)}</summary>
  </entry>`,
  )
  .join("\n")}
</feed>
`;
  return { "articles/feed.xml": rss, "articles/atom.xml": atom };
}

/** Google-style product feed (RSS 2.0 + g: namespace), one item per download. */
export function productFeed(version) {
  const items = [
    ["windows-msix", "Windows (MSIX, mises à jour automatiques)", "appinstaller", "Windows 10 1903+ / Windows 11, x64. Paquet MSIX installé et mis à jour par Windows App Installer."],
    ["windows-setup", "Windows (installateur .exe)", "windowsSetup", "Windows 10 1903+ / Windows 11, x64. Installation par utilisateur, sans droits administrateur."],
    ["macos", "macOS (DMG universel)", "macDmg", "macOS 12 ou plus récent, Apple Silicon et Intel."],
    ["linux", "Linux (paquet .deb)", "linuxDeb", "Ubuntu 24.04+, Debian 13+, x64."],
  ];
  return `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:g="http://base.google.com/ns/1.0">
<channel>
  <title>${x(SITE.name)} — téléchargements</title>
  <link>${abs("/telecharger/")}</link>
  <description>Logiciel de paie et RH gratuit pour les entreprises marocaines, version ${x(version)}.</description>
${items
  .map(
    ([id, label, key, desc]) => `  <item>
    <g:id>radex-paie-rh-${id}</g:id>
    <g:title>${x(`${SITE.name} ${version} — ${label}`)}</g:title>
    <g:description>${x(`Logiciel de paie marocain gratuit : CNSS, AMO, IR 2027, bulletins, e-BDS Damancom, virements SIMT 500 et ISO 20022, export Sage 100 Comptabilité i7. ${desc}`)}</g:description>
    <g:link>${abs("/telecharger/")}</g:link>
    <g:image_link>${abs("/assets/og/telecharger.jpg")}</g:image_link>
    <g:additional_image_link>${abs("/assets/img/shots/overview-light-1920.png")}</g:additional_image_link>
    <g:price>0.00 MAD</g:price>
    <g:availability>in_stock</g:availability>
    <g:condition>new</g:condition>
    <g:brand>Radex</g:brand>
    <g:identifier_exists>no</g:identifier_exists>
    <g:product_type>Logiciel &gt; Paie</g:product_type>
    <g:google_product_category>Software &gt; Computer Software &gt; Business &amp; Productivity Software</g:google_product_category>
    <g:custom_label_0>${x(DOWNLOADS.files[key])}</g:custom_label_0>
    <g:custom_label_1>${x(downloadUrl(key))}</g:custom_label_1>
  </item>`,
  )
  .join("\n")}
</channel>
</rss>
`;
}

export function robotsTxt() {
  const disallow = PRIVATE_PATHS.map((p) => `Disallow: ${p}`).join("\n");
  const groups = BOTS.map((b) => `User-agent: ${b.ua}\n${b.access === "allow" ? `Allow: /\n${disallow}` : "Disallow: /"}`).join("\n\n");
  return `# robots.txt — ${SITE.origin}
# Crawler policy in plain language: ${abs("/bots.txt")}
# Summary of the site for language models: ${abs("/llms.txt")} (full text: ${abs("/llms-full.txt")})
# Generated from site/config/bots.mjs (same source as /bots.txt).

${groups}

User-agent: *
Allow: /
${disallow}

Sitemap: ${abs("/sitemap.xml")}
`;
}

export function botsTxt() {
  const groups = {};
  for (const b of BOTS) (groups[b.kind] ??= []).push(b);
  return `# Politique d’accès des robots — ${SITE.origin}
# Crawler access policy (French). Machine-readable rules: ${abs("/robots.txt")}
# Generated from site/config/bots.mjs, the same source as robots.txt.

Principe
  Toutes les pages publiques (présentation, fonctionnalités, articles, FAQ,
  téléchargements, pages légales) peuvent être explorées, indexées et citées,
  y compris par les assistants et moteurs d’IA.
  Jamais explorés : ${PRIVATE_PATHS.join(", ")}
  Merci de respecter des fréquences raisonnables et d’identifier votre robot.

Résumé pour les modèles de langage : ${abs("/llms.txt")}
Texte intégral des pages principales : ${abs("/llms-full.txt")}
Plans du site : ${abs("/sitemap.xml")}
Flux des articles : ${abs("/articles/feed.xml")}
Contact : ${SITE.contactEmail}

${Object.entries(groups)
  .map(
    ([kind, bots]) => `== ${kind} ==
${bots
  .map(
    (b) => `
User-agent : ${b.ua}
Opérateur  : ${b.operator}
Usage      : ${b.purpose}
Accès      : ${b.access === "allow" ? `autorisé (pages publiques ; refusé : ${PRIVATE_PATHS.join(" ")})` : "refusé"}`,
  )
  .join("\n")}`,
  )
  .join("\n\n")}

== Autres robots ==

User-agent : *
Accès      : autorisé (pages publiques ; refusé : ${PRIVATE_PATHS.join(" ")})
`;
}

export function llmsTxt({ pages, articles, version }) {
  const link = (p, note) => `- [${p.title}](${abs(p.path)})${note ? `: ${note}` : ""}`;
  const find = (path) => pages.find((p) => p.path === path);
  const main = [
    ["/", "présentation, conformité 2026, sécurité"],
    ["/fonctionnalites/", "visite guidée annotée de l’application"],
    ["/alternative-sage-100-paie/", "comparaison factuelle et plan de migration depuis Sage Paie ou Excel"],
    ["/telecharger/", "paquets Windows, macOS, Linux, certificat, SHA-256, déploiement silencieux"],
    ["/faq/", "questions fréquentes"],
    ["/securite/", "architecture locale, chiffrement, divulgation responsable"],
    ["/support/", "obtenir de l’aide"],
  ].map(([p, n]) => link(find(p), n));
  return `# ${SITE.name}

> ${SITE.name}, édité par ${SITE.publisher}, est un logiciel de bureau gratuit de paie et de ressources humaines pour les entreprises marocaines : calcul de la paie (CNSS 4,48 % / 8,98 % plafonnée à 6 000 MAD, AMO 2,26 % / 4,11 %, allocations familiales 6,40 %, TFP 1,60 %, IR au barème 2027, LF 2027), bulletins, livre de paie, déclaration CNSS e-BDS depuis le préétabli Damancom, virements SIMT 500 et ISO 20022, export de l’OD de paie vers Sage 100 Comptabilité i7, état navette et pointeuses ZKTeco, documents RH, synchronisation multi-sites chiffrée de bout en bout. Données stockées localement (PostgreSQL 17) ; rapports de plantage (sans texte libre : types d’erreur techniques et emplacements dans le code uniquement) et statistiques anonymes facultatifs, désactivés par défaut. Windows, macOS et Linux. Version ${version}.

Interface en français. Contact : ${SITE.contactEmail}. Sage et Sage 100 sont des marques de The Sage Group plc ; Radex n’est pas affilié à Sage.

## Pages principales

${main.join("\n")}

## Articles

${articles.map((a) => `- [${a.title}](${abs(a.path)}): ${a.description}`).join("\n")}

## Téléchargements

- [Windows — MSIX (.appinstaller)](${downloadUrl("appinstaller")})
- [Windows — installateur .exe](${downloadUrl("windowsSetup")})
- [macOS — DMG universel](${downloadUrl("macDmg")})
- [Linux — paquet .deb](${downloadUrl("linuxDeb")})
- [Empreintes SHA-256](${downloadUrl("checksums")})

## Optional

- [Texte intégral (llms-full.txt)](${abs("/llms-full.txt")})
- [Nouveautés](${abs("/changelog/")})
- [Politique de confidentialité](${abs("/confidentialite/")})
- [Conditions d’utilisation](${abs("/conditions/")})
- [Politique des robots](${abs("/bots.txt")})
`;
}

export function llmsFullTxt({ pages, articles, version, articleMarkdown }) {
  const order = ["/", "/fonctionnalites/", "/alternative-sage-100-paie/", "/telecharger/", "/faq/", "/securite/", "/support/", "/confidentialite/"];
  const sections = order
    .map((p) => pages.find((x) => x.path === p))
    .filter(Boolean)
    .map((p) => `# ${p.title}\nURL : ${abs(p.path)}\n\n${textOf(p.body)}`);
  const arts = articles.map((a) => `# ${a.title}\nURL : ${abs(a.path)}\nPublié : ${a.date} · mis à jour : ${a.updated} · ${a.author}\n\n${articleMarkdown(a)}`);
  return `${SITE.name} — texte intégral des pages principales et des articles (version ${version}).\nSource : ${SITE.origin}\n\n${[...sections, ...arts].join("\n\n---\n\n")}\n`;
}
