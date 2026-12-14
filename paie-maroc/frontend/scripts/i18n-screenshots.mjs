#!/usr/bin/env node
// Screenshot check of the main pages in Arabic (RTL) and English.
// Serves the built frontend (frontend/dist, browser demo mode: no Go backend,
// automatic demo sign-in), opens each page with the language preset, saves a
// PNG and fails when:
//   - <html dir/lang> is wrong (ar → rtl, en → ltr);
//   - the page scrolls horizontally (layout broken by the mirror);
//   - visible text is still a French catalog message that differs in the
//     target language (missed conversion).
// Usage: npm run build && node scripts/i18n-screenshots.mjs [outDir]
// Needs playwright-core from ../e2e/node_modules and its headless shell.
import { spawn } from "node:child_process";
import { mkdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";

const frontend = fileURLToPath(new URL("..", import.meta.url));
const require = createRequire(join(frontend, "../e2e/package.json"));
const { chromium } = require("playwright-core");
const outDir = process.argv[2] || join(tmpdir(), "radex-i18n-shots");
mkdirSync(outDir, { recursive: true });
const PORT = 4179;

function catalog(lang) {
  const src = readFileSync(join(frontend, `src/i18n/locales/${lang}.ts`), "utf8");
  const out = new Map();
  for (const m of src.matchAll(/^\s+"([\w.]+)": ("(?:[^"\\]|\\.)*"),?$/gm)) out.set(m[1], JSON.parse(m[2]));
  return out;
}
const fr = catalog("fr");
const targets = { ar: catalog("ar"), en: catalog("en") };
// Demo data shown as data (names, the default site), not interface text.
const DEMO_DATA = new Set(["Salma Alaoui", "Siège principal", "Karim Benali", "Agence Agadir"]);
const frenchOnly = (lang) =>
  new Set([...fr].filter(([k, v]) => !v.includes("{") && v.length > 3 && !DEMO_DATA.has(v) && targets[lang].get(k) !== v).map(([, v]) => v));

const server = spawn("npx", ["vite", "preview", "--port", String(PORT), "--strictPort"], { cwd: frontend, stdio: "pipe" });
const stop = () => server.kill("SIGTERM");
process.on("exit", stop);
await new Promise((resolve, reject) => {
  const timer = setTimeout(() => reject(new Error("vite preview did not start")), 30000);
  server.stdout.on("data", (chunk) => {
    if (String(chunk).includes(String(PORT))) {
      clearTimeout(timer);
      resolve();
    }
  });
});

// Sidebar order (demo user is an administrator): label keys of the pages to shoot.
const pages = ["nav.overview", "nav.employees", "nav.payroll", "nav.periods", "nav.cnss", "nav.exports", "nav.attendance", "nav.settings"];
const browser = await chromium.launch();
const failures = [];
try {
  for (const lang of ["ar", "en"]) {
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await context.addInitScript((value) => window.localStorage.setItem("radex.locale", value), lang);
    const page = await context.newPage();
    await page.goto(`http://localhost:${PORT}/`);
    await page.waitForSelector("nav button", { timeout: 20000 });
    const french = frenchOnly(lang);
    for (const key of pages) {
      const label = targets[lang].get(key);
      await page.locator("nav button", { hasText: label }).first().click();
      await page.waitForTimeout(900);
      const state = await page.evaluate(() => {
        const texts = [];
        const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
        while (walker.nextNode()) {
          const el = walker.currentNode.parentElement;
          const text = walker.currentNode.textContent?.trim();
          if (text && el && el.offsetParent !== null && !el.closest(".legal-document, .wd-root, .hf-shell")) texts.push(text);
        }
        const root = document.scrollingElement;
        return { dir: document.documentElement.dir, lang: document.documentElement.lang, overflow: root.scrollWidth - root.clientWidth, texts };
      });
      const leftovers = [...new Set(state.texts.filter((text) => french.has(text)))];
      const file = join(outDir, `${lang}-${key.replace("nav.", "")}.png`);
      await page.screenshot({ path: file, fullPage: false });
      const problems = [];
      if (state.dir !== (lang === "ar" ? "rtl" : "ltr") || state.lang !== lang) problems.push(`dir/lang ${state.dir}/${state.lang}`);
      if (state.overflow > 1) problems.push(`horizontal overflow ${state.overflow}px`);
      if (leftovers.length) problems.push(`French left: ${leftovers.slice(0, 5).join(" | ")}`);
      console.log(`${problems.length ? "FAIL" : "ok  "} ${lang} ${key.padEnd(16)} ${file}${problems.length ? "\n       " + problems.join("\n       ") : ""}`);
      if (problems.length) failures.push(`${lang} ${key}`);
    }
    await context.close();
  }
} finally {
  await browser.close();
  stop();
}
if (failures.length) {
  console.error(`i18n screenshots: ${failures.length} page(s) with problems`);
  process.exit(1);
}
