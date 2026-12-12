// Availability / resilience suite (make e2e-resilience; not in make e2e):
// crashes (kill -9 of the app or of PostgreSQL) in the middle of writes, two
// instances on one data dir, a writer holding locks during a start, read-only
// and full disks, relay outages / latency / flapping / 429, a broken update
// server, and a soak loop with invariants (SOAK_MINUTES, default 5).
// Writes e2e/perf/results/<date>-resilience.{json,md}.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import { generateKeyPairSync } from "node:crypto";
import { appendFileSync, chmodSync, existsSync, mkdirSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { ADMIN, RUN_DIR, closeBrowser, freePort, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { allPages, ribWithKey } from "../lib/data.mjs";
import { Recorder, availableMemoryMB, datasetScale, holdLock, postgresRssMB, rssMB, scaled, seeder } from "../lib/perf.mjs";
import { startRelay } from "../lib/relay.mjs";
import { startProxy } from "../lib/proxy.mjs";

const MONTH = "2026-10";
const memoryAtStart = availableMemoryMB();
const SCALE = datasetScale();
const N = scaled(1000, SCALE);
const SOAK_MINUTES = Number(process.env.SOAK_MINUTES ?? 5);
const rec = new Recorder("resilience");
const outcomes = []; // { scenario, result: "pass" | "fail" | "gap", detail }

function outcome(scenario, result, detail = "") {
  outcomes.push({ scenario, result, detail });
  rec.add(`scenario.${scenario}`, result, { unit: "result", detail });
}

/** Wraps a scenario: records pass/fail in the results file, rethrows failures. */
const scenario = (name, body) => withShots(name, async (t) => {
  try {
    await body(t);
    if (!outcomes.some((o) => o.scenario === name)) outcome(name, "pass");
  } catch (error) {
    outcome(name, "fail", error.message.split("\n")[0].slice(0, 300));
    throw error;
  }
});

const alive = (pid) => {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
};

/** Restarts an app on an existing data dir and logs in. */
async function restart(name, dataDir, extra = {}) {
  const app = await startInstance(name, { dataDir, ...extra });
  const ui = await app.open();
  await ui.ready();
  await ui.loginApi(ADMIN);
  return { app, ui };
}

/** Consistency facts that must hold after any crash. */
function assertConsistent(dataDir, label) {
  const facts = seeder(dataDir, "inspect");
  assert.equal(facts.orphanEntries, 0, `${label}: bulletins sans salarié`);
  assert.equal(facts.incompleteEmploy, 0, `${label}: fiches salarié incomplètes`);
  for (const p of facts.periods) {
    if (p.status === "closed") assert.equal(p.snapshots, p.entries, `${label}: mois ${p.period} clôturé à moitié (${p.snapshots}/${p.entries} figés)`);
  }
  return facts;
}

/** Valid CSV rows for the import scenario (cnss empty, RIB with key). */
function csvRows(count, prefix) {
  const lines = ["matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad"];
  for (let i = 0; i < count; i++) {
    const n = String(i).padStart(6, "0");
    lines.push(`${prefix}${n};Prénom${i};Import${n};ZZ${n};;${ribWithKey(`01178000001${n}00000`)};26;${i % 4};${6000 + (i % 50) * 100}`);
  }
  return "\ufeff" + lines.join("\r\n");
}

describe("resilience", () => {
  after(async () => {
    await closeBrowser();
  });

  describe("crashes (kill -9) during writes", () => {
    let app, ui, dataDir;
    before(async () => {
      app = await startInstance("res-crash");
      ui = await app.open();
      await ui.ready();
      await ui.loginApi(ADMIN);
      await ui.call("LoadDemoData", N);
      dataDir = app.dataDir;
    });
    after(async () => {
      await app?.stop();
    });

    it("kill -9 mid-save: every record is either the old or the new version", scenario("kill-mid-save", async () => {
      const before = await allPages(ui, "ListEmployees");
      ui.page.evaluate(async (list) => {
        await Promise.allSettled(list.map((e, i) => window.go.main.App.SaveEmployee({ ...e, jobTitle: `Crash ${i}` })));
      }, before.slice(0, 300)).catch(() => {});
      await sleep(250);
      const pmBefore = app.postmasterPid();
      await app.kill();
      assert.ok(alive(pmBefore), "PostgreSQL doit survivre au crash de l'application (service partagé)");
      ({ app, ui } = await restart("res-crash-r1", dataDir));
      const afterList = await allPages(ui, "ListEmployees");
      assert.equal(afterList.length, before.length);
      const original = new Map(before.map((e) => [e.id, e.jobTitle]));
      const changed = afterList.filter((e) => e.jobTitle !== original.get(e.id));
      assert.ok(changed.every((e) => /^Crash \d+$/.test(e.jobTitle)), "fiche partiellement écrite");
      rec.add("crash.saves_committed_before_kill", changed.length, { unit: "count", budgetless: true });
      assertConsistent(dataDir, "après crash");
    }));

    it("kill -9 mid-close-month: the month is closed with every snapshot or still open", scenario("kill-mid-close", async () => {
      const t0 = performance.now();
      await ui.call("ClosePeriod", MONTH);
      const closeMs = performance.now() - t0;
      await ui.call("ReopenPeriod", MONTH);
      const reference = await ui.call("CalculatePayroll", await allPages(ui, "ListPeriodEmployees", MONTH));
      const seen = [];
      for (const fraction of [0.3, 0.7]) {
        ui.call("ClosePeriod", MONTH).catch(() => {});
        await sleep(Math.max(20, closeMs * fraction));
        await app.kill();
        ({ app, ui } = await restart(`res-crash-close${Math.round(fraction * 10)}`, dataDir));
        const facts = assertConsistent(dataDir, `clôture tuée à ${fraction}`);
        const month = facts.periods.find((p) => p.period === MONTH);
        seen.push(month.status);
        const batch = await ui.call("CalculatePayroll", await allPages(ui, "ListPeriodEmployees", MONTH));
        assert.equal(batch.grossTotalCentimes, reference.grossTotalCentimes, "masse salariale modifiée par le crash");
        if (month.status === "closed") await ui.call("ReopenPeriod", MONTH);
      }
      // The month can still be closed and reopened normally.
      await ui.call("ClosePeriod", MONTH);
      await ui.call("ReopenPeriod", MONTH);
      rec.add("crash.close_ms", closeMs, { size: N, statuses: seen.join(",") });
    }));

    it("kill -9 mid-CSV-import: committed batches only, re-import completes", scenario("kill-mid-import", async () => {
      const ROWS = 60000; // 12 batches of 5 000 (internal/store commitEvery); about 3 s on this Mac
      const file = join(app.root, "big.csv");
      writeFileSync(file, csvRows(ROWS, "IMP"));
      const before = (await ui.call("ListEmployees", "", "", 1)).total;
      app.answerOpen(file);
      const t0 = performance.now();
      const done = ui.call("ImportEmployeesCSV").then(() => performance.now() - t0).catch(() => -1);
      await sleep(400);
      await app.kill();
      const finished = await done;
      ({ app, ui } = await restart("res-crash-import", dataDir));
      const delta = (await ui.call("ListEmployees", "", "", 1)).total - before;
      assert.ok(delta % 5000 === 0 || delta === ROWS, `import partiel hors lot : ${delta} lignes`);
      assertConsistent(dataDir, "import tué");
      app.answerOpen(file);
      const stats = await ui.call("ImportEmployeesCSV");
      assert.equal(stats.imported, ROWS);
      assert.equal((await ui.call("ListEmployees", "", "", 1)).total, before + ROWS);
      rec.add("crash.import_rows_committed_before_kill", delta, { unit: "rows", budgetless: true, finishedBeforeKill: finished > 0 });
    }));

    it("power loss (app and postmaster killed): the next start recovers the cluster", scenario("power-loss", async () => {
      const total = (await ui.call("ListEmployees", "", "", 1)).total;
      const pm = app.postmasterPid();
      await app.kill();
      process.kill(pm, "SIGKILL");
      await waitFor("postmaster arrêté", () => !alive(pm), { timeout: 10000 });
      const t0 = performance.now();
      ({ app, ui } = await restart("res-crash-power", dataDir));
      rec.add("crash.restart_after_power_loss", performance.now() - t0, { size: N });
      assert.equal((await ui.call("ListEmployees", "", "", 1)).total, total);
      assertConsistent(dataDir, "coupure");
    }));

    it("kill -9 PostgreSQL while the app runs: clear error, data intact after restart", scenario("kill-postgres", async () => {
      const [first] = (await ui.call("ListEmployees", "", "", 1)).items;
      await ui.call("SaveEmployee", { ...first, jobTitle: "Avant arrêt PostgreSQL" });
      const pm = app.postmasterPid();
      process.kill(pm, "SIGKILL");
      await waitFor("postmaster arrêté", () => !alive(pm), { timeout: 10000 });
      const message = await ui.callError("ListEmployees", "", "", 1);
      rec.add("pgkill.error_message", message.slice(0, 200), { unit: "text", budgetless: true });
      assert.ok(alive(app.child.pid), "l'application ne doit pas planter quand PostgreSQL meurt");
      // The UI shows something readable instead of a blank page.
      await ui.reload();
      await ui.page.waitForTimeout(1500);
      const shown = await ui.page.locator("body").innerText();
      rec.add("pgkill.ui_text", shown.replace(/\s+/g, " ").slice(0, 200), { unit: "text", budgetless: true });
      // The process-mode watchdog (internal/pgserver/watchdog.go) restarts it: back within 15 s?
      let recovered = false;
      for (let i = 0; i < 15 && !recovered; i++) {
        recovered = await ui.call("ListEmployees", "", "", 1).then(() => true).catch(() => false);
        if (!recovered) await sleep(1000);
      }
      rec.add("pgkill.recovers_without_restart", recovered ? "oui" : "non", { unit: "text", budgetless: true });
      if (!recovered) outcome("kill-postgres-autorecover", "gap", "PostgreSQL tué en mode processus : rien ne le relance tant que l'application n'est pas redémarrée");
      assert.ok(recovered, "le chien de garde doit relancer PostgreSQL");
      assert.match(message, /Base de données indisponible/, `message: ${message}`);
      // Same session after the restart: no new login needed.
      assert.ok((await ui.call("ListEmployees", "", "", 1)).total > 0);
      if (/connexion requise/i.test(message)) {
        outcome("kill-postgres-message", "gap", "base arrêtée signalée comme « connexion requise » et session effacée (app.go:1316-1321 currentUser)");
      } else if (!/[éèàç]|base|PostgreSQL/i.test(message)) {
        outcome("kill-postgres-message", "gap", `message brut : ${message.slice(0, 160)}`);
      }
      if (/failed to connect|dial tcp|connection refused/i.test(shown)) outcome("kill-postgres-ui", "gap", "écran d'erreur avec le message pgx anglais brut (« failed to connect to user=… »)");
      await app.kill();
      ({ app, ui } = await restart("res-pgkill-r1", dataDir));
      assert.equal((await ui.call("ListEmployees", "", first.id, 1)).items[0].jobTitle, "Avant arrêt PostgreSQL");
      assertConsistent(dataDir, "PostgreSQL tué");
    }));

    it("two instances on the same data dir share the cluster without corrupting it", scenario("two-instances", async () => {
      const t0 = performance.now();
      const second = await startInstance("res-second", { dataDir, keepPostgres: true });
      const ui2 = await second.open();
      await ui2.ready();
      rec.add("twoinstances.second_ready", performance.now() - t0, { size: N });
      await ui2.loginApi(ADMIN);
      const [e1, e2] = (await ui.call("ListEmployees", "", "", 2)).items;
      await Promise.all([
        ui.call("SaveEmployee", { ...e1, jobTitle: "Écrit par A" }),
        ui2.call("SaveEmployee", { ...e2, jobTitle: "Écrit par B" }),
      ]);
      assert.equal((await ui2.call("ListEmployees", "", e1.id, 1)).items[0].jobTitle, "Écrit par A");
      assert.equal((await ui.call("ListEmployees", "", e2.id, 1)).items[0].jobTitle, "Écrit par B");
      outcome("two-instances", "pass", "pas de verrou d'instance : la seconde instance partage le même cluster (écritures sérialisées par PostgreSQL)");
      await second.stop();
      assert.ok((await ui.call("ListEmployees", "", "", 1)).total > 0, "A doit continuer après l'arrêt de B");
      assertConsistent(dataDir, "deux instances");
    }));

    it("a writer holding row locks does not block or deadlock a second start (schema lock)", scenario("schema-lock", async () => {
      const lock = await holdLock(dataDir, 25);
      try {
        const t0 = performance.now();
        const second = await startInstance("res-locked", { dataDir, keepPostgres: true });
        const ui2 = await second.open();
        await waitFor("base prête malgré le verrou", async () => ui2.call("GetAuthState"), { timeout: 20000, interval: 100 });
        const ms = performance.now() - t0;
        rec.add("schemalock.start_with_writer_busy", ms, { size: N });
        assert.ok(ms < 20000, `démarrage bloqué ${ms} ms derrière une transaction`);
        await second.stop();
      } finally {
        lock.kill("SIGTERM");
      }
    }));

    it("full disk: backup and PDF to a full volume fail with a clear error, no crash", scenario("disk-full", async () => {
      const sectors = 8 * 2048; // 8 MB
      const dev = execFileSync("hdiutil", ["attach", "-nomount", `ram://${sectors}`], { encoding: "utf8" }).trim().split(/\s+/)[0];
      appendFileSync(join(RUN_DIR, "ramdisks.list"), dev + "\n");
      const volume = `PaieE2EFull${process.pid}`;
      try {
        execFileSync("diskutil", ["erasevolume", "HFS+", volume, dev], { stdio: "ignore" });
        const mount = `/Volumes/${volume}`;
        spawnSync("dd", ["if=/dev/zero", `of=${mount}/fill`, "bs=1m"], { stdio: "ignore" });
        spawnSync("dd", ["if=/dev/zero", `of=${mount}/fill2`, "bs=512"], { stdio: "ignore" });
        const target = join(mount, "sauvegarde.paiebak");
        app.answerSave(target);
        const backupError = await ui.callError("BackupDatabase");
        rec.add("diskfull.backup_error", backupError.slice(0, 200), { unit: "text", budgetless: true });
        assert.ok(!existsSync(target), "sauvegarde partielle laissée sur le disque plein");
        app.answerSave(join(mount, "bulletins.pdf"));
        const pdfError = await ui.callError("SavePayslipsPDF", { period: MONTH, employeeIds: [], zip: false });
        rec.add("diskfull.pdf_error", pdfError.slice(0, 200), { unit: "text", budgetless: true });
        assert.ok(alive(app.child.pid));
        assert.ok((await ui.call("ListEmployees", "", "", 1)).total > 0);
        const english = [backupError, pdfError].filter((m) => /no space left/i.test(m) && !/(espace|disque|plein)/i.test(m));
        if (english.length) outcome("disk-full-message", "gap", `message système anglais non traduit : ${english[0].slice(0, 160)}`);
      } finally {
        spawnSync("hdiutil", ["detach", dev, "-force"], { stdio: "ignore" });
      }
    }));
  });

  describe("read-only data dir", () => {
    let app;
    const dir = join(RUN_DIR, "res-readonly", "data");
    after(async () => {
      if (existsSync(dir)) chmodSync(dir, 0o755);
      await app?.stop();
    });

    it("a read-only data dir gives a clear French error, no crash", scenario("read-only", async () => {
      mkdirSync(dir, { recursive: true });
      chmodSync(dir, 0o555);
      app = await startInstance("res-readonly", { dataDir: dir });
      const ui = await app.open();
      await sleep(3000);
      const message = await ui.callError("GetAuthState");
      rec.add("readonly.error", message.slice(0, 200), { unit: "text", budgetless: true });
      assert.ok(alive(app.child.pid));
      assert.match(message, /[éèàç]|base|dossier|PostgreSQL/i, `message: ${message}`);
      if (/permission denied/i.test(message)) outcome("read-only-message", "gap", `préfixe français mais cause système anglaise : ${message.replace(/\/\S+/g, "…").slice(0, 140)}`);
      await ui.reload();
      await ui.page.waitForTimeout(1500);
      const shown = (await ui.page.locator("body").innerText()).replace(/\s+/g, " ");
      rec.add("readonly.ui_text", shown.slice(0, 200), { unit: "text", budgetless: true });
      assert.ok(shown.length > 20, "page vide");
    }));
  });

  describe("relay outages", () => {
    let relay, proxy, a, b, ua, ub;
    const employee = async (view, id) => (await view.call("ListEmployees", "", id, 1)).items.find((e) => e.id === id);
    let ids;
    const opts = { timeout: 120000, interval: 1000 };

    before(async () => {
      relay = await startRelay();
      proxy = await startProxy(relay.url);
      a = await startInstance("res-relay-a");
      b = await startInstance("res-relay-b");
      ua = await a.open();
      ub = await b.open();
      await ua.ready();
      await ub.ready();
      await ua.loginApi(ADMIN);
      await ub.loginApi(ADMIN);
      await ua.call("LoadDemoData", 40);
      await ua.call("RelayCreateGroup", { relayUrl: proxy.url, groupLabel: "Résilience", instanceLabel: "Rés A" });
      const invite = await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 1, ttlHours: 1 });
      await ub.call("RelayJoin", { token: invite.token, instanceLabel: "Rés B" });
      const methods = await ua.page.evaluate(() => Object.keys(window.go.main.App));
      const admit = methods.find((m) => /^Relay(Admit|Approve|Accept)/.test(m));
      if (admit) {
        const member = await waitFor("B visible", async () => (await ua.call("RelayMembers")).find((m) => m.label === "Rés B"));
        if (member.status !== "active") await ua.call(admit, member.kid);
      }
      await waitFor("B reçoit les 40 salariés", async () => (await ub.call("ListEmployees", "", "", 1)).total === 40, opts);
      ids = (await ua.call("ListEmployees", "", "", 40)).items.map((e) => e.id);
    });
    after(async () => {
      await a?.stop();
      await b?.stop();
      await proxy?.stop();
      await relay?.stop();
    });

    /** Edits `count` employees on A with a tag; returns the expected titles. */
    async function editOnA(tag, count, pause = 0) {
      const expected = new Map();
      for (let i = 0; i < count; i++) {
        const id = ids[i % ids.length];
        const current = await employee(ua, id);
        const title = `${tag} ${i}`;
        await ua.call("SaveEmployee", { ...current, jobTitle: title });
        expected.set(id, title);
        if (pause) await sleep(pause);
      }
      return expected;
    }

    async function converged(expected, label) {
      const t0 = performance.now();
      await waitFor(`${label}: B à jour`, async () => {
        for (const [id, title] of expected) if ((await employee(ub, id))?.jobTitle !== title) return false;
        return (await ua.call("RelayStatus")).pending === 0;
      }, opts);
      // No duplicates: same employee set on both sides.
      const [onA, onB] = [await allPages(ua, "ListEmployees"), await allPages(ub, "ListEmployees")];
      assert.equal(onB.length, onA.length, `${label}: ${onB.length} salariés chez B pour ${onA.length} chez A`);
      assert.equal(new Set(onB.map((e) => e.id)).size, onB.length);
      return performance.now() - t0;
    }

    it("relay down: offline queue grows, drains after recovery, no duplicates", scenario("relay-down", async () => {
      proxy.setMode("down");
      const expected = await editOnA("Hors ligne", 20);
      const pending = await waitFor("file d'attente non vide", async () => {
        const status = await ua.call("RelayStatus");
        return status.pending > 0 ? status : null;
      }, { timeout: 15000 });
      rec.add("relay.offline_queue", pending.pending, { unit: "changes", budgetless: true, state: pending.state });
      await sleep(8000);
      proxy.setMode("pass");
      rec.add("relay.converge_after_outage", await converged(expected, "après panne"), {});
    }));

    it("relay slow (800 ms per request): still converges", scenario("relay-slow", async () => {
      proxy.setLatency(800);
      try {
        const expected = await editOnA("Lent", 5);
        rec.add("relay.converge_slow", await converged(expected, "relais lent"), {});
      } finally {
        proxy.setLatency(0);
      }
    }));

    it("relay flapping (2 s down / 2 s up for 20 s): converges, no duplicates", scenario("relay-flapping", async () => {
      let flapping = true;
      const flapper = (async () => {
        while (flapping) {
          proxy.setMode("down");
          await sleep(2000);
          proxy.setMode("pass");
          await sleep(2000);
        }
      })();
      const expected = await editOnA("Instable", 10, 1500);
      await sleep(Math.max(0, 20000 - 15000));
      flapping = false;
      await flapper;
      proxy.setMode("pass");
      rec.add("relay.converge_after_flapping", await converged(expected, "relais instable"), {});
    }));

    it("wrangler dev stopped and restarted: converges on the restarted relay", scenario("relay-restart", async () => {
      await relay.stop();
      const expected = await editOnA("Redémarrage", 5);
      await sleep(3000);
      relay = await startRelay();
      proxy.setTarget(relay.url);
      rec.add("relay.converge_after_restart", await converged(expected, "relais redémarré"), {});
    }));

    it("relay answers 429 with Retry-After: the client waits at least that long", scenario("relay-429", async () => {
      proxy.resetStats();
      proxy.setRateLimit(3);
      const expected = await editOnA("Limité", 3);
      await sleep(10000);
      proxy.setRateLimit(0);
      rec.add("relay.converge_after_429", await converged(expected, "429"), {});
      const kid = (await ua.call("RelayStatus")).kid;
      const posts = proxy.stats.get(kid)?.posts || [];
      const throttled = posts.filter((p) => p.injected);
      assert.ok(throttled.length > 0, "aucun envoi pendant la limitation");
      const gaps = [];
      for (const p of throttled) {
        const next = posts.find((q) => q.t > p.t);
        if (next) gaps.push(next.t - p.t);
      }
      rec.add("relay.min_gap_after_429", Math.min(...gaps), { unit: "ms", budgetless: true, attempts: throttled.length });
      assert.ok(Math.min(...gaps) >= 3000 - 300, `réessai ${Math.min(...gaps)} ms après un Retry-After de 3 s`);
    }));
  });

  describe("update server down / garbage / slow", () => {
    let app, ui, server, mode = "garbage";
    const held = new Set();
    before(async () => {
      const port = await freePort();
      server = createServer((req, res) => {
        if (mode === "garbage") {
          res.writeHead(200, { "content-type": "application/json" });
          res.end(Buffer.from("\u0000{garbage<<>>" + "x".repeat(500)));
        } else if (mode === "slow") {
          held.add(res); // never answers
        } else if (mode === "down") {
          req.socket.destroy(); // connection reset, as a server that went away
        } else {
          res.writeHead(500);
          res.end("boom");
        }
      });
      await new Promise((r) => server.listen(port, "127.0.0.1", r));
      const { publicKey } = generateKeyPairSync("ed25519");
      const raw = publicKey.export({ format: "der", type: "spki" }).subarray(-32).toString("base64");
      app = await startInstance("res-updates", { bundle: true, env: { PAIEMAROC_E2E_UPDATE_URL: `http://127.0.0.1:${port}/`, PAIEMAROC_E2E_UPDATE_PUBKEY: raw } });
      ui = await app.open();
      await ui.ready();
      await ui.loginApi(ADMIN);
      await ui.call("LoadDemoData", 20);
      await ui.reload();
      await ui.page.waitForSelector(".sidebar nav button");
    });
    after(async () => {
      for (const res of held) res.destroy();
      server?.closeAllConnections?.();
      await new Promise((r) => (server ? server.close(r) : r()));
      await app?.stop();
    });

    async function responsive() {
      const t0 = performance.now();
      await ui.call("ListEmployees", "", "", 10);
      return performance.now() - t0;
    }

    it("garbage manifest → error state, app unaffected", scenario("update-garbage", async () => {
      mode = "garbage";
      const status = await ui.call("CheckForUpdates");
      rec.add("update.garbage_state", `${status.state}: ${(status.error || "").slice(0, 120)}`, { unit: "text", budgetless: true });
      assert.equal(status.state, "error");
      assert.ok((await responsive()) < 2000);
    }));

    it("server error 500 → error state, app unaffected", scenario("update-500", async () => {
      mode = "error";
      const status = await ui.call("CheckForUpdates");
      assert.equal(status.state, "error");
      rec.add("update.http500_state", `${status.state}: ${(status.error || "").slice(0, 120)}`, { unit: "text", budgetless: true });
    }));

    it("server down (connection reset) → error state, app unaffected", scenario("update-down", async () => {
      mode = "down";
      const status = await ui.call("CheckForUpdates");
      assert.equal(status.state, "error");
      rec.add("update.down_state", `${status.state}: ${(status.error || "").slice(0, 120)}`, { unit: "text", budgetless: true });
      assert.ok((await responsive()) < 2000);
    }));

    it("server never answers → bindings stay responsive while the check hangs; status shown", scenario("update-slow", async () => {
      mode = "slow";
      const check = ui.call("CheckForUpdates").catch((e) => e);
      await sleep(1500);
      const latency = [];
      for (let i = 0; i < 5; i++) latency.push(await responsive());
      rec.add("update.binding_latency_during_hang", Math.max(...latency), { unit: "ms" });
      assert.ok(Math.max(...latency) < 2000, `application ralentie pendant la vérification (${Math.max(...latency)} ms)`);
      await sleep(15000);
      const status = await ui.call("GetUpdateStatus");
      rec.add("update.state_after_17s_hang", status.state, { unit: "text", budgetless: true });
      if (status.state === "checking") outcome("update-slow-timeout", "gap", "aucun délai court sur le manifeste (http.Client Timeout 30 min, internal/updater/client.go:41) : « Recherche… » reste affiché");
      for (const res of held) res.destroy();
      await check;
      await ui.nav("Paramètres société");
      await ui.page.getByRole("tab", { name: "Sauvegarde & données" }).click();
      const panel = ui.page.locator("section").filter({ has: ui.page.getByRole("heading", { name: "Mises à jour" }) });
      const line = panel.locator("p[role=status]").first();
      // The panel loads GetUpdateStatus on mount: wait for the error wording (updates.tsx describeUpdate).
      const shown = await waitFor("statut de mise à jour affiché", async () => {
        const text = await line.innerText().catch(() => "");
        return /impossible|injoignable|erreur/i.test(text) ? text : null;
      }, { timeout: 10000 }).catch(() => null);
      rec.add("update.ui_status", (shown || (await panel.innerText()).replace(/\s+/g, " ")).slice(0, 160), { unit: "text", budgetless: true });
      if (!shown) outcome("update-slow-ui", "gap", "Paramètres → Mises à jour n'affiche pas l'erreur après l'échec de la vérification");
    }));
  });

  describe(`soak (${SOAK_MINUTES} min)`, { skip: SOAK_MINUTES <= 0 }, () => {
    let app, ui;
    after(async () => {
      await app?.stop();
    });

    it("random user actions keep totals consistent, no console errors, stable RSS", scenario("soak", async () => {
      app = await startInstance("res-soak");
      ui = await app.open();
      await ui.ready();
      await ui.loginApi(ADMIN);
      await ui.call("LoadDemoData", scaled(300, SCALE));
      await ui.reload();
      await ui.page.waitForSelector(".sidebar nav button");
      const labels = ["Vue d", "Collaborateurs", "Mois & clôtures", "Journal de pointage", "Exports bancaires", "Documents RH", "Déclaration CNSS"];
      // Demo hire dates can fall after the month (internal/demo/demo.go:88,105): such
      // rows are refused by SavePeriodEmployee, so the soak edits the others.
      const all = await allPages(ui, "ListPeriodEmployees", MONTH);
      const ids = all.filter((e) => !e.hireDate || e.hireDate <= `${MONTH}-31`).map((e) => e.id);
      if (ids.length < all.length) outcome("demo-hire-dates", "gap", `${all.length - ids.length}/${all.length} salariés de démo embauchés après ${MONTH} mais présents dans le mois : SavePeriodEmployee les refuse`);
      const rss = { app: [], pg: [] };
      const sample = () => {
        rss.app.push(rssMB(app.child.pid));
        rss.pg.push(postgresRssMB(app.postmasterPid()));
      };
      const pick = (list, i) => list[(i * 7919) % list.length];
      const actions = [
        async (i) => {
          const [e] = (await ui.call("ListEmployees", "", pick(ids, i), 1)).items;
          await ui.call("SaveEmployee", { ...e, jobTitle: `Soak ${i}` });
        },
        async (i) => {
          const [e] = (await ui.call("ListPeriodEmployees", MONTH, "", pick(ids, i), 1)).items;
          await ui.call("SavePeriodEmployee", MONTH, { ...e, overtimeHours25: i % 6 });
        },
        async (i) => {
          const [e] = (await ui.call("ListPeriodEmployees", MONTH, "", pick(ids, i), 1)).items;
          await ui.call("SaveNavetteBulk", e.siteId || "SIEGE", MONTH, [{ siteId: e.siteId || "SIEGE", month: MONTH, employeeId: e.id, day: 1 + (i % 26), code: i % 5 ? "P" : "ABS" }]);
        },
        async (i) => ui.nav(pick(labels, i)),
        async () => ui.call("GetDashboard", 12),
        async () => ui.call("ListPeriods"),
      ];
      const invariant = async () => {
        const batch = await ui.call("CalculatePayroll", await allPages(ui, "ListPeriodEmployees", MONTH));
        const month = (await ui.call("ListPeriods")).find((p) => p.period === MONTH);
        assert.equal(month.grossCentimes, batch.grossTotalCentimes, "Mois & clôtures ≠ calcul");
        const trend = (await ui.call("GetDashboard", 12)).trend.find((t) => t.period === MONTH);
        assert.equal(trend.gross, batch.grossTotalCentimes, "tableau de bord ≠ calcul");
        assert.deepEqual(ui.errors().filter((e) => !/ResizeObserver/.test(e)), [], "erreurs console");
        assertConsistent(app.dataDir, "soak");
      };
      sample();
      const end = Date.now() + SOAK_MINUTES * 60000;
      let i = 0;
      let nextCheck = Date.now() + 30000;
      while (Date.now() < end) {
        await actions[(i * 31 + (i >> 3)) % actions.length](i);
        i++;
        if (Date.now() >= nextCheck) {
          await invariant();
          sample();
          nextCheck = Date.now() + 30000;
        }
      }
      await invariant();
      sample();
      const growth = (list) => Math.max(0, list.at(-1) - list[0]);
      rec.add("soak.actions", i, { unit: "count", budgetless: true, minutes: SOAK_MINUTES });
      rec.add("soak.app_rss_growth", growth(rss.app), { unit: "MB", first: rss.app[0], last: rss.app.at(-1), max: Math.max(...rss.app) });
      rec.add("soak.pg_rss_growth", growth(rss.pg), { unit: "MB", first: rss.pg[0], last: rss.pg.at(-1), max: Math.max(...rss.pg) });
      assert.ok(growth(rss.app) <= Math.max(150, rss.app[0] * 0.5), `RSS de l'application +${growth(rss.app)} MB pendant le soak`);
    }));
  });

  describe("results", () => {
    it("results written", () => {
      const { violations, file } = rec.write({ scale: SCALE, availableMemoryMBAtStart: memoryAtStart, soakMinutes: SOAK_MINUTES, outcomes });
      assert.ok(existsSync(file));
      console.log(outcomes.map((o) => `${o.result.toUpperCase().padEnd(4)} ${o.scenario}${o.detail ? ` — ${o.detail}` : ""}`).join("\n"));
      assert.deepEqual(violations, [], `budgets dépassés:\n${violations.join("\n")}`);
    });
  });
});
