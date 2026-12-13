// Scenario 10: the updater against a local fake bucket signed with a
// throwaway key (accepted only by the -tags e2e build). The instance runs from
// <run>/updater/app/Radex Paie & RH.app/Contents/MacOS so the updater is in swap mode.
// RestartToUpdate is never called: the staged bundle is only checked on disk.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync, mkdirSync, openSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, RUN_DIR, closeBrowser, startInstance, stopProcess, track, waitFor, withShots } from "../lib/harness.mjs";

const SERVER = process.env.E2E_UPDATESERVER;
let server, base, app, ui;

async function setMode(mode) {
  const response = await fetch(`${base}__mode?m=${mode}`);
  assert.equal(response.status, 200);
}

/** "Rechercher maintenant" in Paramètres → Sauvegarde & données; returns the status line. */
async function checkFromUI() {
  const { page } = ui;
  const panel = page.locator("section").filter({ has: page.getByRole("heading", { name: "Mises à jour" }) });
  await panel.getByRole("button", { name: "Rechercher maintenant" }).click();
  await waitFor("recherche terminée", async () => {
    const status = await ui.call("GetUpdateStatus");
    return !["checking", "downloading", "idle"].includes(status.state);
  }, { timeout: 60000 });
  // « Rechercher maintenant » is always re-enabled once the search ends.
  await waitFor("bouton réactivé", () => panel.getByRole("button", { name: "Rechercher maintenant" }).isEnabled());
  await page.waitForTimeout(300);
  return { status: await ui.call("GetUpdateStatus"), text: await panel.getByRole("status").first().innerText() };
}

describe("updater: fake update server with a test key", () => {
  before(async () => {
    assert.ok(SERVER && existsSync(SERVER), "E2E_UPDATESERVER manquant (make e2e)");
    const work = join(RUN_DIR, "updateserver");
    mkdirSync(work, { recursive: true });
    const out = openSync(join(work, "server.log"), "a");
    server = track("updateserver", spawn(SERVER, ["-version", "1.0.1", "-work", work,
      "-pubkey-out", join(work, "pubkey"), "-addr-out", join(work, "addr")], { stdio: ["ignore", out, out] }));
    const addr = await waitFor("serveur de mises à jour", () => existsSync(join(work, "addr")) && readFileSync(join(work, "addr"), "utf8"));
    base = `http://${addr}/`;
    app = await startInstance("updater", {
      bundle: true,
      env: { PAIEMAROC_E2E_UPDATE_URL: base, PAIEMAROC_E2E_UPDATE_PUBKEY: readFileSync(join(work, "pubkey"), "utf8") },
    });
    ui = await app.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    await ui.reload();
    await ui.page.waitForSelector(".sidebar nav button");
    await ui.nav("Paramètres société");
    await ui.page.getByRole("tab", { name: "Sauvegarde & données" }).click();
  });
  after(async () => {
    await app?.stop();
    await stopProcess(server);
    await closeBrowser();
  });

  it("10a the e2e build enables the updater in swap mode with the test key", withShots("updater-enabled", async () => {
    const status = await ui.call("GetUpdateStatus");
    assert.equal(status.enabled, true, JSON.stringify(status));
    assert.equal(status.mode, "swap", status.reason);
    assert.equal(status.currentVersion, "1.0.0");
  }));

  it("10b a tampered manifest is refused", withShots("updater-tampered", async () => {
    await setMode("tampered");
    const { status, text } = await checkFromUI();
    assert.equal(status.state, "error");
    assert.match(status.error, /non signé ou altéré/);
    assert.match(text, /altéré/);
    assert.ok(!status.availableVersion);
  }));

  it("10b2 a bot-protection page (HTML instead of the manifest) is explained, not reported as tampering", withShots("updater-html", async () => {
    await setMode("html");
    const { status, text } = await checkFromUI();
    assert.equal(status.state, "error");
    assert.match(status.error, /page web au lieu des informations de mise à jour/);
    assert.doesNotMatch(status.error, /altéré/);
    assert.match(text, /^Échec de la recherche : /);
  }));

  it("10c an expired manifest shows « périmé »", withShots("updater-expired", async () => {
    await setMode("expired");
    const { status, text } = await checkFromUI();
    assert.equal(status.state, "stale");
    assert.match(text, /périmées/);
  }));

  it("10d a newer signed version is downloaded, verified and « prête »", withShots("updater-ready", async () => {
    await setMode("ok");
    const { status, text } = await checkFromUI();
    assert.equal(status.state, "ready", status.error);
    assert.equal(status.availableVersion, "1.0.1");
    assert.match(text, /Version 1\.0\.1 prête au redémarrage/);
    assert.equal(status.progress, 100);
    assert.ok(existsSync(join(app.root, "app", "Radex Paie & RH.app.new", "Contents", "Info.plist")), "paquet préparé absent");
    await ui.page.getByText("Mise à jour prête — redémarrer").waitFor({ timeout: 15000 }).catch(async () => {
      await ui.reload(); // the banner reads the status at load if the event was missed
      await ui.page.getByText("Mise à jour prête — redémarrer").waitFor();
    });
  }));

  it("10e « Journal des mises à jour » lists the last events for support", withShots("updater-journal", async () => {
    const journal = await ui.call("GetUpdateJournal");
    assert.ok(journal.length >= 3 && journal.length <= 20, JSON.stringify(journal));
    assert.match(journal[0].message, /1\.0\.1 téléchargée et vérifiée/);
    assert.ok(journal.some((entry) => entry.level === "erreur" && /page web/.test(entry.message)), JSON.stringify(journal));
    const { page } = ui;
    const panel = page.locator("section").filter({ has: page.getByRole("heading", { name: "Mises à jour" }) });
    await panel.getByText("Journal des mises à jour").click();
    await panel.locator(".update-journal li").first().waitFor();
    assert.match(await panel.locator(".update-journal").innerText(), /prête au redémarrage/);
  }));
});
