// Produces the fixture of one released version (run by `run.sh fixtures <v>`,
// E2E_BIN = that version built from its tag): a data dir as a poste of that
// version leaves it — company, users, 3 sites and a closed year (the version's
// own seeder), an open month with navette and a changed pay, a modified
// document template, letterhead, settings, leaves, and a sync group on the
// local relay (cursor, membership) — plus what that version reads from it
// (expected.json.gz). The relay is gone when the fixture is used: the poste
// keeps its group and cursor and shows the relay as unreachable.
import { spawnSync } from "node:child_process";
import { mkdirSync, openSync, readFileSync, readdirSync, rmSync, writeFileSync, writeSync, closeSync, statSync } from "node:fs";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import { PG_BIN, closeBrowser, startInstance, waitFor } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { noisyPNG, online } from "../lib/sync-matrix.mjs";
import { CLOSED_MONTH, FIXTURES, FIXTURE_ADMIN, FIXTURE_MANAGER, OPEN_MONTH, bankExports, companyForExports, snapshot } from "./lib.mjs";

const version = process.argv[2];
const seederBin = process.env.E2E_SEEDER;
if (!version || !seederBin) throw new Error("usage: E2E_SEEDER=… node fixture.mjs <version>");

let app, relay;
try {
  app = await startInstance(`fixture-${version}`);
  const ui = await app.open();
  await ui.ready();
  await ui.loginApi(FIXTURE_ADMIN);
  const seeded = spawnSync(seederBin, ["-data", app.dataDir, "year", "-year", "2026"], { encoding: "utf8", timeout: 600000 });
  if (seeded.status !== 0) throw new Error(`seeder year: ${seeded.stderr || seeded.stdout}`);
  await ui.reload();
  await ui.loginApi(FIXTURE_ADMIN);

  await ui.call("ReopenPeriod", OPEN_MONTH);
  const staff = (await ui.call("ListPeriodEmployees", OPEN_MONTH, "", "", 50)).items;
  if (staff.length < 6) throw new Error(`${OPEN_MONTH}: ${staff.length} salariés`);
  const days = [["P", 1], ["ABS", 2], ["CGE", 3], ["MAL", 4], ["P", 7], ["CGS", 8]];
  for (const [i, e] of staff.slice(0, 4).entries()) {
    for (const [code, day] of days.slice(0, 3 + i)) {
      await ui.call("SaveNavetteEntry", { siteId: e.siteId || "SITE-01", month: OPEN_MONTH, employeeId: e.id, day, code });
    }
  }
  const changed = { ...staff[4], grossCentimes: (staff[4].grossCentimes || 600000) + 12345 };
  await ui.call("SavePeriodEmployee", OPEN_MONTH, changed);
  await ui.call("CreateUser", { ...FIXTURE_MANAGER, siteIds: [staff[0].siteId || "SITE-01"] });
  const settings = await ui.call("GetCompanySettings");
  await ui.call("SaveCompanySettings", { ...settings, address: `${settings.address || "Adresse"} — fixture ${version}` });
  const { templates } = await ui.call("ListDocumentTemplates");
  const template = templates.find((t) => t.builtin && /attestation/i.test(`${t.id} ${t.name}`)) || templates.find((t) => t.builtin);
  await ui.call("SaveDocumentTemplate", { ...template, body: `${template.body}\n<p>Clause ajoutée par la fixture ${version}.</p>` });
  // Images: letterhead logo, stamp and signature, a site logo and identity, an employee photo.
  const letterhead = await ui.call("GetLetterhead");
  const [logo, stamp, signature] = await Promise.all([[400, 200, 1], [200, 200, 2], [300, 120, 3]]
    .map(([w, h, seed]) => ui.call("NormalizeLetterheadImage", noisyPNG(w, h, seed))));
  await ui.call("SaveLetterhead", { ...letterhead, footerText: `Pied de page fixture ${version}`, logoPng: logo, stampPng: stamp,
    signatories: [{ id: "sig-dg", name: "Directeur", title: "DG", imagePng: signature }] });
  const site = staff[0].siteId || "SITE-01";
  await ui.call("SetSiteLogo", site, noisyPNG(128, 128, 4));
  await ui.call("SaveSiteIdentity", site, { legalName: `Site fixture ${version} SARL`, city: "Agadir", letterhead: { ...letterhead, logoPng: logo, tagline: "Site" } });
  await ui.call("SetEmployeePhoto", staff[0].id, noisyPNG(240, 240, 5));
  await ui.call("SaveTalent", { kind: "stagiaire", status: "active", firstName: "Stagiaire", lastName: "Fixture", siteId: site });
  await ui.call("SaveAttendancePunch", { id: 0, employeeId: staff[1].id, deviceId: 0, occurredAt: "2026-12-07T08:01:00Z", direction: "entry", verification: "manual", note: "fixture", reason: "Oubli de pointage" });
  // One approved leave on the first employee without an absence those days.
  let leaveSaved = false;
  for (const e of staff.slice(5)) {
    try {
      await ui.call("SaveEmployeeLeave", { employeeId: e.id, leaveType: "conge_paye", startDate: "2026-12-21", endDate: "2026-12-22", days: 2, status: "approved", note: "fixture" });
      leaveSaved = true;
      break;
    } catch (error) {
      if (!/chevauche/.test(error.message)) throw error;
    }
  }
  if (!leaveSaved) throw new Error("aucun salarié libre pour le congé de la fixture");

  // Sync state: a group on the local relay, at its head, then the relay goes away.
  relay = await startRelay({ name: `fixture-relay-${version}` });
  await ui.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: `Fixture ${version}`, instanceLabel: `Poste ${version}` });
  await online(ui, version);
  await waitFor("poste à la tête du relais", async () => {
    const s = await ui.call("RelayStatus");
    return s.headSeq > 0 && s.lastSeq >= s.headSeq && !s.pending;
  }, { timeout: 240000, interval: 1000 });
  await ui.call("RelaySetEnabled", false); // as a poste left with sync paused
  await relay.stop();
  relay = null;

  // Exports must be reproducible before they can be compared after an upgrade.
  const company = await companyForExports(ui);
  const first = await bankExports(ui, app, [CLOSED_MONTH], company);
  await new Promise((r) => setTimeout(r, 1500));
  const second = await bankExports(ui, app, [CLOSED_MONTH], company);
  for (const [key, value] of Object.entries(first)) {
    if (value.sha256 !== second[key].sha256) throw new Error(`export ${key} non reproductible (normalisation insuffisante)`);
  }
  const expected = { version, generatedAt: new Date().toISOString(), authState: await ui.call("GetAuthState").then((s) => ({ setupRequired: !!s.setupRequired })), ...(await snapshot(ui, app)) };
  for (const value of Object.values(expected.exports)) delete value.file;
  if (Object.values(expected.exports).some((v) => v.error)) console.error("fixture: export en erreur:", JSON.stringify(expected.exports));
  await app.stop();

  mkdirSync(FIXTURES, { recursive: true });
  writeFileSync(join(FIXTURES, `${version}.expected.json.gz`), gzipSync(JSON.stringify(expected), { level: 9 }));
  // The data dir as the poste left it (cluster stopped cleanly), minus logs,
  // the version's own pre-upgrade backups and snapshots.
  pruneWal(join(app.dataDir, "postgres", "pgdata"));
  const check = spawnSync(join(PG_BIN, "pg_ctl"), ["-D", join(app.dataDir, "postgres", "pgdata"), "-o", `-p ${50000 + Math.floor(Math.random() * 9000)} -c listen_addresses=''`, "-w", "-t", "60", "-l", "/dev/null", "start"], { encoding: "utf8" });
  if (check.status !== 0) throw new Error(`cluster élagué illisible: ${check.stderr || check.stdout}`);
  spawnSync(join(PG_BIN, "pg_ctl"), ["-D", join(app.dataDir, "postgres", "pgdata"), "-m", "fast", "-w", "stop"], { encoding: "utf8" });
  pruneWal(join(app.dataDir, "postgres", "pgdata"));
  const tar = spawnSync("/usr/bin/tar", ["-cJf", join(FIXTURES, `${version}.tar.xz`),
    "--exclude", "./postgres/pgdata/log", "--exclude", "./postgres/pgdata/postmaster.pid", "--exclude", "./postgres/pgdata/postmaster.opts",
    "--exclude", "./sauvegardes-mises-a-jour", "--exclude", "./telemetry", "--exclude", "./snapshots", "--exclude", "*.log", "-C", app.dataDir, "."], { encoding: "utf8", env: { ...process.env, XZ_OPT: "-9" } });
  if (tar.status !== 0) throw new Error(`tar: ${tar.stderr}`);
  console.log(`fixture ${version}: employees=${expected.dump.employees.length} periods=${expected.dump.periods.length} lastSeq=${expected.relay.lastSeq}`);
} finally {
  await relay?.stop().catch(() => {});
  await app?.stop().catch(() => {});
  await closeBrowser();
  if (app) rmSync(app.root, { recursive: true, force: true });
}

/**
 * Keeps only the WAL segment of the last (shutdown) checkpoint and zeroes it
 * past that point: the other segments are recycled files of old WAL that
 * PostgreSQL never reads after a clean stop (pg_control state 1 =
 * shut down), and would triple the fixture's size.
 */
function pruneWal(pgdata) {
  const control = readFileSync(join(pgdata, "global", "pg_control"));
  if (control.readInt32LE(16) !== 1) throw new Error("cluster non arrêté proprement (pg_control)");
  const redo = control.readBigUInt64LE(40);
  const tli = control.readUInt32LE(48);
  const walDir = join(pgdata, "pg_wal");
  const segSize = statSync(join(walDir, readdirSync(walDir).find((f) => /^[0-9A-F]{24}$/.test(f)))).size;
  const hex = (n) => n.toString(16).toUpperCase().padStart(8, "0");
  const keep = hex(tli) + hex(Number(redo >> 32n)) + hex(Math.floor(Number(redo & 0xffffffffn) / segSize));
  if (!readdirSync(walDir).includes(keep)) throw new Error(`segment WAL ${keep} absent`);
  for (const f of readdirSync(walDir)) if (/^[0-9A-F]{24}$/.test(f) && f !== keep) rmSync(join(walDir, f));
  const from = (Math.floor(Number(redo % BigInt(segSize)) / 8192) + 2) * 8192;
  const fd = openSync(join(walDir, keep), "r+");
  writeSync(fd, Buffer.alloc(segSize - from), 0, segSize - from, from);
  closeSync(fd);
}
