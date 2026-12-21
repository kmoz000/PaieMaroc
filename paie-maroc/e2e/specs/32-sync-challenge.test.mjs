// Scenario 9 ter: a demanding sync run. Three postes in one group through the
// local relay (wrangler dev --local, never the production relay): concurrent
// edits on the same records, document models with large logos, deletes, an
// offline poste catching up, a relay restart, large batches, a poste joining
// with its own data, live updates of an open screen, removal of a site and of
// a member. Every step ends with the postes converging on the same data.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { deflateSync, crc32 } from "node:zlib";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";

const MONTH = "2026-10";
const slow = { timeout: 90000, interval: 1000 };
let relay, a, b, c, ua, ub, uc;
const state = {};

/** Noisy RGB PNG (does not compress): a logo far above one relay event. */
function noisyPNG(width, height, seed) {
  let x = seed >>> 0 || 1;
  const raw = Buffer.alloc((width * 3 + 1) * height);
  for (let i = 0; i < raw.length; i++) {
    if (i % (width * 3 + 1) === 0) continue; // filter byte 0
    x ^= x << 13; x ^= x >>> 17; x ^= x << 5; x >>>= 0;
    raw[i] = x & 0xff;
  }
  const chunk = (type, data) => {
    const len = Buffer.alloc(4); len.writeUInt32BE(data.length);
    const body = Buffer.concat([Buffer.from(type), data]);
    const crc = Buffer.alloc(4); crc.writeUInt32BE(crc32(body) >>> 0);
    return Buffer.concat([len, body, crc]);
  };
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0); ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; ihdr[9] = 2; // 8-bit RGB
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0)),
  ]).toString("base64");
}

const employees = (view) => allPages(view, "ListEmployees");
const employee = async (view, id) => (await view.call("ListEmployees", "", id, 1)).items.find((e) => e.id === id);
const pick = (e) => [e.id, e.firstName, e.lastName, e.jobTitle, e.siteId, e.grossCentimes, e.exitDate || ""].join("|");

/** What every poste of the group must agree on, one reader per key. */
const READERS = {
  employees: async (view) => (await employees(view)).map(pick).sort(),
  sites: async (view) => (await view.call("ListSites")).map((s) => `${s.id}|${s.name}|${s.enabled}|${(s.logo || "").length}`).sort(),
  // Open months only: closed months are not sent to a poste that joins later
  // (relaySeed, « Closed periods stay local »); see the report.
  periods: async (view) => (await view.call("ListPeriods")).filter((p) => p.status !== "closed").map((p) => `${p.period}|${p.status}`).sort(),
  city: async (view) => (await view.call("GetCompanySettings")).city,
  letterhead: async (view) => {
    const l = await view.call("GetLetterhead");
    return `${l.tagline}|${(l.logoPng || "").length}`;
  },
  templates: async (view) => (await view.call("ListDocumentTemplates")).templates
    .filter((t) => !t.builtin || t.modified).map((t) => `${t.id}|${t.title}|${t.body.length}`).sort(),
  identities: async (view) => Object.entries((await view.call("GetSiteIdentities")) || {})
    .map(([id, i]) => `${id}|${i.legalName}|${(i.letterhead?.logoPng || "").length}`).sort(),
  navette: async (view) => (await view.call("ListNavette", "", MONTH)).map((r) => `${r.siteId}|${r.employeeId}|${JSON.stringify(r.days)}`).sort(),
};
const ALL = Object.keys(READERS);

async function fingerprint(view, keys) {
  const values = await Promise.all(keys.map((key) => READERS[key](view)));
  return Object.fromEntries(keys.map((key, i) => [key, values[i]]));
}

/** Sync state of a poste, for failure messages. */
async function syncState(view) {
  const s = await view.call("RelayStatus").catch((error) => ({ state: error.message }));
  return `[${view.instance.name}] state=${s.state} seq=${s.lastSeq}/${s.headSeq} pending=${s.pending} skipped=${s.skipped} lastError=${s.lastError || ""}`;
}

/** Waits until every view reports the same values for keys; returns them. */
async function converged(what, views, keys = ALL, options = slow) {
  let last;
  try {
    return await waitFor(what, async () => {
      const prints = await Promise.all(views.map((view) => fingerprint(view, keys)));
      last = prints;
      const ref = JSON.stringify(prints[0]);
      return prints.every((p) => JSON.stringify(p) === ref) ? prints[0] : null;
    }, options);
  } catch (error) {
    if (last) {
      for (const key of keys) {
        const values = last.map((p) => JSON.stringify(p[key]));
        if (values.some((v) => v !== values[0])) {
          const diff = values.map((v, i) => {
            const mine = new Set(last[i][key] instanceof Array ? last[i][key] : [last[i][key]]);
            const other = last[(i + 1) % last.length][key];
            const extra = [...mine].filter((x) => !(other instanceof Array ? other : [other]).includes(x));
            return `[${views[i].instance.name}] ${extra.slice(0, 5).join(" ; ").slice(0, 500)}`;
          });
          error.message += `\n  divergence ${key}:\n    ` + diff.join("\n    ");
        }
      }
    }
    error.message += "\n  " + (await Promise.all(views.map(syncState))).join("\n  ");
    throw error;
  }
}

async function online(view, what) {
  await waitFor(`${what} en ligne`, async () => (await view.call("RelayStatus")).state === "online", { timeout: 120000, interval: 1000 });
}

const periodEmployees = async (view) => (await allPages(view, "ListPeriodEmployees", MONTH));

/** Stops a poste (app and PostgreSQL) and starts it again on the same data: a real outage. */
async function restartPoste(instance, during) {
  await instance.stop();
  if (during) await during();
  const again = await startInstance(instance.name, { dataDir: instance.dataDir });
  const view = await again.open();
  await view.ready();
  await view.loginApi(ADMIN);
  return [again, view];
}

describe("sync challenge: three postes, conflicts, outages, large data", () => {
  before(async () => {
    try {
      relay = await startRelay();
      [a, b, c] = await Promise.all([startInstance("chal-a"), startInstance("chal-b"), startInstance("chal-c")]);
      [ua, ub, uc] = await Promise.all([a.open(), b.open(), c.open()]);
      for (const view of [ua, ub, uc]) {
        await view.ready();
        await view.loginApi(ADMIN);
      }
      await ua.call("LoadDemoData", 20);
      await uc.call("LoadDemoData", 3);
      // Document models set before the group exists must reach the postes that join.
      const letterhead = await ua.call("GetLetterhead");
      state.smallLogo = await ua.call("NormalizeLetterheadImage", noisyPNG(120, 60, 11));
      await ua.call("SaveLetterhead", { ...letterhead, tagline: "Avant le groupe", logoPng: state.smallLogo });
      const [model] = (await ua.call("ListDocumentTemplates")).templates;
      await ua.call("SaveDocumentTemplate", { ...model, id: "perso_avant", title: "Modèle d'avant le groupe", builtin: false, modified: false });
      await ua.call("SaveSiteIdentity", "SITE-01", { legalName: "Siège Avant SARL", city: "Rabat" });
    } catch (error) {
      console.error("préparation du défi :", error);
      throw error;
    }
  });
  after(async () => {
    await a?.stop();
    await b?.stop();
    await c?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("c1 A creates the group, B joins empty and receives everything", withShots("chal-join", async () => {
    await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe défi", instanceLabel: "Siège A" });
    await online(ua, "A");
    state.token = (await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 1 })).token;
    await ub.call("RelayJoin", { token: state.token, instanceLabel: "Agence B" });
    await online(ub, "B");
    const print = await converged("données de A reçues par B", [ua, ub], ["employees", "sites", "periods", "city", "navette"]);
    assert.equal(print.employees.length, 20);
    // Document models and site identities existing before the group was created.
    await converged("modèles de documents de A reçus par B", [ua, ub], ["letterhead", "templates", "identities"], { timeout: 30000, interval: 1000 });
  }));

  it("c2 an open screen on B follows A's edits without a reload", withShots("chal-live", async () => {
    await ub.reload();
    await ub.page.waitForSelector(".sidebar nav button");
    await ub.nav("Collaborateurs");
    const [first] = (await ua.call("ListEmployees", "", "", 1)).items;
    await ua.call("SaveEmployee", { ...first, id: "LIVE-0001", lastName: "Endirect", firstName: "Nadia", cin: "", cnss: "", rib: "", personUid: "" });
    await waitFor("salarié reçu par la base de B", async () => Boolean(await employee(ub, "LIVE-0001")), slow);
    await waitFor("liste des collaborateurs de B à jour sans rechargement", async () =>
      ub.page.evaluate(() => document.body.innerText.includes("Endirect")), { timeout: 20000, interval: 500 });
    assert.deepEqual(ub.errors(), []);
  }));

  it("c3 simultaneous edits of the same records converge", withShots("chal-conflicts", async () => {
    const roster = (await periodEmployees(ua)).slice(0, 4);
    const ids = roster.map((e) => e.id);
    const site = roster[0].siteId || "SITE-01";
    for (let round = 0; round < 5; round++) {
      await Promise.all(ids.flatMap((id) => [ua, ub].map(async (view, side) => {
        const current = await employee(view, id);
        await view.call("SaveEmployee", { ...current, jobTitle: `Poste ${round}-${side ? "B" : "A"}` });
      })));
      const [settingsA, settingsB] = await Promise.all([ua.call("GetCompanySettings"), ub.call("GetCompanySettings")]);
      await Promise.all([
        ua.call("SaveCompanySettings", { ...settingsA, city: `Ville A${round}` }),
        ub.call("SaveCompanySettings", { ...settingsB, city: `Ville B${round}` }),
        ua.call("SaveNavetteBulk", site, MONTH, [{ siteId: site, month: MONTH, employeeId: ids[0], day: 3, code: round % 2 ? "MAL" : "CP" }]),
        ub.call("SaveNavetteBulk", site, MONTH, [{ siteId: site, month: MONTH, employeeId: ids[0], day: 3, code: round % 2 ? "CP" : "MAL" }]),
      ]);
    }
    const print = await converged("A et B d'accord après des modifications simultanées", [ua, ub], ["employees", "city", "navette"]);
    // The value kept is one of the two last writes, never an older one.
    for (const id of ids) {
      const kept = print.employees.find((line) => line.startsWith(id + "|"));
      assert.match(kept, /Poste 4-[AB]/, kept);
    }
    assert.match(print.city, /Ville [AB]4/);
  }));

  it("c4 months and leaves travel both ways, deletes included", withShots("chal-periods", async () => {
    await ua.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    await waitFor("mois 2026-11 reçu par B", async () => (await ub.call("ListPeriods")).some((p) => p.period === "2026-11"), slow);
    const target = (await periodEmployees(ub))[1].id;
    const leave = await ub.call("SaveEmployeeLeave", {
      employeeId: target, leaveType: "conge_paye", startDate: "2026-10-12", endDate: "2026-10-14", days: 3, status: "approved", note: "défi",
    });
    await waitFor("congé reçu par A", async () => (await ua.call("ListEmployeeLeaves", target)).some((l) => l.note === "défi"), slow);
    await ub.call("DeleteEmployeeLeave", leave.id);
    await waitFor("suppression du congé reçue par A", async () => !(await ua.call("ListEmployeeLeaves", target)).some((l) => l.note === "défi"), slow);
    await converged("mois identiques", [ua, ub], ["periods"]);
  }));

  it("c5 letterhead with a large logo, templates, site logo and site identity", withShots("chal-documents", async () => {
    const logo = await ua.call("NormalizeLetterheadImage", noisyPNG(560, 280, 7));
    assert.ok(logo.length > 200000, `logo normalisé ${logo.length} octets`);
    state.logo = logo;
    const letterhead = await ua.call("GetLetterhead");
    await ua.call("SaveLetterhead", { ...letterhead, logoPng: logo, tagline: "Défi synchro" });
    await waitFor("en-tête et grand logo reçus par B", async () => {
      const got = await ub.call("GetLetterhead");
      return got.tagline === "Défi synchro" && got.logoPng === logo;
    }, slow);
    const [model] = (await ub.call("ListDocumentTemplates")).templates;
    await ub.call("SaveDocumentTemplate", { ...model, id: "perso_defi_b", title: "Modèle défi B", body: model.body + "<p>Ajout B</p>".repeat(200), builtin: false, modified: false });
    await waitFor("modèle reçu par A", async () => (await ua.call("ListDocumentTemplates")).templates.some((t) => t.title === "Modèle défi B"), slow);
    await ub.call("SetSiteLogo", "SITE-01", noisyPNG(128, 128, 3));
    await waitFor("logo du site reçu par A", async () => ((await ua.call("ListSites")).find((s) => s.id === "SITE-01")?.logo || "").length > 0, slow);
    await converged("A et B d'accord sur les modèles et les sites", [ua, ub], ["letterhead", "templates", "sites"]);
  }));

  it("c5b a site's own identity and letterhead logo (Sites › identité)", withShots("chal-identity", async () => {
    const letterhead = await ua.call("GetLetterhead");
    await ua.call("SaveSiteIdentity", "SITE-01", { legalName: "Filiale Défi SARL", city: "Agadir", letterhead: { ...letterhead, logoPng: state.logo, tagline: "Filiale" } });
    await waitFor("identité légale du site reçue par B", async () => {
      const got = (await ub.call("GetSiteIdentities"))["SITE-01"];
      return got?.legalName === "Filiale Défi SARL" && got?.letterhead?.logoPng === state.logo;
    }, { timeout: 60000, interval: 1000 });
  }));

  it("c6 deletes, and a delete racing an edit, converge", withShots("chal-deletes", async () => {
    // Employees with payslips cannot be deleted (exit date instead): two new ones.
    const [model] = (await ua.call("ListEmployees", "", "", 1)).items;
    const [gone, raced] = ["DEL-0001", "DEL-0002"];
    for (const id of [gone, raced]) await ua.call("SaveEmployee", { ...model, id, lastName: `Supprime${id.slice(-1)}`, cin: "", cnss: "", rib: "", personUid: "" });
    await waitFor("nouveaux salariés reçus par B", async () => Boolean(await employee(ub, raced)), slow);
    await ua.call("DeleteEmployee", gone);
    await waitFor("suppression reçue par B", async () => !(await employee(ub, gone)), slow);
    const onB = await employee(ub, raced);
    await Promise.all([ua.call("DeleteEmployee", raced), ub.call("SaveEmployee", { ...onB, jobTitle: "Modifié pendant la suppression" })]);
    await converged("A et B d'accord après une suppression concurrente", [ua, ub], ["employees"]);
  }));

  it("c7 a poste that was switched off catches up and publishes what it did before", withShots("chal-offline", async () => {
    // B edits, then is switched off before (or while) sending; A works meanwhile.
    const mine = (await employees(ub)).slice(8, 13);
    for (const e of mine) await ub.call("SaveEmployee", { ...e, lastName: `Horsligne${e.id.replace(/\W/g, "")}` });
    [b, ub] = await restartPoste(b, async () => {
      for (const e of (await employees(ua)).slice(0, 30)) await ua.call("SaveEmployee", { ...e, jobTitle: `Pendant l'arrêt de B ${e.id}` });
    });
    await online(ub, "B");
    const print = await converged("A et B d'accord après le retour de B", [ua, ub], ["employees", "navette"]);
    for (const e of mine) assert.ok(print.employees.some((line) => line.includes(`Horsligne${e.id.replace(/\W/g, "")}`)), e.id);
  }));

  it("c8 the relay restarts; edits made while it is down are delivered", withShots("chal-restart", async () => {
    await relay.stop();
    const [first] = (await ua.call("ListEmployees", "", "", 1)).items;
    await ua.call("SaveEmployee", { ...first, jobTitle: "Pendant la panne" });
    const onB = (await employees(ub))[2];
    await ub.call("SaveEmployee", { ...onB, jobTitle: "Pendant la panne B" });
    relay = await relay.restart({ downMs: 3000 });
    await Promise.all([online(ua, "A"), online(ub, "B")]);
    const print = await converged("A et B d'accord après le redémarrage du relais", [ua, ub], ["employees"]);
    assert.ok(print.employees.some((line) => line.includes("Pendant la panne B")));
    assert.ok(print.employees.some((line) => line.includes("Pendant la panne|")));
  }));

  it("c9 large batches: 250 new employees and a full month of navette", withShots("chal-large", async () => {
    const [model] = (await ua.call("ListEmployees", "", "", 1)).items;
    await ua.page.evaluate(async (base) => {
      for (let i = 0; i < 250; i++) {
        const id = `BULK-${String(i).padStart(4, "0")}`;
        await window.go.main.App.SaveEmployee({ ...base, id, firstName: "Lot", lastName: `Masse${i}`, cin: "", cnss: "", rib: "", personUid: "" });
      }
    }, model);
    const roster = (await periodEmployees(ua)).filter((e) => !e.id.startsWith("BULK-"));
    const bySite = new Map();
    for (const e of roster) bySite.set(e.siteId || "SITE-01", [...(bySite.get(e.siteId || "SITE-01") || []), e]);
    for (const [site, list] of bySite) {
      const entries = list.flatMap((e) => Array.from({ length: 31 }, (_, d) => ({ siteId: site, month: MONTH, employeeId: e.id, day: d + 1, code: d % 7 === 0 ? "CP" : "P" })));
      await ua.call("SaveNavetteBulk", site, MONTH, entries);
    }
    const started = Date.now();
    const print = await converged("A et B d'accord après les gros lots", [ua, ub], ["employees", "navette"], { timeout: 300000, interval: 2000 });
    assert.equal(print.employees.filter((line) => line.startsWith("BULK-")).length, 250);
    state.largeMs = Date.now() - started;
  }));

  it("c10 C joins with its own data (migrate) while the group is busy", withShots("chal-join-c", async () => {
    await uc.call("SaveEmployee", {
      id: "C-LOCAL-1", firstName: "Karim", lastName: "Poste C", daysWorked: 26, grossCentimes: 700000, siteId: "SITE-01", hireDate: "2025-03-01", jobTitle: "Agent",
    });
    const busy = (async () => {
      for (const e of (await employees(ua)).slice(0, 10)) await ua.call("SaveEmployee", { ...e, jobTitle: "Pendant l'adhésion de C" });
    })();
    await uc.call("RelayJoin", { token: state.token, instanceLabel: "Agence C", mode: "migrate", targetSiteId: "", targetSiteName: "Agence C Fès" });
    await waitFor("migration de C terminée", async () => {
      const join = (await uc.call("RelayStatus")).join;
      if (join?.error) throw new Error(join.error);
      return join?.phase === "done";
    }, slow);
    await busy;
    await online(uc, "C");
    const print = await converged("A, B et C d'accord", [ua, ub, uc], ["employees", "sites", "periods", "city", "navette", "letterhead", "templates"], { timeout: 300000, interval: 2000 });
    assert.ok(print.employees.some((line) => line.startsWith("C-LOCAL-1|")));
  }));

  it("c11 a site created then removed disappears everywhere", withShots("chal-site", async () => {
    await ua.call("SaveSite", { id: "SITE-07", name: "Annexe éphémère", address: "Rue du test", enabled: true });
    await waitFor("site reçu par B et C", async () =>
      (await Promise.all([ub, uc].map((v) => v.call("ListSites")))).every((sites) => sites.some((s) => s.id === "SITE-07")), slow);
    await ua.call("DeleteSite", "SITE-07");
    await waitFor("site supprimé chez B et C", async () =>
      (await Promise.all([ub, uc].map((v) => v.call("ListSites")))).every((sites) => !sites.some((s) => s.id === "SITE-07")), slow);
    await converged("A, B et C d'accord après la suppression du site", [ua, ub, uc], ["sites"]);
  }));

  it("c12 a removed member stops receiving; the others keep syncing", withShots("chal-revoke", async () => {
    const member = (await ua.call("RelayMembers")).find((m) => m.label === "Agence C");
    await ua.call("RelayRevokeMember", member.kid);
    await waitFor("C révoqué", async () => (await uc.call("RelayStatus")).state === "revoked", slow);
    const [first] = (await ua.call("ListEmployees", "", "", 1)).items;
    await ua.call("SaveEmployee", { ...first, jobTitle: "Après le retrait de C" });
    await waitFor("B reçoit encore", async () => (await employee(ub, first.id))?.jobTitle === "Après le retrait de C", slow);
    await new Promise((r) => setTimeout(r, 5000));
    assert.notEqual((await employee(uc, first.id))?.jobTitle, "Après le retrait de C");
    await converged("A et B d'accord à la fin", [ua, ub], ALL);
    console.log(`  gros lots livrés en ${state.largeMs} ms`);
  }));
});
