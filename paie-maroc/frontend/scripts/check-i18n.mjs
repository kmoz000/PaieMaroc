#!/usr/bin/env node
// Flags user-visible French strings left hard-coded in .tsx files (they should
// go through t("…") from src/i18n). Heuristic, line based:
//   - JSX text between tags that contains letters;
//   - label / placeholder / title / aria-label / alt / hint attributes with text;
//   - string literals containing French accented letters or typographic quotes.
// Ignored: test files, comments, lines ending with `// i18n-ignore`, and
// strings that are already t("key") calls.
//
// Usage: node scripts/check-i18n.mjs [--list] [--max=N] [files...]
//   --list   print every finding (default: per-file counts only)
//   --max=N  exit 1 when more than N findings remain (CI ratchet)
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../src", import.meta.url));
const args = process.argv.slice(2);
const list = args.includes("--list");
const maxArg = args.find((a) => a.startsWith("--max="));
const max = maxArg ? Number(maxArg.slice(6)) : Infinity;
const explicit = args.filter((a) => !a.startsWith("--"));

// French by design, not scanned: the document template editors edit French
// legal templates (payslips, attestations); see i18n/index.ts.
const FRENCH_BY_DESIGN = new Set(["i18n", "template-editor"]);

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return FRENCH_BY_DESIGN.has(name) ? [] : walk(path);
    return /\.tsx$/.test(name) && !/\.test\.tsx$/.test(name) ? [path] : [];
  });
}

const accented = /[éèêëàâîïôûùçœÉÈÀÇ’«»]/;
const attr = /\b(?:label|placeholder|title|aria-label|alt|hint|description|emptyLabel|confirmLabel)=["']([^"'{}]*[A-Za-zÀ-ÿ]{2,}[^"'{}]*)["']/g;
const jsxText = /(?<![=-])>([^<>{}]*[A-Za-zÀ-ÿ]{2,}[^<>{}]*)</g;
const literal = /(["'`])((?:\\.|(?!\1).)*)\1/g;

function stripComments(line, state) {
  let out = line;
  if (state.block) {
    const end = out.indexOf("*/");
    if (end < 0) return "";
    out = out.slice(end + 2);
    state.block = false;
  }
  out = out.replace(/\/\*.*?\*\//g, "");
  const start = out.indexOf("/*");
  if (start >= 0) {
    out = out.slice(0, start);
    state.block = true;
  }
  out = out.replace(/(^|[^:"'`])\/\/.*$/, "$1");
  return out;
}

function scan(file) {
  const findings = [];
  const state = { block: false, ignore: false };
  readFileSync(file, "utf8")
    .split("\n")
    .forEach((raw, index) => {
      // Legal documents (payslip sheet…) stay French: i18n-ignore-start/end.
      if (/i18n-ignore-start/.test(raw)) state.ignore = true;
      if (/i18n-ignore-end/.test(raw)) state.ignore = false;
      if (state.ignore || /i18n-ignore/.test(raw)) return;
      const line = stripComments(raw, state);
      if (!line.trim() || /^\s*import\b/.test(line)) return;
      const hits = new Set();
      for (const m of line.matchAll(attr)) hits.add(m[1].trim());
      for (const m of line.matchAll(jsxText)) {
        const text = m[1].trim();
        // Skip TS generics / comparisons that look like tags (a < b > c).
        if (/[=;()&|]/.test(text) && !accented.test(text)) continue;
        if (/^[\w.]+$/.test(text) && !accented.test(text) && /^[a-z]/.test(text)) continue;
        hits.add(text);
      }
      for (const m of line.matchAll(literal)) {
        const text = m[2];
        const before = line.slice(0, m.index);
        if (/\bt\(\s*$/.test(before)) continue;
        // Unaccented UI text: "Documents RH", "Brouillon" in label-like
        // contexts (props, tuples, toasts, confirms, ternaries).
        const uiContext = /(?:label|title|description|message|hint|placeholder|text|name)\s*[:=]\s*$|(?:setMessage|notify|confirm|alert|setError|setStatus)\(\s*$|\[\s*["'][\w-]+["'],\s*$|[?:]\s*$/.test(before);
        const sentence = /^[A-ZÀ-Ý][a-zà-ÿ]+(?:[\s'’-][A-Za-zÀ-ÿ&]+)*[.…:!?]?$/.test(text) && /[a-zà-ÿ]{3}/.test(text);
        if (!accented.test(text) && !(uiContext && sentence)) continue;
        if (/^[\w./:-]+$/.test(text) && !accented.test(text) && !uiContext) continue;
        hits.add(text.trim());
      }
      // A whole-line JSX text (multi-line children).
      const bare = line.trim();
      if (!hits.size && /^[A-ZÀ-ÿa-z][^<>{}=;()]*[A-Za-zÀ-ÿ.…:!?]$/.test(bare) && /\s/.test(bare) && (accented.test(bare) || /^[A-ZÀ-Ý]/.test(bare)) && !/^(?:const|let|var|return|export|function|if|else|type|interface|case|default|await|import|from)\b/.test(bare)) {
        hits.add(bare);
      }
      for (const text of hits) findings.push({ line: index + 1, text });
    });
  return findings;
}

const files = explicit.length ? explicit : walk(root);
let total = 0;
const rows = [];
for (const file of files) {
  const findings = scan(file);
  total += findings.length;
  if (findings.length) rows.push([relative(root, file), findings]);
}
rows.sort((a, b) => b[1].length - a[1].length);
for (const [file, findings] of rows) {
  console.log(`${String(findings.length).padStart(5)}  ${file}`);
  if (list) for (const f of findings) console.log(`         ${file}:${f.line}  ${f.text.slice(0, 90)}`);
}
console.log(`${String(total).padStart(5)}  total hard-coded strings`);
if (total > max) {
  console.error(`check-i18n: ${total} hard-coded strings (max ${max})`);
  process.exit(1);
}
