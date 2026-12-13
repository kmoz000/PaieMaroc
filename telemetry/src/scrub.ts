// Server-side scrubber: a second pass over what the app already scrubbed
// (internal/telemetry/scrub.go holds the same rules). Anything that could be
// payroll or personal data is replaced by a placeholder; error *shapes* are kept.

const KEEP_CAPITALISED = new Set(
  (
    "A An The No Not Cannot Can Could Failed Failure Invalid Error Errors Unexpected Unable Uncaught Maximum Minified " +
    "Network Load Loading Script Permission Access Object Undefined Null Request Response Server Timeout Context " +
    "Le La Les Un Une Des Du De Aucun Aucune Impossible Erreur Échec Connexion Base Mise Fichier Dossier Accès Délai " +
    "Service Opération Données Requête Paie Paramètres Sauvegarde Restauration Export Import Mot Session Utilisateur"
  ).split(" "),
);
const KEEP_UPPER = new Set(
  "SQLSTATE ERROR FATAL PANIC HTTP HTTPS JSON SQL PDF CNSS AMO IR CSV XML EOF TLS DNS URL ID UTF API GET POST PUT DELETE OK NULL TCP UDP IO OS EACCES ENOENT EPERM ENOSPC".split(" "),
);

const EMAIL = /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}/g;
const URL_QUERY = /(\b[a-z][a-z0-9+.-]*:\/\/[^\s?#'"]*)[?#][^\s'"]*/gi;
const WIN_PATH = /\b[A-Za-z]:\\(?:[^\\\s'"<>|:*?]+\\)*[^\\\s'"<>|:*?]*/g;
const UNIX_PATH = /(?<![\w.:/])\/(?:[^\s/'"()<>:]+\/)+[^\s/'"()<>:]*/g;
const QUOTED = /'[^'\n]*'|"[^"\n]*"|«[^»\n]*»|“[^”\n]*”|‘[^’\n]*’|`[^`\n]*`/g;
const KEY_VALUE = /=\(([^()\n]*)\)/g;
const PARENS = /\(([^()\n]*)\)/g;
const RIB = /\b\d(?:[  ]?\d){23}\b/g;
const CIN = /\b[A-Za-z]{1,2}\d{3,7}\b/g;
const AMOUNT = /(?<![\d.,])\d{1,3}(?:[  .]\d{3})+(?:[.,]\d{1,2})?\b|(?<![\d.,])\d+[.,]\d{1,2}\b(?![.,]?\d)/g;
const LONG_NUMBER = /\d{4,}/g;
const WORD = /[A-Za-zÀ-ÖØ-öø-ÿ][A-Za-zÀ-ÖØ-öø-ÿ'’-]*/g;
// Words in non-Latin scripts (Arabic, Tifinagh…) are names or free text.
const NON_LATIN = /(?:(?!\p{Script=Latin})\p{L})+/gu;
// Any amount followed by a currency, even short (« prime 850 MAD »).
const CURRENCY = /(?:\d{1,3}(?:[ \u00a0.]\d{3})+|\d+)(?:[.,]\d{1,2})?\s?(?:(?:MAD|DHS?|dirhams?|EUR|USD)\b|[€$])/gi;

/** True when the '.' at `dot` follows a code qualifier (errors.New, (*App).Run), not « Karim.Benali ». */
function codeQualifier(text: string, dot: number): boolean {
  const prev = text[dot - 1] ?? "";
  if (prev === ")" || prev === "]") return true;
  const segment = /[\p{L}\p{N}_/]+$/u.exec(text.slice(0, dot))?.[0] ?? "";
  return segment !== "" && /^\p{Ll}/u.test(segment);
}

/** Replaces an absolute path by its module-relative form or by <path>/basename. */
export function relativePath(path: string): string {
  const unix = path.replace(/\\/g, "/");
  for (const marker of ["/paie-maroc/", "/pkg/mod/", "/src/"]) {
    const at = unix.lastIndexOf(marker);
    if (at >= 0) return (marker === "/paie-maroc/" ? "paie-maroc/" : "") + unix.slice(at + marker.length);
  }
  const base = unix.split("/").filter(Boolean).pop() ?? "";
  return base ? `<path>/${base}` : "<path>";
}

function scrubWords(text: string): string {
  return text.replace(WORD, (word, offset: number, all: string) => {
    const before = all[offset - 1] ?? "";
    const after = all[offset + word.length] ?? "";
    // Code identifiers (pkg.Func, TypeError, snake_case, <placeholder>) stay.
    if (before === "<" || before === "_" || after === "_" || (before === "." && codeQualifier(all, offset - 1))) return word;
    if (/^[A-Z]+$/.test(word)) return word.length < 2 || KEEP_UPPER.has(word) ? word : "<MOT>";
    if (/^[A-ZÀ-ÖØ-Þ]/.test(word)) {
      if (KEEP_CAPITALISED.has(word) || /[a-z][A-Z]/.test(word) || /(Error|Exception)$/.test(word)) return word;
      return "<Nom>";
    }
    return word;
  });
}

/** Scrubs a free-form error message. */
export function scrubMessage(input: string, max = 1000): string {
  let text = input
    .split(/\r?\n/)
    .filter((line) => !/^\s*(DETAIL|HINT|WHERE|CONTEXT|STATEMENT|PARAMS?|ARGS?)\b\s*:/i.test(line))
    .join(" ");
  const codes = [...text.matchAll(/SQLSTATE ([0-9A-Z]{5})\b/g)].map((m) => m[1]!);
  text = text.replace(EMAIL, "<email>");
  text = text.replace(URL_QUERY, "$1?<q>");
  text = text.replace(WIN_PATH, (p) => relativePath(p));
  text = text.replace(UNIX_PATH, (p) => relativePath(p));
  text = text.replace(KEY_VALUE, "=(…)");
  text = text.replace(QUOTED, (q) => `${q[0]}…${q[q.length - 1]}`);
  text = text.replace(PARENS, (all, inner: string) => (inner === "" || /^SQLSTATE [0-9A-Z]{5}$/.test(inner) || inner === "…" ? all : "(…)"));
  text = text.replace(NON_LATIN, "<Nom>");
  text = text.replace(RIB, "<rib>");
  text = text.replace(CIN, (m) => (/^[A-Za-z]{1,2}\d{3,7}$/.test(m) && /\d{4}/.test(m) ? "<cin>" : m));
  text = text.replace(CURRENCY, "<montant>");
  text = text.replace(AMOUNT, "<montant>");
  text = text.replace(LONG_NUMBER, "<num>");
  text = scrubWords(text);
  // SQLSTATE codes are error classes, not data: put them back.
  let next = 0;
  text = text.replace(/SQLSTATE (?:<num>|<cin>|<MOT>|<montant>|[0-9A-Z]{5}\b)/g, (all) => (next < codes.length ? `SQLSTATE ${codes[next++]}` : all));
  text = text.replace(/\s+/g, " ").trim();
  return [...text].slice(0, max).join("");
}

const GO_FUNC = /^([\w./*()[\]-]+)\((.*)\)$/;
const GO_FILE = /^\s+(.+?\.go):(\d+)(?:\s+\+0x[0-9a-f]+)?$/;
const JS_AT = /^\s*at\s+(?:(.+?)\s+\()?(.+?):(\d+):(\d+)\)?$/;
const JS_AT_SIGN = /^\s*([^@\s]*)@(.+?):(\d+):(\d+)$/;

function jsFile(url: string): string {
  const clean = url.replace(/[?#].*$/, "");
  const name = clean.split(/[/\\]/).filter(Boolean).pop() ?? "";
  return name || "<url>";
}

const SAFE_IDENT = /^[\w$.<>*()/[\]\- ]{0,200}$/;
const safeIdent = (name: string) => (SAFE_IDENT.test(name) && !/@/.test(name) ? name : "<fn>");

/** Keeps only recognised stack-frame lines, rewritten to name + relative file:line. */
export function scrubStack(input: string, maxFrames = 64): string {
  const out: string[] = [];
  for (const raw of input.split(/\r?\n/)) {
    const line = raw.trimEnd();
    if (out.length >= maxFrames * 2) break;
    if (/^goroutine \d+ \[[\w ,.]+\]:$/.test(line.trim())) {
      out.push(line.trim());
      continue;
    }
    const file = GO_FILE.exec(line);
    if (file) {
      out.push(`\t${relativePath(file[1]!)}:${file[2]}`);
      continue;
    }
    const at = JS_AT.exec(line);
    if (at) {
      const location = `${jsFile(at[2]!)}:${at[3]}:${at[4]}`;
      out.push(at[1] ? `    at ${safeIdent(at[1])} (${location})` : `    at ${location}`);
      continue;
    }
    const sign = JS_AT_SIGN.exec(line);
    if (sign) {
      out.push(`${safeIdent(sign[1]!)}@${jsFile(sign[2]!)}:${sign[3]}:${sign[4]}`);
      continue;
    }
    const fn = GO_FUNC.exec(line.trim());
    if (fn && !/\s/.test(fn[1]!)) {
      out.push(`${safeIdent(fn[1]!)}(...)`);
      continue;
    }
    if (/^created by [\w./*()-]+/.test(line.trim())) {
      out.push(line.trim().replace(/ in goroutine \d+$/, "").slice(0, 200));
    }
    // Anything else (panic values, arguments, free text) is dropped.
  }
  return out.join("\n");
}
