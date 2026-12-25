// Upgrade safety, part 4: the auto-update path from the previous release.
// N-1 runs from a temp « Radex Paie & RH.app » (swap layout) with a temp data
// dir; the fake update bucket (e2e/updateserver, throwaway key) offers N, the
// working-tree build, as a signed ad-hoc bundle. N-1's own updater checks,
// downloads, verifies and stages it; N-1's own Swapper (swaptool, compiled
// from its tag) applies it exactly like « Redémarrer maintenant », except the
// relaunch: macOS LaunchServices (`open -n`) would start the bundle without
// the test environment, i.e. on the real data folder, so the suite starts the
// swapped bundle itself. Then: same data, same user, no first run, settings
// kept, PostgreSQL started, update marked healthy, backup taken.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, openSync, readFileSync, readdirSync, realpathSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, RUN_DIR, closeBrowser, startInstance, stopProcess, track, waitFor, withShots } from "../../lib/harness.mjs";
import { dump } from "../../lib/sync-matrix.mjs";
import { NEW_VERSION, compareDumps, formatDiffs, oldBuild, triage, users } from "../lib.mjs";

const OLD = oldBuild("OLD");
const SERVER = process.env.E2E_UPDATESERVER;
const NAME = "upd";
const BUNDLE = join(RUN_DIR, NAME, "app", "Radex Paie & RH.app");
const EXE = join(BUNDLE, "Contents", "MacOS", "RadexPaieRH");
let server, env, app, ui, before_;
const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");

describe(`upgrade: auto-update ${OLD?.version} → ${NEW_VERSION}`, () => {
  before(async () => {
    assert.ok(OLD && SERVER && existsSync(SERVER), "E2E_OLD_DIR / E2E_UPDATESERVER manquants (e2e/upgrade/run.sh)");
    const work = join(RUN_DIR, "updateserver-upgrade");
    mkdirSync(work, { recursive: true });
    const out = openSync(join(work, "server.log"), "a");
    server = track("updateserver-upgrade", spawn(SERVER, ["-version", NEW_VERSION, "-work", work, "-payload-exe", process.env.E2E_BIN,
      "-pubkey-out", join(work, "pubkey"), "-addr-out", join(work, "addr")], { stdio: ["ignore", out, out] }));
    const addr = await waitFor("serveur de mises à jour", () => existsSync(join(work, "addr")) && readFileSync(join(work, "addr"), "utf8"), { timeout: 120000 });
    env = { PAIEMAROC_E2E_UPDATE_URL: `http://${addr}/`, PAIEMAROC_E2E_UPDATE_PUBKEY: readFileSync(join(work, "pubkey"), "utf8") };
  });
  after(async () => {
    await app?.stop();
    await stopProcess(server);
    await closeBrowser();
  });

  it("u1 N-1 installed with data, settings and a second account", withShots("upd-old", async () => {
    app = await startInstance(NAME, { bundle: true, bin: OLD.bin, env });
    ui = await app.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    await ui.call("LoadDemoData", 10);
    const settings = await ui.call("GetCompanySettings");
    await ui.call("SaveCompanySettings", { ...settings, address: "Adresse avant mise à jour" });
    await ui.call("CreateUser", { username: "upd.gestion", displayName: "Gestion", password: "Upd-Gestion!2026-x", role: "manager", siteIds: [] });
    const status = await ui.call("GetUpdateStatus");
    assert.equal(status.mode, "swap", status.reason);
    assert.equal(status.currentVersion, OLD.version);
    before_ = { dump: await dump(ui), users: await users(ui), settings: await ui.call("GetCompanySettings") };
  }));

  it("u2 N-1's updater downloads, verifies and stages N", withShots("upd-stage", async () => {
    await ui.call("CheckForUpdates");
    const status = await waitFor("mise à jour prête", async () => {
      const s = await ui.call("GetUpdateStatus");
      if (s.state === "error") throw new Error(s.error);
      return s.state === "ready" ? s : null;
    }, { timeout: 300000, interval: 1000 });
    assert.equal(status.availableVersion, NEW_VERSION);
    assert.ok(existsSync(join(BUNDLE + ".new", "Contents", "Info.plist")), "paquet préparé absent");
    await app.stop(); // the user quits; the staged update waits in the state file
  }));

  it("u3 N-1's Swapper applies it; N starts on the same data dir", withShots("upd-new", async () => {
    const swap = spawnSync(OLD.swaptool, ["-exe", EXE, "-state", join(app.dataDir, "updates"), "-version", OLD.version], { encoding: "utf8" });
    const result = JSON.parse(swap.stdout.trim().split("\n").pop() || "{}");
    assert.equal(swap.status, 0, `${swap.stderr} ${JSON.stringify(result)}`);
    assert.equal(result.mode, "swap");
    assert.equal(realpathSync(result.launched), realpathSync(BUNDLE), JSON.stringify(result));
    assert.ok(existsSync(BUNDLE + ".old"), "ancienne version non conservée (.app.old)");
    // codesign rewrites the executable: it differs from N-1 here, and reports N once started (below).
    assert.notEqual(sha(EXE), sha(OLD.bin), "le bundle installé est encore l'ancienne version");
    const dataDir = app.dataDir;
    app = await startInstance(NAME, { dataDir, bin: EXE, env });
    ui = await app.open();
    await ui.ready();
    const auth = await ui.call("GetAuthState");
    assert.equal(!!auth.setupRequired, false, "écran de premier démarrage après la mise à jour");
    await ui.page.getByLabel("Identifiant", { exact: true }).waitFor({ timeout: 20000 });
    assert.equal(await ui.page.getByRole("heading", { name: /Bienvenue dans Radex/ }).count(), 0);
    await ui.call("Login", ADMIN.username, ADMIN.password);
    const status = await ui.call("GetUpdateStatus");
    assert.equal(status.currentVersion, NEW_VERSION);
    // Health and backup bookkeeping of the update, as N-1 recorded it and N completed it.
    const state = await waitFor("mise à jour marquée saine", async () => {
      const s = JSON.parse(readFileSync(join(dataDir, "updates", "state.json"), "utf8"));
      return s.applied?.healthy || s.Applied?.Healthy ? s : null;
    }, { timeout: 60000 });
    const applied = state.applied || state.Applied;
    assert.equal(applied.version || applied.Version, NEW_VERSION, JSON.stringify(state));
    const backups = existsSync(join(dataDir, "sauvegardes-mises-a-jour")) ? readdirSync(join(dataDir, "sauvegardes-mises-a-jour")) : [];
    assert.ok(backups.some((f) => f.includes(`avant-${NEW_VERSION}`)), `sauvegarde avant mise à jour : ${backups}`);

    const after_ = { dump: await dump(ui), users: await users(ui), settings: await ui.call("GetCompanySettings") };
    assert.equal(after_.settings.address, "Adresse avant mise à jour");
    assert.deepEqual(after_.users.map((u) => `${u.username}|${u.role}`), before_.users.map((u) => `${u.username}|${u.role}`));
    const { accepted, refused } = triage(compareDumps(before_.dump, after_.dump), OLD.version);
    if (accepted.length) console.log(formatDiffs(accepted, 8));
    assert.equal(refused.length, 0, `données après la mise à jour :\n${formatDiffs(refused)}`);
    await ui.reload();
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 30000 });
    await ui.page.waitForTimeout(1000);
    assert.deepEqual(ui.errors(), []);
  }));
});
