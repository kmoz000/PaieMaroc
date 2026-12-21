// Harness of the Radex Paie & RH end-to-end suite: starts e2e builds of the app
// (real Go backend + bundled PostgreSQL in a temp data dir), drives them in
// headless Chrome, and tears everything down. See ../README.md.
//
// Environment (set by ../run.sh):
//   E2E_RUN_DIR       scratch dir of this run (data dirs, logs, screenshots)
//   E2E_BIN           app binary built with `-tags dev,e2e`
//   E2E_ASSETS        built frontend (vite outDir)
//   PAIEMAROC_PG_BIN  PostgreSQL 17 bin dir
//   E2E_CHROME        optional headless shell path
import { spawn, spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { createServer } from "node:net";
import {
  appendFileSync, existsSync, linkSync, mkdirSync, openSync, readFileSync, rmSync, writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";

const require = createRequire(import.meta.url);
const { chromium } = require("playwright-core");

function need(name) {
  const value = process.env[name];
  if (!value) throw new Error(`${name} manquant : lancez la suite avec \`make e2e\` (e2e/run.sh)`);
  return value;
}

export const RUN_DIR = need("E2E_RUN_DIR");
export const BIN = need("E2E_BIN");
export const ASSETS = need("E2E_ASSETS");
export const PG_BIN = need("PAIEMAROC_PG_BIN");
export const SHOTS = join(RUN_DIR, "screenshots");
// E2E_CHROME, else the cached Playwright headless shell, else a local Chromium/Chrome.
const CHROME = process.env.E2E_CHROME || [
  `${process.env.HOME}/Library/Caches/ms-playwright/chromium_headless_shell-1254/chrome-headless-shell-mac-arm64/chrome-headless-shell`,
  "/Applications/Chromium.app/Contents/MacOS/Chromium",
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
].find((path) => existsSync(path)) || "chrome-headless-shell (E2E_CHROME)";
// Every process we start is recorded here; run.sh kills leftovers even if node dies.
const PIDS = join(RUN_DIR, "pids");
const PGDATAS = join(RUN_DIR, "pgdata.list");
mkdirSync(PIDS, { recursive: true });
mkdirSync(SHOTS, { recursive: true });

export const ADMIN = { username: "e2e.admin", displayName: "Admin E2E", password: "E2e-Paie!2026-secure", role: "admin" };

/** Drives the first-run wizard (Nouvelle entreprise, defaults, no demo data) up to the workspace. */
export async function firstRunWizard(page, admin, company = "Société E2E SARL") {
  await page.getByRole("heading", { name: "Bienvenue dans Radex Paie & RH" }).waitFor();
  await page.getByRole("radio", { name: /Nouvelle entreprise/ }).check();
  const next = () => page.getByRole("button", { name: "Suivant", exact: true }).click();
  await next();
  await page.getByLabel("Raison sociale").fill(company);
  await next();
  await page.getByLabel("Nom du site").waitFor();
  await next();
  await page.getByLabel("Nom complet").fill(admin.displayName);
  await page.getByLabel("Identifiant", { exact: true }).fill(admin.username);
  await page.getByLabel("Mot de passe", { exact: true }).fill(admin.password);
  await page.getByLabel("Confirmer le mot de passe", { exact: true }).fill(admin.password);
  await next();
  await page.getByRole("heading", { name: "Récapitulatif" }).waitFor();
  const demo = page.getByRole("checkbox", { name: /Charger des données de démonstration/ });
  if (await demo.isChecked()) throw new Error("demo data must be off by default");
  await page.getByRole("button", { name: "Créer mon espace" }).click();
}

// Known noise: the Wails dev bridge overlay throws this when the page reloads.
const IGNORED_ERRORS = [/reading 'nodes'/];

export async function freePort() {
  return new Promise((resolve, reject) => {
    const server = createServer();
    server.unref();
    server.on("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      server.close(() => resolve(port));
    });
  });
}

export async function waitFor(what, check, { timeout = 30000, interval = 250 } = {}) {
  const deadline = Date.now() + timeout;
  let last;
  while (Date.now() < deadline) {
    try {
      const value = await check();
      if (value) return value;
    } catch (error) {
      last = error;
    }
    await sleep(interval);
  }
  throw new Error(`délai dépassé : ${what}${last ? ` (${last.message})` : ""}`);
}

/** Records a child process so that run.sh can kill it if node dies. */
export function track(name, child) {
  writeFileSync(join(PIDS, `${name}.pid`), String(child.pid));
  child.on("exit", () => rmSync(join(PIDS, `${name}.pid`), { force: true }));
  return child;
}

export async function stopProcess(child, timeout = 10000) {
  if (!child || child.exitCode !== null || child.signalCode) return;
  const exited = new Promise((resolve) => child.once("exit", resolve));
  child.kill("SIGTERM");
  const done = await Promise.race([exited.then(() => true), sleep(timeout).then(() => false)]);
  if (!done) {
    child.kill("SIGKILL");
    await exited;
  }
}

/** Port recorded by the app in <dataDir>/postgres/pg-credentials.json (0 if none). */
export function storedPgPort(dataDir) {
  try {
    return JSON.parse(readFileSync(join(dataDir, "postgres", "pg-credentials.json"), "utf8")).port || 0;
  } catch {
    return 0;
  }
}

export function postmasterPid(pgdata) {
  try {
    return Number(readFileSync(join(pgdata, "postmaster.pid"), "utf8").split("\n")[0]) || 0;
  } catch {
    return 0;
  }
}

export function pgStop(pgdata) {
  if (!existsSync(join(pgdata, "postmaster.pid"))) return;
  spawnSync(join(PG_BIN, "pg_ctl"), ["-D", pgdata, "-m", "fast", "-w", "-t", "30", "stop"], { stdio: "ignore" });
}

let browserPromise;
function browser() {
  // Fails fast (missing executable, 30 s launch cap) instead of leaving the spec to hang.
  browserPromise ??= existsSync(CHROME)
    ? chromium.launch({ executablePath: CHROME, timeout: 30000 })
    : Promise.reject(new Error(`navigateur introuvable : ${CHROME} (réglez E2E_CHROME)`));
  return browserPromise;
}

/** Closes the shared browser; a failed launch was already reported by the hook that needed it. */
export async function closeBrowser() {
  if (!browserPromise) return;
  const pending = browserPromise;
  browserPromise = undefined;
  const b = await pending.catch(() => null);
  await b?.close().catch(() => {});
}

const openPages = new Set();

/**
 * Starts one app instance in its own data dir and ports.
 * options.prepare(dataDir) runs before launch (e.g. drop a legacy .db fixture).
 * options.bundle: run the binary from <dir>/Radex Paie & RH.app/Contents/MacOS (updater swap layout).
 * options.configDir: no data-dir override; the app resolves (and migrates)
 *   <configDir>/PaieMaroc → <configDir>/RadexPaieRH like a real installation.
 * options.dataDir: use this data dir (e.g. another instance's, or a restart of
 *   a stopped one) instead of <run>/<name>/data. An existing cluster keeps the
 *   port stored in its pg-credentials.json.
 * options.keepPostgres: stop() leaves the cluster running (shared data dir).
 * options.servePoll: poll interval (ms) while waiting for the dev server (perf: 25).
 */
export async function startInstance(name, { env = {}, prepare, bundle = false, configDir, dataDir: sharedDataDir, keepPostgres = false, servePoll = 250 } = {}) {
  const root = join(RUN_DIR, name);
  const dataDir = configDir ? join(configDir, "RadexPaieRH") : (sharedDataDir || join(root, "data"));
  const dialogs = join(root, "dialogs");
  if (!configDir) mkdirSync(dataDir, { recursive: true });
  mkdirSync(dialogs, { recursive: true });
  if (prepare) await prepare(dataDir);
  let exe = BIN;
  if (bundle) {
    const macos = join(root, "app", "Radex Paie & RH.app", "Contents", "MacOS");
    mkdirSync(macos, { recursive: true });
    exe = join(macos, "RadexPaieRH");
    // A hard link (not a symlink): the updater resolves symlinks to find its bundle.
    if (!existsSync(exe)) linkSync(BIN, exe);
  }
  const port = await freePort();
  const pgPort = storedPgPort(dataDir) || await freePort();
  const pgdata = join(dataDir, "postgres", "pgdata");
  appendFileSync(PGDATAS, pgdata + "\n");
  if (configDir) appendFileSync(PGDATAS, join(configDir, "PaieMaroc", "postgres", "pgdata") + "\n");
  const logFile = join(root, "app.log");
  const out = openSync(logFile, "a");
  const child = track(name, spawn(exe, ["-assetdir", ASSETS, "-devserver", `127.0.0.1:${port}`, "-loglevel", "Warning"], {
    env: {
      ...process.env,
      PAIEMAROC_DATA_DIR: dataDir,
      PAIEMAROC_PG_MODE: "process",
      PAIEMAROC_PG_BIN: PG_BIN,
      PAIEMAROC_E2E_PG_PORT: String(pgPort),
      PAIEMAROC_E2E_DIALOG_DIR: dialogs,
      ...(configDir ? { PAIEMAROC_DATA_DIR: "", RADEXPAIERH_DATA_DIR: "", PAIEMAROC_E2E_CONFIG_DIR: configDir } : {}),
      ...env,
    },
    stdio: ["ignore", out, out],
  }));
  const url = `http://127.0.0.1:${port}/`;
  const instance = {
    name, root, dataDir, dialogs, url, logFile, pgdata, pgPort, child,
    log: () => readFileSync(logFile, "utf8"),
    /** Next save dialog answers this path (default: <dialogs>/<default file name>). */
    answerSave: (path) => writeFileSync(join(dialogs, "next-save"), path),
    /** Next open dialog answers this path (default: cancelled). */
    answerOpen: (path) => writeFileSync(join(dialogs, "next-open"), path),
    /** Opens a page; first-visit guide tours stay off unless `guideTours: true`. */
    async open({ guideTours = false } = {}) {
      const b = await browser();
      const context = await b.newContext({ viewport: { width: 1360, height: 900 } });
      context.setDefaultTimeout(15000);
      if (!guideTours) await context.addInitScript(() => localStorage.setItem("radex.guide.autoTours", "off"));
      const page = await context.newPage();
      const problems = [];
      page.on("pageerror", (error) => problems.push(`pageerror: ${error.message}`));
      page.on("console", (message) => {
        if (message.type() === "error") problems.push(`console: ${message.text()}`);
      });
      page.on("dialog", (dialog) => dialog.accept()); // window.confirm in the UI
      await page.goto(url, { waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => window.go?.main?.App?.GetAuthState, null, { timeout: 20000 });
      const view = makeView(instance, page, problems);
      openPages.add(view);
      return view;
    },
    async stop() {
      for (const view of [...openPages].filter((v) => v.instance === instance)) await view.close();
      await stopProcess(child);
      if (!keepPostgres) pgStop(pgdata);
    },
    /** kill -9 of the app process (PostgreSQL keeps running, as after a crash). */
    async kill() {
      if (child.exitCode === null && !child.signalCode) {
        const exited = new Promise((resolve) => child.once("exit", resolve));
        child.kill("SIGKILL"); // before closing the pages: in-flight calls die with the process
        await exited;
      }
      for (const view of [...openPages].filter((v) => v.instance === instance)) await view.close();
    },
    /** PID of the postmaster (first line of postmaster.pid), or 0. */
    postmasterPid: () => postmasterPid(pgdata),
  };
  child.once("exit", (code, signal) => {
    if (code && code !== 0) console.error(`[${name}] a quitté (code ${code ?? signal}) — voir ${logFile}`);
  });
  // A spawn failure (ENOENT) or an early exit fails at once instead of after the 60 s wait.
  let gone = false; // also ends the polling below, whose timers would keep node alive
  const died = new Promise((_, reject) => {
    child.once("error", (error) => (gone = true, reject(new Error(`${name} : lancement impossible de ${exe} (${error.message})`))));
    child.once("exit", (code, signal) => (gone = true, reject(new Error(`${name} a quitté avant de servir (code ${code ?? signal}) — voir ${logFile}`))));
  });
  died.catch(() => {});
  try {
    await Promise.race([
      waitFor(`${name} sert ${url}`, async () => gone || (await fetch(url)).ok, { timeout: 60000, interval: servePoll }),
      died,
    ]);
  } catch (error) {
    // The caller never gets the instance to stop: a live child would keep the spec process alive.
    if (child.pid !== undefined) await stopProcess(child);
    if (!keepPostgres) pgStop(pgdata);
    throw error;
  }
  return instance;
}

function makeView(instance, page, problems) {
  const view = {
    instance, page,
    /** Calls a bound Go method; rejects with the Go error text. */
    async call(method, ...args) {
      return page.evaluate(async ([m, a]) => {
        try {
          return await window.go.main.App[m](...a);
        } catch (error) {
          throw new Error(`${m}: ${typeof error === "string" ? error : error?.message || JSON.stringify(error)}`);
        }
      }, [method, args]);
    },
    /** Calls a binding expecting an error; returns its message. */
    async callError(method, ...args) {
      try {
        await view.call(method, ...args);
      } catch (error) {
        // "page.evaluate: Error: Method: <go error>\n    at …" → "<go error>"
        const text = error.message.split("\n")[0];
        const marker = `${method}: `;
        return text.includes(marker) ? text.slice(text.indexOf(marker) + marker.length) : text;
      }
      throw new Error(`${method} aurait dû échouer`);
    },
    /** Waits until the backend finished starting (database open). */
    async ready() {
      const state = await waitFor("base de données prête", async () => view.call("GetAuthState"),
        { timeout: 90000, interval: 500 });
      // The page may have rendered "base pas prête" before PostgreSQL was up.
      await view.reload();
      return state;
    },
    async reload() {
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => window.go?.main?.App?.GetAuthState, null, { timeout: 20000 });
    },
    async loginApi(user = ADMIN) {
      const state = await view.call("GetAuthState");
      if (state.setupRequired) return view.call("CreateInitialAdmin", user);
      if (state.authenticated && state.user?.username === user.username) return state;
      return view.call("Login", user.username, user.password);
    },
    /** Clicks a sidebar entry by its label. */
    async nav(label) {
      await page.locator(".sidebar nav button", { hasText: label }).first().click();
      await page.waitForTimeout(400);
    },
    navLabels: () => page.locator(".sidebar nav button").allInnerTexts(),
    async shot(name) {
      const path = join(SHOTS, `${instance.name}-${name}.png`.replace(/[^\w.-]+/g, "_"));
      await page.screenshot({ path, fullPage: false }).catch(() => {});
      return path;
    },
    /** Page/console errors since the last call, minus known noise. */
    errors: () => problems.splice(0).filter((p) => !IGNORED_ERRORS.some((re) => re.test(p))),
    async close() {
      openPages.delete(view);
      await page.context().close().catch(() => {});
    },
  };
  return view;
}

/**
 * Wraps a test body: on failure, screenshots every open page into SHOTS
 * (named after the test) before rethrowing.
 */
export function withShots(name, body) {
  return async (t) => {
    try {
      await body(t);
    } catch (error) {
      for (const view of openPages) await view.shot(`FAIL-${name}`);
      throw error;
    }
  };
}

/** Builds the legacy SQLite fixture (schema of the pre-PostgreSQL releases). */
export function writeLegacySQLiteSQL(path, sql) {
  const result = spawnSync("/usr/bin/sqlite3", [path], { input: sql, encoding: "utf8" });
  if (result.status !== 0) throw new Error(`sqlite3: ${result.stderr}`);
}

export const MAD = (centimes) => (centimes / 100).toFixed(2);

/** Native <select> behind a design-system select (frontend/src/ds-select.tsx), by label. */
export function nativeSelect(page, label) {
  return page.getByLabel(label).and(page.locator("select"));
}

/**
 * Chooses an option of a design-system select the way a user does: opens the
 * trigger and clicks the item in the list. `choice` is a value string,
 * { value } or { index } (index into the <option> list).
 */
export async function pickOption(page, label, choice) {
  const native = nativeSelect(page, label);
  const option =
    typeof choice === "object" && choice !== null && "index" in choice
      ? native.locator("option").nth(choice.index)
      : native.locator(`option[value="${String(typeof choice === "object" ? choice.value : choice).replace(/"/g, '\\"')}"]`);
  const text = ((await option.textContent()) ?? "").trim();
  await native.locator("xpath=..").locator(".ds-select-trigger").click();
  await page.locator(".ds-select-list").getByRole("option", { name: text, exact: true }).click();
}

/** Active site of the top bar (frontend/src/site-picker.tsx): "ALL" or a site id. */
export async function pickSite(page, siteId) {
  await page.locator(".site-picker-trigger").click();
  await page
    .locator(".site-picker-list [role=option]")
    .filter({ hasText: siteId === "ALL" ? /Tous les sites/ : siteId })
    .first()
    .click();
}
