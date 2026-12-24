// Sync matrix 2/3: sites. A Siège (main site, all sites, group owner) and two
// branch sites (AGADIR, MARRAKECH), then a clone of the AGADIR branch. Every
// branch must hold exactly the Siège's data projected on its site plus the
// common domain (settings, document models, site identities, months), never
// another branch's records; branch writes reach the Siège; writes outside the
// branch's site are refused; an employee moved between branches leaves one and
// reaches the other; last writer wins across ranks.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { closeBrowser, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";
import {
  adminOf, digest, employeeById, joinDone, newEmployee, noisyPNG, online, poste, project, settle, sleep, withoutSites,
} from "../lib/sync-matrix.mjs";

const MONTH = "2026-10";
const US = adminOf("S"), UA = adminOf("BA"), UM = adminOf("BM"), UAC = adminOf("BAC");
let relay, s, ba, bm, bac, us, uba, ubm, ubac;
const SITE = new Map(); // view → sites it covers (absent: all)

/** Expected dump of each poste: the Siège's, projected on a branch's sites. */
const expect = (view, dumps) => (SITE.has(view) ? project(dumps[0], SITE.get(view)) : dumps[0]);

/** No poste quarantined a change it refused (SYNC_APPLY_REFUSED). */
async function noQuarantine(views, what) {
  const counts = await Promise.all(views.map((v) => v.call("RelayQuarantinedCount")));
  assert.deepEqual(counts, views.map(() => 0), `${what} : changements en quarantaine ${JSON.stringify(Object.fromEntries(views.map((v, i) => [v.instance.name, counts[i]])))}`);
}
// A branch's own SITE-01 (created at its first start) is local to it.
const shape = (view, d) => (SITE.has(view) ? withoutSites(d) : d);
const settleAll = (what, views, options = {}) => settle(what, views, { expect, shape, ...options });
const lines = (d, key) => d[key].map(([, l]) => l);
const employeesOf = (d) => d.employees.map(([, l]) => JSON.parse(l));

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

/** Nothing of another site on a branch, section by section (on top of the projection). */
function assertOnly(d, site, who) {
  for (const key of ["employees", "periodEmployees", "navette", "leaves", "talents", "punches", "reminders", "photos", "payroll"]) {
    const foreign = d[key].filter(([tag]) => tag !== site);
    assert.deepEqual(foreign.map(([tag, l]) => `${tag} ${l.slice(0, 120)}`), [], `${who} : ${key} d'un autre site`);
  }
}

describe("sync matrix: Siège, two branch sites, a clone of a branch", () => {
  before(async () => {
    relay = await startRelay({ name: "mxs-relay" });
    [[s, us], [ba, uba], [bm, ubm]] = await Promise.all([poste("mxs-siege", US), poste("mxs-agadir", UA), poste("mxs-marrakech", UM)]);
    SITE.set(uba, ["AGADIR"]);
    SITE.set(ubm, ["MARRAKECH"]);
    await us.call("LoadDemoData", 30);
    // A few records of every kind on every site before the group exists.
    const roster = await allPages(us, "ListPeriodEmployees", MONTH);
    for (const e of roster.slice(0, 9)) {
      await us.call("SaveNavetteEntry", { siteId: e.siteId, month: MONTH, employeeId: e.id, day: 3, code: "CGE" });
      await us.call("SaveEmployeeLeave", { employeeId: e.id, leaveType: "conge_paye", startDate: "2026-10-21", endDate: "2026-10-21", days: 1, status: "approved", note: `avant ${e.siteId}` });
      await us.call("SaveAttendancePunch", { id: 0, employeeId: e.id, deviceId: 0, occurredAt: "2026-10-06T08:00:00Z", direction: "entry", verification: "manual", note: "avant", reason: "Saisie" });
    }
    for (const site of ["SIEGE", "AGADIR", "MARRAKECH"]) {
      await us.call("SaveTalent", { kind: "talent", status: "active", firstName: "Talent", lastName: site, siteId: site });
    }
    const someone = roster.find((e) => e.siteId === "AGADIR");
    await us.call("SetEmployeePhoto", someone.id, noisyPNG(200, 200, 41));
  });
  after(async () => {
    for (const x of [s, ba, bm, bac]) await x?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("s1 two branch sites join: each holds its site only, the common domain whole", withShots("mxs-join", async () => {
    await us.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Matrice sites", instanceLabel: "Siège" });
    await online(us, "Siège");
    for (const [view, site, label] of [[uba, "AGADIR", "Agence Agadir"], [ubm, "MARRAKECH", "Agence Marrakech"]]) {
      const invite = await us.call("RelayIssueJoinToken", { kind: "branch", role: "admin", sites: [site], maxUses: 1, ttlHours: 1 });
      assert.equal(invite.kind, "branch");
      await view.call("RelayJoin", { token: invite.token, instanceLabel: label });
      await online(view, label);
    }
    const [full, da, dm] = await settleAll("branches à jour", [us, uba, ubm], {});
    assertOnly(da, "AGADIR", "Agadir");
    assertOnly(dm, "MARRAKECH", "Marrakech");
    assert.ok(da.employees.length > 0 && dm.employees.length > 0, "branche vide");
    assert.equal(full.employees.length, 30);
    // Closed months reach the branches with their site's frozen pays.
    const closed = lines(full, "periods").filter((l) => l.includes("|closed|"));
    assert.ok(closed.length >= 2 && lines(da, "periods").filter((l) => l.includes("|closed|")).length === closed.length);
    assert.ok(da.photos.length === 1, "photo d'Agadir absente");
  }));

  it("s1b leaves and punches existing before the group reach the branches (group seed)", withShots("mxs-join-leaves", async () => {
    const [, da, dm] = await settleAll("congés et pointages d'avant le groupe", [us, uba, ubm], { keys: ["leaves", "punches", "navette"] });
    assert.ok(da.leaves.length > 0 && da.punches.length > 0, "congés/pointages d'Agadir absents");
    assert.ok(dm.leaves.length > 0 && dm.punches.length > 0, "congés/pointages de Marrakech absents");
  }));

  it("s2 Siège edits on each site reach that branch only", withShots("mxs-siege-edits", async () => {
    const list = await allPages(us, "ListEmployees");
    const [ag, mk, sg] = ["AGADIR", "MARRAKECH", "SIEGE"].map((site) => list.find((e) => e.siteId === site));
    await us.call("SaveEmployee", { ...ag, jobTitle: "Siège → Agadir" });
    await us.call("SaveEmployee", { ...mk, jobTitle: "Siège → Marrakech" });
    await us.call("SaveEmployee", { ...sg, jobTitle: "Siège seulement" });
    await us.call("SaveNavetteEntry", { siteId: "AGADIR", month: MONTH, employeeId: ag.id, day: 11, code: "MAL" });
    await us.call("SaveNavetteEntry", { siteId: "MARRAKECH", month: MONTH, employeeId: mk.id, day: 11, code: "ABS" });
    const [, da, dm] = await settleAll("modifications du Siège", [us, uba, ubm]);
    assert.equal(employeesOf(da).find((e) => e.id === ag.id).jobTitle, "Siège → Agadir");
    assert.ok(!employeesOf(da).some((e) => e.id === mk.id || e.id === sg.id));
    assert.equal(employeesOf(dm).find((e) => e.id === mk.id).jobTitle, "Siège → Marrakech");
    assertOnly(da, "AGADIR", "Agadir");
    assertOnly(dm, "MARRAKECH", "Marrakech");
  }));

  it("s3 branch writes on its own site reach the Siège, never the other branch", withShots("mxs-branch-writes", async () => {
    for (const [view, site, tag] of [[uba, "AGADIR", "AG"], [ubm, "MARRAKECH", "MK"]]) {
      await view.call("SaveEmployee", newEmployee(`BR-${tag}-1`, site));
      const [e] = await allPages(view, "ListPeriodEmployees", MONTH);
      await view.call("SavePeriodEmployee", MONTH, { ...e, overtimeHours50: 5 });
      await view.call("SaveNavetteEntry", { siteId: site, month: MONTH, employeeId: e.id, day: 12, code: "CGE" });
      await view.call("SaveEmployeeLeave", { employeeId: e.id, leaveType: "conge_paye", startDate: "2026-10-27", endDate: "2026-10-28", days: 2, status: "approved", note: `branche ${tag}` });
      await view.call("SaveTalent", { kind: "stagiaire", status: "active", firstName: "Stage", lastName: tag, siteId: site });
      await view.call("SaveAttendancePunch", { id: 0, employeeId: e.id, deviceId: 0, occurredAt: "2026-10-07T09:00:00Z", direction: "entry", verification: "manual", note: tag, reason: "Saisie" });
      await view.call("SetEmployeePhoto", `BR-${tag}-1`, noisyPNG(180, 180, tag === "AG" ? 51 : 52));
    }
    const [full, da, dm] = await settleAll("écritures des branches", [us, uba, ubm]);
    const ids = employeesOf(full).map((e) => e.id);
    assert.ok(ids.includes("BR-AG-1") && ids.includes("BR-MK-1"));
    assert.ok(!employeesOf(da).some((e) => e.id === "BR-MK-1"));
    assert.ok(!employeesOf(dm).some((e) => e.id === "BR-AG-1"));
    assert.ok(lines(full, "leaves").some((l) => l.includes("branche AG")) && lines(full, "leaves").some((l) => l.includes("branche MK")));
  }));

  it("s4 a branch cannot write outside its site", withShots("mxs-refused", async () => {
    assert.match(await uba.callError("SaveEmployee", newEmployee("BR-AG-X", "MARRAKECH")), /site|autoris|groupe/i);
    assert.match(await uba.callError("SaveSiteIdentity", "SIEGE", { legalName: "Prise de contrôle", city: "Agadir" }), /site|autoris/i);
    const mine = (await allPages(uba, "ListEmployees"))[0];
    assert.match(await uba.callError("SaveEmployee", { ...mine, siteId: "SIEGE" }), /site|autoris|groupe/i);
    await sleep(3000);
    const [full] = await settleAll("rien ne fuit", [us, uba, ubm]);
    assert.ok(!employeesOf(full).some((e) => e.id === "BR-AG-X"));
    assert.ok(!lines(full, "identities").some((l) => l.includes("Prise de contrôle")));
  }));

  it("s5 an employee moved from Agadir to Marrakech leaves one branch and reaches the other", withShots("mxs-move", async () => {
    const mover = (await allPages(us, "ListEmployees")).find((e) => e.siteId === "AGADIR" && !e.id.startsWith("BR-"));
    await us.call("SaveEmployee", { ...mover, siteId: "MARRAKECH", jobTitle: "Muté à Marrakech" });
    const [, da, dm] = await settleAll("mutation", [us, uba, ubm]);
    assert.ok(!employeesOf(da).some((e) => e.id === mover.id), "toujours chez Agadir");
    assert.equal(employeesOf(dm).find((e) => e.id === mover.id)?.jobTitle, "Muté à Marrakech");
    // Open month only: the closed months stay on Agadir (checked below).
    const openPay = (d) => lines(d, "periodEmployees").some((l) => l.startsWith(`${MONTH}|`) && l.includes(`"id":"${mover.id}"`));
    assert.ok(openPay(dm), "bulletin du mois ouvert absent chez Marrakech");
    assert.ok(!openPay(da), "bulletin du mois ouvert resté chez Agadir");
    // The old branch keeps its closed months: the moved employee's frozen pays
    // still list, preview and print there like on the Siège (same gross), while
    // the employee is out of its employee list.
    assert.ok(!(await allPages(uba, "ListEmployees")).some((e) => e.id === mover.id), "salarié muté encore dans la liste d'Agadir");
    const amounts = (p) => Object.fromEntries(Object.entries(p || {}).filter(([k, v]) => typeof v === "number" && /gross|brut|net/i.test(k)).sort());
    for (const month of ["2026-08", "2026-09"]) {
      const [onS, onA] = await Promise.all([us, uba].map(async (v) => (await allPages(v, "ListPeriodEmployees", month)).find((e) => e.id === mover.id)));
      assert.ok(onA, `${month} : bulletin clôturé de ${mover.id} absent chez Agadir`);
      assert.equal(onA.grossCentimes, onS.grossCentimes, `${month} : brut différent`);
      const [ps, pa] = await Promise.all([us, uba].map((v) => v.call("PreviewPayslip", { period: month, employeeIds: [mover.id], zip: false })));
      assert.ok(Object.keys(amounts(pa)).length > 0, `${month} : aperçu sans montants ${JSON.stringify(Object.keys(pa || {}))}`);
      assert.deepEqual(amounts(pa), amounts(ps), `${month} : aperçu du bulletin différent`);
      assert.equal(JSON.stringify(pa.lines), JSON.stringify(ps.lines), `${month} : lignes du bulletin différentes`);
      const pdf = await uba.call("RenderPayslipsPDF", { period: month, employeeIds: [mover.id], zip: false });
      assert.ok(pdf.pages >= 1 && (pdf.pdfBase64 || "").length > 1000, `${month} : PDF du bulletin vide chez Agadir (${pdf.pages} page(s), ${(pdf.warnings || []).length} avertissement(s))`);
    }
    await noQuarantine([us, uba, ubm], "mutation");
  }));

  it("s6 common domain: letterhead images, templates, settings, site identities, months closed with each site's pays", withShots("mxs-common", async () => {
    const [logo, stamp, sig] = await Promise.all([
      us.call("NormalizeLetterheadImage", noisyPNG(560, 280, 61)),
      us.call("NormalizeLetterheadImage", noisyPNG(300, 300, 62)),
      us.call("NormalizeLetterheadImage", noisyPNG(320, 120, 63)),
    ]);
    await us.call("SaveLetterhead", { ...(await us.call("GetLetterhead")), tagline: "Groupe", logoPng: logo, stampPng: stamp,
      signatories: [{ id: "sig-dg", name: "DG", title: "Directeur", imagePng: sig }] });
    await settleAll("en-tête du Siège", [us, uba, ubm], { keys: ["letterhead"] });
    // A branch administrator edits the shared letterhead and templates (one global set).
    const lm = await ubm.call("GetLetterhead");
    await ubm.call("SaveLetterheadEdit", lm, { ...lm, footerLine: "Pied par Marrakech" });
    const [model] = (await uba.call("ListDocumentTemplates")).templates;
    await uba.call("SaveDocumentTemplate", { ...model, id: "perso_agadir", title: "Modèle d'Agadir", builtin: false, modified: false });
    const identityLogo = await uba.call("NormalizeLetterheadImage", noisyPNG(300, 150, 64));
    await uba.call("SaveSiteIdentity", "AGADIR", { legalName: "Atlas Agadir SARL", city: "Agadir", letterhead: { ...(await uba.call("GetLetterhead")), logoPng: identityLogo } });
    await us.call("SaveCompanySettings", { ...(await us.call("GetCompanySettings")), city: "Casablanca Groupe" });
    await us.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    await settleAll("mois 2026-11 ouvert", [us, uba, ubm], { keys: ["periods", "periodEmployees"] });
    await us.call("ClosePeriod", "2026-11");
    const [full, da, dm] = await settleAll("domaine commun", [us, uba, ubm]);
    const lh = JSON.parse(full.letterhead[0][1]);
    assert.deepEqual([lh.logoPng, lh.stampPng, lh.signatories[0].imagePng, lh.footerLine], [digest(logo), digest(stamp), digest(sig), "Pied par Marrakech"]);
    assert.ok(lines(dm, "templates").some((l) => l.includes("Modèle d'Agadir")));
    assert.ok(lines(dm, "identities").some((l) => l.startsWith("AGADIR|") && l.includes(digest(identityLogo))));
    assert.ok(lines(da, "periods").some((l) => l.startsWith("2026-11|closed|")));
    assertOnly(da, "AGADIR", "Agadir");
    const [frozen] = await allPages(uba, "ListPeriodEmployees", "2026-11");
    assert.match(await uba.callError("SavePeriodEmployee", "2026-11", { ...frozen, daysWorked: 1 }), /clôtur/i);
    assert.ok(full.settings[0][1].includes("Casablanca Groupe") && dm.settings[0][1].includes("Casablanca Groupe"));
    await noQuarantine([us, uba, ubm], "domaine commun");
  }));

  it("s6a a branch administrator's letterhead and template edits are applied by the Siège and the other branch", withShots("mxs-branch-models", async () => {
    // Confirmed client bug (2026-12-22): branch edits of the global document models not applied elsewhere.
    const la = await uba.call("GetLetterhead");
    const logo = await uba.call("NormalizeLetterheadImage", noisyPNG(500, 250, 66));
    await uba.call("SaveLetterheadEdit", la, { ...la, tagline: "En-tête par Agadir", logoPng: logo });
    // A built-in edited on Marrakech: stored as an override, listed modified:true
    // whatever flag is sent (hrdocs.MergeTemplates), so the dump includes it.
    // doc_templates.save carries the whole set (last writer wins per set): each
    // branch saves after the other's set has arrived (concurrent saves: s6b).
    const [builtin] = (await ubm.call("ListDocumentTemplates")).templates.filter((t) => t.builtin);
    await ubm.call("SaveDocumentTemplate", { ...builtin, title: `${builtin.title} (Marrakech)`, body: builtin.body + "<p>Marrakech</p>", modified: true });
    await settleAll("modèle intégré modifié par Marrakech", [us, uba, ubm], { keys: ["letterhead", "templates"] });
    const mine = (await uba.call("ListDocumentTemplates")).templates.find((t) => t.id === "perso_agadir");
    await uba.call("SaveDocumentTemplate", { ...mine, title: "Modèle d'Agadir v2" });
    const [full, da, dm] = await settleAll("modèles de documents des branches", [us, uba, ubm]);
    for (const [d, who] of [[full, "Siège"], [da, "Agadir"], [dm, "Marrakech"]]) {
      const lh = JSON.parse(d.letterhead[0][1]);
      assert.equal(lh.tagline, "En-tête par Agadir", `${who} : en-tête d'Agadir non appliqué`);
      assert.equal(lh.logoPng, digest(logo), `${who} : logo d'Agadir non appliqué`);
      assert.ok(lines(d, "templates").some((l) => l.includes(`${builtin.title} (Marrakech)`)), `${who} : modèle de Marrakech non appliqué`);
      assert.ok(lines(d, "templates").some((l) => l.includes("Modèle d'Agadir v2")), `${who} : modèle d'Agadir non appliqué`);
    }
  }));

  it("s6b two branches edit different templates at the same moment: both edits are kept", withShots("mxs-templates-race", async () => {
    // doc_templates.save is one whole set per save (relay/PROTOCOL.md V3.10: clocked per set):
    // if the later set wins whole, the other branch's edit is lost.
    const ta = (await uba.call("ListDocumentTemplates")).templates.find((t) => t.id === "perso_agadir");
    const [model] = (await ubm.call("ListDocumentTemplates")).templates;
    await Promise.all([
      uba.call("SaveDocumentTemplate", { ...ta, title: "Modèle d'Agadir v3" }),
      ubm.call("SaveDocumentTemplate", { ...model, id: "perso_marrakech", title: "Modèle de Marrakech", builtin: false, modified: false }),
    ]);
    const [full] = await settleAll("modèles modifiés en même temps", [us, uba, ubm], { keys: ["templates"] });
    const titles = lines(full, "templates").map((l) => JSON.parse(l).title);
    assert.ok(titles.includes("Modèle d'Agadir v3"), `modification d'Agadir perdue : ${titles.join(", ")}`);
    assert.ok(titles.includes("Modèle de Marrakech"), `modèle de Marrakech perdu : ${titles.join(", ")}`);
  }));

  it("s7 last writer wins across ranks: an older Siège edit loses to a newer branch edit, and the reverse", withShots("mxs-lww", async () => {
    const [x, y] = (await allPages(uba, "ListEmployees")).filter((e) => e.siteId === "AGADIR" && !e.id.startsWith("BR-") ).slice(0, 2);
    await offline(us, async () => {
      await us.call("SaveEmployee", { ...(await employeeById(us, x.id)), jobTitle: "Siège ancien" });
    });
    await offline(uba, async () => {
      await sleep(1500);
      await uba.call("SaveEmployee", { ...(await employeeById(uba, x.id)), jobTitle: "Agadir récent" });
      await uba.call("SaveEmployee", { ...(await employeeById(uba, y.id)), jobTitle: "Agadir ancien" });
    });
    await sleep(1500);
    await backOn(us);
    await us.call("SaveEmployee", { ...(await employeeById(us, y.id)), jobTitle: "Siège récent" });
    await sleep(1000);
    await backOn(uba);
    const [full] = await settleAll("dernière écriture entre rangs", [us, uba, ubm]);
    const byId = Object.fromEntries(employeesOf(full).map((e) => [e.id, e]));
    assert.equal(byId[x.id].jobTitle, "Agadir récent", "l'édition plus ancienne du Siège a gagné");
    assert.equal(byId[y.id].jobTitle, "Siège récent", "l'édition plus ancienne de la branche a gagné");
  }));

  it("s8 a clone of the Agadir branch joins, holds Agadir only, and merges fields with the branch and the Siège", withShots("mxs-clone", async () => {
    await bm.stop(); // memory: at most three postes at a time
    SITE.delete(ubm);
    bm = undefined;
    // Only the owner grants the admin role (relaysync CanGrant): a branch admin
    // may invite paie/lecteur clones only.
    assert.match(await uba.callError("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: ["AGADIR"], maxUses: 1, ttlHours: 1 }), /non autorisés/);
    const invite = await us.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: ["AGADIR"], maxUses: 1, ttlHours: 1 });
    [bac, ubac] = await poste("mxs-agadir-clone", UAC);
    SITE.set(ubac, ["AGADIR"]);
    await ubac.call("RelayJoin", { token: invite.token, instanceLabel: "Clone Agadir" });
    await joinDone(ubac);
    await online(ubac, "Clone Agadir");
    const [, , dc] = await settleAll("clone d'Agadir à jour", [us, uba, ubac]);
    assertOnly(dc, "AGADIR", "clone d'Agadir");
    const id = (await allPages(ubac, "ListEmployees"))[1].id;
    const loaded = await Promise.all([us, uba, ubac].map((v) => employeeById(v, id)));
    await Promise.all([
      us.call("SaveEmployeeEdit", loaded[0], { ...loaded[0], jobTitle: "Fusion Siège" }),
      uba.call("SaveEmployeeEdit", loaded[1], { ...loaded[1], lastName: "FusionAgadir" }),
      ubac.call("SaveEmployeeEdit", loaded[2], { ...loaded[2], phone: "0662000000" }),
    ]);
    await ubac.call("SaveEmployee", newEmployee("BR-AGC-1", "AGADIR"));
    const [full] = await settleAll("fusion Siège / branche / clone", [us, uba, ubac]);
    const e = employeesOf(full).find((r) => r.id === id);
    assert.deepEqual([e.jobTitle, e.lastName, e.phone], ["Fusion Siège", "FusionAgadir", "0662000000"]);
    assert.ok(employeesOf(full).some((r) => r.id === "BR-AGC-1"));
  }));

  it("s9 a burst of 300 edits on Agadir from the Siège, the branch and its clone converges", withShots("mxs-burst", async () => {
    const agadir = (await allPages(us, "ListEmployees")).filter((e) => e.siteId === "AGADIR").map((e) => e.id);
    await Promise.all([us, uba, ubac].map((view, side) => view.page.evaluate(async ({ side, ids, month }) => {
      const app = window.go.main.App;
      const tag = ["S", "A", "C"][side];
      for (let i = 0; i < 100; i++) {
        const id = ids[i % ids.length];
        if (i % 4 === 0) {
          await app.SaveEmployee({ id: `BURST-${tag}-${i}`, firstName: "Rafale", lastName: `${tag}${i}`, daysWorked: 26, grossCentimes: 600000, siteId: "AGADIR", hireDate: "2025-01-02", jobTitle: "Agent" });
        } else if (i % 4 === 1) {
          await app.SaveNavetteEntry({ siteId: "AGADIR", month, employeeId: id, day: 1 + (i % 28), code: ["P", "CGE", "MAL"][side] });
        } else {
          const e = (await app.ListEmployees("", id, 5)).items.find((x) => x.id === id);
          await app.SaveEmployee({ ...e, jobTitle: `Rafale ${tag} ${i}` });
        }
      }
    }, { side, ids: agadir, month: MONTH })));
    const [full] = await settleAll("rafale sur Agadir", [us, uba, ubac], { timeout: 420000, stableMs: 10000 });
    assert.equal(employeesOf(full).filter((e) => e.id.startsWith("BURST-")).length, 75);
  }));
});
