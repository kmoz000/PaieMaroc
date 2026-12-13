import { env, exports } from "cloudflare:workers";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanLine, cleanText, memoryLimit } from "../src/worker/contact";
import { handle, type Env } from "../src/worker/app";

const ORIGIN = "https://paie.radex.ma";

// --- helpers -----------------------------------------------------------------

interface Sent {
  from: { name: string; email: string };
  to: string;
  replyTo: { name: string; email: string };
  subject: string;
  text: string;
  html?: string;
}

function fakeEmail(fail = false) {
  const sent: Sent[] = [];
  const binding = {
    send: vi.fn(async (msg: Sent) => {
      if (fail) throw new Error("destination address not verified");
      sent.push(msg);
      return { messageId: "test-id" };
    }),
  };
  return { binding: binding as unknown as SendEmail, sent, spy: binding.send };
}

function fakeLimiter(allow: boolean) {
  return { limit: vi.fn(async () => ({ success: allow })) } as unknown as RateLimit;
}

function stubSiteverify(success: boolean) {
  const real = globalThis.fetch;
  return vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : input.url;
    if (url.startsWith("https://challenges.cloudflare.com/turnstile/v0/siteverify")) {
      return Response.json({ success, "error-codes": success ? [] : ["invalid-input-response"] });
    }
    return real(input, init);
  });
}

function testEnv(over: Partial<Env> = {}): Env {
  return {
    ASSETS: env.ASSETS,
    TURNSTILE_SITE_KEY: "1x00000000000000000000AA",
    TURNSTILE_SECRET_KEY: "test-secret",
    CONTACT_TO: "karim@radex.ma",
    CONTACT_FROM: "site-contact@radex.ma",
    CONTACT_LIMITER: fakeLimiter(true),
    ...over,
  };
}

const valid = {
  name: "Aicha Bennani",
  email: "aicha@example.ma",
  company: "Atlas SARL",
  subject: "demo",
  message: "Bonjour, nous voudrions une démonstration pour 120 salariés.",
  consent: true,
  "cf-turnstile-response": "XXXX.DUMMY.TOKEN.XXXX",
};

let ipCounter = 0;
function post(body: unknown, headers: Record<string, string> = {}) {
  ipCounter += 1;
  return new Request(`${ORIGIN}/api/contact`, {
    method: "POST",
    headers: {
      "content-type": "application/json",
      accept: "application/json",
      origin: ORIGIN,
      "cf-connecting-ip": `203.0.113.${ipCounter % 250}`,
      ...headers,
    },
    body: typeof body === "string" ? body : JSON.stringify(body),
  });
}

afterEach(() => vi.restoreAllMocks());

// --- static site + headers ---------------------------------------------------------

describe("static pages and headers", () => {
  it("serves the home page with strict security headers", async () => {
    const res = await exports.default.fetch(`${ORIGIN}/`);
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toContain("text/html");
    const csp = res.headers.get("content-security-policy") ?? "";
    expect(csp).toContain("default-src 'none'");
    expect(csp).toContain("script-src 'self'");
    expect(csp).not.toContain("unsafe-inline");
    expect(csp).not.toContain("challenges.cloudflare.com");
    expect(csp).toContain("frame-ancestors 'none'");
    expect(res.headers.get("strict-transport-security")).toMatch(/max-age=\d{8}/);
    expect(res.headers.get("x-content-type-options")).toBe("nosniff");
    expect(res.headers.get("referrer-policy")).toBe("strict-origin-when-cross-origin");
    expect(res.headers.get("permissions-policy")).toContain("camera=()");
    expect(res.headers.get("cache-control")).toContain("must-revalidate");
    const html = await res.text();
    expect(html).toContain('<link rel="canonical" href="https://paie.radex.ma/">');
    expect(html).toContain('"@type":"SoftwareApplication"');
  });

  it("gives fingerprinted assets an immutable cache", async () => {
    const html = await (await exports.default.fetch(`${ORIGIN}/`)).text();
    const css = html.match(/href="(\/assets\/site\.[0-9a-f]{10}\.css)"/)?.[1];
    expect(css).toBeTruthy();
    const res = await exports.default.fetch(`${ORIGIN}${css}`);
    expect(res.status).toBe(200);
    expect(res.headers.get("cache-control")).toBe("public, max-age=31536000, immutable");
    expect(res.headers.get("x-content-type-options")).toBe("nosniff");
  });

  it("serves every main page", async () => {
    for (const path of ["/fonctionnalites/", "/telecharger/", "/support/", "/faq/", "/contact/", "/confidentialite/", "/conditions/", "/mentions-legales/", "/securite/", "/changelog/"]) {
      const res = await exports.default.fetch(`${ORIGIN}${path}`);
      expect(res.status, path).toBe(200);
      await res.arrayBuffer();
    }
  });

  it("returns the 404 page with headers for unknown paths", async () => {
    const res = await exports.default.fetch(`${ORIGIN}/nexiste-pas/`);
    expect(res.status).toBe(404);
    expect(await res.text()).toContain("Page introuvable");
    expect(res.headers.get("content-security-policy")).toContain("default-src 'none'");
    expect(res.headers.get("cache-control")).toBe("no-store");
  });

  it("serves robots.txt, sitemap.xml and security.txt", async () => {
    const robots = await exports.default.fetch(`${ORIGIN}/robots.txt`);
    expect(await robots.text()).toContain("Sitemap: https://paie.radex.ma/sitemap.xml");
    const sitemap = await (await exports.default.fetch(`${ORIGIN}/sitemap-pages.xml`)).text();
    expect(sitemap).toContain("<loc>https://paie.radex.ma/confidentialite/</loc>");
    expect(sitemap).not.toContain("/contact/merci/");
    const sec = await exports.default.fetch(`${ORIGIN}/.well-known/security.txt`);
    expect(sec.status).toBe(200);
    const text = await sec.text();
    expect(text).toContain("Contact: mailto:karim@radex.ma");
    const expires = Date.parse(text.match(/Expires: (.+)/)![1]!);
    expect(expires).toBeGreaterThan(Date.now());
    expect(sec.headers.get("strict-transport-security")).toBeTruthy();
  });

  it("allows Turnstile only on /contact/ and injects the site key", async () => {
    const res = await exports.default.fetch(`${ORIGIN}/contact/`);
    expect(res.headers.get("content-security-policy")).toContain("script-src 'self' https://challenges.cloudflare.com");
    expect(res.headers.get("content-security-policy")).toContain("frame-src https://challenges.cloudflare.com");
    expect(await res.text()).toContain('data-sitekey="1x00000000000000000000AA"');
  });

  it("disables the widget when the site key is invalid", async () => {
    const res = await handle(new Request(`${ORIGIN}/contact/`), testEnv({ TURNSTILE_SITE_KEY: '"><script>' }));
    const html = await res.text();
    expect(html).not.toContain("data-sitekey");
    expect(html).toContain('data-disabled="true"');
  });

  it("redirects the retired /tarifs page to /contact/ (301)", async () => {
    for (const path of ["/tarifs", "/tarifs/"]) {
      const res = await exports.default.fetch(`${ORIGIN}${path}`, { redirect: "manual" });
      expect(res.status, path).toBe(301);
      expect(res.headers.get("location")).toBe("/contact/");
      expect(res.headers.get("strict-transport-security")).toBeTruthy();
    }
  });

  it("publishes no placeholder text", async () => {
    for (const path of ["/", "/contact/", "/support/", "/faq/", "/confidentialite/", "/conditions/", "/mentions-legales/"]) {
      const html = await (await exports.default.fetch(`${ORIGIN}${path}`)).text();
      expect(html, path).not.toMatch(/À COMPLÉTER|class="placeholder"|\{\{/);
      expect(html, path).not.toContain('href="/tarifs/"');
    }
  });

  it("serves feeds, sitemaps and bot files with the right media types", async () => {
    const cases: Array<[string, string]> = [
      ["/sitemap.xml", "application/xml"],
      ["/sitemap-pages.xml", "application/xml"],
      ["/sitemap-articles.xml", "application/xml"],
      ["/sitemap-images.xml", "application/xml"],
      ["/products.xml", "application/xml"],
      ["/articles/feed.xml", "application/rss+xml"],
      ["/articles/atom.xml", "application/atom+xml"],
      ["/robots.txt", "text/plain"],
      ["/bots.txt", "text/plain"],
      ["/llms.txt", "text/markdown"],
      ["/llms-full.txt", "text/plain"],
    ];
    for (const [path, type] of cases) {
      const res = await exports.default.fetch(`${ORIGIN}${path}`);
      expect(res.status, path).toBe(200);
      expect(res.headers.get("content-type"), path).toBe(`${type}; charset=utf-8`);
      expect(res.headers.get("cache-control"), path).toBe("public, max-age=3600");
      expect(res.headers.get("x-content-type-options"), path).toBe("nosniff");
      await res.arrayBuffer();
    }
  });

  it("declares sitemaps and the AI crawler policy consistently", async () => {
    const robots = await (await exports.default.fetch(`${ORIGIN}/robots.txt`)).text();
    const bots = await (await exports.default.fetch(`${ORIGIN}/bots.txt`)).text();
    expect(robots).toContain("Sitemap: https://paie.radex.ma/sitemap.xml");
    expect(robots).toContain("https://paie.radex.ma/llms.txt");
    expect(robots).toContain("https://paie.radex.ma/bots.txt");
    for (const ua of ["Googlebot", "Bingbot", "GPTBot", "OAI-SearchBot", "ChatGPT-User", "ClaudeBot", "Claude-User", "Claude-SearchBot", "PerplexityBot", "Google-Extended", "CCBot", "Bytespider", "Amazonbot", "Meta-ExternalAgent"]) {
      expect(robots, ua).toMatch(new RegExp(`User-agent: ${ua}\\nAllow: /\\nDisallow: /api/`));
      expect(bots, ua).toContain(`User-agent : ${ua}`);
    }
    const index = await (await exports.default.fetch(`${ORIGIN}/sitemap.xml`)).text();
    expect(index).toContain("<sitemapindex");
    for (const f of ["sitemap-pages.xml", "sitemap-articles.xml", "sitemap-images.xml"]) expect(index).toContain(`https://paie.radex.ma/${f}`);
    const llms = await (await exports.default.fetch(`${ORIGIN}/llms.txt`)).text();
    expect(llms).toMatch(/^# Radex Paie & RH\n\n> /);
    expect(llms).toContain("## Articles");
  });

  it("publishes a product feed with a free offer per platform", async () => {
    const xml = await (await exports.default.fetch(`${ORIGIN}/products.xml`)).text();
    expect(xml).toContain('xmlns:g="http://base.google.com/ns/1.0"');
    expect(xml.match(/<item>/g)?.length).toBe(4);
    expect(xml.match(/<g:price>0.00 MAD<\/g:price>/g)?.length).toBe(4);
    expect(xml).toContain("<g:brand>Radex</g:brand>");
  });

  it("rejects writes outside the API", async () => {
    const res = await exports.default.fetch(`${ORIGIN}/`, { method: "POST" });
    expect(res.status).toBe(405);
  });
});

// --- contact form -------------------------------------------------------------------

describe("POST /api/contact", () => {
  it("sends a sanitised plain-text email and never echoes input", async () => {
    stubSiteverify(true);
    const mail = fakeEmail();
    const res = await handle(
      post({
        ...valid,
        name: "Eve\r\nBcc: victim@example.com",
        company: "<b>ACME</b>‮",
        message: "Ligne 1\r\nLigne 2 <script>alert(1)</script>\u0000",
      }),
      testEnv({ SEND_EMAIL: mail.binding }),
    );
    expect(res.status).toBe(200);
    const body = await res.text();
    expect(JSON.parse(body)).toMatchObject({ ok: true });
    expect(body).not.toContain("Eve");
    expect(body).not.toContain("script");

    expect(mail.spy).toHaveBeenCalledTimes(1);
    const msg = mail.sent[0]!;
    expect(msg.to).toBe("karim@radex.ma");
    expect(msg.from.email).toBe("site-contact@radex.ma");
    expect(msg.replyTo.email).toBe("aicha@example.ma");
    expect(msg.html).toBeUndefined();
    // Header-bound values contain no CR/LF.
    expect(msg.subject).not.toMatch(/[\r\n]/);
    expect(msg.replyTo.name).not.toMatch(/[\r\n]/);
    expect(msg.replyTo.name).toBe("Eve Bcc: victim@example.com");
    expect(msg.subject).toContain("Demande de démonstration");
    // Body: newlines normalised, control and bidi characters stripped.
    expect(msg.text).toContain("Ligne 1\nLigne 2");
    expect(msg.text).not.toContain("\r");
    expect(msg.text).not.toContain("\u0000");
    expect(msg.text).not.toContain("‮");
  });

  it("silently accepts but drops honeypot submissions", async () => {
    const verify = stubSiteverify(true);
    const mail = fakeEmail();
    const res = await handle(post({ ...valid, website: "http://spam.example" }), testEnv({ SEND_EMAIL: mail.binding }));
    expect(res.status).toBe(200);
    expect((await res.json()) as object).toMatchObject({ ok: true });
    expect(mail.spy).not.toHaveBeenCalled();
    expect(verify).not.toHaveBeenCalled();
  });

  it("rejects when Turnstile verification fails", async () => {
    stubSiteverify(false);
    const mail = fakeEmail();
    const res = await handle(post(valid), testEnv({ SEND_EMAIL: mail.binding }));
    expect(res.status).toBe(403);
    expect((await res.json()) as object).toMatchObject({ ok: false, error: "turnstile_failed", fallback: "mailto:karim@radex.ma" });
    expect(mail.spy).not.toHaveBeenCalled();
  });

  it("rejects a missing Turnstile token without calling siteverify", async () => {
    const verify = stubSiteverify(true);
    const { "cf-turnstile-response": _, ...noToken } = valid;
    const res = await handle(post(noToken), testEnv({ SEND_EMAIL: fakeEmail().binding }));
    expect(res.status).toBe(403);
    expect(verify).not.toHaveBeenCalled();
  });

  it("validates fields and length limits", async () => {
    stubSiteverify(true);
    const mail = fakeEmail();
    const cases: Array<[Record<string, unknown>, string]> = [
      [{ ...valid, email: "pas-un-email" }, "email"],
      [{ ...valid, name: "A" }, "name"],
      [{ ...valid, message: "court" }, "message"],
      [{ ...valid, message: "x".repeat(5001) }, "message"],
      [{ ...valid, subject: "inconnu" }, "subject"],
      [{ ...valid, consent: false }, "consent"],
      [{ ...valid, company: "c".repeat(151) }, "company"],
    ];
    for (const [body, field] of cases) {
      const res = await handle(post(body), testEnv({ SEND_EMAIL: mail.binding }));
      expect(res.status, field).toBe(400);
      const json = (await res.json()) as { error: string; fields: string[] };
      expect(json.error).toBe("invalid_fields");
      expect(json.fields).toContain(field);
    }
    expect(mail.spy).not.toHaveBeenCalled();
  });

  it("rejects oversized bodies", async () => {
    const res = await handle(post({ ...valid, message: "x".repeat(20_000) }), testEnv());
    expect(res.status).toBe(413);
  });

  it("rejects cross-origin posts and unsupported types", async () => {
    expect((await handle(post(valid, { origin: "https://evil.example" }), testEnv())).status).toBe(403);
    expect((await handle(post("x", { "content-type": "text/plain" }), testEnv())).status).toBe(415);
    expect((await handle(post("{not json"), testEnv())).status).toBe(415);
  });

  it("rate limits per IP with the binding", async () => {
    stubSiteverify(true);
    const mail = fakeEmail();
    const limiter = fakeLimiter(false);
    const res = await handle(post(valid, { "cf-connecting-ip": "198.51.100.9" }), testEnv({ SEND_EMAIL: mail.binding, CONTACT_LIMITER: limiter }));
    expect(res.status).toBe(429);
    expect(res.headers.get("retry-after")).toBe("60");
    expect(limiter.limit).toHaveBeenCalledWith({ key: "contact:198.51.100.9" });
    expect(mail.spy).not.toHaveBeenCalled();
  });

  it("rate limits with the real binding from wrangler.jsonc (5 per minute)", async () => {
    stubSiteverify(true);
    const mail = fakeEmail();
    const e = testEnv({ SEND_EMAIL: mail.binding, CONTACT_LIMITER: env.CONTACT_LIMITER });
    const statuses: number[] = [];
    for (let i = 0; i < 7; i++) {
      const res = await handle(post(valid, { "cf-connecting-ip": "198.51.100.77" }), e);
      statuses.push(res.status);
    }
    expect(statuses.slice(0, 5)).toEqual([200, 200, 200, 200, 200]);
    expect(statuses.slice(5)).toEqual([429, 429]);
  });

  it("falls back to an in-memory limiter without the binding", () => {
    const now = 1_000_000;
    for (let i = 0; i < 5; i++) expect(memoryLimit("k-test", 5, 60_000, now + i)).toBe(true);
    expect(memoryLimit("k-test", 5, 60_000, now + 10)).toBe(false);
    expect(memoryLimit("k-test", 5, 60_000, now + 60_001)).toBe(true);
  });

  it("returns a mailto fallback when the email binding fails", async () => {
    stubSiteverify(true);
    const mail = fakeEmail(true);
    const res = await handle(post(valid), testEnv({ SEND_EMAIL: mail.binding }));
    expect(res.status).toBe(502);
    expect((await res.json()) as object).toMatchObject({ ok: false, error: "send_failed", fallback: "mailto:karim@radex.ma" });
  });

  it("reports not_configured without a Turnstile secret", async () => {
    const res = await handle(post(valid), testEnv({ TURNSTILE_SECRET_KEY: undefined, SEND_EMAIL: fakeEmail().binding }));
    expect(res.status).toBe(503);
  });

  it("redirects classic form posts to static result pages", async () => {
    stubSiteverify(true);
    const mail = fakeEmail();
    const form = new URLSearchParams({ ...valid, consent: "on" } as unknown as Record<string, string>);
    const ok = await handle(
      new Request(`${ORIGIN}/api/contact`, { method: "POST", headers: { "content-type": "application/x-www-form-urlencoded", origin: ORIGIN, "cf-connecting-ip": "192.0.2.1" }, body: form }),
      testEnv({ SEND_EMAIL: mail.binding }),
    );
    expect(ok.status).toBe(303);
    expect(ok.headers.get("location")).toBe("/contact/merci/");
    const bad = await handle(
      new Request(`${ORIGIN}/api/contact`, { method: "POST", headers: { "content-type": "application/x-www-form-urlencoded", "cf-connecting-ip": "192.0.2.2" }, body: "name=x" }),
      testEnv({ SEND_EMAIL: mail.binding }),
    );
    expect(bad.status).toBe(303);
    expect(bad.headers.get("location")).toBe("/contact/erreur/");
  });

  it("answers GET with 405", async () => {
    const res = await exports.default.fetch(`${ORIGIN}/api/contact`);
    expect(res.status).toBe(405);
    expect(res.headers.get("allow")).toBe("POST");
  });
});

describe("entry module", () => {
  it("exports only the default handler (workerd rejects other named exports)", async () => {
    const entry = await import("../src/worker/index");
    expect(Object.keys(entry)).toEqual(["default"]);
  });
});

describe("sanitisers", () => {
  it("strips controls, bidi and header-breaking characters", () => {
    expect(cleanLine("a\r\nb\tc")).toBe("a b c");
    expect(cleanText("x​y⁦z\r\nw")).toBe("xyz\nw");
    expect(cleanLine(42)).toBe("");
  });
});
