#!/usr/bin/env node
// Layout, type and responsiveness audit of the interface.
// Starts the Vite dev server (browser demo mode: no Go backend, automatic demo
// sign-in), visits every sidebar page plus the main dialogs, panels and
// settings tabs, and at each window size / zoom / language checks:
//   - horizontal page scroll (document or the workspace scrolls sideways);
//   - clipped controls: a button, link, field or tab whose box goes past the
//     visible rect of its clipping/scrolling ancestor (or the window);
//   - dialogs taller or wider than the window;
//   - visible interface text below 12 px (printed documents are exempt);
// and statically scans the stylesheets and TSX for hard-coded font sizes,
// weights, families and colours outside token declarations.
// Screenshots: <outDir>/<state>--<W>x<H>[@zoom]-<lang>-<theme>.png
// Usage: npm run audit:layout [-- outDir] [--quick] [--only=payroll,settings]
// Needs playwright-core from ../e2e/node_modules and its headless shell.
// Exit code 1 when a runtime check fails (static findings are reported only).
import { spawn } from "node:child_process";
import { mkdirSync, readFileSync, readdirSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { join, relative } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { inspect, issueId, SIZES as ALL_SIZES, sizeKey, viewportOf } from "./layout-inspect.mjs";

const frontend = fileURLToPath(new URL("..", import.meta.url));
const require = createRequire(join(frontend, "../e2e/package.json"));
const { chromium } = require("playwright-core");
const args = process.argv.slice(2);
const flag = (name) => args.find((a) => a.startsWith(`--${name}`));
const outDir = args.find((a) => !a.startsWith("--")) || join(tmpdir(), "radex-layout-shots", "audit");
const quick = Boolean(flag("quick"));
const only = flag("only")?.split("=")[1]?.split(",") ?? null;
mkdirSync(outDir, { recursive: true });
const PORT = 4181;

// ---------- static scan ----------
function walk(dir, ext, out = []) {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) walk(path, ext, out);
    else if (ext.some((e) => name.endsWith(e)) && !/\.test\./.test(name)) out.push(path);
  }
  return out;
}
const PRINT_FILE = /document-output\.css$/; // printed letterhead preview
function staticScan() {
  const findings = [];
  for (const file of walk(join(frontend, "src"), [".css"])) {
    const lines = readFileSync(file, "utf8").split("\n");
    lines.forEach((line, i) => {
      if (/^\s*--[\w-]+\s*:/.test(line) || /audit:\s*allow/.test(line)) return; // token declaration / allowed
      const decls = line.split(";");
      for (const decl of decls) {
        const m = decl.match(/(?:^|[{\s])(font-size|font-weight|font-family|font|color|background(?:-color)?|border(?:-[a-z-]+)?-color|fill|stroke)\s*:\s*([^;}]+)/);
        if (!m) continue;
        const [, prop, raw] = m;
        const value = raw.replace(/var\([^()]*(?:\([^()]*\)[^()]*)*\)/g, "");
        let kind = null;
        if (prop === "font-size" && /\d(px|pt|rem|em)\b/.test(value) && !/^\s*[\d.]+em\s*$/.test(value)) kind = "font-size";
        else if (prop === "font-weight" && /\b[1-9]00|[1-9]50\b/.test(value)) kind = "font-weight";
        else if (prop === "font-family" && /[A-Za-z]/.test(value.replace(/inherit|monospace|serif|sans-serif/g, ""))) kind = "font-family";
        else if (prop === "font" && /\d(px|pt)|\b[1-9]00\b|Helvetica|Arial/.test(value)) kind = "font";
        else if (!prop.startsWith("font") && /#[0-9a-f]{3,8}\b|rgba?\(|hsla?\(/i.test(value)) kind = "colour";
        if (kind) findings.push({ file: relative(frontend, file), line: i + 1, kind, print: PRINT_FILE.test(file), text: decl.trim().slice(0, 90) });
      }
    });
  }
  for (const file of walk(join(frontend, "src"), [".tsx"])) {
    readFileSync(file, "utf8").split("\n").forEach((line, i) => {
      if (/fontSize:\s*["']?\d|fontWeight:\s*["']?\d|fontFamily:\s*["'][A-Za-z]/.test(line))
        findings.push({ file: relative(frontend, file), line: i + 1, kind: "inline-font", text: line.trim().slice(0, 90) });
    });
  }
  return findings;
}

// ---------- server and browser ----------
const server = spawn("npx", ["vite", "--port", String(PORT), "--strictPort"], { cwd: frontend, stdio: "pipe" });
const stop = () => server.kill("SIGTERM");
process.on("exit", stop);
await new Promise((resolve, reject) => {
  const timer = setTimeout(() => reject(new Error("vite did not start")), 30000);
  const on = (chunk) => {
    if (String(chunk).includes(String(PORT))) {
      clearTimeout(timer);
      resolve();
    }
  };
  server.stdout.on("data", on);
  server.stderr.on("data", on);
});

const SIZES = quick ? [{ w: 1120, h: 700 }, { w: 1366, h: 768 }] : ALL_SIZES;
const SHOT_SIZES = new Set(["1120x700", "1366x768", "1920x1080@1.5"]);
const LANGS = ["fr", "ar"];

function catalog(lang) {
  const src = readFileSync(join(frontend, `src/i18n/locales/${lang}.ts`), "utf8");
  const map = new Map();
  for (const m of src.matchAll(/^\s+"([\w.]+)": ("(?:[^"\\]|\\.)*"),?$/gm)) map.set(m[1], JSON.parse(m[2]));
  return map;
}
const catalogs = { fr: catalog("fr"), ar: catalog("ar") };

const close = async (page) => {
  for (let i = 0; i < 3; i++) {
    const open = await page.locator(".backdrop, [role=dialog][aria-modal=true], .cmdk-backdrop, .notice-panel").count();
    if (!open) return;
    await page.keyboard.press("Escape");
    await page.waitForTimeout(250);
  }
};
const tap = async (locator) => {
  if (!(await locator.count())) return false;
  await locator.first().scrollIntoViewIfNeeded().catch(() => {});
  await locator.first().click({ timeout: 4000 });
  return true;
};

// Named states: route index (sidebar order) + optional step that opens a panel.
// Steps use classes/roles and catalog keys, never French text.
function states(lang) {
  const k = (key) => catalogs[lang].get(key);
  const nav = (id) => async (page) => tap(page.locator("nav[data-tour=nav] button", { hasText: k(`nav.${id}`) }));
  const list = [
    ["overview", nav("overview")],
    ["overview-bell", async (p) => (await nav("overview")(p)) && tap(p.locator(".notice-bell-button"))],
    ["overview-cmdk", async (p) => { await nav("overview")(p); await p.keyboard.press("Control+k"); return true; }],
    ["overview-guide", async (p) => (await nav("overview")(p)) && tap(p.locator("[data-tour=guide-button]"))],
    ["employees", nav("employees")],
    ["employees-fiche", async (p) => (await nav("employees")(p)) && tap(p.locator(".person-open"))],
    ["payroll", nav("payroll")],
    ["payroll-variables", async (p) => (await nav("payroll")(p)) && tap(p.locator(".row-actions button", { hasText: k("app.variables") }))],
    ["payroll-picker", async (p) => (await nav("payroll")(p)) && tap(p.locator("[data-tour=payroll-add] button.primary"))],
    ["payroll-payslip", async (p) => (await nav("payroll")(p)) && tap(p.locator(".row-actions button", { hasText: k("app.bulletin") }))],
    ["periods", nav("periods")],
    ["cnss", nav("cnss")],
    ["exports", nav("exports")],
    ["attendance", nav("attendance")],
    ["devices", nav("devices")],
    ["signature", nav("signature")],
    ["hrdocs", nav("hrdocs")],
    ["sites", nav("sites")],
    ["access", nav("access")],
    ["settings", nav("settings")],
  ];
  return list;
}

const browser = await chromium.launch();
const failures = new Map();
const counts = {};
const SHOT_STATES = new Set(); // every state is screenshotted at SHOT_SIZES
try {
  for (const lang of LANGS) {
    const lightOnly = lang === "ar";
    for (const theme of lightOnly ? ["light"] : ["light", "dark"]) {
      const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
      await context.addInitScript(([l, th]) => {
        localStorage.setItem("radex.locale", l);
        localStorage.setItem("paiemaroc.theme", th);
        // Skip the welcome tour and the opt-in banner in the demo.
        localStorage.setItem("radex.guide.autoTours", "off");
      }, [lang, theme]);
      let page = await context.newPage();
      await page.goto(`http://localhost:${PORT}/`);
      await page.waitForSelector("nav[data-tour=nav] button", { timeout: 30000 });
      await page.waitForTimeout(1200);
      // Expand the state list with each settings tab.
      const list = states(lang);
      await list.find(([n]) => n === "settings")[1](page);
      await page.waitForTimeout(600);
      const tabs = await page.locator(".settings-tabs [role=tab]").count();
      for (let i = 0; i < tabs; i++)
        list.push([`settings-tab${i + 1}`, async (p) => (await list.find(([n]) => n === "settings")[1](p)) && tap(p.locator(".settings-tabs [role=tab]").nth(i))]);
      for (const [name, open] of list) {
        if (only && !only.some((o) => name.startsWith(o))) continue;
        await close(page);
        let ok = false;
        let why = "";
        try {
          ok = await open(page);
        } catch (error) {
          why = String(error.message).split("\n")[0];
        }
        if (!ok) {
          console.log(`skip ${lang}/${theme} ${name}: could not open ${why}`);
          continue;
        }
        await page.waitForTimeout(700);
        // Dark theme: screenshots only (geometry is theme-independent).
        const sizes = theme === "dark" ? SIZES.filter((s) => sizeKey(s) === "1366x768") : SIZES;
        for (const size of sizes) {
          await page.setViewportSize(viewportOf(size));
          await page.waitForTimeout(250);
          const key = sizeKey(size);
          if (theme === "light") {
            const issues = await page.evaluate(inspect);
            for (const issue of issues) {
              counts[issue.kind] = (counts[issue.kind] || 0) + 1;
              // Same element across window sizes → one line listing the sizes.
              const id = `${lang} ${name}: ${issueId(issue)}`;
              if (!failures.has(id)) failures.set(id, []);
              failures.get(id).push(key);
            }
          }
          if (SHOT_SIZES.has(key) || theme === "dark")
            await page.screenshot({ path: join(outDir, `${name}--${key}-${lang}-${theme}.png`) });
        }
        await page.setViewportSize({ width: 1366, height: 768 });
      }
      await context.close();
    }
  }
} finally {
  await browser.close();
  stop();
}

const findings = staticScan();
const byKind = {};
for (const f of findings) byKind[f.kind] = (byKind[f.kind] || 0) + 1;
console.log("\n== static: hard-coded fonts/colours outside token declarations ==");
console.log(Object.entries(byKind).map(([k, n]) => `${k}: ${n}`).join(", ") || "none");
if (flag("static-details")) for (const f of findings) console.log(`  ${f.file}:${f.line} ${f.kind}${f.print ? " (print)" : ""} ${f.text}`);
console.log("\n== runtime ==");
const lines = [...failures].map(([id, sizes]) => `${id} @ ${sizes.join(" ")}`).sort();
for (const line of lines.slice(0, Number(flag("max")?.split("=")[1] ?? 400))) console.log("  " + line);
console.log(`\n${lines.length} distinct runtime issue(s) (${JSON.stringify(counts)} across sizes); screenshots in ${outDir}`);
process.exit(lines.length ? 1 : 0);
