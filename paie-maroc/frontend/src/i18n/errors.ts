// Backend errors arrive as French text (usererr, mavalid, store, auth). The Go
// side keeps them (logs, telemetry and existing tests rely on them); here each
// known message is mapped to a stable code ("err.*" key) with its parameters,
// then translated. Unknown messages fall back to the French original.
// Classification code (login, CNSS, employee field) must use rawErrorText,
// never the translated text.
import { fr, type MessageKey } from "./locales/fr";
import { getLocale, t } from "./index";

/** "Error: x" / Error / string → "x" (the server's French message). */
export function rawErrorText(error: unknown): string {
  const text =
    typeof error === "string" ? error : error instanceof Error ? error.message : String(error);
  return text.replace(/^Error:\s*/, "");
}

type Pattern = { key: MessageKey; re: RegExp; params: (m: RegExpMatchArray) => Record<string, string> };

/** Messages with parameters: French source → code + params. */
const patterns: Pattern[] = [
  { key: "err.moduleRestricted", re: /accès restreint au module (\S+)/, params: (m) => ({ module: m[1] }) },
];

/** Exact French messages (fr.ts "err.*" values) → code, longest first so a
 * message containing another one is replaced as a whole. */
const exact: [string, MessageKey][] = (Object.keys(fr) as MessageKey[])
  .filter((key) => key.startsWith("err.") && typeof fr[key] === "string" && !(fr[key] as string).includes("{"))
  .map((key) => [fr[key] as string, key] as [string, MessageKey])
  .sort((a, b) => b[0].length - a[0].length);

/** Error code of a server message, if known (stable across languages). */
export function errorCode(error: unknown): { code: MessageKey; params?: Record<string, string> } | null {
  const text = rawErrorText(error);
  for (const [french, key] of exact) if (text.includes(french)) return { code: key };
  for (const pattern of patterns) {
    const match = text.match(pattern.re);
    if (match) return { code: pattern.key, params: pattern.params(match) };
  }
  return null;
}

/** Translates a server error for display. French: unchanged. Other languages:
 * every known message inside the text (including usererr "context: cause
 * (path)" wrapping) is replaced; unknown parts stay French. */
export function translateError(error: unknown): string {
  const text = rawErrorText(error);
  // Never render an empty toast: a blank message is what "it responds with
  // nothing" looks like. Fall back to a generic, localised failure message.
  if (!text.trim()) return t("common.operationFailed");
  if (getLocale() === "fr") return text;
  let out = text;
  for (const [french, key] of exact) if (out.includes(french)) out = out.split(french).join(t(key));
  for (const pattern of patterns) out = out.replace(pattern.re, (...args) => t(pattern.key, pattern.params(args as unknown as RegExpMatchArray)));
  return out;
}

let reverse: Map<string, MessageKey> | null = null;

/** Any known French message (validation hints mirrored from mavalid,
 * employee-validation, server errors) shown in the interface language.
 * Unknown text is returned through translateError (French fallback). */
export function translateKnown(text: string | undefined | null): string {
  if (!text) return "";
  if (getLocale() === "fr") return text;
  if (!reverse) {
    reverse = new Map();
    for (const key of Object.keys(fr) as MessageKey[]) {
      const value = fr[key];
      if (typeof value === "string" && !value.includes("{") && !reverse.has(value)) reverse.set(value, key);
    }
  }
  const key = reverse.get(text.trim());
  if (key) return t(key);
  const max = /^(\d+) caractères maximum\.$/.exec(text.trim());
  if (max) return t("val.maxChars", { max: max[1] });
  return translateError(text);
}
