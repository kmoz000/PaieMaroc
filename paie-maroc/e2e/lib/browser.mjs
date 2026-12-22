// One place to find the headless browser for every e2e / layout / screenshot
// script (e2e harness, frontend/scripts/layout-audit.mjs, e2e/shot.mjs).
// Order: E2E_CHROME, any cached Playwright headless shell (newest first, any
// version, so a playwright-core bump never breaks the suite), then a local
// Chromium, Chrome, Edge or Brave.
import { existsSync, readdirSync } from "node:fs";
import { createRequire } from "node:module";
import { homedir } from "node:os";
import { join } from "node:path";

const require = createRequire(import.meta.url);

function playwrightShells() {
  const cache = process.env.PLAYWRIGHT_BROWSERS_PATH || join(homedir(), "Library/Caches/ms-playwright");
  let dirs = [];
  try {
    dirs = readdirSync(cache).filter((d) => /^chromium_headless_shell-\d+$/.test(d) || /^chromium-\d+$/.test(d));
  } catch {
    return [];
  }
  dirs.sort((a, b) => Number(b.split("-").pop()) - Number(a.split("-").pop()));
  const out = [];
  for (const d of dirs) {
    for (const rel of [
      "chrome-headless-shell-mac-arm64/chrome-headless-shell",
      "chrome-headless-shell-mac-x64/chrome-headless-shell",
      "chrome-mac-arm64/Chromium.app/Contents/MacOS/Chromium",
      "chrome-mac/Chromium.app/Contents/MacOS/Chromium",
      "chrome-headless-shell-linux64/chrome-headless-shell",
      "chrome-linux/chrome",
    ])
      out.push(join(cache, d, rel));
  }
  return out;
}

const LOCAL = [
  "/Applications/Chromium.app/Contents/MacOS/Chromium",
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
  "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
  "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
  "/usr/bin/chromium",
  "/usr/bin/google-chrome",
];

/** Path of the browser to use, or "" when none is installed. */
export function findChrome() {
  if (process.env.E2E_CHROME) return process.env.E2E_CHROME;
  // A headless shell has no window: headed mode needs a real Chromium.
  const shells = playwrightShells().filter((p) => process.env.E2E_HEADED !== "1" || !p.includes("headless-shell"));
  return [...shells, ...LOCAL].find((p) => existsSync(p)) || "";
}

/** playwright-core's chromium, from e2e/node_modules. */
export function chromiumApi() {
  return require("playwright-core").chromium;
}

/** Visible mode: E2E_HEADED=1 opens a real Chromium window you can watch;
 * E2E_SLOWMO=<ms> slows every action down (default 250 when headed). */
export function launchOptions() {
  const headed = process.env.E2E_HEADED === "1";
  const slowMo = Number(process.env.E2E_SLOWMO || (headed ? 250 : 0));
  return { headless: !headed, slowMo, args: headed ? ["--window-position=80,60"] : [] };
}

/** Launches the browser (headless unless E2E_HEADED=1); a clear French error when none is found. */
export async function launchBrowser(options = {}) {
  const executablePath = findChrome();
  if (!executablePath)
    throw new Error("navigateur introuvable : installez Chromium ou Chrome, ou réglez E2E_CHROME (chemin du binaire)");
  return chromiumApi().launch({ executablePath, timeout: 30000, ...launchOptions(), ...options });
}
