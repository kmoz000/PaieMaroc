// Scenario 9: two instances synchronised through the local relay.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";

const MONTH = "2026-10";
let relay, a, b, ua, ub;
const state = {};

const employee = async (view, id) => (await view.call("ListEmployees", "", id, 1)).items.find((e) => e.id === id);
const periodEmployee = async (view, id) => (await view.call("ListPeriodEmployees", MONTH, "", id, 1)).items.find((e) => e.id === id);

describe("sync: two instances through the local relay", () => {
  before(async () => {
    relay = await startRelay();
    a = await startInstance("sync-a");
    b = await startInstance("sync-b");
    ua = await a.open();
    ub = await b.open();
    await ua.ready();
    await ub.ready();
    await ua.loginApi(ADMIN);
    await ub.loginApi(ADMIN);
    await ua.call("LoadDemoData", 30);
  });
  after(async () => {
    await a?.stop();
    await b?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("9a A creates the group and issues a 3-use join token (4 is refused)", withShots("sync-create", async () => {
    const status = await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe E2E", instanceLabel: "Siège A" });
    assert.equal(status.configured, true);
    assert.equal(status.isOwner, true);
    await waitFor("A en ligne", async () => (await ua.call("RelayStatus")).state === "online", { timeout: 30000 });
    assert.match(await ua.callError("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 4, ttlHours: 1 }), /entre 1 et 3|utilisations/);
    const invite = await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 1 });
    assert.equal(invite.maxUses, 3);
    assert.ok(invite.token.length > 20);
    state.token = invite.token;
  }));

  it("9b B joins and receives A's data", withShots("sync-join", async () => {
    const joined = await ub.call("RelayJoin", { token: state.token, instanceLabel: "Agence B" });
    assert.equal(joined.configured, true);
    // Owner-only admission (if the build has it): A approves the newcomer.
    const methods = await ua.page.evaluate(() => Object.keys(window.go.main.App));
    const admit = methods.find((m) => /^Relay(Admit|Approve|Accept)/.test(m));
    if (admit) {
      const members = await waitFor("B visible chez A", async () =>
        (await ua.call("RelayMembers")).find((m) => m.label === "Agence B"));
      if (members.status !== "active") await ua.call(admit, members.kid);
    }
    await waitFor("B en ligne", async () => (await ub.call("RelayStatus")).state === "online", { timeout: 60000 });
    await waitFor("salariés de A reçus par B", async () => (await ub.call("ListEmployees", "", "", 1)).total === 30, { timeout: 90000, interval: 1000 });
    const members = await ua.call("RelayMembers");
    assert.ok(members.some((m) => m.label === "Agence B"), JSON.stringify(members));
  }));

  it("9c edits flow both ways: employees, settings, navette, period variables", withShots("sync-edits", async () => {
    const [first] = (await ua.call("ListEmployees", "", "", 1)).items;
    state.employeeId = first.id;
    const opts = { timeout: 60000, interval: 1000 };
    for (const [src, dst, tag] of [[ua, ub, "A→B"], [ub, ua, "B→A"]]) {
      const current = await employee(src, first.id);
      await src.call("SaveEmployee", { ...current, jobTitle: `Chef de projet (${tag})` });
      await waitFor(`fiche salarié ${tag}`, async () => (await employee(dst, first.id))?.jobTitle === `Chef de projet (${tag})`, opts);

      const settings = await src.call("GetCompanySettings");
      await src.call("SaveCompanySettings", { ...settings, city: `Fès (${tag})` });
      await waitFor(`paramètres société ${tag}`, async () => (await dst.call("GetCompanySettings")).city === `Fès (${tag})`, opts);

      const site = (await periodEmployee(src, first.id)).siteId;
      const day = tag === "A→B" ? 9 : 10;
      await src.call("SaveNavetteBulk", site, MONTH, [{ siteId: site, month: MONTH, employeeId: first.id, day, code: "MAL" }]);
      await waitFor(`navette ${tag}`, async () =>
        (await dst.call("ListNavette", site, MONTH)).find((r) => r.employeeId === first.id)?.days?.[day] === "MAL", opts);

      const hours = tag === "A→B" ? 2 : 3;
      const onSrc = await periodEmployee(src, first.id);
      await src.call("SavePeriodEmployee", MONTH, { ...onSrc, overtimeHours50: hours, advanceCentimes: hours * 10000 });
      await waitFor(`variables du mois ${tag}`, async () => {
        const onDst = await periodEmployee(dst, first.id);
        return onDst?.overtimeHours50 === hours && onDst?.advanceCentimes === hours * 10000;
      }, opts);
    }
  }));

  it("9d the sync settings tab lists the members", withShots("sync-ui", async () => {
    const { page } = ua;
    await ua.reload();
    await page.waitForSelector(".sidebar nav button");
    await ua.nav("Paramètres société");
    await page.getByRole("tab", { name: "Synchronisation" }).click();
    // A member row cell: site pickers also hold (hidden) « Agence B » options.
    await page.getByRole("cell", { name: /Agence B/ }).first().waitFor();
    assert.deepEqual(ua.errors(), []);
  }));

  it("9e B is revoked and stops receiving", withShots("sync-revoke", async () => {
    const member = (await ua.call("RelayMembers")).find((m) => m.label === "Agence B");
    await ua.call("RelayRevokeMember", member.kid);
    await waitFor("B révoqué", async () => (await ub.call("RelayStatus")).state === "revoked", { timeout: 60000, interval: 1000 });
    const first = await employee(ua, state.employeeId);
    await ua.call("SaveEmployee", { ...first, jobTitle: "Après révocation" });
    const marker = await ua.call("ListEmployees", "", "", 1);
    assert.ok(marker.total >= 30);
    await new Promise((r) => setTimeout(r, 8000));
    assert.equal((await employee(ub, state.employeeId)).jobTitle, "Chef de projet (B→A)");
    const all = await allPages(ub, "ListEmployees");
    assert.equal(all.length, 30);
  }));
});
