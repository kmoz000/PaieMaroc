// Sync matrix 3/3: outages and join flows. A (main, owner) and B (clone);
// then C (own data, « Migrer »), and a late joiner D. A poste switched off
// while others edit, the relay restarted in the middle of a stream, a poste
// killed (kill -9) while it receives, edits queued while sync is off on two
// postes, restore refused in a group, leave / restore / rejoin with
// « Repartir », and a late joiner receiving the full history with closed
// months. Every step ends with a full, stable comparison of the dumps.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { join } from "node:path";
import { closeBrowser, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";
import {
  adminOf, employeeById, joinDone, newEmployee, noisyPNG, online, poste, restartPoste, settle, sleep, slow,
} from "../lib/sync-matrix.mjs";

const MONTH = "2026-10";
const UA = adminOf("RA"), UB = adminOf("RB"), UC = adminOf("RC"), UD = adminOf("RD");
let relay, a, b, c, d, ua, ub, uc, ud;
const state = {};
const employeesOf = (dumped) => dumped.employees.map(([, l]) => JSON.parse(l));

describe("sync matrix: outages, restarts, join flows", () => {
  before(async () => {
    relay = await startRelay({ name: "mxr-relay" });
    [[a, ua], [b, ub]] = await Promise.all([poste("mxr-a", UA), poste("mxr-b", UB)]);
    await ua.call("LoadDemoData", 20);
    await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Matrice pannes", instanceLabel: "Siège A" });
    await online(ua, "A");
    state.token = (await ua.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 3, ttlHours: 2 })).token;
    await ub.call("RelayJoin", { token: state.token, instanceLabel: "Clone B" });
    await online(ub, "B");
  });
  after(async () => {
    for (const x of [a, b, c, d]) await x?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("r1 B is switched off with queued edits while A makes 150 edits; B comes back and both converge", withShots("mxr-off", async () => {
    await settle("départ", [ua, ub]);
    const list = await allPages(ub, "ListEmployees");
    await ub.call("RelaySetEnabled", false);
    for (const e of list.slice(0, 5)) await ub.call("SaveEmployee", { ...e, lastName: `Arret${e.id.replace(/\W/g, "")}` });
    [b, ub] = await restartPoste(b, UB, {
      during: async () => {
        const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
        await ua.page.evaluate(async ({ list, roster, month }) => {
          const app = window.go.main.App;
          for (let i = 0; i < 100; i++) {
            const e = list[i % list.length];
            const cur = (await app.ListEmployees("", e.id, 5)).items.find((x) => x.id === e.id);
            await app.SaveEmployee({ ...cur, jobTitle: `Pendant l'arrêt ${i}` });
          }
          for (let i = 0; i < 50; i++) {
            const r = roster[i % roster.length];
            await app.SaveNavetteEntry({ siteId: r.siteId, month, employeeId: r.id, day: 1 + (i % 28), code: "CGE" });
          }
        }, { list: list.map((e) => ({ id: e.id })), roster: roster.map((r) => ({ id: r.id, siteId: r.siteId })), month: MONTH });
        await ua.call("SaveLetterhead", { ...(await ua.call("GetLetterhead")), tagline: "Pendant l'arrêt", logoPng: await ua.call("NormalizeLetterheadImage", noisyPNG(400, 200, 71)) });
      },
    });
    assert.ok((await ub.call("RelayStatus")).pending >= 5, "modifications de B perdues au redémarrage");
    await ub.call("RelaySetEnabled", true);
    await online(ub, "B");
    const [dumped] = await settle("retour de B", [ua, ub]);
    for (const e of list.slice(0, 5)) {
      const got = employeesOf(dumped).find((x) => x.id === e.id);
      assert.equal(got.lastName, `Arret${e.id.replace(/\W/g, "")}`, "nom de B perdu");
      assert.match(got.jobTitle, /^Pendant l'arrêt \d+$/, "intitulé de A perdu");
    }
  }));

  it("r2 the relay restarts in the middle of a 300-edit stream", withShots("mxr-relay", async () => {
    const [model] = (await ua.call("ListEmployees", "", "", 1)).items;
    const stream = ua.page.evaluate(async (base) => {
      const app = window.go.main.App;
      for (let i = 0; i < 300; i++) {
        await app.SaveEmployee({ ...base, id: `FLUX-${String(i).padStart(3, "0")}`, firstName: "Flux", lastName: `Flux${i}`, cin: "", cnss: "", rib: "", personUid: "" });
      }
    }, model);
    await waitFor("flux commencé chez B", async () => (await ub.call("ListEmployees", "", "FLUX-", 1)).total > 0, slow);
    relay = await relay.restart({ downMs: 3000 });
    const onB = (await allPages(ub, "ListEmployees")).find((e) => !e.id.startsWith("FLUX-"));
    await ub.call("SaveEmployee", { ...onB, jobTitle: "Pendant le redémarrage du relais" });
    await stream;
    await Promise.all([online(ua, "A"), online(ub, "B")]);
    const [dumped] = await settle("après le redémarrage du relais", [ua, ub], { timeout: 420000 });
    assert.equal(employeesOf(dumped).filter((e) => e.id.startsWith("FLUX-")).length, 300);
    assert.equal(employeesOf(dumped).find((e) => e.id === onB.id).jobTitle, "Pendant le redémarrage du relais");
  }));

  it("r3 B is killed (kill -9) while it receives a stream, restarts and converges", withShots("mxr-kill", async () => {
    const list = (await allPages(ua, "ListEmployees")).filter((e) => e.id.startsWith("FLUX-"));
    const stream = ua.page.evaluate(async (items) => {
      const app = window.go.main.App;
      for (const [i, e] of items.entries()) {
        const cur = (await app.ListEmployees("", e.id, 1)).items.find((x) => x.id === e.id);
        await app.SaveEmployee({ ...cur, jobTitle: `Avant le crash ${i}` });
      }
    }, list.map((e) => ({ id: e.id })));
    await waitFor("B reçoit le flux", async () => (await employeeById(ub, list[5].id))?.jobTitle?.startsWith("Avant le crash"), slow);
    [b, ub] = await restartPoste(b, UB, { kill: true });
    await stream;
    await online(ub, "B");
    const [dumped] = await settle("après le crash de B", [ua, ub], { timeout: 420000 });
    assert.ok(employeesOf(dumped).filter((e) => e.id.startsWith("FLUX-")).every((e) => e.jobTitle.startsWith("Avant le crash")));
  }));

  it("r4 edits queued on two postes with sync off: fields merge, the newer same-field edit wins", withShots("mxr-queued", async () => {
    const ids = (await allPages(ua, "ListEmployees")).filter((e) => !e.id.startsWith("FLUX-")).slice(6, 11).map((e) => e.id);
    await ua.call("RelaySetEnabled", false);
    await ub.call("RelaySetEnabled", false);
    try {
      for (const id of ids) {
        const e = await employeeById(ua, id);
        await ua.call("SaveEmployeeEdit", e, { ...e, jobTitle: `File A ${id}`, phone: "0611111111" });
      }
      await sleep(1500);
      for (const id of ids) {
        const e = await employeeById(ub, id);
        await ub.call("SaveEmployeeEdit", e, { ...e, lastName: `FileB${id.replace(/\W/g, "")}`, phone: "0622222222" });
      }
      // Many saves of one record while off: one queued row (compaction), the last value.
      const e0 = await employeeById(ub, ids[0]);
      for (let i = 0; i < 50; i++) await ub.call("SaveEmployee", { ...e0, lastName: `FileB${ids[0].replace(/\W/g, "")}`, phone: "0622222222", jobTitle: i === 49 ? "File B dernier" : `File B ${i}` });
      const [sa, sb] = await Promise.all([ua.call("RelayStatus"), ub.call("RelayStatus")]);
      assert.ok(sa.pending >= ids.length && sb.pending >= ids.length, `en attente A=${sa.pending} B=${sb.pending}`);
      assert.ok(sb.pending <= ids.length + 2, `file de B non compactée : ${sb.pending}`);
    } finally {
      await ua.call("RelaySetEnabled", true);
      await ub.call("RelaySetEnabled", true);
    }
    await Promise.all([online(ua, "A"), online(ub, "B")]);
    const [dumped] = await settle("files envoyées", [ua, ub]);
    for (const id of ids) {
      const e = employeesOf(dumped).find((x) => x.id === id);
      assert.equal(e.lastName, `FileB${id.replace(/\W/g, "")}`, `${id} : nom de B perdu`);
      assert.equal(e.phone, "0622222222", `${id} : le téléphone plus ancien de A a gagné`);
      assert.equal(e.jobTitle, id === ids[0] ? "File B dernier" : `File A ${id}`, `${id} : intitulé`);
    }
  }));

  it("r5 restoring a backup or a snapshot is refused while in the group", withShots("mxr-restore", async () => {
    const path = join(b.dialogs, "groupe-b.paiebak");
    ub.instance.answerSave(path);
    assert.equal(await ub.call("BackupDatabase"), path);
    assert.match(await ub.callError("RestoreDatabase", path), /restauration refusée.*groupe/i);
    const snap = await ub.call("TakeSnapshotNow");
    assert.match(await ub.callError("RestoreSnapshot", snap.name), /restauration refusée.*groupe/i);
    await settle("rien n'a bougé", [ua, ub]);
  }));

  it("r6 C joins with its own data (« Migrer »): its records reach the group", withShots("mxr-migrate", async () => {
    [c, uc] = await poste("mxr-c", UC);
    await uc.call("LoadDemoData", 3);
    await uc.call("SaveEmployee", newEmployee("C-LOCAL-1", "SIEGE"));
    const preview = await uc.call("RelayJoinPreview", state.token);
    assert.equal(preview.needsChoice, true);
    await uc.call("RelayJoin", { token: state.token, instanceLabel: "Poste C", mode: "migrate", targetSiteId: "", targetSiteName: "Agence C" });
    const done = await joinDone(uc);
    assert.equal(done.mode, "migrate");
    await online(uc, "C");
    const [dumped] = await settle("A, B et C après la migration", [ua, ub, uc], { timeout: 420000 });
    assert.ok(employeesOf(dumped).some((e) => e.id === "C-LOCAL-1"), "salarié de C absent du groupe");
  }));

  it("r7 C leaves (edits stay local), restores its own backup outside the group, rejoins with « Repartir »", withShots("mxr-rejoin", async () => {
    const path = join(c.dialogs, "c-dans-le-groupe.paiebak");
    uc.instance.answerSave(path);
    await uc.call("BackupDatabase");
    const left = await uc.call("RelayReset");
    assert.equal(left.configured, false);
    const [e1, e2] = (await allPages(ua, "ListEmployees")).slice(0, 2);
    await ua.call("SaveEmployee", { ...(await employeeById(ua, e1.id)), jobTitle: "Après le départ de C" });
    await uc.call("SaveEmployee", { ...(await employeeById(uc, e2.id)), jobTitle: "C hors groupe" });
    await sleep(8000);
    assert.notEqual((await employeeById(uc, e1.id)).jobTitle, "Après le départ de C", "C reçoit encore");
    assert.notEqual((await employeeById(ua, e2.id)).jobTitle, "C hors groupe", "C publie encore");
    // Outside the group a restore is allowed (its sync position is dropped).
    await uc.call("RestoreDatabase", path);
    await uc.reload();
    await uc.loginApi(UC);
    const token = (await ua.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 1, ttlHours: 1 })).token;
    assert.equal((await uc.call("RelayJoinPreview", token)).needsChoice, true);
    await uc.call("RelayJoin", { token, instanceLabel: "Poste C bis", mode: "replace", targetSiteId: "", targetSiteName: "" });
    const done = await joinDone(uc);
    assert.equal(done.mode, "replace");
    await online(uc, "C");
    await uc.call("SaveEmployee", { ...(await employeeById(uc, e2.id)), jobTitle: "C de retour" });
    const [dumped] = await settle("C de retour dans le groupe", [ua, ub, uc], { timeout: 420000 });
    assert.equal(employeesOf(dumped).find((e) => e.id === e1.id).jobTitle, "Après le départ de C");
    assert.equal(employeesOf(dumped).find((e) => e.id === e2.id).jobTitle, "C de retour");
  }));

  it("r8 a late joiner receives the full history: closed, reopened and re-closed months with their pays", withShots("mxr-late", async () => {
    await c.stop(); // memory: at most three postes
    c = undefined;
    await ua.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    await ua.call("ClosePeriod", "2026-11");
    await settle("clôture reçue par B", [ua, ub], { keys: ["periods"] });
    await ub.call("ReopenPeriod", "2026-11");
    const [first] = await allPages(ub, "ListPeriodEmployees", "2026-11");
    await ub.call("SavePeriodEmployee", "2026-11", { ...first, overtimeHours50: 7 });
    await ub.call("ClosePeriod", "2026-11");
    await ua.call("CreatePeriod", { period: "2026-12", copyFrom: "2026-11" });
    await settle("mois avant l'arrivée de D", [ua, ub]);
    [d, ud] = await poste("mxr-d", UD);
    const token = (await ua.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 1, ttlHours: 1 })).token;
    await ud.call("RelayJoin", { token, instanceLabel: "Poste D" });
    await online(ud, "D");
    const [, , dd] = await settle("D a tout l'historique", [ua, ub, ud], { timeout: 420000 });
    const closed = dd.periods.map(([, l]) => l).filter((l) => l.includes("|closed|"));
    assert.ok(closed.some((l) => l.startsWith("2026-11|")) && closed.length >= 3, closed.join(" ; "));
    const pay = dd.periodEmployees.map(([, l]) => l).find((l) => l.startsWith("2026-11|") && l.includes(`"id":"${first.id}"`));
    assert.match(pay, /"overtimeHours50":7/);
    const [frozen] = await allPages(ud, "ListPeriodEmployees", "2026-11");
    assert.match(await ud.callError("SavePeriodEmployee", "2026-11", { ...frozen, daysWorked: 1 }), /clôtur/i);
  }));
});
