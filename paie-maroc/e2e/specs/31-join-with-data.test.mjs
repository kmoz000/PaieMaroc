// Scenario 9 bis: postes that already hold data join a group through the local
// relay, without restarting: B migrates its data (new site ids, a matricule
// already in the group reported), C starts again from the group's data.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";

let relay, a, b, c, ua, ub, uc;
const state = {};
const slow = { timeout: 180000, interval: 1000 };

const own = (id, firstName, cin, rib) => ({
  id, firstName, lastName: "Locale", cin, rib, daysWorked: 26, grossCentimes: 650000, siteId: "SITE-01",
  hireDate: "2024-01-02", jobTitle: "Agent",
});

describe("sync: joining a group with local data, no restart", () => {
  before(async () => {
    relay = await startRelay();
    // The device-ID join claims on PAIEMAROC_RELAY_URL (default: the hosted relay): keep it local.
    const env = { PAIEMAROC_RELAY_URL: relay.url };
    a = await startInstance("join-a", { env });
    b = await startInstance("join-b", { env });
    c = await startInstance("join-c", { env });
    [ua, ub, uc] = await Promise.all([a.open(), b.open(), c.open()]);
    for (const view of [ua, ub, uc]) {
      await view.ready();
      await view.loginApi(ADMIN);
    }
    await ua.call("LoadDemoData", 12);
    // B: demo data whose matricules are also in A (collisions) + two of its own.
    await ub.call("LoadDemoData", 3);
    await ub.call("SaveEmployee", own("LOC-0001", "Samir", "ZX100001", "011780000099998888777797"));
    await ub.call("SaveEmployee", own("LOC-0002", "Rania", "ZX100002", "011780000098765432101233"));
    await uc.call("LoadDemoData", 4);
  });
  after(async () => {
    await a?.stop();
    await b?.stop();
    await c?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("9f A creates the group; a poste with data must choose", withShots("join-create", async () => {
    await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe E2E", instanceLabel: "Siège A" });
    await waitFor("A en ligne", async () => (await ua.call("RelayStatus")).state === "online", { timeout: 30000 });
    state.token = (await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 1 })).token;
    const preview = await ub.call("RelayJoinPreview", state.token);
    assert.equal(preview.needsChoice, true);
    assert.equal(preview.employees, 5);
    assert.ok(preview.sites.some((site) => site.id === "SITE-01"), JSON.stringify(preview.sites));
    assert.match(await ub.callError("RelayJoin", { token: state.token, instanceLabel: "Agence B" }), /choisissez/);
    assert.equal((await ub.call("RelayStatus")).configured, false);
  }));

  it("9g B migrates its data: remapped sites, collisions reported, published to A, UI reloaded live", withShots("join-migrate", async () => {
    // The shell is open (sites loaded once) and is never reloaded below.
    await ub.reload();
    await ub.page.waitForSelector(".sidebar nav button");
    const before = (await ub.call("ListSites")).map((site) => site.id);
    await ub.call("RelayJoin", { token: state.token, instanceLabel: "Agence B", mode: "migrate", targetSiteId: "", targetSiteName: "Agence B Tanger" });
    const done = await waitFor("migration de B terminée", async () => {
      const join = (await ub.call("RelayStatus")).join;
      if (join?.error) throw new Error(join.error);
      return join?.phase === "done" ? join : null;
    }, slow);
    assert.equal(done.mode, "migrate");
    assert.ok(done.safetySnapshot && done.parkedSnapshot, JSON.stringify(done));
    const merged = done.report.employees;
    assert.deepEqual([...merged].sort(), ["LOC-0001", "LOC-0002"]);
    assert.equal(done.report.collisions.filter((item) => item.kind === "employee").length, 3);
    const target = done.report.sites.find((site) => site.from === "SITE-01").to;
    assert.ok(!before.includes(target) || target !== "SITE-01", `site cible ${target}`);
    const sites = await ub.call("ListSites");
    assert.equal(sites.find((site) => site.id === target)?.name, "Agence B Tanger");
    // B holds A's employees and its own two (moved to the target site).
    const employees = await allPages(ub, "ListEmployees");
    assert.equal(employees.find((e) => e.id === "LOC-0001")?.siteId, target);
    assert.ok(employees.length >= 12 + 2, `${employees.length} salariés chez B`);
    // A receives B's migrated employees through the normal change log.
    await waitFor("salariés migrés reçus par A", async () => {
      const list = await allPages(ua, "ListEmployees");
      return list.some((e) => e.id === "LOC-0001" && e.siteId === target) && list.some((e) => e.id === "LOC-0002");
    }, slow);
    const log = await ub.call("ListChangeLog", { kind: "employee", limit: 50 });
    assert.ok(JSON.stringify(log).includes("employee"), "journal des modifications de B");
    // The site picker and the dashboard follow without a reload or a restart.
    assert.notEqual(before.length, sites.length);
    await waitFor("sélecteur de sites de B à jour", async () =>
      ub.page.evaluate((label) => document.body.innerText.includes(label), `Tous les sites (${sites.length})`), { timeout: 30000, interval: 500 });
    await ub.shot("join-migrate-done");
    assert.deepEqual(ub.errors(), []);
  }));

  it("9h C starts again from the group's data through the UI (choice required, verified snapshot named)", withShots("join-replace", async () => {
    const { page } = uc;
    await page.setViewportSize({ width: 1100, height: 800 });
    await uc.reload();
    await page.waitForSelector(".sidebar nav button");
    await uc.nav("Paramètres société");
    await page.getByRole("tab", { name: "Synchronisation" }).click();
    // Invitation tokens are gone from the UI: C asks by its device ID, A authorises that ID.
    const join = page.locator('section[aria-labelledby="relay-device-join-title"]');
    // The ID shows « … » until RelayDeviceInfo answers.
    const deviceId = await waitFor("identifiant du poste affiché", async () => {
      const text = (await join.getByTestId("device-id").innerText()).trim();
      return /^[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/.test(text) ? text : null;
    }, { timeout: 15000, interval: 200 });
    await join.getByLabel("Nom de ce poste").fill("Agence C");
    const ask = join.getByRole("button", { name: "Rejoindre mon groupe", exact: true });
    await ask.click();
    await join.getByRole("status").filter({ hasText: deviceId }).waitFor();
    await ua.call("RelayAuthorizeDevice", { deviceId, role: "admin", kind: "clone", sites: "", confirmNewKeys: false });
    await ask.click();
    await join.getByText("Ce poste contient déjà des données").waitFor({ timeout: 30000 });
    const confirm = join.getByRole("button", { name: "Rejoindre le groupe" });
    assert.equal(await confirm.isDisabled(), true, "confirmation possible sans choix");
    await uc.shot("join-choice-1100");
    await join.getByLabel(/Repartir des données du groupe/).check();
    assert.equal(await confirm.isDisabled(), false);
    await confirm.click();
    const done = await waitFor("remplacement de C terminé", async () => {
      const join = (await uc.call("RelayStatus")).join;
      if (join?.error) throw new Error(join.error);
      return join?.phase === "done" ? join : null;
    }, slow);
    assert.equal(done.mode, "replace");
    await page.getByText("Les données du groupe sont en place.").waitFor({ timeout: 30000 });
    await uc.shot("join-replace-done-1100");
    const snapshots = await uc.call("GetSnapshotStatus");
    assert.ok(JSON.stringify(snapshots).includes(done.parkedSnapshot), "snapshot nommé présent");
    await waitFor("C a les données du groupe", async () => {
      const [mine, group] = await Promise.all([allPages(uc, "ListEmployees"), allPages(ua, "ListEmployees")]);
      const ids = (list) => list.map((e) => e.id).sort().join(",");
      return ids(mine) === ids(group);
    }, slow);
    assert.deepEqual(uc.errors(), []);
  }));
});
