// POST /api/contact: honeypot, per-IP rate limit, validation, Turnstile, then
// a plain-text email through the send_email binding. User input is never
// echoed back in responses; messages are fixed French strings.

export interface ContactEnv {
  SEND_EMAIL?: SendEmail;
  CONTACT_LIMITER?: RateLimit;
  TURNSTILE_SECRET_KEY?: string;
  CONTACT_TO?: string;
  CONTACT_FROM?: string;
}

export const LIMITS = {
  bodyBytes: 16 * 1024,
  name: [2, 100],
  email: [6, 254],
  company: [0, 150],
  message: [10, 5000],
} as const;

export const SUBJECTS: Record<string, string> = {
  commercial: "Demande commerciale / devis",
  demo: "Demande de démonstration",
  support: "Support technique",
  partenariat: "Partenariat / intégrateur",
  securite: "Sécurité",
  autre: "Autre",
};

const FALLBACK_EMAIL = "karim@radex.ma";
const SITEVERIFY = "https://challenges.cloudflare.com/turnstile/v0/siteverify";

export type ContactError =
  | "method_not_allowed"
  | "forbidden_origin"
  | "payload_too_large"
  | "unsupported_media_type"
  | "rate_limited"
  | "invalid_fields"
  | "turnstile_failed"
  | "not_configured"
  | "send_failed";

const MESSAGES: Record<ContactError | "ok", string> = {
  ok: "Merci, votre message a bien été envoyé. Nous vous répondrons par e-mail.",
  method_not_allowed: "Méthode non autorisée.",
  forbidden_origin: "Requête refusée.",
  payload_too_large: "Le message est trop long.",
  unsupported_media_type: "Format de requête non pris en charge.",
  rate_limited: "Trop de messages envoyés depuis votre connexion. Réessayez dans une minute.",
  invalid_fields: "Certains champs sont manquants ou invalides.",
  turnstile_failed: "La vérification anti-robot a échoué. Rechargez la page et réessayez.",
  not_configured: "Le formulaire est momentanément indisponible.",
  send_failed: "L’envoi a échoué.",
};

const STATUS: Record<ContactError, number> = {
  method_not_allowed: 405,
  forbidden_origin: 403,
  payload_too_large: 413,
  unsupported_media_type: 415,
  rate_limited: 429,
  invalid_fields: 400,
  turnstile_failed: 403,
  not_configured: 503,
  send_failed: 502,
};

// --- sanitising -----------------------------------------------------------

// C0/C1 controls except tab and newline, bidi overrides/isolates, zero-width
// and BOM characters.
const UNSAFE_CHARS = /[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F-\u009F​-‏‪-‮⁠-⁩﻿]/g;

/** Multi-line text: normalised newlines, no control or bidi characters. */
export function cleanText(value: unknown): string {
  if (typeof value !== "string") return "";
  return value.replace(/\r\n?/g, "\n").replace(UNSAFE_CHARS, "").normalize("NFC").trim();
}

/** Single-line text (safe for an email header): CR/LF and tabs become spaces. */
export function cleanLine(value: unknown): string {
  return cleanText(value).replace(/[\n\t]+/g, " ").replace(/ {2,}/g, " ").trim();
}

const EMAIL_RE = /^[A-Za-z0-9.!#$%&'*+/=?^_`{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$/;

export interface ContactFields {
  name: string;
  email: string;
  company: string;
  subject: string;
  message: string;
}

export function validate(raw: Record<string, unknown>): { fields?: ContactFields; invalid: string[] } {
  const fields: ContactFields = {
    name: cleanLine(raw.name),
    email: cleanLine(raw.email).toLowerCase(),
    company: cleanLine(raw.company),
    subject: cleanLine(raw.subject),
    message: cleanText(raw.message),
  };
  const invalid: string[] = [];
  const within = (v: string, [min, max]: readonly [number, number]) => v.length >= min && v.length <= max;
  if (!within(fields.name, LIMITS.name)) invalid.push("name");
  if (!within(fields.email, LIMITS.email) || !EMAIL_RE.test(fields.email)) invalid.push("email");
  if (!within(fields.company, LIMITS.company)) invalid.push("company");
  if (!(fields.subject in SUBJECTS)) invalid.push("subject");
  if (!within(fields.message, LIMITS.message)) invalid.push("message");
  const consent = raw.consent;
  if (!(consent === true || consent === "on" || consent === "true" || consent === "1")) invalid.push("consent");
  return invalid.length ? { invalid } : { fields, invalid };
}

// --- rate limiting --------------------------------------------------------

// Fallback when the CONTACT_LIMITER binding is absent (e.g. local dev):
// best-effort per-isolate fixed window, same limit as wrangler.jsonc.
const memoryWindows = new Map<string, { start: number; count: number }>();
export function memoryLimit(key: string, limit = 5, periodMs = 60_000, now = Date.now()): boolean {
  const w = memoryWindows.get(key);
  if (!w || now - w.start >= periodMs) {
    memoryWindows.set(key, { start: now, count: 1 });
    if (memoryWindows.size > 10_000) memoryWindows.clear();
    return true;
  }
  w.count += 1;
  return w.count <= limit;
}

async function allowed(env: ContactEnv, ip: string): Promise<boolean> {
  const key = `contact:${ip}`;
  if (env.CONTACT_LIMITER) {
    try {
      return (await env.CONTACT_LIMITER.limit({ key })).success;
    } catch {
      return memoryLimit(key);
    }
  }
  return memoryLimit(key);
}

// --- Turnstile --------------------------------------------------------------

export async function verifyTurnstile(secret: string, token: string, ip: string): Promise<boolean> {
  if (!token || token.length > 2048) return false;
  const body = new FormData();
  body.append("secret", secret);
  body.append("response", token);
  if (ip) body.append("remoteip", ip);
  try {
    const res = await fetch(SITEVERIFY, { method: "POST", body });
    if (!res.ok) return false;
    const data = (await res.json()) as { success?: boolean };
    return data.success === true;
  } catch {
    return false;
  }
}

// --- email ------------------------------------------------------------------

export function buildEmail(fields: ContactFields, meta: { ip: string; country: string; date: string }) {
  const subjectLabel = SUBJECTS[fields.subject] ?? "Autre";
  const subject = cleanLine(`[paie.radex.ma] ${subjectLabel} — ${fields.name}`).slice(0, 180);
  const text = [
    "Nouveau message depuis le formulaire de contact de https://paie.radex.ma/contact/",
    "",
    `Nom : ${fields.name}`,
    `E-mail : ${fields.email}`,
    `Société : ${fields.company || "—"}`,
    `Objet : ${subjectLabel}`,
    `Date : ${meta.date}`,
    `Pays (Cloudflare) : ${meta.country || "—"}`,
    "",
    "Message :",
    "----------------------------------------",
    fields.message,
    "----------------------------------------",
    "",
    "Répondre à cet e-mail répond directement à l’expéditeur (Reply-To).",
  ].join("\n");
  return { subject, text };
}

// --- handler ----------------------------------------------------------------

function wantsJson(request: Request): boolean {
  const accept = request.headers.get("accept") ?? "";
  const type = request.headers.get("content-type") ?? "";
  return accept.includes("application/json") || type.includes("application/json");
}

function reply(request: Request, result: "ok" | ContactError, extra: Record<string, unknown> = {}): Response {
  const ok = result === "ok";
  const status = ok ? 200 : STATUS[result];
  const headers: Record<string, string> = { "Cache-Control": "no-store" };
  if (result === "rate_limited") headers["Retry-After"] = "60";
  if (!wantsJson(request) && request.method === "POST") {
    // No-JS form post: send the visitor to a static result page.
    headers.Location = ok ? "/contact/merci/" : "/contact/erreur/";
    return new Response(null, { status: 303, headers });
  }
  headers["Content-Type"] = "application/json; charset=utf-8";
  const body = ok
    ? { ok: true, message: MESSAGES.ok }
    : { ok: false, error: result, message: MESSAGES[result], fallback: `mailto:${FALLBACK_EMAIL}`, ...extra };
  return new Response(JSON.stringify(body), { status, headers });
}

async function readBody(request: Request): Promise<Record<string, unknown> | "too_large" | "unsupported"> {
  const declared = Number(request.headers.get("content-length") ?? "0");
  if (declared > LIMITS.bodyBytes) return "too_large";
  const type = (request.headers.get("content-type") ?? "").toLowerCase();
  const buf = await request.arrayBuffer();
  if (buf.byteLength > LIMITS.bodyBytes) return "too_large";
  const text = new TextDecoder().decode(buf);
  try {
    if (type.startsWith("application/json")) {
      const data = JSON.parse(text);
      return data && typeof data === "object" && !Array.isArray(data) ? (data as Record<string, unknown>) : "unsupported";
    }
    if (type.startsWith("application/x-www-form-urlencoded")) {
      return Object.fromEntries(new URLSearchParams(text));
    }
    if (type.startsWith("multipart/form-data")) {
      const form = await new Response(buf, { headers: { "content-type": type } }).formData();
      const out: Record<string, unknown> = {};
      for (const [k, v] of form.entries()) if (typeof v === "string") out[k] = v;
      return out;
    }
  } catch {
    return "unsupported";
  }
  return "unsupported";
}

export async function handleContact(request: Request, env: ContactEnv): Promise<Response> {
  if (request.method !== "POST") {
    const res = reply(request, "method_not_allowed");
    res.headers.set("Allow", "POST");
    return res;
  }
  const origin = request.headers.get("origin");
  if (origin && origin !== new URL(request.url).origin) return reply(request, "forbidden_origin");

  const raw = await readBody(request);
  if (raw === "too_large") return reply(request, "payload_too_large");
  if (raw === "unsupported") return reply(request, "unsupported_media_type");

  // Honeypot: bots filling the hidden field get a normal-looking success.
  if (cleanLine(raw.website)) return reply(request, "ok");

  const ip = request.headers.get("cf-connecting-ip") ?? "unknown";
  if (!(await allowed(env, ip))) return reply(request, "rate_limited");

  const { fields, invalid } = validate(raw);
  if (!fields) return reply(request, "invalid_fields", { fields: invalid });

  if (!env.TURNSTILE_SECRET_KEY || !env.SEND_EMAIL || !env.CONTACT_TO || !env.CONTACT_FROM) {
    return reply(request, "not_configured");
  }
  const token = cleanLine(raw["cf-turnstile-response"]);
  if (!(await verifyTurnstile(env.TURNSTILE_SECRET_KEY, token, ip === "unknown" ? "" : ip))) {
    return reply(request, "turnstile_failed");
  }

  const country = cleanLine((request as Request & { cf?: { country?: string } }).cf?.country ?? "");
  const { subject, text } = buildEmail(fields, { ip, country, date: new Date().toISOString() });
  try {
    await env.SEND_EMAIL.send({
      from: { name: "Site Radex Paie & RH", email: env.CONTACT_FROM },
      to: env.CONTACT_TO,
      replyTo: { name: fields.name, email: fields.email },
      subject,
      text,
    });
  } catch (err) {
    console.error("contact: send failed", err instanceof Error ? err.message : "unknown");
    return reply(request, "send_failed");
  }
  return reply(request, "ok");
}
