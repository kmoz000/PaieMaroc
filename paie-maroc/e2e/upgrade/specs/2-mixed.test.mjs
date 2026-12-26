// Upgrade safety, part 2: a sync group mixing the previous release (N-1,
// owner), the one before (N-2, when built) and the working tree (N) through
// the local relay. From each poste in turn: employees (create, edit, delete),
// photo, navette, pay variable, site with logo and identity, settings,
// template, letterhead with logo / stamp / signature, leave, talent, punch;
// then months created, closed and reopened from each. After each step every
// poste is quiet at the relay head with no quarantined change (0.5.33+), no
// sync error, and the same dump (fields a version does not know are empty on
// its side and dropped by canon(); see fieldsNewerThan for the ones N fills). Kinds only N knows (employee_document.save,
// blob.site_chunk for a 2 MB document) pass the old postes without error or
// quarantine, then reach N-1 once its binary is swapped for N on the same
// data dir. Not covered here: matricule scheme, annual reminders, talent
// onboarding, month delete, user accounts (covered by the sync matrix 33–36
// between postes of one version).
import { after, before, describe, it } from "node:test";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { closeBrowser, startInstance, waitFor, withShots } from "../../lib/harness.mjs";
import { startRelay } from "../../lib/relay.mjs";
import { allPages } from "../../lib/data.mjs";
import { adminOf, employeeById, newEmployee, noisyPNG, online, poste, settle as settleDumps, slow } from "../../lib/sync-matrix.mjs";
import { NEW_VERSION, oldBuild } from "../lib.mjs";

const OLD = oldBuild("OLD");
const OLD2 = oldBuild("OLD2");
const MONTH = "2026-10";
let relay;
const postes = []; // { name, version, instance, view, user }
const views = () => postes.map((p) => p.view);
const byName = (name) => postes.find((p) => p.name === name);

// An older poste cannot hold a field added after its model: it drops it on
// apply and shows it empty, by design (relaysync AddedSince; the anti-entropy
// compares at the older side's field level the same way). So two postes are
// compared without the fields added after the older one's model version, and
// only those: every field the older one knows must be equal, and two postes
// of the same model compare every field. The fields and versions are read from
// relaysync/schema.go (the *Added maps; SchemaVersion of each release's tag),
// never listed here, so a new field that diverges is caught once both know it.
const SCHEMA = "internal/relaysync/schema.go";
const schemaVersionOf = (source) => Number(/^const SchemaVersion = (\d+)/m.exec(source)?.[1] || 1);
const addedMap = (source, name) => Object.fromEntries([...(new RegExp(`^var ${name} = map\\[string\\]int\\{([^}]*)\\}`, "m").exec(source)?.[1] || "")
  .matchAll(/"(\w+)":\s*(\d+)/g)].map(([, field, sv]) => [field, Number(sv)]));
const N_SCHEMA = readFileSync(new URL(`../../../${SCHEMA}`, import.meta.url), "utf8");
const N_SV = schemaVersionOf(N_SCHEMA);
// Dump section → fields added to its kind after version 1.
const ADDED = { employees: addedMap(N_SCHEMA, "employeeAdded"), periodEmployees: addedMap(N_SCHEMA, "employeeAdded"), settings: addedMap(N_SCHEMA, "settingsAdded") };
assert.ok(Object.keys(ADDED.employees).length && Object.keys(ADDED.settings).length, `${SCHEMA}: maps employeeAdded / settingsAdded introuvables`);
function releaseSV(version) {
  const source = execFileSync("git", ["show", `v${version}:./${SCHEMA}`], { cwd: new URL("../../../", import.meta.url), encoding: "utf8" });
  return schemaVersionOf(source);
}
function fieldsNewerThan(section, sv) {
  return Object.entries(ADDED[section] || {}).filter(([, added]) => added > sv).map(([field]) => field);
}
/** Dump of poste i as compared with poste j: without the fields newer than the older of the two. */
function pairShape(d, i, j) {
  const level = Math.min(postes[i].sv, postes[j].sv);
  const out = { ...d };
  for (const section of Object.keys(ADDED)) {
    const drop = fieldsNewerThan(section, level);
    if (!drop.length || !out[section]) continue;
    out[section] = out[section].map(([site, line]) => {
      const at = line.indexOf("{");
      if (at < 0) return [site, line];
      const record = JSON.parse(line.slice(at));
      for (const field of drop) delete record[field];
      return [site, line.slice(0, at) + JSON.stringify(record)];
    });
  }
  return out;
}
const settle = (what, views, options = {}) => settleDumps(what, views, { ...options, pairShape });

async function health(p) {
  const s = await p.view.call("RelayStatus");
  let quarantined = null;
  try {
    quarantined = await p.view.call("RelayQuarantinedCount");
  } catch (error) {
    if (!/is not a function|undefined/.test(error.message)) throw error; // before 0.5.33: no quarantine
  }
  return { state: s.state, lastError: s.lastError || "", skipped: s.skipped || 0, quarantined, lastSeq: s.lastSeq, headSeq: s.headSeq, pending: s.pending };
}

async function assertHealthy(what) {
  for (const p of postes) {
    const h = await health(p);
    assert.equal(h.lastError, "", `${what}: erreur de synchro sur ${p.name} (${p.version}) : ${h.lastError}`);
    assert.ok(!h.quarantined, `${what}: ${h.quarantined} changement(s) en quarantaine sur ${p.name} (${p.version})`);
    assert.equal(h.state, "online", `${what}: ${p.name} ${h.state}`);
  }
}

/** One change of every kind made on `p`, then convergence and health. */
async function round(p, tag) {
  const v = p.view;
  const id = `UP-${tag}`;
  await v.call("SaveEmployee", newEmployee(id, "SIEGE"));
  await v.call("SaveEmployee", newEmployee(`${id}-DEL`, "AGADIR"));
  await settle(`${tag}: salariés créés`, views(), { keys: ["employees"] });
  await v.call("SaveEmployee", { ...(await employeeById(v, id)), jobTitle: `Édité ${tag}`, grossCentimes: 712300 });
  await v.call("DeleteEmployee", `${id}-DEL`);
  const staff = (await v.call("ListPeriodEmployees", MONTH, "", "", 5)).items;
  await v.call("SaveNavetteEntry", { siteId: staff[0].siteId || "SIEGE", month: MONTH, employeeId: staff[0].id, day: 3 + postes.indexOf(p), code: "ABS" });
  await v.call("SavePeriodEmployee", MONTH, { ...staff[1], grossCentimes: (staff[1].grossCentimes || 600000) + 1000 + postes.indexOf(p) });
  const [model] = await v.call("ListSites");
  await v.call("SaveSite", { ...model, id: `SITE-${tag}`, name: `Annexe ${tag}`, address: "Rue du test", isLocal: false, color: "", logo: "", syncToken: "", hasSyncToken: false, enabled: true });
  const settings = await v.call("GetCompanySettings");
  await v.call("SaveCompanySettings", { ...settings, address: `Adresse ${tag}` });
  const { templates } = await v.call("ListDocumentTemplates");
  const template = templates.find((t) => t.builtin) || templates[0];
  await v.call("SaveDocumentTemplate", { ...template, body: `${template.body}\n<p>${tag}</p>` });
  const letterhead = await v.call("GetLetterhead");
  await v.call("SaveLetterhead", { ...letterhead, footerText: `Pied ${tag}` });
  await v.call("SaveEmployeeLeave", { employeeId: id, leaveType: "conge_paye", startDate: "2026-10-12", endDate: "2026-10-13", days: 2, status: "approved", note: tag });
  await v.call("SaveTalent", { kind: "stagiaire", status: "active", firstName: "Stagiaire", lastName: tag, siteId: "SIEGE" });
  // Images: employee photo, site logo and identity, letterhead logo / stamp / signature.
  const seed = 10 * (postes.indexOf(p) + 1);
  await v.call("SetEmployeePhoto", id, noisyPNG(220, 220, seed));
  await v.call("SetSiteLogo", `SITE-${tag}`, noisyPNG(128, 128, seed + 1));
  const [logo, stamp, signature] = await Promise.all([[400, 200, seed + 2], [200, 200, seed + 3], [300, 120, seed + 4]]
    .map(([w, h, k]) => v.call("NormalizeLetterheadImage", noisyPNG(w, h, k))));
  await v.call("SaveSiteIdentity", `SITE-${tag}`, { legalName: `Annexe ${tag} SARL`, city: "Agadir", letterhead: { ...letterhead, logoPng: logo, tagline: tag } });
  await v.call("SaveLetterhead", { ...(await v.call("GetLetterhead")), logoPng: logo, stampPng: stamp,
    signatories: [{ id: "sig-dg", name: `Directeur ${tag}`, title: "DG", imagePng: signature }] });
  await v.call("SaveAttendancePunch", { id: 0, employeeId: id, deviceId: 0, occurredAt: "2026-10-05T08:01:00Z", direction: "entry", verification: "manual", note: tag, reason: "Oubli de pointage" });
  await settle(`${tag}: toutes les sortes depuis ${p.name} (${p.version})`, views(), { timeout: 300000 });
  await assertHealthy(tag);
}

async function months(p, tag) {
  const v = p.view;
  const next = { a: "2026-11", b: "2026-12", c: "2027-01" }[tag];
  const from = { a: MONTH, b: "2026-11", c: "2026-12" }[tag];
  await v.call("CreatePeriod", { period: next, copyFrom: from });
  await settle(`${tag}: mois ${next} créé par ${p.name}`, views(), { keys: ["periods", "periodEmployees"], timeout: 300000 });
  await v.call("ClosePeriod", next);
  await settle(`${tag}: mois ${next} clos par ${p.name}`, views(), { keys: ["periods", "payroll"], timeout: 300000 });
  await v.call("ReopenPeriod", next);
  await settle(`${tag}: mois ${next} rouvert par ${p.name}`, views(), { keys: ["periods", "payroll"], timeout: 300000 });
  await assertHealthy(`${tag} mois`);
}

describe(`upgrade: mixed-version sync group (N-1 ${OLD?.version}${OLD2 ? `, N-2 ${OLD2.version}` : ""}, N ${NEW_VERSION})`, () => {
  before(async () => {
    assert.ok(OLD, "E2E_OLD_DIR manquant (e2e/upgrade/run.sh)");
    relay = await startRelay({ name: "mix-relay" });
    const specs = [["old", OLD.version, { bin: OLD.bin }], ["new", NEW_VERSION, {}]];
    if (OLD2) specs.push(["old2", OLD2.version, { bin: OLD2.bin }]);
    for (const [name, version, options] of specs) {
      const user = adminOf(name);
      const [instance, view] = await poste(`mix-${name}`, user, options);
      postes.push({ name, version, instance, view, user, sv: options.bin ? releaseSV(version) : N_SV });
    }
  });
  after(async () => {
    for (const p of postes) await p.instance?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("x1 N-1 creates the group with demo data; N and N-2 join and receive the history", withShots("mix-join", async () => {
    const owner = byName("old").view;
    await owner.call("LoadDemoData", 12);
    await owner.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Versions mêlées", instanceLabel: `Poste ${OLD.version}` });
    await online(owner, "old");
    const invite = await owner.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 3, ttlHours: 1 });
    for (const p of postes.filter((x) => x.name !== "old")) {
      await p.view.call("RelayJoin", { token: invite.token, instanceLabel: `Poste ${p.version}` });
      await online(p.view, p.name);
    }
    const [d] = await settle("historique du propriétaire partout", views(), { timeout: 300000 });
    assert.equal(d.employees.length, 12);
    await assertHealthy("adhésion");
  }));

  it("x2 every kind changed from N-1, then N, then N-2", withShots("mix-kinds", async () => {
    for (const p of postes) await round(p, p.name.toUpperCase());
  }));

  it("x3 months created, closed and reopened from each version", withShots("mix-months", async () => {
    const tags = ["a", "b", "c"];
    for (const [i, p] of postes.entries()) await months(p, tags[i]);
  }));

  it("x4 a kind only N knows (employee document) is ignored by older postes, then caught up after their update", withShots("mix-newkind", async () => {
    const n = byName("new").view;
    const [employee] = await allPages(n, "ListEmployees");
    // A small document (one employee_document.save) and a 2 MB one (blob.site_chunk slices).
    const header = Buffer.from("%PDF-1.4\n1 0 obj<<>>endobj\n");
    const small = Buffer.concat([header, Buffer.from("trailer<<>>\n%%EOF\n")]).toString("base64");
    const big = Buffer.concat([header, randomBytes(2 << 20), Buffer.from("\n%%EOF\n")]).toString("base64");
    const docs = [
      await n.call("UploadEmployeeDocument", employee.id, "contrat-upgrade.pdf", "Contrat (upgrade)", small),
      await n.call("UploadEmployeeDocument", employee.id, "dossier-upgrade.pdf", "Dossier (upgrade)", big),
    ];
    await waitFor("N a tout envoyé", async () => {
      const s = await n.call("RelayStatus");
      return !s.pending && s.lastSeq >= s.headSeq ? s : null;
    }, slow);
    await settle("données communes inchangées", views(), { timeout: 300000 });
    for (const p of postes.filter((x) => x.name !== "new")) {
      const h = await health(p);
      assert.equal(h.lastError, "", `${p.name} (${p.version}) : ${h.lastError}`);
      assert.ok(!h.quarantined, `${p.name} (${p.version}) : ${h.quarantined} en quarantaine pour une sorte inconnue`);
    }
    // N-1 updates: same data dir, the new binary.
    const old = byName("old");
    await old.instance.stop();
    old.instance = await startInstance("mix-old", { dataDir: old.instance.dataDir });
    old.view = await old.instance.open();
    await old.view.ready();
    await old.view.loginApi(old.user);
    old.version = `${NEW_VERSION} (ex ${OLD.version})`;
    old.sv = N_SV;
    await online(old.view, "old mis à jour");
    const caught = await waitFor("document rattrapé par le poste mis à jour", async () => {
      const got = (await old.view.call("ListEmployeeDocuments", employee.id)) || [];
      return docs.every((d) => got.some((g) => g.id === d.id && g.size === d.size && g.sha256 === d.sha256)) ? got : null;
    }, { timeout: 180000, interval: 2000 }).catch((error) => error);
    assert.ok(!(caught instanceof Error), `le poste mis à jour n'a pas rattrapé le document créé avant sa mise à jour (${caught?.message})`);
    await settle("après mise à jour du poste N-1", views(), { timeout: 300000 });
    await assertHealthy("après mise à jour");
  }));
});
