// Sync matrix 4/4: targeted faults, all through the fault-injecting proxy in
// front of the local relay (lib/proxy.mjs):
//   f1  the answer to POST …/events is lost after the relay accepted it: the
//       month reopen / close must be applied once, not replayed;
//   f2  a poste closed (SIGTERM) then killed (kill -9) in the middle of
//       receiving a letterhead cut into blob.chunk slices: after a restart the
//       letterhead arrives complete;
//   f3  a poste whose clock is 5 minutes behind (and then ahead) of the others
//       (lib/clock-skew.c interposer, built at run time with clang; skipped
//       without clang) still syncs, or shows a clear clock message.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { RUN_DIR, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { startProxy } from "../lib/proxy.mjs";
import { allPages } from "../lib/data.mjs";
import {
  adminOf, digest, employeeById, online, noisyPNG, poste, settle, sleep, slow,
} from "../lib/sync-matrix.mjs";

const MONTH = "2026-10";
const UA = adminOf("FA"), UB = adminOf("FB"), UC = adminOf("FC");
let relay, proxy, a, b, c, ua, ub, uc;
const state = {};

/** Builds the clock-offset interposer into the run dir; null without clang. */
function skewLibrary() {
  const source = resolve(fileURLToPath(import.meta.url), "../../lib/clock-skew.c");
  const out = join(RUN_DIR, "clock-skew.dylib");
  const built = spawnSync("clang", ["-dynamiclib", "-o", out, source], { encoding: "utf8" });
  return built.status === 0 ? out : null;
}

/** Big letterhead (logo, stamp, two signatures): several blob.chunk slices. */
async function bigLetterhead(view, seed) {
  const [logo, stamp, s1, s2] = await Promise.all([
    view.call("NormalizeLetterheadImage", noisyPNG(600, 300, seed)),
    view.call("NormalizeLetterheadImage", noisyPNG(400, 400, seed + 1)),
    view.call("NormalizeLetterheadImage", noisyPNG(500, 180, seed + 2)),
    view.call("NormalizeLetterheadImage", noisyPNG(500, 180, seed + 3)),
  ]);
  const saved = { ...(await view.call("GetLetterhead")), tagline: `Gros en-tête ${seed}`, logoPng: logo, stampPng: stamp,
    signatories: [{ id: "s1", name: "Un", title: "DG", imagePng: s1 }, { id: "s2", name: "Deux", title: "DRH", imagePng: s2 }] };
  await view.call("SaveLetterhead", saved);
  return { size: logo.length + stamp.length + s1.length + s2.length, digests: [digest(logo), digest(stamp), digest(s1), digest(s2)] };
}
const letterheadDigests = (l) => [digest(l.logoPng), digest(l.stampPng), ...(l.signatories || []).map((s) => digest(s.imagePng))];

describe("sync matrix: lost answers, interrupted blobs, skewed clocks", () => {
  before(async () => {
    relay = await startRelay({ name: "mxf-relay" });
    proxy = await startProxy(relay.url);
    [[a, ua], [b, ub]] = await Promise.all([poste("mxf-a", UA), poste("mxf-b", UB)]);
    await ua.call("LoadDemoData", 12);
    await ua.call("RelayCreateGroup", { relayUrl: proxy.url, groupLabel: "Matrice pannes ciblées", instanceLabel: "Siège A" });
    await online(ua, "A");
    state.token = (await ua.call("RelayIssueJoinToken", { kind: "clone", role: "admin", sites: [], maxUses: 3, ttlHours: 2 })).token;
    await ub.call("RelayJoin", { token: state.token, instanceLabel: "Clone B" });
    await online(ub, "B");
    await settle("départ", [ua, ub]);
  });
  after(async () => {
    for (const x of [a, b, c]) await x?.stop();
    await proxy?.stop();
    await relay?.stop();
    await closeBrowser();
  });

  it("f1 the answer to POST /events is lost: a month reopen and close are applied once", withShots("mxf-lost", async () => {
    const kidA = (await ua.call("RelayStatus")).kid;
    await ua.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    await ua.call("ClosePeriod", "2026-11");
    await settle("mois clôturé", [ua, ub], { keys: ["periods"] });
    // Reopen: the relay stores the event, the answer never reaches A.
    proxy.dropEventAnswers(1, kidA);
    await ua.call("ReopenPeriod", "2026-11");
    await waitFor("réponse perdue", async () => proxy.pendingDrops === 0, { timeout: 60000, interval: 250 });
    await waitFor("réouverture reçue par B", async () => (await ub.call("ListPeriods")).find((p) => p.period === "2026-11")?.status !== "closed", slow);
    const [pe] = await allPages(ua, "ListPeriodEmployees", "2026-11");
    await ua.call("SavePeriodEmployee", "2026-11", { ...pe, overtimeHours50: 2 });
    await ua.call("ClosePeriod", "2026-11");
    const [d1] = await settle("fermeture après une réponse perdue", [ua, ub], { stableMs: 12000 });
    assert.ok(d1.periods.some(([, l]) => l.startsWith("2026-11|closed|")), `2026-11 rouvert deux fois ? ${JSON.stringify(d1.periods)}`);
    // Close with a lost answer, then reopen from B: open at the end.
    proxy.dropEventAnswers(1, kidA);
    await ua.call("ReopenPeriod", "2026-11");
    await settle("rouvert", [ua, ub], { keys: ["periods"] });
    proxy.dropEventAnswers(1, kidA);
    await ua.call("ClosePeriod", "2026-11");
    await waitFor("réponse perdue (clôture)", async () => proxy.pendingDrops === 0, { timeout: 60000, interval: 250 });
    await waitFor("clôture reçue par B", async () => (await ub.call("ListPeriods")).find((p) => p.period === "2026-11")?.status === "closed", slow);
    await ub.call("ReopenPeriod", "2026-11");
    const [d2] = await settle("réouverture après une clôture à réponse perdue", [ua, ub], { stableMs: 12000 });
    assert.ok(d2.periods.some(([, l]) => l.startsWith("2026-11|") && !l.includes("|closed|")), `2026-11 re-clôturé par un rejeu ? ${JSON.stringify(d2.periods)}`);
    const posts = (proxy.stats.get(kidA)?.posts || []).filter((p) => p.answerDropped);
    assert.equal(posts.length, 3);
  }));

  for (const how of ["closed", "killed"]) {
    it(`f2 B ${how === "closed" ? "closed (SIGTERM)" : "killed (kill -9)"} while receiving a large letterhead gets it complete after a restart`, withShots(`mxf-blob-${how}`, async () => {
      let interrupted = false;
      let want;
      for (let attempt = 0; attempt < 3 && !interrupted; attempt++) {
        const seq0 = (await ub.call("RelayStatus")).lastSeq;
        await b.stop();
        want = await bigLetterhead(ua, 100 + attempt * 10 + (how === "killed" ? 5 : 0));
        assert.ok(want.size > 600000, `en-tête de ${want.size} octets`);
        await waitFor("en-tête publié par A", async () => (await ua.call("RelayStatus")).pending === 0, slow);
        proxy.setLatency(600 + attempt * 600);
        b = await startInstance("mxf-b", { dataDir: b.dataDir });
        ub = await b.open();
        await ub.ready();
        await ub.loginApi(UB);
        // Stop B as soon as it has applied part of the stream, before the end.
        const deadline = Date.now() + 60000;
        while (Date.now() < deadline) {
          const s = await ub.call("RelayStatus").catch(() => null);
          if (s && s.lastSeq >= s.headSeq && s.headSeq > seq0) break; // too late: everything arrived
          if (s && s.lastSeq > seq0 && s.lastSeq < s.headSeq) {
            interrupted = true;
            if (how === "killed") await b.kill();
            else await b.stop();
            break;
          }
          await sleep(100);
        }
        proxy.setLatency(0);
        if (!interrupted) console.log(`  f2 (${how}) : flux reçu avant l'interruption, essai ${attempt + 1}`);
        else console.log(`  f2 (${how}) : B interrompu au milieu du flux (essai ${attempt + 1})`);
        if (interrupted) {
          b = await startInstance("mxf-b", { dataDir: b.dataDir });
          ub = await b.open();
          await ub.ready();
          await ub.loginApi(UB);
        }
      }
      assert.ok(interrupted, "B n'a jamais pu être interrompu au milieu du flux (fenêtre manquée trois fois)");
      await online(ub, "B");
      await settle("en-tête complet après redémarrage", [ua, ub], { keys: ["letterhead"] });
      assert.deepEqual(letterheadDigests(await ub.call("GetLetterhead")), want.digests);
    }));
  }

  it("f3 a poste whose clock is 5 minutes behind, then 5 minutes ahead, still syncs (or says why)", withShots("mxf-clock", async (t) => {
    const dylib = skewLibrary();
    if (!dylib) return t.skip("clang absent : horloge décalée non testable");
    const skew = (seconds) => ({ DYLD_INSERT_LIBRARIES: dylib, E2E_CLOCK_OFFSET_S: String(seconds) });
    [c, uc] = await poste("mxf-c", UC, { env: skew(-300) });
    const shown = await uc.page.evaluate(() => Date.now());
    const now = await uc.call("GetAuthState").then(() => Date.now());
    assert.ok(Math.abs(shown - now) < 5000, "la page suit l'horloge du Mac (seul le processus Go est décalé)");
    const clockMessage = async () => /horloge|heure|clock/i.test(String((await uc.call("RelayStatus")).lastError || ""));
    try {
      await uc.call("RelayJoin", { token: state.token, instanceLabel: "Poste C en retard" });
      await online(uc, "C");
    } catch (error) {
      if (/horloge/i.test(String(error.message)) || await clockMessage()) return console.log(`  f3 : message d'horloge clair : ${(await uc.call("RelayStatus")).lastError}`);
      throw error;
    }
    const id = (await allPages(ua, "ListEmployees"))[3].id;
    await ua.call("SaveEmployee", { ...(await employeeById(ua, id)), jobTitle: "A à l'heure" });
    await settle("C (en retard) reçoit", [ua, ub, uc]);
    await sleep(1500);
    // C edits after A, with a clock 5 minutes behind: its later edit must win.
    await uc.call("SaveEmployee", { ...(await employeeById(uc, id)), jobTitle: "C en retard mais après" });
    const [d] = await settle("C (en retard) publie", [ua, ub, uc]);
    assert.equal(d.employees.map(([, l]) => JSON.parse(l)).find((e) => e.id === id).jobTitle, "C en retard mais après");
    // Same poste restarted 5 minutes ahead.
    await c.stop();
    c = await startInstance("mxf-c", { dataDir: c.dataDir, env: skew(300) });
    uc = await c.open();
    await uc.ready();
    await uc.loginApi(UC);
    await online(uc, "C");
    const id2 = (await allPages(ua, "ListEmployees"))[4].id;
    await uc.call("SaveEmployee", { ...(await employeeById(uc, id2)), jobTitle: "C en avance" });
    await sleep(1500);
    await ub.call("SaveEmployee", { ...(await employeeById(ub, id)), jobTitle: "B après C (en avance)" });
    const [d2] = await settle("C (en avance)", [ua, ub, uc]);
    assert.equal(d2.employees.map(([, l]) => JSON.parse(l)).find((e) => e.id === id2).jobTitle, "C en avance");
    assert.equal(d2.employees.map(([, l]) => JSON.parse(l)).find((e) => e.id === id).jobTitle, "B après C (en avance)");
  }));
});
