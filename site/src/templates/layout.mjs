import { SITE } from "../../config/site.mjs";
import { h, icon } from "./helpers.mjs";

/**
 * Full HTML document.
 * page: { path, title, description, body, jsonLd?, scripts?, noindex?, ogImage? }
 * ctx:  { strings, assets: { css, theme, site, contact }, locale }
 */
export function layout(page, ctx) {
  const { strings: t, assets } = ctx;
  const canonical = SITE.origin + page.path;
  const fullTitle = page.path === "/" ? page.title : `${page.title} — ${SITE.name}`;
  const ogImage = SITE.origin + (page.ogImage ?? "/assets/img/og-image.png");
  const navLinks = t.nav
    .map(([href, label]) => {
      const current = page.path.startsWith(href) ? ' aria-current="page"' : "";
      return `<li><a href="${href}"${current}>${h(label)}</a></li>`;
    })
    .join("");
  const jsonLd = (page.jsonLd ?? [])
    .map((obj) => `<script type="application/ld+json">${JSON.stringify(obj).replace(/</g, "\\u003c")}</script>`)
    .join("\n");
  const scripts = [assets.site, ...(page.scripts ?? []).map((s) => assets[s] ?? s)]
    .map((src) => `<script src="${src}" defer></script>`)
    .join("\n");
  const col = (title, links) =>
    `<div><h2 class="footer__title">${h(title)}</h2><ul>${links
      .map(([href, label]) => `<li><a href="${href}">${h(label)}</a></li>`)
      .join("")}</ul></div>`;

  return `<!doctype html>
<html lang="${t.lang}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${h(fullTitle)}</title>
<meta name="description" content="${h(page.description)}">
<link rel="canonical" href="${canonical}">
${page.noindex ? '<meta name="robots" content="noindex">' : ""}
<meta name="color-scheme" content="light dark">
<meta name="theme-color" content="${SITE.themeColor}">
<meta property="og:type" content="website">
<meta property="og:site_name" content="${h(SITE.name)}">
<meta property="og:locale" content="${t.ogLocale}">
<meta property="og:title" content="${h(fullTitle)}">
<meta property="og:description" content="${h(page.description)}">
<meta property="og:url" content="${canonical}">
<meta property="og:image" content="${ogImage}">
<meta property="og:image:width" content="1200">
<meta property="og:image:height" content="630">
<meta property="og:image:alt" content="${h(SITE.name)} — logiciel de paie et RH pour le Maroc">
<meta name="twitter:card" content="summary_large_image">
<link rel="alternate" hreflang="fr" href="${canonical}">
<link rel="alternate" hreflang="x-default" href="${canonical}">
<link rel="icon" href="/favicon.ico" sizes="32x32">
<link rel="icon" href="/assets/brand/icon.svg" type="image/svg+xml">
<link rel="apple-touch-icon" href="/assets/brand/apple-touch-icon.png">
<link rel="manifest" href="/site.webmanifest">
<link rel="stylesheet" href="${assets.css}">
<script src="${assets.theme}"></script>
${scripts}
${jsonLd}
</head>
<body>
<a class="skip" href="#contenu">${h(t.skip)}</a>
<header class="site-header">
  <div class="wrap site-header__inner">
    <a class="brand" href="/" aria-label="${h(t.homeLabel)}">
      <img src="/assets/brand/icon.svg" width="36" height="36" alt="">
      <span class="brand__name">Radex <strong>Paie&nbsp;&amp;&nbsp;RH</strong></span>
    </a>
    <button class="nav-toggle" type="button" aria-expanded="false" aria-controls="site-nav">
      <span class="visually-hidden">${h(t.menu)}</span><span class="nav-toggle__bars" aria-hidden="true"></span>
    </button>
    <nav id="site-nav" class="site-nav" aria-label="${h(t.navLabel)}">
      <ul>${navLinks}</ul>
      <div class="site-nav__actions">
        <button class="theme-toggle" type="button" title="${h(t.themeToggle)}">
          <span class="visually-hidden">${h(t.themeToggle)}</span>${icon("sun", "icon icon--sun")}${icon("moon", "icon icon--moon")}
        </button>
        <a class="btn btn--primary btn--sm" href="/telecharger/">${h(t.download)}</a>
      </div>
    </nav>
  </div>
</header>
<main id="contenu" tabindex="-1">
${page.body}
</main>
<footer class="site-footer">
  <div class="wrap site-footer__grid">
    <div class="site-footer__about">
      <a class="brand brand--footer" href="/"><img src="/assets/brand/icon.svg" width="32" height="32" alt=""><span class="brand__name">Radex <strong>Paie&nbsp;&amp;&nbsp;RH</strong></span></a>
      <p>${h(t.footer.tagline)}</p>
      <p class="muted small">${h(t.footer.formerly)} ${h(t.footer.noCookies)}</p>
    </div>
    ${col(t.footer.product, t.footer.productLinks)}
    ${col(t.footer.company, t.footer.companyLinks)}
    ${col(t.footer.legal, t.footer.legalLinks)}
  </div>
  <div class="wrap site-footer__bottom">
    <p>© ${ctx.year} ${h(SITE.publisher)}. Tous droits réservés. ${h(SITE.name)} est une marque de ${h(SITE.publisher)}.</p>
    <p><a href="mailto:${SITE.contactEmail}">${SITE.contactEmail}</a></p>
  </div>
</footer>
</body>
</html>
`;
}
