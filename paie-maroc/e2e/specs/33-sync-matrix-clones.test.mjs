// Sync matrix 1/3: clones. Three postes of the same site set (A: main site,
// group owner; B and C: clones, C's clock in Pacific/Kiritimati, UTC+14) through
// the local relay. Every synced entity kind is created, edited and deleted from
// every poste; same-field conflicts (last writer wins on the UTC origin time),
// different fields of one record (field-level merge), delete against edit, and
// a burst of 300+ edits. Each step ends with `settle`: every poste quiet, then
// identical full dumps that stay identical for several seconds.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { closeBrowser, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { startProxy } from "../lib/proxy.mjs";
import { allPages, reminderComparable } from "../lib/data.mjs";
import {
  adminOf, digest, employeeById, newEmployee, noisyPNG, online, poste, restartPoste, settle, sleep, slow,
} from "../lib/sync-matrix.mjs";

const MONTH = "2026-10";
const UA = adminOf("A"), UB = adminOf("B"), UC = adminOf("C");
let relay, proxy, a, b, c, d, ua, ub, uc, ud;
const state = {};
const all = () => [ua, ub, uc];

/** Turns sync off on a poste, runs body (edits queued), waits, then the caller turns it on. */
async function offline(view, body) {
  await view.call("RelaySetEnabled", false);
  try {
    await body();
  } catch (error) {
    await view.call("RelaySetEnabled", true);
    throw error;
  }
}
const backOn = async (view) => {
  await view.call("RelaySetEnabled", true);
  await online(view);
};

describe("sync matrix: three clones of one site", () => {
  before(async () => {
    relay = await startRelay({ name: "mx-relay" });
    // Pass-through proxy: m18 swallows one poste's verify.poste_hello signals.
    proxy = await startProxy(relay.url);
    [[a, ua], [b, ub], [c, uc]] = await Promise.all([
      poste("mx-a", UA), poste("mx-b", UB), poste("mx-c", UC, { env: { TZ: "Pacific/Kiritimati" } }),
    ]);
    await ua.call("LoadDemoData", 24);
  });
  after(async () => {
    await a?.stop();
    await b?.stop();
    await c?.stop();
    await d?.stop();
    await proxy?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("m1 A creates the group, two empty clones join and hold the full history", withShots("mx-join", async () => {
    await ua.call("RelayCreateGroup", { relayUrl: proxy.url, groupLabel: "Matrice clones", instanceLabel: "Siège A" });
    await online(ua, "A");
    const invite = await ua.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 3, ttlHours: 1 });
    await ub.call("RelayJoin", { token: invite.token, instanceLabel: "Clone B" });
    await uc.call("RelayJoin", { token: invite.token, instanceLabel: "Clone C" });
    state.token = invite.token; // one use left (m18)
    await Promise.all([online(ub, "B"), online(uc, "C")]);
    const [d] = await settle("historique de A chez B et C", all());
    assert.equal(d.employees.length, 24);
    assert.ok(d.periods.filter(([, l]) => l.includes("|closed|")).length >= 2, JSON.stringify(d.periods));
    assert.ok(d.periodEmployees.length >= 3 * 24, `bulletins : ${d.periodEmployees.length}`);
    assert.ok(d.payroll.every(([, l]) => !l.includes("brut=0|")), JSON.stringify(d.payroll.slice(0, 3)));
  }));

  it("m1b leaves existing before the group reach the clones that join (group seed)", withShots("mx-join-leaves", async () => {
    const [d] = await settle("congés d'avant le groupe", all(), { keys: ["leaves", "punches", "navette"] });
    assert.ok(d.leaves.length > 0, "aucun congé de démonstration reçu");
  }));

  it("m2 employees: create on each poste, edit each other's, delete", withShots("mx-employees", async () => {
    await Promise.all([
      ua.call("SaveEmployee", newEmployee("MX-A1", "SIEGE")),
      ub.call("SaveEmployee", newEmployee("MX-B1", "AGADIR")),
      uc.call("SaveEmployee", newEmployee("MX-C1", "MARRAKECH")),
      ub.call("SaveEmployee", newEmployee("MX-DEL", "SIEGE")),
    ]);
    await settle("créations", all(), { keys: ["employees"] });
    await Promise.all([
      (async () => ua.call("SaveEmployee", { ...(await employeeById(ua, "MX-B1")), jobTitle: "Édité par A" }))(),
      (async () => ub.call("SaveEmployee", { ...(await employeeById(ub, "MX-C1")), grossCentimes: 777700 }))(),
      (async () => uc.call("SaveEmployee", { ...(await employeeById(uc, "MX-A1")), lastName: "ParC" }))(),
      uc.call("DeleteEmployee", "MX-DEL"),
    ]);
    const [d] = await settle("modifications croisées et suppression", all());
    const ids = d.employees.map(([, l]) => JSON.parse(l).id);
    assert.ok(!ids.includes("MX-DEL"));
    const byId = Object.fromEntries(d.employees.map(([, l]) => JSON.parse(l)).map((e) => [e.id, e]));
    assert.equal(byId["MX-B1"].jobTitle, "Édité par A");
    assert.equal(byId["MX-C1"].grossCentimes, 777700);
    assert.equal(byId["MX-A1"].lastName, "ParC");
  }));

  it("m3 employee photos: set, replaced on another poste, removed", withShots("mx-photos", async () => {
    await ua.call("SetEmployeePhoto", "MX-A1", noisyPNG(240, 240, 5));
    await ub.call("SetEmployeePhoto", "MX-C1", noisyPNG(200, 260, 6));
    await settle("photos posées", all(), { keys: ["photos", "employees"] });
    await uc.call("SetEmployeePhoto", "MX-A1", noisyPNG(260, 200, 9));
    await ua.call("SetEmployeePhoto", "MX-C1", "");
    const [d] = await settle("photo remplacée et photo retirée", all(), { keys: ["photos", "employees"] });
    assert.ok(d.photos.some(([, l]) => l.startsWith("MX-A1|")), "photo de MX-A1 absente");
    assert.ok(!d.photos.some(([, l]) => l.startsWith("MX-C1|")), "photo de MX-C1 non retirée");
    const full = await Promise.all(all().map((v) => v.call("GetEmployeePhoto", "MX-A1")));
    assert.ok(full.every((p) => digest(p) === digest(full[0]) && p), "photo pleine taille différente");
  }));

  it("m4 navette cells and bulk rows from every poste", withShots("mx-navette", async () => {
    const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
    const [e1, e2, e3] = [roster[0], roster[1], roster[2]];
    const row = (e, code) => Array.from({ length: 31 }, (_, d) => ({ siteId: e.siteId, month: MONTH, employeeId: e.id, day: d + 1, code: d % 5 === 0 ? code : "P" }));
    await Promise.all([
      ua.call("SaveNavetteBulk", e1.siteId, MONTH, row(e1, "CGE")),
      ub.call("SaveNavetteBulk", e2.siteId, MONTH, row(e2, "MAL")),
      uc.call("SaveNavetteEntry", { siteId: e3.siteId, month: MONTH, employeeId: e3.id, day: 7, code: "ABS" }),
    ]);
    await settle("navette", all(), { keys: ["navette"] });
    await ub.call("SaveNavetteEntry", { siteId: e1.siteId, month: MONTH, employeeId: e1.id, day: 2, code: "" });
    const [d] = await settle("cellule vidée", all(), { keys: ["navette"] });
    const r1 = d.navette.map(([, l]) => l).find((l) => l.includes(`|${e1.id}|`));
    assert.ok(r1 && !r1.includes('["2",'), `cellule 2 non vidée : ${r1}`);
  }));

  it("m5 months: create, pay variables, close, read-only everywhere, reopen, close again, delete", withShots("mx-periods", async () => {
    await ub.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    await settle("mois créé par B", all(), { keys: ["periods", "periodEmployees"] });
    const [first, second] = await allPages(uc, "ListPeriodEmployees", "2026-11");
    await uc.call("SavePeriodEmployee", "2026-11", { ...first, overtimeHours50: 4 });
    await ua.call("SavePeriodEmployee", "2026-11", { ...second, advanceCentimes: 50000 });
    await settle("variables du mois", all(), { keys: ["periodEmployees", "payroll"] });
    await ua.call("ClosePeriod", "2026-11");
    await settle("mois clôturé par A", all(), { keys: ["periods", "periodEmployees", "payroll"] });
    const [frozen] = await allPages(ub, "ListPeriodEmployees", "2026-11");
    assert.match(await ub.callError("SavePeriodEmployee", "2026-11", { ...frozen, daysWorked: 1 }), /clôtur/i);
    await uc.call("ReopenPeriod", "2026-11");
    await settle("mois rouvert par C", all(), { keys: ["periods"] });
    const [again] = await allPages(ub, "ListPeriodEmployees", "2026-11");
    await ub.call("SavePeriodEmployee", "2026-11", { ...again, overtimeHours50: 6 });
    await ub.call("ClosePeriod", "2026-11");
    await uc.call("CreatePeriod", { period: "2026-12", copyFrom: "2026-11" });
    await settle("re-clôture et mois suivant", all(), { keys: ["periods"] });
    await ua.call("DeletePeriod", "2026-12");
    const [d] = await settle("mois supprimé", all());
    assert.ok(d.periods.some(([, l]) => l.startsWith("2026-11|closed|")), JSON.stringify(d.periods));
    assert.ok(!d.periods.some(([, l]) => l.startsWith("2026-12|")));
    const pay = d.periodEmployees.map(([, l]) => l).find((l) => l.startsWith("2026-11|") && l.includes(`"id":"${again.id}"`));
    assert.match(pay, /"overtimeHours50":6/);
  }));

  it("m6 sites, site logo and site identity", withShots("mx-sites", async () => {
    const [model] = await uc.call("ListSites");
    const base = { ...model, isLocal: false, color: "", logo: "", syncToken: "", hasSyncToken: false };
    await uc.call("SaveSite", { ...base, id: "SITE-MX", name: "Annexe matrice", address: "Rue du test", enabled: true });
    await settle("site créé par C", all(), { keys: ["sites"] });
    const onA = (await ua.call("ListSites")).find((s) => s.id === "SITE-MX");
    await ua.call("SaveSite", { ...onA, name: "Annexe renommée" });
    await ub.call("SetSiteLogo", "SITE-MX", noisyPNG(128, 128, 21));
    const letterhead = await ua.call("GetLetterhead");
    const logo = await ua.call("NormalizeLetterheadImage", noisyPNG(400, 200, 22));
    await ua.call("SaveSiteIdentity", "SITE-MX", { legalName: "Annexe SARL", city: "Tétouan", letterhead: { ...letterhead, logoPng: logo, tagline: "Annexe" } });
    const [d] = await settle("site renommé, logo, identité", all(), { keys: ["sites", "identities"] });
    const site = JSON.parse(d.sites.find(([id]) => id === "SITE-MX")[1]);
    assert.equal(site.name, "Annexe renommée");
    assert.ok(site.logo, "logo du site absent");
    assert.ok(d.identities.some(([, l]) => l.startsWith("SITE-MX|") && l.includes("Annexe SARL") && l.includes(digest(logo))), "identité du site");
    await ub.call("DeleteSite", "SITE-MX");
    const [after] = await settle("site supprimé par B", all(), { keys: ["sites"] });
    assert.ok(!after.sites.some(([id]) => id === "SITE-MX"));
  }));

  it("m7 letterhead with logo, stamp and signatures; templates created, edited, deleted", withShots("mx-letterhead", async () => {
    const [logo, stamp, sig1, sig2] = await Promise.all([
      ua.call("NormalizeLetterheadImage", noisyPNG(560, 280, 31)),
      ua.call("NormalizeLetterheadImage", noisyPNG(300, 300, 32)),
      ua.call("NormalizeLetterheadImage", noisyPNG(320, 120, 33)),
      ua.call("NormalizeLetterheadImage", noisyPNG(320, 120, 34)),
    ]);
    const letterhead = await ua.call("GetLetterhead");
    await ua.call("SaveLetterhead", {
      ...letterhead, tagline: "Matrice", logoPng: logo, stampPng: stamp,
      signatories: [{ id: "sig-dg", name: "Directeur", title: "DG", imagePng: sig1 }, { id: "sig-rh", name: "RH", title: "DRH", imagePng: sig2 }],
    });
    const [d1] = await settle("en-tête, cachet, signatures", all(), { keys: ["letterhead"] });
    const lh = JSON.parse(d1.letterhead[0][1]);
    assert.equal(lh.logoPng, digest(logo));
    assert.equal(lh.stampPng, digest(stamp));
    assert.deepEqual(lh.signatories.map((s) => s.imagePng), [digest(sig1), digest(sig2)]);
    // Different fields of the letterhead from two postes at once: both kept.
    const [lb, lc] = await Promise.all([ub.call("GetLetterhead"), uc.call("GetLetterhead")]);
    const stamp2 = await ub.call("NormalizeLetterheadImage", noisyPNG(280, 280, 35));
    await Promise.all([
      ub.call("SaveLetterheadEdit", lb, { ...lb, stampPng: stamp2 }),
      uc.call("SaveLetterheadEdit", lc, { ...lc, phone: "0522000000" }),
    ]);
    const [d2] = await settle("en-tête : deux champs de deux postes", all(), { keys: ["letterhead"] });
    const merged = JSON.parse(d2.letterhead[0][1]);
    assert.equal(merged.stampPng, digest(stamp2), "cachet de B perdu");
    assert.equal(merged.phone, "0522000000", "téléphone de C perdu");
    assert.equal(merged.logoPng, digest(logo));
    // Templates.
    const [model] = (await ub.call("ListDocumentTemplates")).templates;
    await ub.call("SaveDocumentTemplate", { ...model, id: "perso_mx1", title: "Matrice 1", body: model.body + "<p>B</p>".repeat(300), builtin: false, modified: false });
    await ub.call("SaveDocumentTemplate", { ...model, id: "perso_mx2", title: "Matrice 2", builtin: false, modified: false });
    await settle("modèles de B", all(), { keys: ["templates"] });
    const t1 = (await uc.call("ListDocumentTemplates")).templates.find((t) => t.id === "perso_mx1");
    await uc.call("SaveDocumentTemplate", { ...t1, title: "Matrice 1 par C" });
    await settle("modèle modifié par C", all(), { keys: ["templates"] });
    await ua.call("DeleteDocumentTemplate", "perso_mx2");
    const [d3] = await settle("modèle supprimé par A", all(), { keys: ["templates"] });
    const titles = d3.templates.map(([, l]) => JSON.parse(l).title);
    assert.ok(titles.includes("Matrice 1 par C"), titles.join(","));
    assert.ok(!titles.includes("Matrice 2"), titles.join(","));
  }));

  it("m8 company settings (three fields from three postes at once) and the matricule scheme", withShots("mx-settings", async () => {
    const loaded = await Promise.all(all().map((v) => v.call("GetCompanySettings")));
    await Promise.all([
      ua.call("SaveCompanySettingsEdit", loaded[0], { ...loaded[0], bankName: "Banque A" }),
      ub.call("SaveCompanySettingsEdit", loaded[1], { ...loaded[1], city: "Ville B" }),
      uc.call("SaveCompanySettingsEdit", loaded[2], { ...loaded[2], address: "Adresse C" }),
    ]);
    const [d] = await settle("paramètres société", all(), { keys: ["settings"] });
    const s = JSON.parse(d.settings[0][1]);
    assert.deepEqual([s.bankName, s.city, s.address], ["Banque A", "Ville B", "Adresse C"]);
    const scheme = await ua.call("GetMatriculeScheme");
    await ua.call("SaveMatriculeScheme", { ...scheme, prefix: "MX", installationCode: scheme.installationCode || "A" });
    const [d2] = await settle("numérotation", all(), { keys: ["matriculeScheme"] });
    assert.match(d2.matriculeScheme[0][1], /"prefix":"MX"/);
    // A clone cannot change the shared scheme.
    const onB = await ub.call("GetMatriculeScheme");
    assert.match(await ub.callError("SaveMatriculeScheme", { ...onB, prefix: "ZZ", installationCode: onB.installationCode || "B" }), /site principal/);
  }));

  it("m9 leaves, talents and onboarding, annual reminders, punches", withShots("mx-misc", async () => {
    const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
    const [x, y] = [roster[3].id, roster[4].id];
    const leave = await ub.call("SaveEmployeeLeave", { employeeId: x, leaveType: "conge_paye", startDate: "2026-10-12", endDate: "2026-10-14", days: 3, status: "approved", note: "mx-b" });
    const gone = await uc.call("SaveEmployeeLeave", { employeeId: y, leaveType: "conge_paye", startDate: "2026-10-20", endDate: "2026-10-20", days: 1, status: "approved", note: "mx-gone" });
    await settle("congés", all(), { keys: ["leaves"] });
    const onC = (await uc.call("ListEmployeeLeaves", x)).find((l) => l.note === "mx-b");
    await uc.call("SaveEmployeeLeave", { ...onC, note: "mx-b par C" });
    const onA = (await ua.call("ListEmployeeLeaves", y)).find((l) => l.note === "mx-gone");
    await ua.call("DeleteEmployeeLeave", onA.id);
    assert.ok(leave.id && gone.id);
    const [dl] = await settle("congé modifié et supprimé", all(), { keys: ["leaves"] });
    assert.ok(dl.leaves.some(([, l]) => l.includes("mx-b par C")));
    assert.ok(!dl.leaves.some(([, l]) => l.includes("mx-gone")));

    const { talent: t1 } = await ua.call("SaveTalent", { kind: "talent", status: "active", firstName: "Nadia", lastName: "Matrice", siteId: "SIEGE" });
    const { talent: t2 } = await ub.call("SaveTalent", { kind: "stagiaire", status: "active", firstName: "Omar", lastName: "Supprime", siteId: "AGADIR" });
    await settle("talents", all(), { keys: ["talents"] });
    await waitFor("talent de A présent sur C", async () => Boolean(await uc.call("GetTalent", t1.id).catch(() => null)), slow);
    const onboarding = await uc.call("GetTalentOnboarding", t1.id);
    const steps = (onboarding.steps?.length ? onboarding.steps : [{ key: "contrat", label: "Contrat", done: false }]).map((s, i) => (i === 0 ? { ...s, done: true, notes: "par C" } : s));
    await uc.call("SaveTalentOnboarding", { ...onboarding, talentId: t1.id, steps });
    await ua.call("DeleteTalent", t2.id);
    await ub.call("SaveTalent", { ...(await ub.call("GetTalent", t1.id)), jobTitle: "Analyste" });
    const [dt] = await settle("talents modifiés, intégration, suppression", all(), { keys: ["talents"] });
    assert.ok(dt.talents.some(([, l]) => l.includes("Analyste")));
    assert.ok(dt.talents.some(([, l]) => l.startsWith(`onboarding|${t1.id}|`) && l.includes("par C")), "intégration de C absente");
    assert.ok(!dt.talents.some(([, l]) => l.includes("Supprime")));

    // Away from the window edges, so every poste lists them (reminderComparable).
    const reminders = ((await ua.call("ListAnnualReminders", "ALL")).items || []).filter((r) => reminderComparable(r.dueDate));
    if (reminders.length >= 2) {
      const [r1, r2] = reminders;
      await ub.call("MarkAnnualReminderDone", r1.employeeId, r1.kind, r1.year, r1.dueDate);
      await uc.call("SnoozeAnnualReminder", r2.employeeId, r2.kind, r2.year, r2.dueDate);
      await settle("rappels annuels", all(), { keys: ["reminders"] });
    } else {
      console.log(`  m9: ${reminders.length} rappel(s) annuel(s) dans les données de démo, marques non testées`);
    }

    await ua.call("SaveAttendancePunch", { id: 0, employeeId: x, deviceId: 0, occurredAt: "2026-10-05T08:01:00Z", direction: "entry", verification: "manual", note: "mx", reason: "Oubli de pointage" });
    await ub.call("SaveAttendancePunch", { id: 0, employeeId: y, deviceId: 0, occurredAt: "2026-10-05T17:02:00Z", direction: "exit", verification: "manual", note: "mx", reason: "Oubli de pointage" });
    const [dp] = await settle("pointages", all(), { keys: ["punches"] });
    assert.ok(dp.punches.length >= 2, JSON.stringify(dp.punches));
  }));

  it("m10 accounts: a clone's users in the owner's directory; an owner's order creates an account on a clone", withShots("mx-users", async () => {
    await ub.call("CreateUser", { username: "mx.b.compta", displayName: "Compta B", password: "Mx-Compta!2026-ok", role: "manager", allowedModules: ["employees"], siteIds: [] });
    const kidB = (await ub.call("RelayStatus")).kid;
    const kidC = (await uc.call("RelayStatus")).kid;
    const created = await waitFor("ordre de création accepté", async () => {
      try {
        return await ua.call("RelayUserCommand", { targetKid: kidC, op: "create", username: "mx.groupe", displayName: "Groupe MX",
          role: "manager", enabled: true, paused: false, allowedModules: ["employees"], siteIds: [] });
      } catch (error) {
        if (/pas encore publié/.test(String(error?.message || error))) return null;
        throw error;
      }
    }, slow);
    await waitFor("compte créé sur C", async () => (await uc.call("ListUsers")).some((u) => u.username === "mx.groupe"), slow);
    await waitFor("accusé de C", async () => (await ua.call("RelayUserDirectory")).audit.some((e) => e.commandId === created.commandId && e.status === "applied"), slow);
    await ua.call("RelayUserCommand", { targetKid: kidC, op: "update", username: "mx.groupe", displayName: "Groupe MX", role: "manager", enabled: false, paused: false, allowedModules: ["employees"], siteIds: [] });
    await waitFor("compte désactivé sur C", async () => (await uc.call("ListUsers")).find((u) => u.username === "mx.groupe")?.enabled === false, slow);
    // B's own account is in its published directory: the owner can disable it there.
    // (An all-sites clone is not listed in RelayUserDirectory().sites, see spec 32 c13.)
    await waitFor("compte local de B désactivé par l'ordre de A", async () => {
      try {
        await ua.call("RelayUserCommand", { targetKid: kidB, op: "update", username: "mx.b.compta", displayName: "Compta B", role: "manager", enabled: false, paused: false, allowedModules: ["employees"], siteIds: [] });
      } catch (error) {
        if (/pas encore publié|inconnu|introuvable/i.test(String(error?.message || error))) return null;
        throw error;
      }
      return waitFor("B applique", async () => (await ub.call("ListUsers")).find((u) => u.username === "mx.b.compta")?.enabled === false, { timeout: 60000, interval: 1000 });
    }, slow);
  }));

  it("m11 same field, one edit older: the newer UTC edit wins whichever poste and time zone", withShots("mx-lww", async () => {
    const [p, q, r] = (await allPages(ua, "ListEmployees")).filter((e) => !e.id.startsWith("MX-")).slice(5, 8);
    const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
    const cell = roster[6];
    // (1) B older (offline), A newer.
    await offline(ub, async () => {
      await ub.call("SaveEmployee", { ...(await employeeById(ub, p.id)), jobTitle: "LWW B ancien" });
      await ub.call("SaveNavetteEntry", { siteId: cell.siteId, month: MONTH, employeeId: cell.id, day: 9, code: "MAL" });
    });
    await sleep(1500);
    await ua.call("SaveEmployee", { ...(await employeeById(ua, p.id)), jobTitle: "LWW A récent" });
    await ua.call("SaveNavetteEntry", { siteId: cell.siteId, month: MONTH, employeeId: cell.id, day: 9, code: "CGE" });
    // (2) C (UTC+14) older: a local-time stamp would make it win by 14 hours.
    await offline(uc, async () => {
      await uc.call("SaveEmployee", { ...(await employeeById(uc, q.id)), jobTitle: "LWW C ancien (UTC+14)" });
      const s = await uc.call("GetCompanySettings");
      await uc.call("SaveCompanySettings", { ...s, city: "LWW C ancien" });
    });
    await sleep(1500);
    await ub.call("SaveEmployee", { ...(await employeeById(ub, q.id)), jobTitle: "LWW B récent" });
    const s = await ua.call("GetCompanySettings");
    await ua.call("SaveCompanySettings", { ...s, city: "LWW A récent" });
    // (3) A older, C (UTC+14) newer.
    await offline(ua, async () => {
      await ua.call("SaveEmployee", { ...(await employeeById(ua, r.id)), jobTitle: "LWW A ancien" });
    });
    await sleep(1500);
    await uc.call("SaveEmployee", { ...(await employeeById(uc, r.id)), jobTitle: "LWW C récent (UTC+14)" });
    await sleep(1500);
    await backOn(uc);
    await backOn(ub);
    await backOn(ua);
    const [d] = await settle("dernière écriture UTC", all());
    const titleOf = (id) => d.employees.map(([, l]) => JSON.parse(l)).find((e) => e.id === id).jobTitle;
    assert.equal(titleOf(p.id), "LWW A récent", "B (plus ancien) a gagné");
    assert.equal(titleOf(q.id), "LWW B récent", "C (UTC+14, plus ancien) a gagné : horodatage local ?");
    assert.equal(titleOf(r.id), "LWW C récent (UTC+14)", "C (plus récent) a perdu");
    assert.equal(JSON.parse(d.settings[0][1]).city, "LWW A récent");
    const navRow = d.navette.map(([, l]) => l).find((l) => l.includes(`|${cell.id}|`));
    assert.ok(navRow.includes('["9","CGE"]'), `cellule : ${navRow}`);
  }));

  it("m12 the same fields edited on three postes at once, five rounds, converge on a last-round value", withShots("mx-same", async () => {
    const ids = (await allPages(ua, "ListEmployees")).filter((e) => !e.id.startsWith("MX-")).slice(10, 14).map((e) => e.id);
    const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
    const cell = roster[8];
    for (let round = 0; round < 5; round++) {
      await Promise.all(all().flatMap((view, side) => [
        ...ids.map(async (id) => view.call("SaveEmployee", { ...(await employeeById(view, id)), jobTitle: `Tour ${round}-${"ABC"[side]}` })),
        (async () => view.call("SaveCompanySettings", { ...(await view.call("GetCompanySettings")), city: `Ville ${round}-${"ABC"[side]}` }))(),
        view.call("SaveNavetteEntry", { siteId: cell.siteId, month: MONTH, employeeId: cell.id, day: 4, code: ["CGE", "MAL", "ABS"][(side + round) % 3] }),
      ]));
    }
    const [d] = await settle("modifications simultanées", all());
    for (const id of ids) assert.match(d.employees.map(([, l]) => JSON.parse(l)).find((e) => e.id === id).jobTitle, /^Tour 4-[ABC]$/);
    assert.match(JSON.parse(d.settings[0][1]).city, /^Ville 4-[ABC]$/);
  }));

  it("m13 different fields of one record from three postes at once are all kept", withShots("mx-merge", async () => {
    const id = (await allPages(ua, "ListEmployees")).filter((e) => !e.id.startsWith("MX-"))[15].id;
    const loaded = await Promise.all(all().map((v) => employeeById(v, id)));
    await Promise.all([
      ua.call("SaveEmployeeEdit", loaded[0], { ...loaded[0], jobTitle: "Fusion A" }),
      ub.call("SaveEmployeeEdit", loaded[1], { ...loaded[1], lastName: "FusionB" }),
      uc.call("SaveEmployeeEdit", loaded[2], { ...loaded[2], phone: "0661000000" }),
    ]);
    // Month pay of one employee: two variables from two postes.
    const pe = (await allPages(ua, "ListPeriodEmployees", MONTH))[16];
    const [pa, pb] = await Promise.all([ua, ub].map(async (v) => (await allPages(v, "ListPeriodEmployees", MONTH)).find((e) => e.id === pe.id)));
    await Promise.all([
      ua.call("SavePeriodEmployee", MONTH, { ...pa, overtimeHours50: 3 }),
      ub.call("SavePeriodEmployee", MONTH, { ...pb, advanceCentimes: 30000 }),
    ]);
    // A site identity: two fields.
    const [ia, ib] = await Promise.all([ua, ub].map(async (v) => ((await v.call("GetSiteIdentities")) || {}).AGADIR || {}));
    await Promise.all([
      ua.call("SaveSiteIdentityEdit", "AGADIR", ia, { ...ia, legalName: "Atlas Fusion SARL" }),
      ub.call("SaveSiteIdentityEdit", "AGADIR", ib, { ...ib, city: "Agadir Fusion" }),
    ]);
    // A leave: note on C, end date on A.
    const x = (await allPages(ua, "ListPeriodEmployees", MONTH))[17].id;
    await ua.call("SaveEmployeeLeave", { employeeId: x, leaveType: "conge_paye", startDate: "2026-10-05", endDate: "2026-10-06", days: 2, status: "approved", note: "fusion" });
    await settle("congé à fusionner", all(), { keys: ["leaves"] });
    const [la, lc] = await Promise.all([ua, uc].map(async (v) => (await v.call("ListEmployeeLeaves", x)).find((l) => l.note === "fusion")));
    await Promise.all([
      ua.call("SaveEmployeeLeave", { ...la, endDate: "2026-10-07", days: 3 }),
      uc.call("SaveEmployeeLeave", { ...lc, note: "fusion C" }),
    ]);
    const [d] = await settle("fusion par champ", all());
    const e = d.employees.map(([, l]) => JSON.parse(l)).find((r) => r.id === id);
    assert.deepEqual([e.jobTitle, e.lastName, e.phone], ["Fusion A", "FusionB", "0661000000"]);
    const pay = JSON.parse(d.periodEmployees.map(([, l]) => l).find((l) => l.startsWith(`${MONTH}|`) && l.includes(`"id":"${pe.id}"`)).slice(MONTH.length + 1));
    assert.deepEqual([pay.overtimeHours50, pay.advanceCentimes], [3, 30000]);
    const ident = d.identities.map(([, l]) => l).find((l) => l.startsWith("AGADIR|"));
    assert.ok(ident.includes("Atlas Fusion SARL") && ident.includes("Agadir Fusion"), ident);
    const lv = d.leaves.map(([, l]) => JSON.parse(l)).find((l) => l.employeeId === x && /^fusion/.test(l.note));
    assert.deepEqual([lv.endDate, lv.note], ["2026-10-07", "fusion C"]);
  }));

  it("m14 delete against edit: newer delete wins, newer edit brings the record back, a race converges", withShots("mx-delete", async () => {
    for (const id of ["MX-R1", "MX-R2", "MX-R3"]) await ua.call("SaveEmployee", newEmployee(id, "SIEGE"));
    await ua.call("SaveEmployeeLeave", { employeeId: "MX-R1", leaveType: "conge_paye", startDate: "2026-10-26", endDate: "2026-10-26", days: 1, status: "approved", note: "r1" });
    await settle("salariés à supprimer", all(), { keys: ["employees", "leaves"] });
    // (1) B edits offline (older), A deletes later (newer): stays deleted.
    await offline(ub, async () => {
      await ub.call("SaveEmployee", { ...(await employeeById(ub, "MX-R1")), jobTitle: "Édité avant suppression" });
      const lv = (await ub.call("ListEmployeeLeaves", "MX-R1")).find((l) => l.note === "r1");
      await ub.call("SaveEmployeeLeave", { ...lv, note: "r1 édité avant suppression" });
    });
    await sleep(1500);
    const lvA = (await ua.call("ListEmployeeLeaves", "MX-R1")).find((l) => l.note === "r1");
    await ua.call("DeleteEmployeeLeave", lvA.id);
    await ua.call("DeleteEmployee", "MX-R1");
    // (2) A deletes offline (older), C edits later (newer): the record comes back.
    await offline(ua, async () => {
      await ua.call("DeleteEmployee", "MX-R2");
    });
    await sleep(1500);
    await uc.call("SaveEmployee", { ...(await employeeById(uc, "MX-R2")), jobTitle: "Édité après suppression" });
    await sleep(1000);
    await backOn(ub);
    await backOn(ua);
    // (3) A race.
    const r3 = await employeeById(uc, "MX-R3");
    await Promise.all([ub.call("DeleteEmployee", "MX-R3"), uc.call("SaveEmployee", { ...r3, jobTitle: "Course" })]);
    const [d] = await settle("suppressions contre modifications", all());
    const ids = d.employees.map(([, l]) => JSON.parse(l));
    assert.ok(!ids.some((e) => e.id === "MX-R1"), "une modification plus ancienne a ressuscité MX-R1");
    assert.ok(!d.leaves.some(([, l]) => l.includes("r1 édité")), "une modification plus ancienne a ressuscité le congé");
    assert.equal(ids.find((e) => e.id === "MX-R2")?.jobTitle, "Édité après suppression", "la modification plus récente n'a pas ramené MX-R2");
  }));

  it("m15 a burst of 330 edits from the three postes at once converges", withShots("mx-burst", async () => {
    const shared = (await allPages(ua, "ListEmployees")).filter((e) => !e.id.startsWith("MX-")).slice(0, 10);
    const roster = await allPages(ua, "ListPeriodEmployees", MONTH);
    await Promise.all(all().map((view, side) => view.page.evaluate(async ({ side, shared, roster, month }) => {
      const app = window.go.main.App;
      const tag = "ABC"[side];
      for (let i = 0; i < 100; i++) {
        const e = shared[i % shared.length];
        if (i % 3 === 0) {
          await app.SaveEmployee({ ...e, id: `BURST-${tag}-${String(i).padStart(3, "0")}`, lastName: `Rafale${tag}${i}`, cin: "", cnss: "", rib: "", personUid: "" });
        } else if (i % 3 === 1) {
          const list = await app.ListEmployees("", e.id, 1);
          await app.SaveEmployee({ ...list.items.find((x) => x.id === e.id), jobTitle: `Rafale ${tag} ${i}` });
        } else {
          const r = roster[(i + side * 7) % roster.length];
          await app.SaveNavetteEntry({ siteId: r.siteId, month, employeeId: r.id, day: 1 + (i % 28), code: ["P", "CGE", "MAL"][side] });
        }
      }
      for (let i = 0; i < 10; i++) {
        const r = roster[i];
        await app.SaveNavetteEntry({ siteId: r.siteId, month, employeeId: r.id, day: 30, code: tag === "A" ? "CGE" : "P" });
      }
    }, { side, shared, roster: roster.map((r) => ({ id: r.id, siteId: r.siteId })), month: MONTH })));
    const [d] = await settle("rafale", all(), { timeout: 420000, stableMs: 10000 });
    const ids = d.employees.map(([, l]) => JSON.parse(l).id);
    assert.equal(ids.filter((id) => id.startsWith("BURST-")).length, 3 * 34);
  }));

  it("m16 navette half-day codes from every poste: same counts and same prorated pay everywhere", withShots("mx-halfday", async () => {
    const roster = (await allPages(ua, "ListPeriodEmployees", MONTH)).slice(18, 21);
    const [e1, e2, e3] = roster;
    await Promise.all([
      ua.call("SaveNavetteEntry", { siteId: e1.siteId, month: MONTH, employeeId: e1.id, day: 6, code: "P/ABS" }),
      ub.call("SaveNavetteBulk", e2.siteId, MONTH, [6, 7].map((day) => ({ siteId: e2.siteId, month: MONTH, employeeId: e2.id, day, code: "P/CGE" }))),
      uc.call("SaveNavetteBulk", e3.siteId, MONTH, [
        { siteId: e3.siteId, month: MONTH, employeeId: e3.id, day: 6, code: "P/MAL" },
        { siteId: e3.siteId, month: MONTH, employeeId: e3.id, day: 7, code: "P/CGS" },
      ]),
    ]);
    await settle("demi-journées", all(), { keys: ["navette"] });
    for (const site of [...new Set(roster.map((e) => e.siteId))]) await ub.call("ApplyNavetteToPeriod", site, MONTH);
    const [d] = await settle("demi-journées appliquées à la paie", all(), { keys: ["navette", "periodEmployees", "payroll"] });
    const row = (id) => d.navette.map(([, l]) => l).find((l) => l.includes(`|${id}|`)) || "";
    assert.match(row(e1.id), /\["6","P\/ABS"\]/, row(e1.id));
    assert.match(row(e2.id), /\["7","P\/CGE"\]/, row(e2.id));
    assert.match(row(e3.id), /\["6","P\/MAL"\],\["7","P\/CGS"\]/, row(e3.id));
    // The same count and the same pay line on every poste.
    const lineOf = async (v) => (await v.call("CalculatePeriod", MONTH, e1.siteId)).lines.find((l) => l.employeeId === e1.id);
    const lines = await Promise.all(all().map(lineOf));
    assert.ok(lines.every((l) => l && l.daysWorked === lines[0].daysWorked && l.gross === lines[0].gross && l.netPay === lines[0].netPay), JSON.stringify(lines.map((l) => [l?.daysWorked, l?.gross])));
    const halfBefore = await Promise.all(all().map(async (v) => (await allPages(v, "ListPeriodEmployees", MONTH)).find((e) => e.id === e1.id)?.halfDay || false));
    // The same cell as a full absence (ABS): no half day any more, everywhere.
    await uc.call("SaveNavetteEntry", { siteId: e1.siteId, month: MONTH, employeeId: e1.id, day: 6, code: "ABS" });
    await settle("absence entière", all(), { keys: ["navette"] });
    await ub.call("ApplyNavetteToPeriod", e1.siteId, MONTH);
    await settle("absence entière appliquée", all(), { keys: ["navette", "periodEmployees", "payroll"] });
    const full = await Promise.all(all().map(lineOf));
    assert.ok(full.every((l) => l.daysWorked === full[0].daysWorked && l.gross === full[0].gross), JSON.stringify(full.map((l) => [l.daysWorked, l.gross])));
    // Whole days stay in daysWorked; the half day is the month row's halfDay flag
    // (store.ApplyNavetteToPeriod), so P/ABS and ABS differ by that flag only.
    assert.equal(lines[0].daysWorked, full[0].daysWorked, `P/ABS ${lines[0].daysWorked} j, ABS ${full[0].daysWorked} j`);
    assert.ok(halfBefore.every((h) => h === true), `demi-journée P/ABS non marquée : ${JSON.stringify(halfBefore)}`);
    const halfAfter = await Promise.all(all().map(async (v) => (await allPages(v, "ListPeriodEmployees", MONTH)).find((e) => e.id === e1.id)?.halfDay || false));
    assert.ok(halfAfter.every((h) => h === false), `demi-journée restée après ABS : ${JSON.stringify(halfAfter)}`);
    assert.ok(lines[0].gross >= full[0].gross, `paie : P/ABS ${lines[0].gross} < ABS ${full[0].gross}`);
  }));

  it("m17 every poste said hello: hourly pay is allowed, and an hourly employee's gross is equal everywhere", withShots("mx-hourly", async () => {
    for (const view of all()) {
      await waitFor(`paie à l'heure autorisée sur ${view.instance.name}`, async () => !(await view.call("HourlyPayStatus", true)).blocked, slow);
    }
    await ua.call("SaveEmployee", newEmployee("MX-H1", "SIEGE", { hourlyPaid: true, hourlyRateCentimes: 2500, hoursWorked: 120 }));
    await ua.call("AddEmployeesToPeriod", MONTH, ["MX-H1"]);
    await settle("salarié payé à l'heure", all(), { keys: ["employees", "periodEmployees", "payroll"] });
    const onB = (await allPages(ub, "ListPeriodEmployees", MONTH)).find((e) => e.id === "MX-H1");
    assert.ok(onB?.hourlyPaid && onB.hourlyRateCentimes === 2500, JSON.stringify(onB));
    const before = (await ua.call("CalculatePeriod", MONTH, "SIEGE")).lines.find((l) => l.employeeId === "MX-H1").gross;
    await ub.call("SavePeriodEmployee", MONTH, { ...onB, hoursWorked: 150 });
    await settle("heures modifiées par B", all(), { keys: ["employees", "periodEmployees", "payroll"] });
    const gross = await Promise.all(all().map(async (v) => (await v.call("CalculatePeriod", MONTH, "SIEGE")).lines.find((l) => l.employeeId === "MX-H1")?.gross));
    assert.ok(gross.every((g) => g === gross[0] && g > 0), `brut : ${gross.join(" / ")}`);
    // Paid by the hour: the gross follows the hours of the month row (150 h vs the hours it held).
    const hoursBefore = onB.hoursWorked || 191;
    assert.ok(Math.abs(gross[0] / before - 150 / hoursBefore) < 0.01, `brut ${before} (${hoursBefore} h) → ${gross[0]} (150 h)`);
    console.log(`  m17 : heures du mois à l'ajout ${onB.hoursWorked} (fiche : 120)`);
  }));

  it("m18 a poste that never says hello blocks hourly pay until it does", withShots("mx-hourly-gate", async () => {
    // Memory: at most three postes; C (already announced) is switched off, D joins.
    await c.stop();
    c = undefined;
    proxy.dropSignals("verify.poste_hello"); // every hello swallowed while D joins: D stays silent
    try {
      [d, ud] = await poste("mx-d", adminOf("D"));
      await ud.call("RelayJoin", { token: state.token, instanceLabel: "Clone D muet" });
      await online(ud, "D");
      // D says hello on its gate round (every 2 minutes once its sync is active).
      await waitFor("bonjour de D intercepté", async () => proxy.droppedSignals > 0, { timeout: 240000, interval: 1000 });
      const status = await waitFor("paie à l'heure bloquée par D", async () => {
        const st = await ua.call("HourlyPayStatus", true);
        return st.blocked && !st.unread ? st : null;
      }, slow);
      const kidD = (await ud.call("RelayStatus")).kid;
      assert.ok(status.postes.some((p) => /Clone D/.test(p) || p.includes(kidD.slice(0, 8))), JSON.stringify(status));
      assert.match(await ua.callError("SaveEmployee", newEmployee("MX-H2", "SIEGE", { hourlyPaid: true, hourlyRateCentimes: 2600, hoursWorked: 100 })), /heure|poste|mettre à jour/i);
      // An employee already hourly stays editable.
      await ua.call("SaveEmployee", { ...(await employeeById(ua, "MX-H1")), jobTitle: "Horaire pendant le blocage" });
    } finally {
      proxy.dropSignals("");
    }
    // D (which believes its hello went out) is restarted: it says hello again, the gate opens.
    [d, ud] = await restartPoste(d, adminOf("D"));
    await online(ud, "D");
    await waitFor("paie à l'heure de nouveau autorisée", async () => !(await ua.call("HourlyPayStatus", true)).blocked, { timeout: 300000, interval: 2000 });
    await ua.call("SaveEmployee", newEmployee("MX-H2", "SIEGE", { hourlyPaid: true, hourlyRateCentimes: 2600, hoursWorked: 100 }));
  }));
});
