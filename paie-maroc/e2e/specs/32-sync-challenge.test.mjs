// Scenario 9 ter: a demanding sync run. Three postes in one group through the
// local relay (wrangler dev --local, never the production relay): concurrent
// edits on the same records, document models with large logos, deletes, an
// offline poste catching up, a relay restart, large batches, a poste joining
// with its own data, live updates of an open screen, removal of a site and of
// a member, closed months for the postes that join, edits made while sync is
// off, and one session per user across the group. Every step ends with the
// postes converging on the same data.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { deflateSync, crc32 } from "node:zlib";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages } from "../lib/data.mjs";

const MONTH = "2026-10";
// Each poste signs in with its own administrator (local accounts: one session
// per group account only, c13).
const ADMIN_B = { ...ADMIN, username: "e2e.admin.b", displayName: "Admin B" };
const ADMIN_C = { ...ADMIN, username: "e2e.admin.c", displayName: "Admin C" };
const ADMIN_D = { ...ADMIN, username: "e2e.admin.d", displayName: "Admin D" };
const KICKED = { username: "e2e.kick", displayName: "Kick E2E", password: "E2e-Kick!2026-secure", role: "admin" };
const LOCAL_TWIN = { username: "e2e.local.twin", displayName: "Local homonyme", password: "E2e-Local!2026-secure", role: "admin" };
const slow = { timeout: 90000, interval: 1000 };
let relay, a, b, c, d, ua, ub, uc, ud;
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
  // Closed months included: they reach the postes that join later (relaySeed).
  periods: async (view) => (await view.call("ListPeriods")).map((p) => `${p.period}|${p.status}|${p.status === "closed" ? p.closedAt : ""}`).sort(),
  // The frozen pays of the closed months, identical on every poste.
  closedPays: async (view) => {
    const closed = (await view.call("ListPeriods")).filter((p) => p.status === "closed").map((p) => p.period);
    const lines = [];
    for (const period of closed) {
      for (const e of await allPages(view, "ListPeriodEmployees", period)) lines.push(`${period}|${e.id}|${e.siteId}|${e.grossCentimes}|${e.daysWorked}`);
    }
    return lines.sort();
  },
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
async function restartPoste(instance, during, user = ADMIN) {
  await instance.stop();
  if (during) await during();
  const again = await startInstance(instance.name, { dataDir: instance.dataDir });
  const view = await again.open();
  await view.ready();
  await view.loginApi(user);
  return [again, view];
}

describe("sync challenge: three postes, conflicts, outages, large data", () => {
  before(async () => {
    try {
      relay = await startRelay();
      [a, b, c] = await Promise.all([startInstance("chal-a"), startInstance("chal-b"), startInstance("chal-c")]);
      [ua, ub, uc] = await Promise.all([a.open(), b.open(), c.open()]);
      for (const [view, user] of [[ua, ADMIN], [ub, ADMIN_B], [uc, ADMIN_C]]) {
        await view.ready();
        await view.loginApi(user);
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
    await d?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("c1 A creates the group, B joins empty and receives everything", withShots("chal-join", async () => {
    await ua.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe défi", instanceLabel: "Siège A" });
    await online(ua, "A");
    state.token = (await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 1 })).token;
    await ub.call("RelayJoin", { token: state.token, instanceLabel: "Agence B" });
    await online(ub, "B");
    const print = await converged("données de A reçues par B", [ua, ub], ["employees", "sites", "periods", "closedPays", "city", "navette"]);
    assert.equal(print.employees.length, 20);
    // Closed months (demo data: two) reach the poste that joined, closed and read-only.
    const closed = print.periods.filter((line) => line.includes("|closed|"));
    assert.ok(closed.length >= 2, print.periods.join(" ; "));
    assert.ok(print.closedPays.length >= 20, `bulletins figés reçus : ${print.closedPays.length}`);
    const month = closed[0].split("|")[0];
    const [frozen] = await allPages(ub, "ListPeriodEmployees", month);
    assert.match(await ub.callError("SavePeriodEmployee", month, { ...frozen, daysWorked: 1 }), /clôtur/i);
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

  it("c3b the same template and the same leave edited on two postes at once converge", withShots("chal-same-model", async () => {
    const [model] = (await ua.call("ListDocumentTemplates")).templates;
    await ua.call("SaveDocumentTemplate", { ...model, id: "perso_concurrent", title: "Concurrent 0", builtin: false, modified: false });
    await waitFor("modèle reçu par B", async () => (await ub.call("ListDocumentTemplates")).templates.some((t) => t.id === "perso_concurrent"), slow);
    const target = (await periodEmployees(ua))[2].id;
    await ua.call("SaveEmployeeLeave", {
      employeeId: target, leaveType: "conge_paye", startDate: "2026-10-20", endDate: "2026-10-21", days: 2, status: "approved", note: "concurrent 0",
    });
    const leaveOf = async (view) => (await view.call("ListEmployeeLeaves", target)).find((l) => (l.note || "").startsWith("concurrent"));
    await waitFor("congé reçu par B", async () => Boolean(await leaveOf(ub)), slow);
    for (let round = 1; round <= 3; round++) {
      const [ta, tb] = await Promise.all([ua, ub].map(async (v) => (await v.call("ListDocumentTemplates")).templates.find((t) => t.id === "perso_concurrent")));
      const [la, lb] = await Promise.all([ua, ub].map(leaveOf));
      await Promise.all([
        ua.call("SaveDocumentTemplate", { ...ta, title: `Concurrent ${round}-A` }),
        ub.call("SaveDocumentTemplate", { ...tb, title: `Concurrent ${round}-B` }),
        ua.call("SaveEmployeeLeave", { ...la, note: `concurrent ${round}-A` }),
        ub.call("SaveEmployeeLeave", { ...lb, note: `concurrent ${round}-B` }),
      ]);
    }
    const both = async (view) => {
      const template = (await view.call("ListDocumentTemplates")).templates.find((t) => t.id === "perso_concurrent");
      const leaves = (await view.call("ListEmployeeLeaves", target)).filter((l) => (l.note || "").startsWith("concurrent"));
      return JSON.stringify([template?.title, leaves.map((l) => `${l.startDate}|${l.endDate}|${l.note}`)]);
    };
    const kept = await waitFor("même modèle et même congé sur A et B", async () => {
      const [x, y] = await Promise.all([ua, ub].map(both));
      return x === y ? JSON.parse(x) : null;
    }, slow);
    assert.match(kept[0], /^Concurrent 3-[AB]$/);
    assert.equal(kept[1].length, 1, kept[1].join(" ; "));
    assert.match(kept[1][0], /concurrent 3-[AB]$/);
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
    // B edits the last names, then is switched off before (or while) sending;
    // A then edits the job titles of the SAME employees (newer saves of the
    // same records, another field): field-level merge keeps both edits.
    // B's sync is off while it edits, so A cannot have B's edits yet.
    const mine = (await employees(ub)).slice(8, 13);
    await ub.call("RelaySetEnabled", false);
    for (const e of mine) await ub.call("SaveEmployee", { ...e, lastName: `Horsligne${e.id.replace(/\W/g, "")}` });
    [b, ub] = await restartPoste(b, async () => {
      for (const e of mine) {
        const onA = await employee(ua, e.id);
        await ua.call("SaveEmployee", { ...onA, jobTitle: `Pendant l'arrêt de B ${e.id}` });
      }
    }, ADMIN_B);
    await ub.call("RelaySetEnabled", true);
    await online(ub, "B");
    const print = await converged("A et B d'accord après le retour de B", [ua, ub], ["employees", "navette"]);
    for (const e of mine) {
      const line = print.employees.find((l) => l.startsWith(`${e.id}|`));
      assert.ok(line?.includes(`Horsligne${e.id.replace(/\W/g, "")}`), `nom de B perdu : ${line}`);
      assert.ok(line?.includes(`Pendant l'arrêt de B ${e.id}`), `intitulé de A perdu : ${line}`);
    }
  }));

  it("c7b a stale form saves only the field the user changed", withShots("chal-stale-form", async () => {
    // B opens a fiche; A changes the salary and B receives it; B, from its
    // form loaded before, changes only the phone.
    // Full-list lookups: the prefix search of employee() can return another id first.
    const byId = async (view, id) => (await employees(view)).find((e) => e.id === id);
    const loaded = (await employees(ub))[15];
    // The salary field the fiche keeps (the gross follows the base salary when there is one).
    const pay = loaded.baseSalaryCentimes ? "baseSalaryCentimes" : "grossCentimes";
    const salary = loaded[pay] + 12345;
    await ua.call("SaveEmployee", { ...(await byId(ua, loaded.id)), [pay]: salary });
    try {
      await waitFor("salaire de A reçu par B", async () => (await byId(ub, loaded.id))?.[pay] === salary, slow);
    } catch (error) {
      error.message += "\n  " + (await Promise.all([ua, ub].map(syncState))).join("\n  ") +
        `\n  A ${JSON.stringify(await byId(ua, loaded.id))}\n  B ${JSON.stringify(await byId(ub, loaded.id))}`;
      throw error;
    }
    await ub.call("SaveEmployeeEdit", loaded, { ...loaded, phone: "0612345678" });
    await waitFor("A et B ont le salaire de A et le téléphone de B", async () => {
      const both = await Promise.all([byId(ua, loaded.id), byId(ub, loaded.id)]);
      return both.every((e) => e?.[pay] === salary && e?.phone === "0612345678");
    }, slow);
  }));

  it("c7c fields emptied in a form reach the other poste", withShots("chal-cleared", async () => {
    // Emptied fields are omitted from the record (omitempty): A clears the
    // phone and sets the children to 0 from its form; B must match.
    const byId = async (view, id) => (await employees(view)).find((e) => e.id === id);
    const id = (await employees(ub))[15].id;
    const before = await byId(ua, id);
    await ua.call("SaveEmployeeEdit", before, { ...before, phone: "0612345678", childrenCount: 2 });
    await waitFor("téléphone et enfants reçus par B", async () => {
      const onB = await byId(ub, id);
      return onB?.phone === "0612345678" && onB?.childrenCount === 2;
    }, slow);
    const loaded = await byId(ua, id);
    await ua.call("SaveEmployeeEdit", loaded, { ...loaded, phone: "", childrenCount: 0 });
    await waitFor("téléphone vidé et 0 enfant sur A et B", async () => {
      const both = await Promise.all([byId(ua, id), byId(ub, id)]);
      return both.every((e) => e && !e.phone && !e.childrenCount);
    }, slow);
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

  it("c8b edits made while sync is off are queued, sent when it is back on; the newer edit wins", withShots("chal-paused", async () => {
    await ub.reload(); // B's page was opened before its restart (c7) signed it in over the API
    await ub.page.waitForSelector(".sidebar nav button");
    await ub.call("RelaySetEnabled", false);
    const list = await employees(ub);
    const [mine, contested] = [list[4], list[5]];
    try {
    await ub.call("SaveEmployee", { ...mine, jobTitle: "Hors synchro B" });
    await ub.call("SaveEmployee", { ...contested, jobTitle: "Hors synchro B ancien" });
    const off = await ub.call("RelayStatus");
    assert.equal(off.enabled, false);
    assert.ok(off.pending >= 2, `en attente : ${off.pending}`);
    // The quiet count in Paramètres › Synchronisation.
    await ub.nav("Paramètres société");
    await ub.page.getByRole("tab", { name: "Synchronisation" }).click();
    await waitFor("compte « modifications en attente »", async () =>
      ub.page.evaluate(() => /\d+ modifications? en attente/.test(document.querySelector(".relay-paused-pending")?.textContent || "")), { timeout: 15000, interval: 500 });
    // A edits the contested record after B: A's edit is the newer one.
    await new Promise((r) => setTimeout(r, 1500));
    await ua.call("SaveEmployee", { ...(await employee(ua, contested.id)), jobTitle: "Siège plus récent" });
    await new Promise((r) => setTimeout(r, 4000));
    assert.notEqual((await employee(ua, mine.id)).jobTitle, "Hors synchro B", "envoyé alors que la synchronisation est coupée");
    await ub.call("RelaySetEnabled", true);
    await online(ub, "B");
    var print = await converged("A et B d'accord après la reprise de B", [ua, ub], ["employees"]);
    } finally {
      if (!(await ub.call("RelayStatus")).enabled) await ub.call("RelaySetEnabled", true); // later steps need B online
    }
    assert.ok(print.employees.some((line) => line.startsWith(`${mine.id}|`) && line.includes("|Hors synchro B|")), "modification hors synchro de B perdue");
    assert.ok(print.employees.some((line) => line.startsWith(`${contested.id}|`) && line.includes("|Siège plus récent|")), "la modification plus ancienne de B a écrasé la plus récente de A");
    assert.equal((await ub.call("RelayStatus")).pending, 0);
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
    const print = await converged("A, B et C d'accord", [ua, ub, uc], ["employees", "sites", "periods", "closedPays", "city", "navette", "letterhead", "templates"], { timeout: 300000, interval: 2000 });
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

  it("c13 one session per group account: signing in on B ends the session on A; local accounts never", withShots("chal-session", async () => {
    // Purely local accounts of the same name on two postes are different
    // people: neither sign-in ends the other.
    for (const view of [ua, ub]) await view.call("CreateUser", { ...LOCAL_TWIN, allowedModules: [], siteIds: [] });
    await ua.call("Logout");
    await ua.call("Login", LOCAL_TWIN.username, LOCAL_TWIN.password);
    await ub.call("Logout");
    await ub.call("Login", LOCAL_TWIN.username, LOCAL_TWIN.password);
    await new Promise((r) => setTimeout(r, 8000)); // well past a sync round trip
    assert.equal((await ua.call("GetAuthState")).authenticated, true, "compte local de A fermé par le compte local homonyme de B");
    assert.equal((await ub.call("GetAuthState")).authenticated, true);
    // A group account: A's administrator creates it on B through the group
    // directory (« Comptes des autres sites ») and has it here too.
    await ua.call("Login", ADMIN.username, ADMIN.password);
    const kidB = (await ub.call("RelayStatus")).kid;
    // B (all sites, like A) is not listed on A's screen, but its published
    // directory is known: the order is refused until B has published it.
    const created = await waitFor("annuaire de B reçu par A", async () => {
      try {
        return await ua.call("RelayUserCommand", { targetKid: kidB, op: "create", username: KICKED.username, displayName: KICKED.displayName,
          role: "admin", enabled: true, paused: false, allowedModules: [], siteIds: [] });
      } catch (error) {
        if (/pas encore publié/.test(String(error?.message || error))) return null;
        throw error;
      }
    }, slow);
    await ua.call("CreateUser", { ...KICKED, allowedModules: [], siteIds: [] });
    // B's acknowledgement comes in the same publication as the new account
    // (with its group identity): from then on A knows it is a group account.
    await waitFor("compte de groupe créé et publié par B", async () => (await ua.call("RelayUserDirectory")).audit
      .some((entry) => entry.commandId === created.commandId && entry.status === "applied"), slow);
    await ua.call("Logout");
    await ua.reload();
    await ua.call("Login", KICKED.username, KICKED.password);
    await ua.reload();
    await ua.page.waitForSelector(".sidebar nav button");
    await new Promise((r) => setTimeout(r, 1500));
    await ub.call("Logout");
    await ub.call("Login", KICKED.username, created.temporaryPassword);
    await waitFor("session de A fermée", async () => {
      const state = await ua.call("GetAuthState");
      return !state.authenticated && state.sessionEnded === "other_poste";
    }, slow);
    await waitFor("écran de connexion de A avec le motif", async () =>
      ua.page.evaluate(() => document.body.innerText.includes("Session ouverte sur un autre poste")), { timeout: 20000, interval: 500 });
    assert.equal((await ub.call("GetAuthState")).authenticated, true, "la session la plus récente (B) reste ouverte");
    // The other postes' administrators are unaffected; back to them for the next steps.
    assert.equal((await uc.call("GetAuthState")).user?.username, ADMIN_C.username);
    await ua.call("Login", ADMIN.username, ADMIN.password);
    await ub.call("Logout");
    await ub.call("Login", ADMIN_B.username, ADMIN_B.password);
    assert.deepEqual(ua.errors().filter((e) => !/connexion requise/i.test(e)), []);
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

  it("c14 a branch member (one site) sees only its site, edits only its site, receives only its site's closed months", withShots("chal-branch", async () => {
    // C (revoked in c12) is stopped to keep the run within memory.
    await c?.stop();
    c = undefined;
    const site = "AGADIR";
    const invite = await ua.call("RelayIssueJoinToken", { role: "admin", sites: [site], maxUses: 1, ttlHours: 1 });
    d = await startInstance("chal-d");
    ud = await d.open();
    await ud.ready();
    await ud.loginApi(ADMIN_D);
    await ud.call("RelayJoin", { token: invite.token, instanceLabel: "Agence D Agadir" });
    await online(ud, "D");
    const mineOnA = (await employees(ua)).filter((e) => e.siteId === site).map(pick).sort();
    assert.ok(mineOnA.length > 0, "aucun salarié d'Agadir chez A");
    await waitFor("salariés d'Agadir reçus par D", async () => JSON.stringify((await employees(ud)).map(pick).sort()) === JSON.stringify(mineOnA), slow);
    const onD = await employees(ud);
    assert.ok(onD.every((e) => e.siteId === site), `D voit d'autres sites : ${[...new Set(onD.map((e) => e.siteId))]}`);
    // Closed months: closed on D with the frozen pays of its site only.
    const closed = (await ua.call("ListPeriods")).filter((p) => p.status === "closed").map((p) => p.period);
    assert.ok(closed.length >= 2, closed.join(","));
    await waitFor("mois clôturés reçus par D", async () => {
      const periods = await ud.call("ListPeriods");
      return closed.every((m) => periods.some((p) => p.period === m && p.status === "closed"));
    }, slow);
    for (const month of closed) {
      const want = (await allPages(ua, "ListPeriodEmployees", month)).filter((e) => e.siteId === site).map((e) => `${e.id}|${e.grossCentimes}`).sort();
      const got = (await allPages(ud, "ListPeriodEmployees", month)).map((e) => `${e.siteId}|${e.id}|${e.grossCentimes}`).sort();
      assert.ok(got.every((line) => line.startsWith(`${site}|`)), `${month} : bulletins d'autres sites chez D`);
      assert.deepEqual(got.map((line) => line.slice(site.length + 1)), want, `${month} : bulletins d'Agadir`);
    }
    // Another site's identity: refused; its own: saved and received by A.
    assert.match(await ud.callError("SaveSiteIdentity", "SIEGE", { legalName: "Prise de contrôle", city: "Agadir" }), /site|autoris/i);
    await ud.call("SaveSiteIdentity", site, { legalName: "Atlas Agadir SARL", city: "Agadir" });
    await waitFor("identité d'Agadir reçue par A", async () => ((await ua.call("GetSiteIdentities")) || {})[site]?.legalName === "Atlas Agadir SARL", slow);
    assert.notEqual(((await ua.call("GetSiteIdentities")) || {}).SIEGE?.legalName, "Prise de contrôle");
    assert.deepEqual(ud.errors().filter((e) => !/connexion requise/i.test(e)), []);
  }));
});
