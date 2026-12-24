// Articles: Markdown files in src/content/fr/articles/*.md with front matter
// (title, description, slug, date, updated, author, category, readingMinutes).

import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { SITE } from "../../../../config/site.mjs";
import { breadcrumb, h } from "../../../templates/helpers.mjs";

const REQUIRED = ["title", "description", "slug", "date", "updated", "author", "category"];
const dateFr = (iso) => new Date(iso + "T12:00:00Z").toLocaleDateString("fr-FR", { day: "numeric", month: "long", year: "numeric" });

export function loadArticles(dir, marked) {
  return readdirSync(dir)
    .filter((f) => f.endsWith(".md"))
    .map((f) => {
      const raw = readFileSync(path.join(dir, f), "utf8");
      const m = raw.match(/^---\n([\s\S]*?)\n---\n([\s\S]*)$/);
      if (!m) throw new Error(`Missing front matter: ${f}`);
      const meta = Object.fromEntries(
        m[1].split("\n").filter(Boolean).map((l) => [l.slice(0, l.indexOf(":")).trim(), l.slice(l.indexOf(":") + 1).trim()]),
      );
      for (const k of REQUIRED) if (!meta[k]) throw new Error(`${f}: missing "${k}"`);
      if (meta.slug !== f.replace(/\.md$/, "")) throw new Error(`${f}: slug must match the file name`);
      const md = m[2].replace(/^(#{2,6}) (.+?) \{#([\w-]+)\}$/gm, (_, hashes, text, id) => `<h${hashes.length} id="${id}">${marked.parseInline(text)}</h${hashes.length}>`);
      let html = marked.parse(md, { gfm: true });
      html = html.replace(/<table>/g, '<div class="table-scroll"><table>').replace(/<\/table>/g, "</table></div>");
      // External links open normally but never leak the referrer.
      html = html.replace(/<a href="(https?:\/\/(?!paie\.radex\.ma)[^"]+)"/g, '<a href="$1" rel="noopener noreferrer"');
      const words = m[2].replace(/[#*`>|[\]()-]/g, " ").split(/\s+/).filter(Boolean).length;
      return { ...meta, path: `/articles/${meta.slug}/`, html, words, readingMinutes: Number(meta.readingMinutes) || Math.max(1, Math.round(words / 220)) };
    })
    .sort((a, b) => (a.date === b.date ? a.title.localeCompare(b.title, "fr") : b.date.localeCompare(a.date)));
}

export function articlePage(a, all) {
  const crumb = breadcrumb([["/articles/", "Articles"], [a.path, a.title]]);
  const toc = [...a.html.matchAll(/<h2 id="([\w-]+)">(.*?)<\/h2>/g)];
  const related = all.filter((x) => x.slug !== a.slug && x.category === a.category).concat(all.filter((x) => x.slug !== a.slug && x.category !== a.category)).slice(0, 3);
  const ld = {
    "@context": "https://schema.org",
    "@type": "Article",
    headline: a.title,
    description: a.description,
    inLanguage: "fr-MA",
    datePublished: a.date,
    dateModified: a.updated,
    author: { "@type": "Organization", name: a.author, url: SITE.origin + "/" },
    publisher: { "@id": SITE.origin + "/#organization", "@type": "Organization", name: SITE.publisher, logo: { "@type": "ImageObject", url: SITE.origin + "/assets/brand/icon-512.png" } },
    mainEntityOfPage: SITE.origin + a.path,
    image: SITE.origin + `/assets/og/${a.ogSlug}.jpg`,
    articleSection: a.category,
    wordCount: a.words,
  };
  const body = `
<header class="page-head page-head--zellige">
  <div class="narrow">
    ${crumb.html}
    <p class="eyebrow">${h(a.category)}</p>
    <h1>${h(a.title)}</h1>
    <p class="lead">${h(a.description)}</p>
    <p class="article-meta">Par ${h(a.author)} · publié le <time datetime="${a.date}">${dateFr(a.date)}</time> · mis à jour le <time datetime="${a.updated}">${dateFr(a.updated)}</time> · ${a.readingMinutes} min de lecture</p>
  </div>
</header>
<article class="prose article">
  <div class="narrow">
    ${toc.length > 2 ? `<nav class="toc" aria-label="Sommaire"><ul>${toc.map(([, id, t]) => `<li><a href="#${id}">${t}</a></li>`).join("")}</ul></nav>` : ""}
    ${a.html}
    <aside class="article-cta" aria-label="Essayer Radex Paie &amp; RH">
      <p><strong>Radex Paie &amp; RH applique ces règles automatiquement.</strong> Logiciel de paie marocain gratuit pour Windows, macOS et Linux.</p>
      <p><a class="btn btn--primary" href="/telecharger/">Télécharger gratuitement</a> <a class="btn btn--ghost" href="/fonctionnalites/">Voir les fonctionnalités</a></p>
    </aside>
  </div>
</article>
<section class="section section--plaster" aria-labelledby="related">
  <div class="wrap">
    <h2 id="related">À lire aussi</h2>
    <ul class="article-list" role="list">${related.map(card).join("")}</ul>
  </div>
</section>`;
  return {
    path: a.path,
    title: a.title,
    description: a.description,
    ogTitle: a.title,
    ogEyebrow: a.category,
    body,
    jsonLd: [crumb.ld, ld],
    article: { date: a.date, updated: a.updated, author: a.author, category: a.category },
    priority: "0.7",
    lastmod: a.updated,
  };
}

const card = (a) =>
  `<li class="article-card"><p class="article-card__cat">${h(a.category)}</p><h3><a href="${a.path}">${h(a.title)}</a></h3><p>${h(a.description)}</p><p class="article-card__meta"><time datetime="${a.updated}">${dateFr(a.updated)}</time> · ${a.readingMinutes} min</p></li>`;

export function articlesIndex(all) {
  const crumb = breadcrumb([["/articles/", "Articles"]]);
  const ld = {
    "@context": "https://schema.org",
    "@type": "CollectionPage",
    name: "Articles paie et RH au Maroc",
    url: SITE.origin + "/articles/",
    inLanguage: "fr-MA",
    hasPart: all.map((a) => ({ "@type": "Article", headline: a.title, url: SITE.origin + a.path, datePublished: a.date, dateModified: a.updated })),
  };
  const body = `
<header class="page-head page-head--zellige">
  <div class="wrap">
    ${crumb.html}
    <h1>Articles : la paie marocaine, expliquée</h1>
    <p class="lead">IR 2026, CNSS et AMO, heures supplémentaires, ancienneté, solde de tout compte, e-BDS, virements et migration : des guides pratiques, avec des exemples chiffrés. <a href="/articles/feed.xml">Flux RSS</a> · <a href="/articles/atom.xml">Atom</a></p>
  </div>
</header>
<section class="section" aria-labelledby="liste-articles">
  <div class="wrap"><h2 id="liste-articles" class="visually-hidden">Tous les articles</h2><ul class="article-list article-list--all" role="list">${all.map(card).join("")}</ul></div>
</section>`;
  return {
    path: "/articles/",
    title: "Articles paie et RH au Maroc : IR, CNSS, AMO, e-BDS",
    description: "Guides pratiques sur la paie marocaine 2026 : barème IR, cotisations CNSS et AMO, heures supplémentaires, ancienneté, solde de tout compte, e-BDS, virements.",
    ogTitle: "La paie marocaine, expliquée",
    body,
    jsonLd: [crumb.ld, ld],
    priority: "0.8",
  };
}
