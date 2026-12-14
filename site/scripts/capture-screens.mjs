#!/usr/bin/env node
// Regenerates every app screenshot of the site and of the Microsoft Store kit
// from the CURRENT app UI, in one command:
//
//   cd site && npm run capture            (or: node scripts/capture-screens.mjs)
//
// 1. Runs the app's screens spec (paie-maroc/e2e/specs/90-screens.test.mjs:
//    real backend, throw-away PostgreSQL cluster, demo data, French UI) into a
//    temp folder: <tmp>/after/<capture>--<W>x<H>-<light|dark>.png.
// 2. Checks that every capture listed in config/screens.mjs exists (images.mjs
//    wipes the shots folder first, so a partial run must stop here).
// 3. scripts/images.mjs: AVIF/WebP/PNG shots, Store screenshots, OG image.
// 4. Build + link check (incl. lightbox targets) + verify.
//
// Options: --keep (keep the raw captures), --shots <dir> (skip step 1 and use
// existing captures), --ignore-swap. Needs PAIEMAROC_PG_BIN (default
// $TMPDIR/pgbin/x/bin), Go, magick, cwebp, avifenc. Steps 1 and 3 run under the
// shared heavy-job lock ($TMPDIR/radex-heavy.lock) and refuse to start when
// more than 1 GB of swap is in use.

import { execFileSync, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, rmdirSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { SCREENS, screenThemes } from "../config/screens.mjs";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const app = path.resolve(root, "../paie-maroc");
const TMP = (process.env.TMPDIR ?? tmpdir()).replace(/\/$/, "");
const args = process.argv.slice(2);
const has = (f) => args.includes(f);
const opt = (name) => (args.indexOf(name) >= 0 ? args[args.indexOf(name) + 1] : undefined);
const LOCK = path.join(TMP, "radex-heavy.lock");
const SIZES = { 1366: 768, 1920: 1080 };

function step(cmd, argv, opts = {}) {
  console.log(`\n$ ${cmd} ${argv.join(" ")}`);
  const r = spawnSync(cmd, argv, { stdio: "inherit", ...opts });
  if (r.status !== 0) throw new Error(`${cmd} ${argv.join(" ")} failed (status ${r.status})`);
}

function checkSwap() {
  if (has("--ignore-swap")) return;
  const out = execFileSync("sysctl", ["-n", "vm.swapusage"], { encoding: "utf8" });
  const used = Number(out.match(/used = ([0-9.]+)M/)?.[1] ?? 0);
  if (used > 1024) throw new Error(`swap in use ${used.toFixed(0)} MB > 1 GB: try again later (or --ignore-swap)`);
}

// Remove the lock on Ctrl-C / kill too, but only if this process took it.
let ownLock = false;
const dropLock = () => {
  if (ownLock) {
    ownLock = false;
    try { rmdirSync(LOCK); } catch {}
  }
};
process.on("exit", dropLock);
for (const sig of ["SIGINT", "SIGTERM"]) process.on(sig, () => { dropLock(); process.exit(130); });

async function heavy(fn) {
  while (true) {
    try {
      mkdirSync(LOCK);
      ownLock = true;
      break;
    } catch {
      console.log("waiting for the heavy-job lock…");
      await new Promise((r) => setTimeout(r, 5000));
    }
  }
  try {
    return fn();
  } finally {
    dropLock();
  }
}

const given = opt("--shots");
checkSwap(); // once, up front: a later refusal would waste a finished capture
const shotsDir = given ? path.resolve(given) : mkdtempSync(path.join(TMP, "radex-screens-"));
let ok = false;
try {
  if (!given) {
    const env = { ...process.env, E2E_SHOTS_DIR: shotsDir, PAIEMAROC_PG_BIN: process.env.PAIEMAROC_PG_BIN ?? `${TMP}/pgbin/x/bin` };
    await heavy(() => step("make", ["e2e", "SPEC=screens"], { cwd: app, env }));
  }

  const missing = [];
  for (const s of Object.values(SCREENS))
    for (const theme of screenThemes(s))
      for (const w of s.sizes ?? [1366, 1920]) {
        const f = path.join(shotsDir, s.dir ?? "after", `${s.source}--${w}x${SIZES[w]}-${theme}.png`);
        if (!existsSync(f)) missing.push(path.relative(shotsDir, f));
      }
  if (missing.length) throw new Error(`missing captures (site images left untouched):\n  ${missing.join("\n  ")}`);

  await heavy(() => step("node", ["scripts/images.mjs", "--shots", shotsDir], { cwd: root }));
  step("node", ["scripts/build.mjs"], { cwd: root });
  step("node", ["scripts/check-links.mjs"], { cwd: root });
  step("node", ["scripts/verify.mjs"], { cwd: root });
  ok = true;
  console.log("\ncapture-screens: done — review src/static/assets/img/shots and store/ (hotspots: config/screens.mjs).");
} finally {
  if (!given && !ok) console.log(`captures kept for a retry: node scripts/capture-screens.mjs --shots ${shotsDir}`);
  if (!given && ok && !has("--keep")) rmSync(shotsDir, { recursive: true, force: true });
  rmSync(path.join(TMP, "radex-site-images"), { recursive: true, force: true });
}
