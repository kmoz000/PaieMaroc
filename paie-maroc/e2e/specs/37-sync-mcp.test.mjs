// Live relay sync driven through MCP (make e2e SPEC=37-sync-mcp). Two postes
// on the local relay (A creates the group, B joins by its device ID as a
// clone), the local MCP server of each switched to HTTPS (the instance's own
// CA, never the system trust store), an admin key (read + write + manage) and
// a read key on each. Every change below goes through the MCP tools of A or B,
// alternating and sometimes at the same moment: company settings, sites,
// employees (create, edit, move, delete), pay variables and primes, navette
// (half days, « Aucun » rest day), leaves, months (create, close, reopen,
// delete), templates, employee documents, hourly / daily pay and the seniority
// default once both postes said hello, exports into the confined folder.
// After each step both postes must agree, read through the OTHER poste's MCP
// read key (settle: same dump, same payroll totals, at the relay head), with
// no quarantined change and no sync error. Conflicts (same field within a
// second: last writer wins), a relay restart and a restart of B mid-sequence,
// and the MCP security rules (bad / revoked key, read key cannot write, write
// key cannot manage, files confined, admin accounts refused, TLS only) too.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, rmSync, symlinkSync } from "node:fs";
import { join } from "node:path";
import { RUN_DIR, closeBrowser, freePort, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";
import { mcpClient, rawPost } from "../lib/mcp-client.mjs";
import { adminOf, joinDone, newEmployee, noisyPNG, online, poste, settle, sleep, slow } from "../lib/sync-matrix.mjs";

const M1 = "2026-11", M2 = "2026-12", M3 = "2027-01";
const UA = adminOf("MCPA"), UB = adminOf("MCPB");
const RESERVED_PORTS = new Set([47811]); // another agent's MCP instance
let relay, a, b, ua, ub;
// Per poste: admin MCP client (writes), reader client (settle / checks), views over them.
const P = { A: {}, B: {} };
const sha = (text) => createHash("sha256").update(text).digest("hex");

async function mcpPort() {
  for (;;) {
    const port = await freePort();
    if (!RESERVED_PORTS.has(port)) return port;
  }
}

/** settle through the read keys, then no quarantined change and no sync error on either poste. */
async function converge(what, options = {}) {
  const dumps = await settle(what, [P.A.read, P.B.read], options);
  for (const side of ["A", "B"]) {
    const reader = P[side].reader;
    assert.equal(await reader.callMethod("RelayQuarantinedCount"), 0, `${what}: changement en quarantaine sur ${side}`);
    const status = await reader.callMethod("RelayStatus");
    assert.equal(status.lastError || "", "", `${what}: erreur de synchro sur ${side}`);
    assert.ok(status.lastSeq >= status.headSeq, `${what}: ${side} pas en tête (${status.lastSeq}/${status.headSeq})`);
  }
  return dumps;
}

const employeesOf = (d) => Object.fromEntries(d.employees.map(([, l]) => JSON.parse(l)).map((e) => [e.id, e]));
const employee = async (side, id) => (await allPages(P[side].admin.view(), "ListEmployees")).find((e) => e.id === id);
const periodRow = async (side, period, id) => (await allPages(P[side].admin.view(), "ListPeriodEmployees", period)).find((e) => e.id === id);
const line = async (side, period, site, id) => (await P[side].reader.callMethod("CalculatePeriod", period, site)).lines.find((l) => l.employeeId === id);

/** Enables MCP HTTPS on a poste (bindings: MCP settings are window-only) and makes its two keys. */
async function enableMCP(side, view, port) {
  const on = await view.call("SetMCPServer", true, port);
  assert.ok(on.running, `MCP ${side} démarré : ${JSON.stringify(on)}`);
  const status = await view.call("SetMCPHTTPS", true);
  assert.ok(status.running && status.https && status.url === `https://127.0.0.1:${port}/mcp`, JSON.stringify(status));
  assert.ok(status.caPath && existsSync(status.caPath), `CA locale ${status.caPath}`);
  const admin = await view.call("CreateMCPKey", { name: `admin-${side}`, scopes: ["read", "write", "manage"], siteIds: [], expiresInDays: 0 });
  const reader = await view.call("CreateMCPKey", { name: `lecture-${side}`, scopes: ["read"], siteIds: [], expiresInDays: 0 });
  const writer = await view.call("CreateMCPKey", { name: `ecriture-${side}`, scopes: ["read", "write"], siteIds: [], expiresInDays: 0 });
  Object.assign(P[side], {
    port, caPath: status.caPath, secrets: { admin: admin.secret, reader: reader.secret, writer: writer.secret },
    admin: mcpClient({ port, caPath: status.caPath, secret: admin.secret, name: `${side}/admin` }),
    reader: mcpClient({ port, caPath: status.caPath, secret: reader.secret, name: `${side}/lecture` }),
    writer: mcpClient({ port, caPath: status.caPath, secret: writer.secret, name: `${side}/ecriture` }),
  });
}
function bindViews(side, instance) {
  P[side].instance = instance;
  P[side].read = P[side].reader.view(instance);
  P[side].admin.view = () => ({ instance, call: (m, ...args) => P[side].admin.callMethod(m, ...args) });
}

const MA = (m, ...args) => P.A.admin.callMethod(m, ...args);
const MB = (m, ...args) => P.B.admin.callMethod(m, ...args);
const M = { A: MA, B: MB };

const tinyPDF = Buffer.from("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n" +
  "3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n").toString("base64");

describe("sync through MCP: two postes on the local relay", () => {
  before(async () => {
    relay = await startRelay({ name: "mcp-relay" });
    // The device flow claims on PAIEMAROC_RELAY_URL (default: the real relay): always the local one.
    const env = { PAIEMAROC_RELAY_URL: relay.url };
    [[a, ua], [b, ub]] = await Promise.all([poste("mcp-a", UA, { env }), poste("mcp-b", UB, { env })]);
    P.A.env = env;
    P.B.env = env;
  });
  after(async () => {
    await a?.stop();
    await b?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("s1 A creates the group, B joins by its device ID; MCP HTTPS and keys on both", withShots("mcp-join", async () => {
    await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe MCP", instanceLabel: "Poste A" });
    await online(ua, "A");
    const info = await ub.call("RelayDeviceInfo");
    assert.match(info.deviceId, /^[A-Z0-9]{4}-[A-Z0-9]{4}-[A-Z0-9]{4}$/);
    const ask = { token: "", instanceLabel: "Poste B", mode: "", targetSiteId: "", targetSiteName: "" };
    await ub.call("RelayDeviceRequest", ask);
    await ua.call("RelayAuthorizeDevice", { deviceId: info.deviceId, role: "admin", kind: "clone", sites: "", confirmNewKeys: false });
    await waitFor("B autorisé et en cours d'adhésion", async () => {
      const s = await ub.call("RelayStatus");
      if (s.join || s.configured) return s; // the window's poll may have joined already
      const view = await ub.call("RelayDeviceCheck", ask);
      if (view.preview?.needsChoice) await ub.call("RelayDeviceCheck", { ...ask, mode: "replace" });
      return null;
    }, slow);
    await joinDone(ub);
    await online(ub, "B");
    await enableMCP("A", ua, await mcpPort());
    await enableMCP("B", ub, await mcpPort());
    bindViews("A", a);
    bindViews("B", b);
    const who = await P.A.admin.call("mcp_whoami");
    assert.equal(who.user, UA.username);
    assert.deepEqual(who.scopes, ["read", "write", "manage"]);
    assert.ok(who.exportsDir.startsWith(a.dataDir), who.exportsDir);
    await converge("groupe formé");
  }));

  it("s2 company settings from both postes (field merge), then sites created, renamed and deleted", withShots("mcp-settings-sites", async () => {
    const [sa, sb] = await Promise.all([MA("GetCompanySettings"), MB("GetCompanySettings")]);
    await Promise.all([
      MA("SaveCompanySettingsEdit", sa, { ...sa, name: "Société MCP SARL", city: "Casablanca" }),
      MB("SaveCompanySettingsEdit", sb, { ...sb, address: "12 rue MCP", bankName: "Banque B" }),
    ]);
    const [d1] = await converge("réglages fusionnés", { keys: ["settings"] });
    const settings = JSON.parse(d1.settings[0][1]);
    assert.equal(settings.name, "Société MCP SARL");
    assert.equal(settings.city, "Casablanca");
    assert.equal(settings.address, "12 rue MCP");
    assert.equal(settings.bankName, "Banque B");

    const [model] = await MA("ListSites");
    await Promise.all([
      MA("SaveSite", { ...model, id: "SITE-MA", name: "Agadir MCP", address: "Av. A", enabled: true }),
      MB("SaveSite", { ...model, id: "SITE-MB", name: "Rabat MCP", address: "Av. B", enabled: true }),
      MB("SaveSite", { ...model, id: "SITE-DEL", name: "Site à supprimer", address: "", enabled: true }),
    ]);
    await converge("sites créés", { keys: ["sites"] });
    const onB = (await MB("ListSites")).find((s) => s.id === "SITE-MA");
    await MB("SaveSiteEdit", onB, { ...onB, name: "Agadir MCP (renommé par B)" });
    await MA("DeleteSite", "SITE-DEL");
    const [d2] = await converge("site renommé et site supprimé", { keys: ["sites"] });
    const sites = Object.fromEntries(d2.sites.map(([id, l]) => [id, JSON.parse(l)]));
    assert.equal(sites["SITE-MA"].name, "Agadir MCP (renommé par B)");
    assert.ok(!sites["SITE-DEL"], "SITE-DEL encore présent");
  }));

  it("s3 employees: created on both, edited across, moved between sites, deleted", withShots("mcp-employees", async () => {
    await Promise.all([
      MA("CreateEmployee", newEmployee("MCP-A1", "SITE-01")),
      MA("CreateEmployee", newEmployee("MCP-A2", "SITE-01", { grossCentimes: 900000 })),
      MA("CreateEmployee", newEmployee("MCP-A3", "SITE-MA", { hireDate: "2012-03-01" })),
      MB("CreateEmployee", newEmployee("MCP-B1", "SITE-MB")),
      MB("CreateEmployee", newEmployee("MCP-B2", "SITE-MB")),
      MB("CreateEmployee", newEmployee("MCP-B3", "SITE-01", { hireDate: "2010-06-01" })),
    ]);
    await converge("créations", { keys: ["employees"] });
    const [a1b, b1a] = await Promise.all([employee("B", "MCP-A1"), employee("A", "MCP-B1")]);
    await Promise.all([
      MB("SaveEmployeeEdit", a1b, { ...a1b, jobTitle: "Comptable (B)" }),
      MA("SaveEmployeeEdit", b1a, { ...b1a, lastName: "ParA", phone: "0661000001" }),
    ]);
    const a2 = await employee("B", "MCP-A2");
    await MB("SaveEmployee", { ...a2, siteId: "SITE-MB" }); // move between sites
    await MA("DeleteEmployee", "MCP-B2");
    const [d] = await converge("modifications croisées, déplacement et suppression", { keys: ["employees"] });
    const byId = employeesOf(d);
    assert.equal(byId["MCP-A1"].jobTitle, "Comptable (B)");
    assert.equal(byId["MCP-B1"].lastName, "ParA");
    assert.equal(byId["MCP-A2"].siteId, "SITE-MB");
    assert.ok(!byId["MCP-B2"], "MCP-B2 non supprimé");
  }));

  it("s4 month created, primes and variables from both, payroll totals equal", withShots("mcp-month", async () => {
    await MA("CreatePeriod", { period: M1, copyFrom: "" });
    await converge("mois créé", { keys: ["periods", "periodEmployees", "payroll"] });
    const before = await line("B", M1, "SITE-01", "MCP-A1");
    const pa1 = await periodRow("B", M1, "MCP-A1");
    const pb3 = await periodRow("A", M1, "MCP-B3");
    await Promise.all([
      MB("SavePeriodEmployee", M1, { ...pa1, overtimeHours50: 4, items: [
        { code: "3010", label: "Prime de rendement", kind: "gain", amountCentimes: 60000, taxable: true },
        { code: "3040", label: "Gratification", kind: "gain", amountCentimes: 40000, taxable: true },
      ] }),
      MA("SavePeriodEmployee", M1, { ...pb3, advanceCentimes: 50000, dependants: 2 }),
    ]);
    const [d] = await converge("primes et variables", { keys: ["periodEmployees", "payroll"] });
    const after1 = await Promise.all(["A", "B"].map((s) => line(s, M1, "SITE-01", "MCP-A1")));
    assert.ok(after1.every((l) => l.gross === after1[0].gross && l.netPay === after1[0].netPay), JSON.stringify(after1.map((l) => [l.gross, l.netPay])));
    assert.ok(after1[0].gross >= before.gross + 100000, `brut ${before.gross} → ${after1[0].gross} (primes 1 000 MAD)`);
    assert.ok(d.payroll.length >= 3, JSON.stringify(d.payroll));
  }));

  it("s5 navette: codes, half days and bulk rows from both, applied to the month", withShots("mcp-navette", async () => {
    const cell = (id, site, day, code) => ({ siteId: site, month: M1, employeeId: id, day, code });
    await Promise.all([
      MA("SaveNavetteEntry", cell("MCP-A1", "SITE-01", 3, "ABS")),
      MA("SaveNavetteEntry", cell("MCP-A1", "SITE-01", 4, "P/ABS")),
      MB("SaveNavetteBulk", "SITE-01", M1, [5, 6].map((d) => cell("MCP-B3", "SITE-01", d, "P/CGE"))),
      MB("SaveNavetteBulk", "SITE-MB", M1, [10, 11, 12].map((d) => cell("MCP-B1", "SITE-MB", d, "CGE"))),
    ]);
    await converge("navette", { keys: ["navette"] });
    await MB("SaveNavetteEntry", cell("MCP-A1", "SITE-01", 3, "")); // cleared on the other poste
    await Promise.all([MA("ApplyNavetteToPeriod", "SITE-01", M1), MB("ApplyNavetteToPeriod", "SITE-MB", M1)]);
    const [d] = await converge("navette appliquée", { keys: ["navette", "periodEmployees", "payroll"] });
    const rows = d.navette.map(([, l]) => l);
    assert.ok(rows.some((l) => l.includes("MCP-A1") && l.includes('"P/ABS"') && !l.includes('["3"')), JSON.stringify(rows));
    const half = await Promise.all(["A", "B"].map(async (s) => (await periodRow(s, M1, "MCP-A1"))?.halfDay || false));
    assert.deepEqual(half, [true, true], "demi-journée P/ABS");
    const csv = await Promise.all([MA("ExportNavetteCSV", "SITE-01", M1), MB("ExportNavetteCSV", "SITE-01", M1)]);
    assert.equal(sha(csv[0]), sha(csv[1]), "export navette différent");
  }));

  it("s6 leaves: recorded on A, edited on B, one deleted", withShots("mcp-leaves", async () => {
    await Promise.all([
      MA("SaveEmployeeLeave", { employeeId: "MCP-A1", leaveType: "conge_paye", startDate: "2026-11-16", endDate: "2026-11-18", days: 3, status: "approved", note: "mcp-a" }),
      MB("SaveEmployeeLeave", { employeeId: "MCP-B1", leaveType: "conge_paye", startDate: "2026-11-23", endDate: "2026-11-23", days: 1, status: "approved", note: "mcp-gone" }),
    ]);
    await converge("congés", { keys: ["leaves"] });
    const onB = (await MB("ListEmployeeLeaves", "MCP-A1")).find((l) => l.note === "mcp-a");
    await MB("SaveEmployeeLeave", { ...onB, endDate: "2026-11-19", days: 4, note: "mcp-a par B" });
    const gone = (await MA("ListEmployeeLeaves", "MCP-B1")).find((l) => l.note === "mcp-gone");
    await MA("DeleteEmployeeLeave", gone.id);
    const [d] = await converge("congé modifié et congé supprimé", { keys: ["leaves"] });
    const notes = d.leaves.map(([, l]) => JSON.parse(l));
    assert.ok(notes.some((l) => l.note === "mcp-a par B" && l.days === 4), JSON.stringify(notes));
    assert.ok(!notes.some((l) => l.note === "mcp-gone"));
  }));

  it("s7 conflicts: same field within a second, last writer wins on both", withShots("mcp-lww", async () => {
    const [ea, eb] = await Promise.all([employee("A", "MCP-B3"), employee("B", "MCP-B3")]);
    await MA("SaveEmployee", { ...ea, jobTitle: "LWW A (ancien)" });
    await sleep(300);
    await MB("SaveEmployee", { ...eb, jobTitle: "LWW B (récent)" });
    const cell = { siteId: "SITE-01", month: M1, employeeId: "MCP-B3", day: 9 };
    await MB("SaveNavetteEntry", { ...cell, code: "MAL" });
    await sleep(300);
    await MA("SaveNavetteEntry", { ...cell, code: "ABS" });
    const [sa, sb] = await Promise.all([MA("GetCompanySettings"), MB("GetCompanySettings")]);
    await Promise.all([MA("SaveCompanySettings", { ...sa, city: "Tanger A" }), MB("SaveCompanySettings", { ...sb, city: "Tanger B" })]);
    const [d] = await converge("conflits", { keys: ["employees", "navette", "settings"] });
    assert.equal(employeesOf(d)["MCP-B3"].jobTitle, "LWW B (récent)");
    assert.ok(d.navette.some(([, l]) => l.includes("MCP-B3") && l.includes('["9","ABS"]')), "case 9 : ABS (plus récent) attendu");
    assert.ok(["Tanger A", "Tanger B"].includes(JSON.parse(d.settings[0][1]).city));
  }));

  it("s8 templates and employee documents (PDF and PNG) from both", withShots("mcp-docs", async () => {
    const [model] = (await MB("ListDocumentTemplates")).templates;
    await MB("SaveDocumentTemplate", { ...model, id: "perso_mcp1", title: "Modèle MCP", body: model.body + "<p>MCP</p>", builtin: false, modified: false });
    await converge("modèle créé", { keys: ["templates"] });
    const t = (await MA("ListDocumentTemplates")).templates.find((x) => x.id === "perso_mcp1");
    await MA("SaveDocumentTemplate", { ...t, title: "Modèle MCP (par A)" });
    const [d] = await converge("modèle modifié", { keys: ["templates"] });
    assert.ok(d.templates.some(([, l]) => l.includes("Modèle MCP (par A)")));

    const png = noisyPNG(64, 64, 7);
    const [docA, docB] = await Promise.all([
      MA("UploadEmployeeDocument", "MCP-A1", "contrat.pdf", "Contrat", tinyPDF),
      MB("UploadEmployeeDocument", "MCP-B1", "badge.png", "", png),
    ]);
    const sameDocs = async (what, check) => waitFor(what, async () => {
      const lists = await Promise.all(["A", "B"].map(async (s) => {
        const all = [];
        for (const id of ["MCP-A1", "MCP-B1"]) all.push(...(await P[s].reader.callMethod("ListEmployeeDocuments", id)));
        return all.filter((x) => !x.deleted).map((x) => `${x.id}|${x.employeeId}|${x.fileName}|${x.label || ""}|${x.sha256}|${x.size}`).sort();
      }));
      return JSON.stringify(lists[0]) === JSON.stringify(lists[1]) && check(lists[0]) ? lists[0] : null;
    }, slow);
    await sameDocs("documents reçus de l'autre poste", (l) => l.length === 2);
    const contents = await Promise.all([P.B.reader.callMethod("GetEmployeeDocument", docA.id), P.A.reader.callMethod("GetEmployeeDocument", docB.id)]);
    assert.equal(sha(contents[0].content.replace(/^data:[^,]*,/, "")), sha(tinyPDF), "contenu PDF reçu par B");
    assert.equal(sha(contents[1].content.replace(/^data:[^,]*,/, "")), sha(png), "contenu PNG reçu par A");
    await MB("RenameEmployeeDocument", docA.id, "contrat-signe.pdf", "Contrat signé");
    await MA("DeleteEmployeeDocument", docB.id);
    const final = await sameDocs("document renommé et document supprimé", (l) => l.length === 1 && l[0].includes("contrat-signe.pdf|Contrat signé"));
    assert.equal(final.length, 1);
    await converge("après documents");
  }));

  it("s9 months: close on B, reopen on A, edit, close again; next month created then deleted", withShots("mcp-close", async () => {
    await MB("ClosePeriod", M1);
    const [d1] = await converge("mois clôturé par B", { keys: ["periods", "periodEmployees", "payroll"] });
    assert.ok(d1.periods.some(([, l]) => l.startsWith(`${M1}|closed|`)), JSON.stringify(d1.periods));
    const closedTotals = d1.payroll.map(([, l]) => l).join("\n");
    await assert.rejects(MA("SavePeriodEmployee", M1, { ...(await periodRow("A", M1, "MCP-A3")), advanceCentimes: 1000 }), /clôtur|closed|ferm/i);
    await MA("ReopenPeriod", M1);
    await converge("mois rouvert par A", { keys: ["periods"] });
    await MB("SavePeriodEmployee", M1, { ...(await periodRow("B", M1, "MCP-A3")), items: [{ code: "3010", label: "Prime de rendement", kind: "gain", amountCentimes: 25000, taxable: true }] }); // a gross-mode fiche ignores overtime hours
    const [d15] = await converge("prime de B dans le mois rouvert", { keys: ["periodEmployees", "payroll"] });
    const editedTotals = d15.payroll.map(([, l]) => l).join("\n");
    assert.notEqual(editedTotals, closedTotals, "prime de B sans effet sur la paie");
    await MA("ClosePeriod", M1);
    const [d2] = await converge("mois clôturé à nouveau", { keys: ["periods", "periodEmployees", "payroll"] });
    assert.equal(d2.payroll.map(([, l]) => l).join("\n"), editedTotals, "mois reclôturé sans les prime de B");
    await MB("CreatePeriod", { period: M2, copyFrom: M1 });
    await converge("mois suivant créé", { keys: ["periods", "periodEmployees"] });
    await MA("DeletePeriod", M2);
    const [d3] = await converge("mois suivant supprimé", { keys: ["periods", "periodEmployees", "payroll"] });
    assert.ok(!d3.periods.some(([, l]) => l.startsWith(`${M2}|`)));
  }));

  it("s10 relay restarted while both postes write through MCP: queued, then caught up", withShots("mcp-relay-restart", async () => {
    const restart = relay.restart({ downMs: 6000 });
    await sleep(1500);
    const [e1, e2] = await Promise.all([employee("A", "MCP-A1"), employee("B", "MCP-B1")]);
    await Promise.all([
      MA("SaveEmployee", { ...e1, jobTitle: "Pendant la coupure (A)" }),
      MB("SaveEmployee", { ...e2, jobTitle: "Pendant la coupure (B)" }),
      MA("CreateEmployee", newEmployee("MCP-OUT1", "SITE-MA")),
      MB("CreateEmployee", newEmployee("MCP-OUT2", "SITE-MB")),
    ]);
    relay = await restart; // a new handle: after() must stop the running relay
    await Promise.all([online(P.A.read, "A"), online(P.B.read, "B")]);
    const [d] = await converge("rattrapage après redémarrage du relais", { keys: ["employees"] });
    const byId = employeesOf(d);
    assert.equal(byId["MCP-A1"].jobTitle, "Pendant la coupure (A)");
    assert.equal(byId["MCP-B1"].jobTitle, "Pendant la coupure (B)");
    assert.ok(byId["MCP-OUT1"] && byId["MCP-OUT2"]);
  }));

  it("s11 B stopped while A writes through MCP; restarted, MCP refused until signed in, then caught up", withShots("mcp-restart-b", async () => {
    await b.stop();
    await MA("CreatePeriod", { period: M2, copyFrom: M1 });
    await MA("SaveEmployee", { ...(await employee("A", "MCP-A3")), jobTitle: "Pendant l'arrêt de B" });
    await MA("SaveNavetteEntry", { siteId: "SITE-MA", month: M2, employeeId: "MCP-A3", day: 2, code: "P/MAL" });
    b = await startInstance("mcp-b", { dataDir: b.dataDir, env: P.B.env });
    ub = await b.open();
    await ub.ready();
    bindViews("B", b);
    // The MCP server comes back with its stored settings (HTTPS, port, CA) but nobody is signed in.
    const refused = await waitFor("MCP de B de retour", async () => {
      try {
        await P.B.reader.call("list_sites");
        return "accepté";
      } catch (error) {
        return error.toolError ? error.toolError : null;
      }
    }, { timeout: 60000, interval: 500 });
    assert.match(refused, /aucune session|connectez-vous/i);
    await ub.loginApi(UB);
    await online(P.B.read, "B");
    const [d] = await converge("B a rattrapé", { keys: ["employees", "periods", "periodEmployees", "navette", "payroll"] });
    assert.equal(employeesOf(d)["MCP-A3"].jobTitle, "Pendant l'arrêt de B");
    assert.ok(d.periods.some(([, l]) => /^2026-12\|(open|draft)\|/.test(l)), JSON.stringify(d.periods));
  }));

  it("s12 hourly and daily pay, « Aucun » rest day and the seniority default once both postes said hello", withShots("mcp-pay-modes", async () => {
    for (const side of ["A", "B"]) {
      await waitFor(`paie à l'heure / journée autorisée sur ${side}`, async () => {
        const st = await P[side].reader.callMethod("HourlyPayStatus", true);
        return !st.blocked && !st.dailyBlocked ? st : null;
      }, { timeout: 300000, interval: 2000 });
    }
    await Promise.all([
      MA("CreateEmployee", newEmployee("MCP-H1", "SITE-01", { hourlyPaid: true, hourlyRateCentimes: 2500, hoursWorked: 150 })),
      MB("CreateEmployee", newEmployee("MCP-D1", "SITE-MB", { dailyPaid: true, dailyRateCentimes: 30000, restDay: "AUC" })),
    ]);
    const a3 = await employee("B", "MCP-A3");
    await MB("SaveEmployee", { ...a3, seniorityMode: "off" });
    const s = await MA("GetCompanySettings");
    await MA("SaveCompanySettingsEdit", s, { ...s, seniorityBonusOff: !s.seniorityBonusOff });
    await converge("modes de paie", { keys: ["employees", "settings"] });
    await MB("CreatePeriod", { period: M3, copyFrom: "" });
    await MA("SaveNavetteEntry", { siteId: "SITE-MB", month: M3, employeeId: "MCP-D1", day: 4, code: "P/ABS" });
    await MB("ApplyNavetteToPeriod", "SITE-MB", M3);
    const [d] = await converge("mois des modes de paie", { keys: ["employees", "settings", "periods", "periodEmployees", "navette", "payroll"] });
    const byId = employeesOf(d);
    assert.ok(byId["MCP-H1"].hourlyPaid && byId["MCP-D1"].dailyPaid && byId["MCP-D1"].restDay === "AUC", JSON.stringify([byId["MCP-H1"], byId["MCP-D1"]]));
    assert.equal(byId["MCP-A3"].seniorityMode, "off");
    for (const [site, id] of [["SITE-01", "MCP-H1"], ["SITE-MB", "MCP-D1"], ["SITE-MA", "MCP-A3"], ["SITE-01", "MCP-B3"]]) {
      const lines = await Promise.all(["A", "B"].map((side) => line(side, M3, site, id)));
      assert.ok(lines[0] && lines[0].gross > 0, `${id} absent ou brut nul : ${JSON.stringify(lines[0])}`);
      assert.deepEqual([lines[1].gross, lines[1].netPay, lines[1].incomeTax, lines[1].employerCost], [lines[0].gross, lines[0].netPay, lines[0].incomeTax, lines[0].employerCost], `${id} diffère entre A et B`);
    }
  }));

  it("s13 MCP security: keys, scopes, transport and confined files", withShots("mcp-security", async () => {
    const { port, caPath } = P.A;
    const ca = readFileSync(caPath);
    const ping = { jsonrpc: "2.0", id: 1, method: "tools/list", params: {} };
    assert.equal((await rawPost({ port, ca, body: ping })).status, 401, "sans clé");
    assert.equal((await rawPost({ port, ca, secret: "rxp_invalide0000000000", body: ping })).status, 401, "clé invalide");
    assert.equal((await rawPost({ port, ca, secret: P.A.secrets.reader, body: ping, headers: { Origin: "https://evil.example" } })).status, 403, "Origin");
    assert.equal((await rawPost({ port, ca, secret: P.A.secrets.reader, body: ping, host: "evil.example:80" })).status, 403, "Host");
    // TLS only: plain HTTP refused, and a client without the instance's CA cannot connect.
    const plain = await rawPost({ port, secret: P.A.secrets.reader, body: ping, plain: true }).catch((e) => ({ status: 0, body: e.message }));
    assert.notEqual(plain.status, 200, "HTTP en clair accepté");
    await assert.rejects(rawPost({ port, ca: undefined, secret: P.A.secrets.reader, body: ping }), /certificate|self.signed|issuer/i);
    // A revoked key is refused at once.
    const temp = await ua.call("CreateMCPKey", { name: "temporaire", scopes: ["read"], siteIds: [], expiresInDays: 0 });
    assert.equal((await rawPost({ port, ca, secret: temp.secret, body: ping })).status, 200);
    await ua.call("RevokeMCPKey", temp.key.id);
    assert.equal((await rawPost({ port, ca, secret: temp.secret, body: ping })).status, 401, "clé révoquée");
    // Read key: no write or manage tool, and calling one fails.
    const readTools = (await P.A.reader.tools()).map((t) => t.name);
    for (const tool of ["save_employee", "create_employee", "delete_employee", "close_period", "save_company_settings", "upload_employee_document", "sql_query"]) {
      assert.ok(!readTools.includes(tool), `${tool} visible pour la clé lecture`);
    }
    await assert.rejects(P.A.reader.call("save_employee", { employee: newEmployee("MCP-RO", "SITE-01") }));
    await assert.rejects(P.A.writer.call("close_period", { period: M3 }), "clé écriture : clôture refusée");
    await assert.rejects(P.A.writer.call("delete_employee", { id: "MCP-A1" }));
    assert.ok(await employee("A", "MCP-A1"), "MCP-A1 supprimé par une clé sans gestion");
    // Admin accounts are window-only; a manager account can be made and narrowed.
    await assert.rejects(MA("CreateUser", { username: "mcp.admin2", displayName: "X", password: "Mcp-Admin!2026-ok", role: "admin", allowedModules: [], siteIds: [] }), /fenêtre|administrateur/i);
    await MA("CreateUser", { username: "mcp.gest", displayName: "Gestion MCP", password: "Mcp-Gest!2026-ok", role: "manager", allowedModules: ["employees"], siteIds: [] });
    const gest = (await MA("ListUsers")).find((u) => u.username === "mcp.gest");
    await MA("SetUserPermissions", gest.id, ["employees", "payroll"], ["SITE-01"]);
    const admin = (await MA("ListUsers")).find((u) => u.username === UA.username);
    await assert.rejects(MA("SetUserPermissions", admin.id, ["employees"], ["SITE-01"]), /fenêtre|administrateur/i);
    await MA("DeleteUser", gest.id);
    // Files: only inside the MCP exports / imports folders.
    const who = await P.A.admin.call("mcp_whoami");
    const outside = join(RUN_DIR, "mcp-outside");
    mkdirSync(outside, { recursive: true });
    for (const path of ["../evil.csv", join(outside, "evil.csv"), "/tmp/evil.csv", "sous/../../evil.csv"]) {
      await assert.rejects(P.A.admin.call("export_employees_csv", { savePaths: [path] }), /chemin refusé|invalide|dossier/i, path);
    }
    symlinkSync(join(outside, "lien.csv"), join(who.exportsDir, "lien.csv"));
    await assert.rejects(P.A.admin.call("export_employees_csv", { savePaths: ["lien.csv"] }), /chemin refusé/i);
    await assert.rejects(P.A.admin.call("import_employees_csv", { openPaths: ["/etc/hosts"] }), /chemin refusé/i);
    assert.ok(!existsSync(join(outside, "evil.csv")) && !existsSync(join(outside, "lien.csv")) && !existsSync("/tmp/evil.csv"), "fichier écrit hors du dossier MCP");
    rmSync(join(who.exportsDir, "lien.csv"));
    // Exports of both postes are byte-identical once converged.
    await converge("avant les exports");
    const files = [];
    for (const side of ["A", "B"]) {
      const me = await P[side].admin.call("mcp_whoami");
      const count = await P[side].admin.call("export_employees_csv", { savePaths: ["salaries.csv"] });
      assert.ok(count > 5, `${side}: ${count} salariés exportés`);
      files.push(readFileSync(join(me.exportsDir, "salaries.csv"), "utf8"));
    }
    assert.equal(sha(files[0]), sha(files[1]), "export salariés différent entre A et B");
  }));

  it("s14 final: full dumps equal, nothing quarantined, every MCP call accounted for", withShots("mcp-final", async () => {
    await converge("état final");
    const calls = ["A", "B"].flatMap((s) => ["admin", "reader", "writer"].map((k) => `${s}/${k}=${P[s][k].stats.calls} (429 : ${P[s][k].stats.retried429})`));
    console.log(`  appels MCP : ${calls.join(", ")}`);
  }));
});
