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
import { existsSync, mkdirSync, readFileSync, readdirSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { join, relative } from "node:path";
import { tmpdir } from "node:os";
import { fileURLToPath } from "node:url";
import { applySize, inspect, issueId, SIZES as ALL_SIZES, sizeKey, sweepPopovers } from "./layout-inspect.mjs";
import { findChrome, launchOptions } from "../../e2e/lib/browser.mjs";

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
// One Vite server without file watching or HMR: edits made in the tree while
// the audit runs (other work in progress) never reload the page mid-state.
const { createServer } = await import(join(frontend, "node_modules/vite/dist/node/index.js"));
const server = await createServer({ root: frontend, logLevel: "warn", server: { port: PORT, strictPort: true, hmr: false, watch: { ignored: ["**/*"] } } });
await server.listen();
const stop = () => server.close().catch(() => {});

const SIZES = quick ? [{ w: 1024, h: 640 }, { w: 1120, h: 720 }, { w: 1440, h: 900 }] : ALL_SIZES;
const SHOT_SIZES = new Set(["1024x640", "1440x900"]);
// Dark theme and the popover sweep: the smallest window and a common one.
const DARK_SIZES = new Set(["1024x640", "1440x900"]);
const SWEEP_SIZES = new Set(["1024x640", "1440x900"]);
const noSweep = Boolean(flag("no-sweep"));
const LANGS = ["fr", "ar"];

function catalog(lang) {
  const src = readFileSync(join(frontend, `src/i18n/locales/${lang}.ts`), "utf8");
  const map = new Map();
  for (const m of src.matchAll(/^\s+"([\w.]+)": ("(?:[^"\\]|\\.)*"),?$/gm)) map.set(m[1], JSON.parse(m[2]));
  return map;
}
const catalogs = { fr: catalog("fr"), ar: catalog("ar") };

const close = async (page) => {
  // Menus and popovers (period, site, date pickers) are not modal: close them too.
  await page.keyboard.press("Escape");
  for (let i = 0; i < 3; i++) {
    const open = await page.locator(".backdrop, [role=dialog][aria-modal=true], .palette-backdrop, .notice-panel, .pm-calendar, .ds-select-list").count();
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
// Steps use classes/roles and catalog keys, never French text. Conditional
// states (errors shown, long values, expanded sections, every tab, menus) are
// listed here because their layout bugs only appear once they are open.
// What each conditional state must show once opened (first match wins): a
// step that silently did nothing would otherwise audit the wrong screen.
const TARGETS = [
  [/^overview-bell$/, ".notice-panel"],
  [/^overview-cmdk/, ".palette-backdrop"],
  [/^employees-fiche-journal$/, "#ef-panel-journal"],
  [/^employees-fiche-documents-preview$/, ".edocs-preview"],
  [/^employees-fiche-documents$/, "#ef-panel-documents"],
  [/^employees-fiche/, ".employee-file"],
  [/^employees-new-errors$/, ".employee-dialog .field-error"],
  [/^employees-edit-foreign/, ".employee-dialog input[name=idDocNumber]"],
  [/^employees-edit-/, ".employee-dialog .field-error, .employee-dialog .form-error"],
  [/^employees-(new|edit)/, ".employee-dialog"],
  [/^talents-new-errors$/, ".talents-dialog .field-error"],
  [/^talents-new/, ".talents-dialog"],
  [/^payroll-variables-items$/, ".pay-items-table tbody tr"],
  [/^payroll-variables-base$/, ".pay-overtime"],
  [/^payroll-variables/, ".pay-items-editor"],
  [/^payroll-payslip$/, ".payslip-dialog"],
  [/^payroll-close$/, ".close-confirm"],
  [/^payroll-(remove|picker)$/, ".dialog, [role=dialog]"],
  [/^periods-(new|delete)$/, "[role=dialog], .dialog"],
  [/^cnss-generate$/, ".bds-notice, .bds-result"],
  [/^exports-(feedback|format)/, ".export-feedback"],
  [/^attendance-(manual|edit)$/, ".attendance-dialog"],
  [/^attendance-export$/, ".export-dialog"],
  [/^devices-discover$/, ".discovered-devices"],
  [/^settings-company-errors$/, ".workspace .field-error"],
  [/^access-(modules|password|remove)$/, "[role=dialog], .dialog"],
];
const LONG_FIRST = "Mohamed-Amine Abdelilah";
const LONG_LAST = "Benabdeljalil El Idrissi Ouazzani Alaoui";
function states(lang) {
  const k = (key) => catalogs[lang].get(key);
  // Text before a {placeholder} (« Stagiaires ({count}) » → « Stagiaires »).
  const kp = (key) => k(key).split("{")[0].replace(/[\s(]+$/, "");
  // Closed sidebar = icon rail (.app-shell.sidebar-closed, nav without data-tour).
  const sidebarOpen = async (p) => !(await p.locator(".app-shell.sidebar-closed").count());
  const nav = (id) => async (page) => {
    if (!(await sidebarOpen(page))) await page.locator("#sidebar-toggle").click();
    return tap(page.locator("nav[data-tour=nav] button", { hasText: k(`nav.${id}`) }));
  };
  const ws = (p, sel, text) => p.locator(`.workspace ${sel}`, text ? { hasText: text } : undefined);
  const wait = (p, ms = 300) => p.waitForTimeout(ms);
  const then = (id, ...steps) => async (p) => {
    if (!(await nav(id)(p))) return false;
    await wait(p);
    // Pages keep their search between visits: start every state unfiltered.
    for (const search of await ws(p, "input[type=search]").all()) if (await search.inputValue()) await search.fill("");
    for (const step of steps) if ((await step(p)) === false) return false;
    return true;
  };
  const click = (sel, text, nth = 0) => async (p) => {
    const l = ws(p, sel, text);
    if ((await l.count()) <= nth) return false;
    await l.nth(nth).scrollIntoViewIfNeeded().catch(() => {});
    await l.nth(nth).click({ timeout: 4000 });
    await wait(p);
    return true;
  };
  const inDialog = (sel) => (p) => p.locator(`[role=dialog] ${sel}, .dialog ${sel}`).last();
  const fill = (sel, value) => async (p) => {
    const l = inDialog(sel)(p);
    if (!(await l.count())) return false;
    await l.fill(value);
    await l.blur();
    return true;
  };
  const pick = (sel, value) => async (p) => {
    const l = inDialog(sel)(p);
    if (!(await l.count())) return false;
    await l.selectOption(value, { force: true });
    return true;
  };
  const submit = async (p) => {
    await inDialog("button[type=submit], .dialog-actions button.primary")(p).click({ timeout: 4000 });
    await wait(p, 400);
    return true;
  };
  const press = (keys) => async (p) => { await p.keyboard.press(keys); await wait(p); return true; };
  const type = (text) => async (p) => { await p.keyboard.type(text); await wait(p, 500); return true; };
  // Bring a result (feedback banner, discovered list, first error) into the
  // screenshot: it often appears below the fold.
  const reveal = (sel) => async (p) => {
    const l = p.locator(sel).first();
    if (await l.count()) await l.evaluate((el) => el.scrollIntoView({ block: "center" }));
    await wait(p);
    return true;
  };
  const collapse = async (p) => { if (await sidebarOpen(p)) await p.locator("#sidebar-toggle").click(); await wait(p); return true; };
  const tab = (key) => (p) => tap(p.locator(".settings-tabs [role=tab]", { hasText: k(key) }));
  const edit = click("button.button.secondary.small", k("common.edit"));
  const list = [
    // Overall: search, notices, guide, setup steps.
    ["overview", nav("overview")],
    ["overview-bell", then("overview", (p) => tap(p.locator(".notice-bell-button")))],
    ["overview-cmdk", then("overview", press("Control+k"))],
    ["overview-cmdk-results", then("overview", press("Control+k"), type("a"))],
    ["overview-cmdk-empty", then("overview", press("Control+k"), type("zzqx"))],
    ["overview-guide", then("overview", (p) => tap(p.locator("[data-tour=guide-button]")))],
    ["overview-setup", then("overview", click(".setup-toggle"))],
    ["overview-period-menu", then("overview", (p) => tap(p.locator(".topbar .ds-select-trigger")))],
    ["overview-site-menu", then("overview", (p) => tap(p.locator(".site-picker-trigger")))],
    // Collaborateurs.
    ["employees", nav("employees")],
    ["employees-empty", then("employees", async (p) => { await ws(p, "input[type=search]").first().fill("zzqx"); await wait(p); return true; })],
    ["employees-reminders", then("employees", click(".reminder-filter"))],
    ["employees-fiche", then("employees", click(".person-open"))],
    ...Array.from({ length: 9 }, (_, i) => [`employees-fiche-tab${i + 1}`, then("employees", click(".person-open"), click(".ef-filters button", undefined, i))]),
    ["employees-fiche-journal", then("employees", click(".person-open"), (p) => tap(p.locator(".ef-tabs [role=tab]").nth(1)))],
    ["employees-fiche-documents", then("employees", click(".person-open"), (p) => tap(p.locator(".ef-tabs [role=tab]").nth(2)))],
    ["employees-fiche-documents-preview", then("employees", click(".person-open"), (p) => tap(p.locator(".ef-tabs [role=tab]").nth(2)), async (p) => {
      // One image with a long name through the browser file chooser, then « Aperçu ».
      const chooser = p.waitForEvent("filechooser", { timeout: 8000 });
      await p.locator("#ef-panel-documents .edocs-button").first().click();
      const png = Buffer.from("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==", "base64");
      await (await chooser).setFiles({ name: "Contrat de travail CDD saison été 2026 — avenant n°3 signé par les deux parties.png", mimeType: "image/png", buffer: png });
      await p.locator("#ef-panel-documents tbody tr .edocs-button").first().waitFor({ timeout: 8000 });
      await p.locator("#ef-panel-documents tbody tr .edocs-button").first().click();
      await wait(p, 500);
      return true;
    })],
    ["employees-new", then("employees", click("button.button.primary", k("app.nouveauCollaborateur")))],
    ["employees-new-errors", then("employees", click("button.button.primary", k("app.nouveauCollaborateur")), submit)],
    ["employees-edit", then("employees", edit)],
    ["employees-edit-foreign-passport", then("employees", edit, fill("input[name=nationality]", "Espagnole"), pick("select[name=idDocType]", "passport"), fill("input[name=cin]", ""), fill("input[name=idDocNumber]", "1"), reveal(".employee-dialog input[name=idDocNumber]"))],
    ["employees-edit-foreign-residence", then("employees", edit, fill("input[name=nationality]", "Sénégalaise"), pick("select[name=idDocType]", "residence"), fill("input[name=idDocNumber]", "X"), fill("input[name=idDocExpiry]", "31/02/2020"), reveal(".employee-dialog input[name=idDocNumber]"))],
    ["employees-edit-long-exit", then("employees", edit, fill("input[name=firstName]", LONG_FIRST), fill("input[name=lastName]", LONG_LAST), fill("input[name=jobTitle]", "Responsable administratif, financier et des ressources humaines"), fill("input[name=exitDate]", "15/11/2026"), pick("select[name=exitReason]", ""), fill("input[name=rib]", "0123"), fill("input[name=email]", "x@"), submit)],
    // Talents & stagiaires (the demo has no rows: dialogs and empty states).
    ["talents", nav("talents")],
    ["talents-new", then("talents", click("button.button.primary", k("tal.newTalent")))],
    ["talents-new-errors", then("talents", click("button.button.primary", k("tal.newTalent")), submit)],
    ["talents-stagiaires", then("talents", click(".segmented button", undefined, 1))],
    ["talents-new-stagiaire", then("talents", click(".segmented button", undefined, 1), click("button.button.primary", k("tal.newStagiaire")), submit)],
    // Préparer la paie.
    ["payroll", nav("payroll")],
    ["payroll-empty", then("payroll", async (p) => { await ws(p, "input[type=search]").first().fill("zzqx"); await wait(p); return true; })],
    ["payroll-control", then("payroll", click("button.button.secondary", k("app.controler")))],
    ["payroll-close", then("payroll", click("button.button.primary", k("app.cloturerLeMois")))],
    ["payroll-remove", then("payroll", click(".row-actions .icon-button"))],
    ["payroll-variables", then("payroll", click(".row-actions button", k("app.variables")))],
    ["payroll-variables-base", then("payroll", click(".row-actions button", k("app.variables")), (p) => tap(p.locator(".pay-mode [role=radio]").nth(1)))],
    ["payroll-variables-net", then("payroll", click(".row-actions button", k("app.variables")), (p) => tap(p.locator(".pay-mode [role=radio]").nth(2)))],
    ["payroll-variables-items", then("payroll", click(".row-actions button", k("app.variables")), (p) => tap(p.locator(".pay-mode [role=radio]").nth(1)), async (p) => {
      const add = p.locator(".pay-items-head select");
      const values = await add.locator("option").evaluateAll((os) => os.map((o) => o.value).filter(Boolean));
      for (const v of values.slice(0, 6)) await add.selectOption(v, { force: true });
      await tap(p.locator(".pay-items-head button.button.secondary"));
      await tap(p.locator(".pay-items-head button.button.secondary"));
      for (const input of await p.locator(".pay-overtime input").all()) await input.fill("12.5");
      await fill("input[name=advanceCentimes]", "1250000")(p);
      await wait(p);
      return true;
    }, reveal(".pay-items-table"))],
    ["payroll-picker", then("payroll", (p) => tap(p.locator("[data-tour=payroll-add] button.primary")))],
    ["payroll-payslip", then("payroll", click(".row-actions button", k("app.bulletin")))],
    // Mois & clôtures.
    ["periods", nav("periods")],
    ["periods-new", then("periods", click(".page-title button.button.primary"))],
    ["periods-delete", then("periods", click("button.button.danger", k("app.supprimerCeMois")))],
    // Déclaration CNSS and exports.
    ["cnss", nav("cnss")],
    ["cnss-generate", then("cnss", click("button.button.primary", k("app.choisirEtGenerer")), wait, reveal(".bds-notice, .bds-result"))],
    ["exports", nav("exports")],
    ["exports-feedback", then("exports", click("button.button.primary", k("app.controlerEtExporter")), reveal(".export-feedback"))],
    ...Array.from({ length: 6 }, (_, i) => [`exports-format${i + 1}`, then("exports", click(".format-picker button", undefined, i), click("button.button.primary", k("app.controlerEtExporter")), reveal(".export-feedback"))]),
    ["exports-slice", then("exports", async (p) => { const r = ws(p, "input[name=transfer-slice]"); if ((await r.count()) < 2) return false; await r.nth(1).click({ force: true }); await wait(p); return true; })],
    ["exports-multi", then("exports", click(".multi-period-toggle"))],
    ["exports-livre", then("exports", click("button.button.secondary", k("app.livreDePaieArt370")))],
    // Pointage.
    ["attendance", nav("attendance")],
    ["attendance-manual", then("attendance", click(".page-title-actions button.button.secondary"))],
    ["attendance-filters", then("attendance", async (p) => { await ws(p, "input[type=search]").first().fill("zzqx"); return true; }, click("button.button.secondary", k("app.appliquer")))],
    ["attendance-export", then("attendance", click("button.button.secondary", k("app.exportPersonnalise")))],
    ["attendance-grid", then("attendance", click("button", k("app.grilleInteractive")))],
    ["attendance-day", then("attendance", click("button", k("app.parJour")))],
    ["attendance-edit", then("attendance", click(".row-actions .icon-button.labeled"))],
    ...["app.etatNavette", "app.congesAbsences", "app.calendrierCoefficients", "app.reglesDeTravail"].map((key, i) => [`attendance-tab${i + 2}`, then("attendance", click(".folder-tabs button", k(key)))]),
    // Pointeuses.
    ["devices", nav("devices")],
    ["devices-add", then("devices", click("button.button.primary", k("app.ajouterUnePointeuse")), reveal(".device-form"))],
    ["devices-discover", then("devices", click("button.button.secondary", k("app.discoverSearch")), wait, reveal(".discovered-devices"))],
    ["devices-configure", then("devices", click("button.button.secondary", k("app.configurer")))],
    // Signer un document, Documents RH.
    ["signature", nav("signature")],
    ["signature-photo", then("signature", click(".signature-studio-tabs [role=tab]", undefined, 1))],
    ["hrdocs", nav("hrdocs")],
    ...Array.from({ length: 4 }, (_, i) => [`hrdocs-kind${i + 1}`, then("hrdocs", click(".hrdocs-kind", undefined, i))]),
    ["sites", nav("sites")],
    ["access", nav("access")],
    ["sites-edit", then("sites", click("button.button.secondary.small", undefined, 1))],
    ["sites-errors", then("sites", async (p) => { await ws(p, "input[name=cnssAffiliate]").first().fill("12"); await ws(p, "input[name=rib]").first().fill("0123"); return true; }, click("button.button.primary.wide"), reveal(".workspace .field-error"))],
    ["access-modules", then("access", click("button.button.secondary.small", k("app.modules")))],
    ["access-password", then("access", click("button.button.secondary.small", k("auth.password")))],
    ["access-remove", then("access", click(".user-remove:not([disabled])"))],
    ["settings", nav("settings")],
    ["settings-mcp-key", then("settings", tab("settings.tab.mcp"), async (p) => { const f = ws(p, ".mcp-key-form input:not([type=checkbox])").first(); if (!(await f.count())) return false; await f.fill("Clé de démonstration pour un assistant avec un nom assez long"); return true; }, click(".mcp-key-form button.button.primary"))],
    // « Restaurer une sauvegarde » needs the native file chooser: audited in e2e/specs/95-layout (real backend).
    ["settings-help-search", then("settings", tab("settings.tab.help"), async (p) => { await ws(p, "input[type=search]").first().fill("zzqx"); await wait(p); return true; })],
    ["settings-company-errors", then("settings", tab("settings.tab.company"), async (p) => { for (const [n, v] of [["ice", "12"], ["rib", "0123"], ["affiliateCnss", "1"], ["if", "x"]]) { const f = ws(p, `input[name=${n}]`).first(); if (await f.count()) { await f.fill(v); await f.blur(); } } await wait(p); return true; }, reveal(".workspace .field-error"))],
    ["settings-sage-errors", then("settings", tab("settings.tab.company"), async (p) => { const inputs = ws(p, ".settings-accounts input"); if ((await inputs.count()) < 2) return false; for (const i of [0, 1]) { await inputs.nth(i).fill("4441-ABCDEFGHIJKLMNOPQRSTUVWXYZ"); await inputs.nth(i).blur(); } return true; }, reveal(".settings-accounts input[aria-invalid=true]"))],
    ["settings-matricule-manual", then("settings", tab("settings.tab.company"), async (p) => { const sel = ws(p, ".matricule-settings select"); if (!(await sel.count())) return false; await sel.first().selectOption({ index: 1 }, { force: true }); await wait(p); return true; })],
  ];
  // Sidebar collapsed (⌃⌘S / Ctrl+Shift+S) on every page: the workspace widens.
  const pages = ["overview", "employees", "talents", "payroll", "periods", "cnss", "exports", "attendance", "devices", "signature", "hrdocs", "sites", "access", "settings"];
  for (const id of pages) list.push([`${id}-collapsed`, then(id, collapse)]);
  return list;
}
// Settings tab i (expanded at run time, once the tab count is known).
const tabState = (i) => async (page) => {
  await page.locator(`nav[data-tour=nav] button`).filter({ hasText: catalogs.fr.get("nav.settings") }).or(page.locator(`nav[data-tour=nav] button`).filter({ hasText: catalogs.ar.get("nav.settings") })).first().click();
  const tab = page.locator(".settings-tabs [role=tab]").nth(i);
  await tab.waitFor({ timeout: 8000 });
  await tab.click();
  await page.waitForTimeout(300);
  return true;
};

// Same browser lookup as the e2e harness (e2e/lib/browser.mjs).
const CHROME = findChrome();
const browser = await chromium.launch({ ...(CHROME ? { executablePath: CHROME } : {}), ...launchOptions() });
const failures = new Map();
const samples = new Map(); // first full detail of each issue (measured px)
const skipped = [];
const counts = {};
const same = []; // states whose screen was identical to an earlier one (not re-measured)
const t0 = Date.now();
const elapsed = () => `${Math.round((Date.now() - t0) / 1000)}s`;
const record = (lang, theme, name, key, issues) => {
  for (const issue of issues) {
    counts[issue.kind] = (counts[issue.kind] || 0) + 1;
    // Same element across window sizes → one line listing the sizes.
    const id = `${lang}${theme === "dark" ? "/dark" : ""} ${name}: ${issueId(issue)}`;
    if (!failures.has(id)) failures.set(id, []);
    if (!samples.has(id)) samples.set(id, issue.detail);
    failures.get(id).push(key);
  }
};
// Fingerprint of what is on screen (shell, workspace, dialogs, layers) at the
// reference size: a state that opens exactly the same screen as an earlier one
// of the same language would only repeat its measurements.
const fingerprint = (page) => page.evaluate(() => {
  const html = document.body.innerHTML.replace(/ data-sweep="\d+"/g, "");
  let h = 2166136261;
  for (let i = 0; i < html.length; i++) h = Math.imul(h ^ html.charCodeAt(i), 16777619);
  return `${html.length}:${h >>> 0}:${document.documentElement.dataset.theme}`;
});
// Repaint after a resize or a theme flip: two frames, then a short settle for
// ResizeObserver-driven placement (floating layers, virtualised grids).
const settle = async (page, ms = 120) => {
  await page.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
  await page.waitForTimeout(ms);
};
const setTheme = (page, theme) => page.evaluate((t) => { document.documentElement.dataset.theme = t; }, theme);

// One language per browser context, both languages at once (2 pages in
// parallel, never more). Each opened state is measured at every size in the
// light theme, then flipped to dark (html[data-theme], what the theme setting
// does) and measured again at DARK_SIZES: the dark spot check reuses the open
// state instead of opening every state a second time.
async function auditLang(lang) {
  const context = await browser.newContext({ viewport: { width: 1366, height: 768 } });
  await context.addInitScript((l) => {
    localStorage.setItem("radex.locale", l);
    localStorage.setItem("paiemaroc.theme", "light");
    // Skip the welcome tour and the opt-in banner in the demo.
    localStorage.setItem("radex.guide.autoTours", "off");
  }, lang);
  const page = await context.newPage();
  // Leave guards (beforeunload) must not cancel the reload between states.
  page.on("dialog", (dialog) => dialog.accept().catch(() => {}));
  await page.goto(`http://localhost:${PORT}/`);
  await page.waitForSelector("nav[data-tour=nav] button", { timeout: 30000 });
  await page.waitForTimeout(1200);
  // Expand the state list with each settings tab.
  const list = states(lang);
  await list.find(([n]) => n === "settings")[1](page);
  await page.waitForTimeout(600);
  const tabs = await page.locator(".settings-tabs [role=tab]").count();
  for (let i = 0; i < tabs; i++) list.push([`settings-tab${i + 1}`, tabState(i)]);
  const seen = new Map(); // fingerprint → first state name
  let dirty = false;
  for (const [name, open] of list) {
    if (only && !only.some((o) => name.startsWith(o))) continue;
    await close(page);
    // A conditional state leaves things behind (typed values, filters, a
    // segment, an unsaved form whose leave guard blocks navigation): start
    // the next one from a fresh load (the demo data is reset too).
    if (dirty) {
      await page.reload();
      await page.waitForSelector(".app-shell", { timeout: 30000 });
      await page.waitForTimeout(500);
      // The closed sidebar is remembered: every state starts open.
      if (await page.locator(".app-shell.sidebar-closed").count()) await page.locator("#sidebar-toggle").click();
    }
    dirty = name.includes("-");
    let ok = false;
    let why = "";
    try {
      ok = await open(page);
    } catch (error) {
      why = String(error.message).split("\n")[0];
    }
    if (ok) await page.waitForTimeout(500);
    const target = TARGETS.find(([re]) => re.test(name))?.[1];
    if (ok && target && !(await page.locator(target).first().isVisible().catch(() => false))) {
      ok = false;
      why = `${target} not shown`;
    }
    if (!ok) {
      console.log(`skip ${lang} ${name}: could not open ${why}`);
      skipped.push(`${lang} ${name}`);
      continue;
    }
    const print = await fingerprint(page);
    if (seen.has(print)) {
      same.push(`${lang} ${name}=${seen.get(print)}`);
      continue;
    }
    seen.set(print, name);
    try {
      for (const size of SIZES) {
        await applySize(page, size);
        await settle(page);
        const key = sizeKey(size);
        const issues = await page.evaluate(inspect);
        // Date pickers, selects, comboboxes and bubbles of this screen, opened one at a time.
        if (!noSweep && SWEEP_SIZES.has(key)) issues.push(...(await sweepPopovers(page)));
        record(lang, "light", name, key, issues);
        if (SHOT_SIZES.has(key)) await page.screenshot({ path: join(outDir, `${name}--${key}-${lang}-light.png`) });
      }
      // Dark theme: the smallest window and 1440 only, same open state.
      await setTheme(page, "dark");
      for (const size of SIZES.filter((s) => DARK_SIZES.has(sizeKey(s)))) {
        await applySize(page, size);
        await settle(page);
        const key = sizeKey(size);
        record(lang, "dark", name, key, await page.evaluate(inspect));
        if (SHOT_SIZES.has(key)) await page.screenshot({ path: join(outDir, `${name}--${key}-${lang}-dark.png`) });
      }
      await setTheme(page, "light");
    } catch (error) {
      // The page navigated away mid-check (a link, a reload): the state is not audited.
      console.log(`skip ${lang} ${name}: ${String(error.message).split("\n")[0]}`);
      skipped.push(`${lang} ${name}`);
      await page.goto(`http://localhost:${PORT}/`).catch(() => {});
      await page.waitForSelector(".app-shell", { timeout: 30000 }).catch(() => {});
      dirty = false;
    }
    await applySize(page, { w: 1366, h: 768 });
  }
  console.log(`${lang}: ${seen.size} states measured in ${elapsed()}`);
  await context.close();
}

try {
  await Promise.all(LANGS.map(auditLang));
} finally {
  await browser.close();
  await stop();
}

const findings = staticScan();
const byKind = {};
for (const f of findings) byKind[f.kind] = (byKind[f.kind] || 0) + 1;
console.log("\n== static: hard-coded fonts/colours outside token declarations ==");
console.log(Object.entries(byKind).map(([k, n]) => `${k}: ${n}`).join(", ") || "none");
if (flag("static-details")) for (const f of findings) console.log(`  ${f.file}:${f.line} ${f.kind}${f.print ? " (print)" : ""} ${f.text}`);
console.log("\n== runtime ==");
const lines = [...failures].map(([id, sizes]) => `${id} @ ${[...new Set(sizes)].join(" ")}${flag("details") ? `  [${samples.get(id)}]` : ""}`).sort();
for (const line of lines.slice(0, Number(flag("max")?.split("=")[1] ?? 400))) console.log("  " + line);
console.log(`\n${lines.length} distinct runtime issue(s) (${JSON.stringify(counts)} across sizes); screenshots in ${outDir}`);
// A state that could not be opened is a failure too: its layout went unchecked.
if (same.length) console.log(`${same.length} state(s) identical to an earlier one (measured once): ${same.join(", ")}`);
console.log(`total ${elapsed()}`);
console.log(`${skipped.length} state(s) could not be opened${skipped.length ? ": " + skipped.join(", ") : ""}`);
process.exit(lines.length || skipped.length ? 1 : 0);
