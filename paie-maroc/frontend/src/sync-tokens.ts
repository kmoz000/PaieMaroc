// Helpers shared by the site sync token and relay join token screens:
// client-side format checks (precise French errors, null when valid),
// clipboard copy and mailto links.

const BASE64URL_RE = /^[A-Za-z0-9_-]+$/;
const PRINTABLE_NO_SPACE_RE = /^[\x21-\x7e]+$/;

// Site sync tokens: generated ones are 43-char base64url (32 random bytes);
// tokens typed by hand before the generator existed may be any printable,
// non-space ASCII string of 16 to 512 characters. Mirrors validSyncTokenFormat
// in app_site_token.go.
export const SITE_TOKEN_MIN = 16;
export const SITE_TOKEN_MAX = 512;

export function validateSiteTokenFormat(token: string): string | null {
  if (!token) return "Format invalide : le jeton est vide.";
  if (/\s/.test(token)) return "Format invalide : le jeton ne doit contenir ni espace ni saut de ligne.";
  if (!PRINTABLE_NO_SPACE_RE.test(token)) {
    return "Format invalide : le jeton contient des caractères non autorisés (lettres accentuées ou caractères de contrôle).";
  }
  if (token.length < SITE_TOKEN_MIN) {
    return `Format invalide : le jeton est trop court (${token.length} caractères, ${SITE_TOKEN_MIN} au minimum).`;
  }
  if (token.length > SITE_TOKEN_MAX) {
    return `Format invalide : le jeton est trop long (${token.length} caractères, ${SITE_TOKEN_MAX} au maximum).`;
  }
  return null;
}

// Relay join tokens (internal/relaysync/token.go): "paie1." followed by the
// base64url (no padding) of a JSON object {u, r, t, s, m}: relay URL, room id
// (32 chars), token id (16 bytes), relay secret and MAC secret (32 bytes each).
// Whitespace is ignored, as ParseJoinToken does; whole token ≤ 2048 chars.
// paie1. (protocol 1) or paie2. (protocol 2: clone or branch, field "k").
const JOIN_PREFIX = "paie1.";
const JOIN_PREFIX_V2 = "paie2.";
const JOIN_MAX = 2048;

function base64UrlBytes(text: string): Uint8Array | null {
  if (!text || !BASE64URL_RE.test(text) || text.length % 4 === 1) return null;
  const padded = text.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((text.length + 3) % 4);
  try {
    const binary = atob(padded);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    return bytes;
  } catch {
    return null;
  }
}

export function validateJoinToken(token: string): string | null {
  const text = token.replace(/\s+/g, "");
  if (!text) return "Collez le jeton d'invitation.";
  const prefix = text.startsWith(JOIN_PREFIX_V2) ? JOIN_PREFIX_V2 : JOIN_PREFIX;
  if (!text.startsWith(prefix)) {
    return `Jeton d'invitation invalide : il doit commencer par « ${JOIN_PREFIX} » ou « ${JOIN_PREFIX_V2} ».`;
  }
  if (text.length > JOIN_MAX) {
    return `Jeton d'invitation invalide : trop long (${text.length} caractères, ${JOIN_MAX} au maximum).`;
  }
  const body = text.slice(prefix.length);
  if (!BASE64URL_RE.test(body)) {
    return `Jeton d'invitation invalide : caractères non autorisés (seuls A–Z, a–z, 0–9, « - » et « _ » sont admis après « ${prefix} »).`;
  }
  const raw = base64UrlBytes(body);
  if (!raw) return "Jeton d'invitation invalide : il semble tronqué (copie incomplète ?).";
  let parsed: unknown;
  try {
    parsed = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(raw));
  } catch {
    return "Jeton d'invitation invalide : contenu illisible (copie incomplète ou modifiée ?).";
  }
  if (!parsed || typeof parsed !== "object") {
    return "Jeton d'invitation invalide : contenu illisible (copie incomplète ou modifiée ?).";
  }
  const fields = parsed as Record<string, unknown>;
  const str = (key: string) => (typeof fields[key] === "string" ? (fields[key] as string) : "");
  let relayHost = "";
  try {
    relayHost = new URL(str("u")).host;
  } catch {
    relayHost = "";
  }
  if (!relayHost) return "Jeton d'invitation invalide : adresse du relais absente ou incorrecte.";
  if (str("r").length !== 32) return "Jeton d'invitation invalide : identifiant du groupe incorrect.";
  if (base64UrlBytes(str("t"))?.length !== 16) return "Jeton d'invitation invalide : identifiant du jeton incorrect.";
  if (base64UrlBytes(str("s"))?.length !== 32 || base64UrlBytes(str("m"))?.length !== 32) {
    return "Jeton d'invitation invalide : secrets incomplets (copie tronquée ?).";
  }
  // Same rule as relaysync.ParseJoinToken: the kind goes with the prefix.
  const kind = str("k");
  if (prefix === JOIN_PREFIX_V2 ? kind !== "clone" && kind !== "branch" : kind !== "") {
    return "Jeton d'invitation invalide : type d'invitation incorrect.";
  }
  return null;
}

type WailsWindow = {
  runtime?: { ClipboardSetText?: (text: string) => Promise<boolean>; BrowserOpenURL?: (url: string) => void };
};

// copyText copies to the clipboard, falling back to a hidden textarea and
// document.execCommand("copy") when the async clipboard API is missing or
// refused (e.g. some WebViews). Returns false when both fail.
export async function copyText(text: string): Promise<boolean> {
  try {
    if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to the native and textarea fallbacks
  }
  // In the desktop app the Wails runtime can write to the system clipboard
  // even when the WebView refuses navigator.clipboard.
  const runtime = typeof window !== "undefined" ? (window as unknown as WailsWindow).runtime : undefined;
  if (runtime?.ClipboardSetText) {
    try {
      if (await runtime.ClipboardSetText(text)) return true;
    } catch {
      // fall through
    }
  }
  if (typeof document === "undefined" || !document.body) return false;
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.setAttribute("aria-hidden", "true");
  area.style.position = "fixed";
  area.style.top = "-1000px";
  area.style.opacity = "0";
  document.body.appendChild(area);
  try {
    area.select();
    return typeof document.execCommand === "function" && document.execCommand("copy");
  } catch {
    return false;
  } finally {
    area.value = "";
    area.remove();
  }
}

// mailtoHref builds a mailto: link. encodeURIComponent encodes spaces as %20
// (never "+"), and line breaks are normalised to CRLF (%0D%0A) per RFC 6068.
export function mailtoHref({ to, subject, body }: { to: string; subject: string; body: string }): string {
  const crlf = (text: string) => text.replace(/\r\n|\r|\n/g, "\r\n");
  const params: string[] = [];
  if (subject) params.push(`subject=${encodeURIComponent(crlf(subject))}`);
  if (body) params.push(`body=${encodeURIComponent(crlf(body))}`);
  const recipient = to
    .split(",")
    .map((part) => part.trim())
    .filter(Boolean)
    .map((part) => encodeURIComponent(part).replace(/%40/g, "@"))
    .join(",");
  return `mailto:${recipient}${params.length ? `?${params.join("&")}` : ""}`;
}

export function validEmail(text: string): boolean {
  return /^[^\s@,;]+@[^\s@,;]+\.[^\s@,;]+$/.test(text.trim());
}

// openExternal hands a mailto:/https: link to the system (Wails runtime in the
// desktop app; plain navigation in a browser).
export function openExternal(href: string): void {
  const runtime = (window as unknown as WailsWindow).runtime;
  if (runtime?.BrowserOpenURL) {
    runtime.BrowserOpenURL(href);
    return;
  }
  window.location.href = href;
}
