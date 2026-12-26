// Helpers of the sync matrix specs (33-sync-matrix-*): a full deterministic
// dump of what a poste shows through its bindings, the projection of the
// Siège's dump on a branch's sites, and a convergence check that waits for
// quiescence (every poste online, nothing pending, at the head of the chain)
// and then for the dumps to stay equal over a window of several seconds, so a
// transient equal moment in the middle of a stream never passes for
// convergence.
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { deflateSync, crc32 } from "node:zlib";
import assert from "node:assert/strict";
import { ADMIN, startInstance, waitFor } from "./harness.mjs";
import { allPages, reminderComparable } from "./data.mjs";

export const slow = { timeout: 180000, interval: 1000 };
export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

/** Noisy RGB PNG (does not compress), base64. */
export function noisyPNG(width, height, seed) {
  let x = seed >>> 0 || 1;
  const raw = Buffer.alloc((width * 3 + 1) * height);
  for (let i = 0; i < raw.length; i++) {
    if (i % (width * 3 + 1) === 0) continue;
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
  ihdr[8] = 8; ihdr[9] = 2;
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", ihdr), chunk("IDAT", deflateSync(raw)), chunk("IEND", Buffer.alloc(0)),
  ]).toString("base64");
}

/** Content hash of an image or long text (a length alone misses a badly reassembled blob). */
export const digest = (value) => (value ? `${createHash("sha256").update(String(value)).digest("hex").slice(0, 16)}:${String(value).length}` : "");

/** JSON with sorted keys, empty values dropped (omitempty on one side, "" on the other). */
export function canon(value) {
  const norm = (v) => {
    if (Array.isArray(v)) return v.map(norm);
    if (v && typeof v === "object") {
      const out = {};
      for (const key of Object.keys(v).sort()) {
        const n = norm(v[key]);
        if (n === undefined || n === null || n === "" || (Array.isArray(n) && n.length === 0) || (typeof n === "object" && !Array.isArray(n) && Object.keys(n).length === 0)) continue;
        out[key] = n;
      }
      return out;
    }
    return v;
  };
  return JSON.stringify(norm(value));
}

const omit = (object, keys) => Object.fromEntries(Object.entries(object || {}).filter(([k]) => !keys.includes(k)));

// Poste-local fields: never synchronised by design (relay/PROTOCOL.md, site.save
// carries no token, no local flag, no sync status).
const SITE_LOCAL = ["isLocal", "syncEndpoint", "syncToken", "useWireGuard", "lastSyncAt", "lastSyncStatus", "tokenCheckedAt", "tokenCheckStatus", "hasSyncToken"];

function hashLetterhead(l) {
  if (!l) return l;
  return {
    ...l,
    logoPng: digest(l.logoPng),
    stampPng: digest(l.stampPng),
    signatories: (l.signatories || []).map((s) => ({ ...s, imagePng: digest(s.imagePng) })),
  };
}

/**
 * Full dump of a poste: one section per synced entity, each line tagged with
 * its site (null: common to the group). Errors are kept as values so that a
 * refused read is compared too.
 */
export async function dump(view, { months } = {}) {
  const out = {};
  const section = async (name, read) => {
    try {
      out[name] = await read();
    } catch (error) {
      out[name] = [[null, `ERREUR ${String(error.message).split("\n")[0].slice(0, 200)}`]];
    }
  };
  const employees = await allPages(view, "ListEmployees").catch(() => []);
  const siteOf = new Map(employees.map((e) => [e.id, e.siteId || ""]));
  await section("employees", async () => employees.map((e) => [e.siteId || "", canon(omit(e, ["photo", "photoThumb", "hasPhoto"]))]));
  await section("photos", async () => {
    if (!employees.length) return [];
    const thumbs = (await view.call("GetEmployeePhotoThumbs", employees.map((e) => e.id))) || {};
    return Object.entries(thumbs).filter(([, v]) => v).map(([id, v]) => [siteOf.get(id) ?? "?", `${id}|${digest(v)}`]);
  });
  await section("sites", async () => (await view.call("ListSites")).map((s) => [s.id, canon({ ...omit(s, SITE_LOCAL), logo: digest(s.logo) })]));
  await section("identities", async () => Object.entries((await view.call("GetSiteIdentities")) || {})
    .map(([id, i]) => [null, `${id}|${canon({ ...i, letterhead: hashLetterhead(i.letterhead) })}`]));
  await section("letterhead", async () => [[null, canon(hashLetterhead(await view.call("GetLetterhead")))]]);
  await section("templates", async () => (await view.call("ListDocumentTemplates")).templates
    .filter((t) => !t.builtin || t.modified).map((t) => [null, canon({ ...omit(t, ["updatedAt"]), body: digest(t.body) })]));
  await section("settings", async () => [[null, canon(await view.call("GetCompanySettings"))]]);
  await section("matriculeScheme", async () => [[null, canon(omit(await view.call("GetMatriculeScheme"), ["installationCode"]))]]);
  const periods = await view.call("ListPeriods").catch(() => []);
  await section("periods", async () => periods.map((p) => [null, `${p.period}|${p.status}|${p.status === "closed" ? p.closedAt : ""}`]));
  const wanted = months || periods.map((p) => p.period);
  await section("periodEmployees", async () => {
    const lines = [];
    for (const period of wanted) {
      if (!periods.some((p) => p.period === period)) continue;
      for (const e of await allPages(view, "ListPeriodEmployees", period)) lines.push([e.siteId || "", `${period}|${canon(omit(e, ["photo", "photoThumb", "hasPhoto"]))}`]);
    }
    return lines;
  });
  await section("payroll", async () => {
    const lines = [];
    const sites = [...new Set(employees.map((e) => e.siteId || ""))].filter(Boolean).sort();
    for (const period of wanted) {
      if (!periods.some((p) => p.period === period)) continue;
      for (const site of sites) {
        const r = await view.call("CalculatePeriod", period, site);
        lines.push([site, `${period}|${site}|n=${r.employeeCount}|brut=${r.grossTotal}|net=${r.netTotal}|ir=${r.incomeTaxTotal}|cout=${r.employerCostTotal}`]);
      }
    }
    return lines;
  });
  await section("navette", async () => {
    const lines = [];
    for (const period of wanted) {
      if (!periods.some((p) => p.period === period)) continue;
      for (const r of await view.call("ListNavette", "", period)) {
        const days = Object.entries(r.days || {}).filter(([, code]) => code).sort(([a], [b]) => Number(a) - Number(b));
        if (days.length) lines.push([r.siteId || "", `${period}|${r.siteId}|${r.employeeId}|${JSON.stringify(days)}`]);
      }
    }
    return lines;
  });
  await section("leaves", async () => (await view.call("ListEmployeeLeaves", "")).map((l) => [siteOf.get(l.employeeId) ?? "?", canon(omit(l, ["id", "createdAt", "updatedAt"]))]));
  await section("talents", async () => {
    const list = [];
    let cursor = "";
    for (let guard = 0; guard < 50; guard++) {
      const page = await view.call("ListTalents", cursor, "", "", "", 500);
      list.push(...(page.items || []));
      if (!page.nextCursor) break;
      cursor = page.nextCursor;
    }
    const lines = [];
    for (const t of list) {
      lines.push([t.siteId || "", canon(omit(t, ["createdAt"]))]);
      const onboarding = await view.call("GetTalentOnboarding", t.id).catch(() => null);
      if (onboarding?.steps?.length) lines.push([t.siteId || "", `onboarding|${t.id}|${canon(omit(onboarding, ["updatedAt"]))}`]);
    }
    return lines;
  });
  await section("punches", async () => {
    const page = await view.call("ListAttendancePunches", { from: "2026-01-01", to: "2027-12-31", employeeId: "", deviceId: 0, query: "", cursor: 0, limit: 1000 });
    return (page.items || []).map((p) => [siteOf.get(p.employeeId) ?? "?", `${p.employeeId}|${p.occurredAt}|${p.direction}|${p.note || ""}|${p.edited}`]);
  });
  await section("reminders", async () => ((await view.call("ListAnnualReminders", "ALL")).items || [])
    .filter((r) => reminderComparable(r.dueDate))
    .map((r) => [r.siteId || "", `${r.employeeId}|${r.kind}|${r.year}|${r.dueDate}|${r.snoozedUntil || ""}`]));
  for (const key of Object.keys(out)) out[key] = out[key].map(([site, line]) => [site, line]).sort((x, y) => (x[1] < y[1] ? -1 : x[1] > y[1] ? 1 : 0));
  return out;
}

/** Sections whose lines are scoped by site (the others are common to the group). */
const SITE_SCOPED = ["employees", "photos", "periodEmployees", "payroll", "navette", "leaves", "talents", "punches", "reminders", "sites"];

/**
 * What a member covering `sites` must hold, from an all-sites dump: site lines
 * of its sites only, common sections whole. `ignoreSites` drops site records a
 * fresh poste always has locally (its own SITE-01).
 */
export function project(full, sites, { ignoreSites = ["SITE-01"] } = {}) {
  const out = {};
  for (const [key, lines] of Object.entries(full)) {
    out[key] = SITE_SCOPED.includes(key) ? lines.filter(([site]) => sites.includes(site)) : lines;
    if (key === "sites") out[key] = out[key].filter(([site]) => !ignoreSites.includes(site));
  }
  return out;
}

export function withoutSites(d, ignore = ["SITE-01"]) {
  return { ...d, sites: d.sites.filter(([site]) => !ignore.includes(site)) };
}

const flat = (d, keys) => Object.fromEntries((keys || Object.keys(d)).map((k) => [k, d[k].map(([, line]) => line)]));

/** Lines of a in key that b lacks (first few), for failure messages. */
function diffLines(a, b, key, max = 4) {
  const other = new Set((b[key] || []).map(([, l]) => l));
  return (a[key] || []).map(([, l]) => l).filter((l) => !other.has(l)).slice(0, max).map((l) => l.slice(0, 400));
}

export async function syncState(view) {
  const s = await view.call("RelayStatus").catch((error) => ({ state: error.message }));
  return `[${view.instance.name}] state=${s.state} enabled=${s.enabled} seq=${s.lastSeq}/${s.headSeq} pending=${s.pending} skipped=${s.skipped} lastError=${s.lastError || ""}`;
}

/** Last lines of a poste's app.log mentioning sync (for bug reports). */
export function logTail(view, lines = 12) {
  try {
    return readFileSync(view.instance.logFile, "utf8").split("\n").filter((l) => /relay|sync|synchro|ERR|error|erreur/i.test(l)).slice(-lines).join("\n    ");
  } catch {
    return "";
  }
}

/**
 * Waits for quiescence and convergence, then checks it holds: every poste
 * online, sync enabled, nothing pending, at the relay head; every poste's dump
 * equal to its expected value (`expect(view, dumps)`: default, equal to the
 * first poste's), unchanged over `stableMs` (at least 3 samples). Returns the
 * dumps. `keys` restricts the compared sections; `shape(view, dump)` adjusts
 * a dump before comparing (e.g. drop a branch's own local SITE-01).
 * `pairShape(dump, i, j)`: every pair of postes compared, each dump shaped for
 * that pair (dump of poste i as compared with poste j), instead of `expect`.
 */
export async function settle(what, views, { keys, expect, shape, pairShape, stableMs = 8000, timeout = 240000, months } = {}) {
  const deadline = Date.now() + timeout;
  let last, lastStates, stableSince = 0, stableRef = "", samples = 0, skipped0;
  const states = async () => Promise.all(views.map((v) => v.call("RelayStatus").catch(() => null)));
  skipped0 = (await states()).map((s) => s?.skipped ?? 0);
  while (Date.now() < deadline) {
    lastStates = await states();
    const quiet = lastStates.every((s) => s && s.enabled && s.state === "online" && !s.pending && s.lastSeq >= s.headSeq)
      && lastStates.every((s) => s.headSeq === lastStates[0].headSeq);
    if (!quiet) {
      stableSince = 0;
      await sleep(1000);
      continue;
    }
    const dumps = await Promise.all(views.map(async (v) => (shape ? shape(v, await dump(v, { months })) : dump(v, { months }))));
    last = dumps;
    const expected = expect ? views.map((v, i) => expect(v, dumps, i)) : dumps.map(() => dumps[0]);
    const same = (a, b) => JSON.stringify(flat(a, keys)) === JSON.stringify(flat(b, keys));
    const equal = pairShape
      ? dumps.every((d, i) => dumps.every((e, j) => j <= i || same(pairShape(d, i, j), pairShape(e, j, i))))
      : dumps.every((d, i) => same(d, expected[i]));
    const fp = JSON.stringify(dumps.map((d) => flat(d, keys))) + JSON.stringify(lastStates.map((s) => s.headSeq));
    if (!equal) {
      stableSince = 0;
      await sleep(1000);
      continue;
    }
    if (!stableSince || fp !== stableRef) {
      stableSince = Date.now();
      stableRef = fp;
      samples = 1;
    } else {
      samples++;
      if (Date.now() - stableSince >= stableMs && samples >= 3) {
        const grew = lastStates.map((s, i) => (s.skipped || 0) - skipped0[i]);
        assert.ok(grew.every((g) => g === 0), `${what}: événements ignorés pendant la convergence ${JSON.stringify(grew)}`);
        return dumps;
      }
    }
    await sleep(1500);
  }
  // Failure: name the diverging sections and each poste's state.
  let message = `convergence non atteinte : ${what}`;
  if (last) {
    const expected = expect ? views.map((v, i) => expect(v, last, i)) : last.map(() => last[0]);
    for (const key of keys || Object.keys(last[0])) {
      for (let i = 0; i < views.length; i++) {
        // With pairShape: poste i against the first poste, both shaped for that pair.
        const [mine, ref] = pairShape ? [pairShape(last[i], i, 0), pairShape(last[0], 0, i)] : [last[i], expected[i]];
        if (JSON.stringify(flat(mine, [key])) === JSON.stringify(flat(ref, [key]))) continue;
        message += `\n  ${key} [${views[i].instance.name}] en trop : ${JSON.stringify(diffLines(mine, ref, key))}`;
        message += `\n  ${key} [${views[i].instance.name}] manquant : ${JSON.stringify(diffLines(ref, mine, key))}`;
      }
    }
  } else {
    message += " (jamais au repos)";
  }
  message += "\n  " + (await Promise.all(views.map(syncState))).join("\n  ");
  for (const v of views) message += `\n  log ${v.instance.name}:\n    ${logTail(v)}`;
  console.error(message); // at once: the spec reporter prints failures only at the end
  throw new Error(message);
}

export async function online(view, what = view.instance.name) {
  await waitFor(`${what} en ligne`, async () => (await view.call("RelayStatus")).state === "online", { timeout: 120000, interval: 1000 });
}

/** Waits for a join (RelayJoin with a mode) to finish; throws its error. */
export async function joinDone(view) {
  return waitFor(`adhésion de ${view.instance.name} terminée`, async () => {
    const s = await view.call("RelayStatus");
    if (s.join?.error) throw new Error(s.join.error);
    if (!s.join) return s.configured && s.state === "online" ? s : null;
    return s.join.phase === "done" ? s.join : null;
  }, slow);
}

/** Starts a poste, opens a page, waits for the database and signs in (creating its admin). */
export async function poste(name, user = ADMIN, options = {}) {
  const instance = await startInstance(name, options);
  const view = await instance.open();
  await view.ready();
  await view.loginApi(user);
  return [instance, view];
}

/** Stops a poste and starts it again on the same data (a real outage), signed in again. */
export async function restartPoste(instance, user = ADMIN, { during, kill = false, env } = {}) {
  if (kill) await instance.kill();
  else await instance.stop();
  if (during) await during();
  const again = await startInstance(instance.name, { dataDir: instance.dataDir, env });
  const view = await again.open();
  await view.ready();
  await view.loginApi(user);
  return [again, view];
}

export const employeeById = async (view, id) => (await allPages(view, "ListEmployees")).find((e) => e.id === id);

/** A minimal employee of a site (no CIN/CNSS/RIB: no uniqueness collisions). */
export const newEmployee = (id, siteId, extra = {}) => ({
  id, firstName: "Test", lastName: id.replace(/\W/g, ""), daysWorked: 26, grossCentimes: 650000, siteId,
  hireDate: "2024-01-02", jobTitle: "Agent", ...extra,
});

/** Admin accounts per poste (local accounts: no cross-poste session kick). */
export const adminOf = (name) => ({ ...ADMIN, username: `e2e.${name.replace(/\W/g, "").toLowerCase()}`, displayName: `Admin ${name}` });

