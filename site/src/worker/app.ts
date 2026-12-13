// Request handling for https://paie.radex.ma (entry point: index.ts): serves the static site from the ASSETS
// binding with security/caching headers, and handles POST /api/contact.

import { handleContact, type ContactEnv } from "./contact";
import { cacheControlFor, withSecurityHeaders } from "./headers";

export interface Env extends ContactEnv {
  ASSETS: Fetcher;
  TURNSTILE_SITE_KEY?: string;
}

// RFC 9116. Served from code so it never depends on dot-directory uploads.
// Update "Expires" at least once a year.
export const SECURITY_TXT = [
  "Contact: mailto:karim@radex.ma",
  "Expires: 2027-12-01T00:00:00.000Z",
  "Preferred-Languages: fr, en",
  "Canonical: https://paie.radex.ma/.well-known/security.txt",
  "Policy: https://paie.radex.ma/securite/#signalement",
  "",
].join("\n");

// Explicit media types for feeds and machine-readable files.
const CONTENT_TYPES: Record<string, string> = {
  "/articles/feed.xml": "application/rss+xml; charset=utf-8",
  "/articles/atom.xml": "application/atom+xml; charset=utf-8",
  "/llms.txt": "text/markdown; charset=utf-8",
  "/llms-full.txt": "text/plain; charset=utf-8",
};

// Pages that no longer exist, permanently redirected.
const REDIRECTS: Record<string, string> = {
  "/tarifs": "/contact/",
  "/tarifs/": "/contact/",
};

const SITE_KEY_RE = /^[0-9A-Za-z_-]{10,100}$/;

function json(status: number, body: unknown, headers: Record<string, string> = {}): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store", ...headers },
  });
}

export async function handle(request: Request, env: Env): Promise<Response> {
  const url = new URL(request.url);

  if (url.pathname === "/api/contact") {
    return withSecurityHeaders(await handleContact(request, env), { cache: "no-store" });
  }
  if (url.pathname.startsWith("/api/")) {
    return withSecurityHeaders(json(404, { ok: false, error: "not_found" }));
  }
  if (request.method !== "GET" && request.method !== "HEAD") {
    return withSecurityHeaders(
      new Response("Méthode non autorisée.\n", { status: 405, headers: { Allow: "GET, HEAD", "Content-Type": "text/plain; charset=utf-8" } }),
    );
  }

  // Retired pages.
  const moved = REDIRECTS[url.pathname];
  if (moved) {
    return withSecurityHeaders(new Response(null, { status: 301, headers: { Location: moved } }), { cache: "public, max-age=86400" });
  }

  if (url.pathname === "/.well-known/security.txt" || url.pathname === "/security.txt") {
    const res = new Response(request.method === "HEAD" ? null : SECURITY_TXT, {
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    });
    return withSecurityHeaders(res, { cache: "public, max-age=86400" });
  }

  let asset = await env.ASSETS.fetch(request);
  const forcedType = CONTENT_TYPES[url.pathname] ?? (url.pathname.endsWith(".xml") ? "application/xml; charset=utf-8" : url.pathname.endsWith(".txt") ? "text/plain; charset=utf-8" : null);
  if (forcedType && asset.status === 200) {
    asset = new Response(asset.body, asset);
    asset.headers.set("Content-Type", forcedType);
  }
  const type = asset.headers.get("content-type");
  const isContact = url.pathname === "/contact/" && asset.status === 200;
  const cache = asset.status === 200 ? cacheControlFor(url.pathname, type) : "no-store";
  let res = withSecurityHeaders(asset, { turnstile: isContact, cache: asset.status >= 300 && asset.status < 400 ? undefined : cache });

  if (isContact && type?.includes("text/html")) {
    // Inject the public Turnstile site key from configuration (wrangler vars).
    const key = env.TURNSTILE_SITE_KEY && SITE_KEY_RE.test(env.TURNSTILE_SITE_KEY) ? env.TURNSTILE_SITE_KEY : "";
    res = new HTMLRewriter()
      .on("[data-turnstile]", {
        element(el) {
          if (key) el.setAttribute("data-sitekey", key);
          else el.setAttribute("data-disabled", "true");
        },
      })
      .transform(res);
  }
  return res;
}
