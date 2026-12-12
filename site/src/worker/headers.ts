// Security and caching headers applied to every response served by the Worker.

const TURNSTILE_ORIGIN = "https://challenges.cloudflare.com";

export function contentSecurityPolicy(withTurnstile: boolean): string {
  const scripts = withTurnstile ? `'self' ${TURNSTILE_ORIGIN}` : "'self'";
  const directives = [
    "default-src 'none'",
    `script-src ${scripts}`,
    "style-src 'self'",
    "img-src 'self' data:",
    "font-src 'self'",
    "connect-src 'self'",
    "manifest-src 'self'",
    withTurnstile ? `frame-src ${TURNSTILE_ORIGIN}` : "frame-src 'none'",
    "base-uri 'none'",
    "form-action 'self'",
    "frame-ancestors 'none'",
    "object-src 'none'",
    "upgrade-insecure-requests",
  ];
  return directives.join("; ");
}

export const BASE_SECURITY_HEADERS: Record<string, string> = {
  "Strict-Transport-Security": "max-age=63072000; includeSubDomains",
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": "strict-origin-when-cross-origin",
  "Permissions-Policy":
    "accelerometer=(), autoplay=(), camera=(), display-capture=(), geolocation=(), gyroscope=(), " +
    "magnetometer=(), microphone=(), midi=(), payment=(), usb=(), browsing-topics=()",
  "X-Frame-Options": "DENY",
  "Cross-Origin-Opener-Policy": "same-origin",
  "Cross-Origin-Resource-Policy": "same-origin",
};

/** Cache-Control for a static path. Fingerprinted files (name.<hash>.ext) are immutable. */
export function cacheControlFor(pathname: string, contentType: string | null): string {
  if (/\.[0-9a-f]{10}\.(css|js)$/.test(pathname)) return "public, max-age=31536000, immutable";
  if (pathname.startsWith("/assets/")) return "public, max-age=604800, stale-while-revalidate=86400";
  if (contentType?.includes("text/html")) return "public, max-age=0, must-revalidate";
  return "public, max-age=3600";
}

export function withSecurityHeaders(response: Response, opts: { turnstile?: boolean; cache?: string } = {}): Response {
  const res = new Response(response.body, response);
  for (const [name, value] of Object.entries(BASE_SECURITY_HEADERS)) res.headers.set(name, value);
  res.headers.set("Content-Security-Policy", contentSecurityPolicy(Boolean(opts.turnstile)));
  if (opts.cache) res.headers.set("Cache-Control", opts.cache);
  return res;
}
