// Mac ↔ Windows cross-machine sync scenario (started by e2e/cross/run.sh, see
// ../README.md « Mac ↔ Windows »). Real customer data flows through it: it
// never prints a record. Only section names, counts, states and timings
// reach the console and $TMPDIR/cross/report.txt (screenshots do show data:
// they stay under $TMPDIR/cross until `e2e/cross/run.sh clean`).
//
// CROSS_MODE=dry   Mac side only: LAN relay with the app proof required, the
//                  Mac instance restored from the COPY of the backup, the group
//                  created, the cachet/signature UI flow checked on the Mac,
//                  then a preflight of the PC (reports what is missing).
// CROSS_MODE=full  + Windows: wipe and install the dev profile, launch, join
//                  (« Repartir » when the PC has data), full-dump convergence,
//                  edits both ways, cachet PNG + signature JPG picked through
//                  the real Windows file dialog (winctl), app restart mid-sync.
import { randomBytes } from "node:crypto";
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { join } from "node:path";
import { setTimeout as sleep } from "node:timers/promises";
import { ADMIN, closeBrowser, startInstance, waitFor } from "../lib/harness.mjs";
import { digest, dump, newEmployee, noisyPNG } from "../lib/sync-matrix.mjs";
import { windowsPC } from "../lib/windows.mjs";
import { relaySetting, startLanRelay } from "./relay-lan.mjs";

const env = (name, fallback) => process.env[name] || fallback;
const MODE = env("CROSS_MODE", "dry");
const RUN = env("CROSS_RUN");
const PRIVATE = env("CROSS_PRIVATE");
const SHOTS = env("CROSS_SHOTS");
const LAN_IP = env("CROSS_LAN_IP");
const RELAY_PORT = Number(env("CROSS_RELAY_PORT", "8790"));
const SETTLE_MS = Number(env("CROSS_SETTLE_MIN", "15")) * 60000;
const WIN = { host: env("WIN_HOST", "10.255.255.55"), user: env("WIN_USER", "argon") };
mkdirSync(SHOTS, { recursive: true });

// ------------------------------------------------------------------ report
const report = [];
const started = Date.now();
function note(line) {
  report.push(line);
  console.log(`cross: ${line}`);
}
async function step(name, body) {
  const t0 = Date.now();
  try {
    const detail = await body();
    note(`PASS ${name} (${((Date.now() - t0) / 1000).toFixed(1)} s)${detail ? ` — ${detail}` : ""}`);
    return true;
  } catch (error) {
    // Binding errors are French messages without record values; cut anyway.
    note(`FAIL ${name} (${((Date.now() - t0) / 1000).toFixed(1)} s) — ${String(error.message).split("\n").slice(0, 6).join(" | ").slice(0, 600)}`);
    return false;
  }
}
function writeReport() {
  writeFileSync(join(SHOTS, "report.txt"), [
    `Radex Paie & RH — Mac ↔ Windows sync rig, ${new Date().toISOString()} (${MODE}, ${Math.round((Date.now() - started) / 1000)} s)`,
    `relay http://${LAN_IP}:${RELAY_PORT} (local wrangler, app proof required), PC ${WIN.user}@${WIN.host}`,
    "", ...report, "",
  ].join("\n"));
}

// ------------------------------------------------------------------ compare (counts only)
const flat = (d) => Object.fromEntries(Object.entries(d).map(([k, lines]) => [k, lines.map(([, l]) => l)]));
function differences(a, b) {
  const out = [];
  const fa = flat(a), fb = flat(b);
  for (const key of new Set([...Object.keys(fa), ...Object.keys(fb)])) {
    const la = fa[key] || [], lb = fb[key] || [];
    if (JSON.stringify(la) === JSON.stringify(lb)) continue;
    const sb = new Set(lb), sa = new Set(la);
    out.push(`${key}: mac ${la.length} / windows ${lb.length} (only mac ${la.filter((l) => !sb.has(l)).length}, only windows ${lb.filter((l) => !sa.has(l)).length})`);
  }
  return out;
}
const sizes = (d) => Object.entries(d).filter(([, l]) => l.length).map(([k, l]) => `${k}=${l.length}`).join(" ");

async function state(view) {
  const s = await view.call("RelayStatus").catch((e) => ({ state: `? ${String(e.message).slice(0, 80)}` }));
  return { s, text: `${view.instance.name}: ${s.state} seq ${s.lastSeq}/${s.headSeq} pending ${s.pending ?? "?"}${s.lastError ? ` err ${String(s.lastError).slice(0, 100)}` : ""}` };
}

/** Both postes quiet at the same head, dumps equal over two samples ≥ 6 s apart. */
async function converge(what, mac, win, { months, timeout = SETTLE_MS } = {}) {
  const deadline = Date.now() + timeout;
  let lastDiff = ["jamais au repos"], equalSince = 0, ref = "";
  while (Date.now() < deadline) {
    const [a, b] = await Promise.all([state(mac), state(win)]);
    const quiet = [a.s, b.s].every((s) => s.enabled && s.state === "online" && !s.pending && s.lastSeq >= s.headSeq) && a.s.headSeq === b.s.headSeq;
    if (!quiet) {
      lastDiff = [a.text, b.text];
      equalSince = 0;
      await sleep(2000);
      continue;
    }
    const [dm, dw] = await Promise.all([dump(mac, { months }), dump(win, { months })]);
    const diff = differences(dm, dw);
    if (diff.length) {
      lastDiff = diff;
      equalSince = 0;
      await sleep(2000);
      continue;
    }
    const fp = JSON.stringify(flat(dm)) + a.s.headSeq;
    if (!equalSince || fp !== ref) {
      equalSince = Date.now();
      ref = fp;
    } else if (Date.now() - equalSince >= 6000) {
      return sizes(dm);
    }
    await sleep(3000);
  }
  throw new Error(`${what}: pas de convergence en ${Math.round(timeout / 60000)} min — ${lastDiff.join(" ; ")}`);
}

// ------------------------------------------------------------------ cachet / signature UI flow
const ADD_SIGNATORY = "Ajouter un signataire";
/**
 * Paramètres société › Cachet et signatures: picks a cachet and a new
 * signatory's signature, saves, returns the stored digests. `pick(label,
 * input, file)` opens the file: setInputFiles on the Mac self-check, the real
 * Windows file dialog through winctl on the PC.
 */
async function letterheadAssets(view, { cachet, signature, pick, signatory }) {
  const { page } = view;
  // Signed in through the API: the page still shows the login screen until reloaded.
  await view.reload();
  await page.locator(".sidebar nav button").first().waitFor({ timeout: 30000 });
  await view.nav("Paramètres société");
  const assets = page.locator(".doc-assets");
  await assets.waitFor();
  await assets.scrollIntoViewIfNeeded();
  const before = await view.call("GetLetterhead");
  const known = new Set((before.signatories || []).map((s) => s.imagePng).filter(Boolean));
  const stampInput = assets.locator('input[type=file][aria-label="Fichier du cachet"]');
  await pick(assets.locator("label", { has: stampInput }), stampInput, cachet);
  await waitFor("cachet chargé", async () => (await assets.locator("img.doc-asset-thumb").count()) > 0 && !(await assets.locator(".is-busy").count()), { timeout: 30000 });
  const rows = assets.locator('[aria-label^="Signataire "]');
  if ((await rows.count()) < 6) await assets.getByRole("button", { name: ADD_SIGNATORY }).click();
  const row = rows.last();
  await row.getByLabel("Nom", { exact: true }).fill(signatory);
  const title = row.getByLabel("Qualité", { exact: true });
  if (await title.count()) await title.fill("Test de synchronisation");
  const sigInput = row.locator('input[type=file][aria-label^="Image de la signature de"]');
  await pick(row.locator("label", { has: sigInput }), sigInput, signature);
  await waitFor("signature chargée", async () => (await row.locator("img").count()) > 0, { timeout: 30000 });
  await page.locator(".settings-save button[type=submit]").click();
  const after = await waitFor("en-tête enregistré", async () => {
    const l = await view.call("GetLetterhead");
    const sig = (l.signatories || []).find((s) => s.name === signatory && s.imagePng && !known.has(s.imagePng));
    return l.stampPng && l.stampPng !== before.stampPng && sig ? l : null;
  }, { timeout: 30000 });
  const sig = after.signatories.find((s) => s.name === signatory && !known.has(s.imagePng));
  return { stamp: digest(after.stampPng), signature: digest(sig.imagePng), signatoryId: sig.id };
}

function images(dir, seed) {
  const cachet = join(dir, "cachet.png");
  writeFileSync(cachet, Buffer.from(noisyPNG(240, 120, seed), "base64"));
  const png = join(dir, "signature-src.png");
  writeFileSync(png, Buffer.from(noisyPNG(300, 100, seed + 1), "base64"));
  const jpg = join(dir, "signature.jpg");
  const r = spawnSync("sips", ["-s", "format", "jpeg", png, "--out", jpg], { encoding: "utf8" });
  if (r.status !== 0) throw new Error("sips: conversion JPEG impossible");
  return { cachet, signature: jpg };
}

// ------------------------------------------------------------------ main
const password = () => `Cross-${randomBytes(12).toString("base64url")}-9`;
const MAC_ADMIN = { username: "cross.mac", displayName: "Cross Mac", password: password(), role: "admin" };
const WIN_ADMIN = { username: "cross.win", displayName: "Cross Windows", password: password(), role: "admin" };
const WIN_LOCAL = { username: "cross.winlocal", displayName: "Cross Windows local", password: password(), role: "admin" };

let relay, mac, ui, pc, win, token;
let ok = true;
const months = async (view) => (await view.call("ListPeriods").catch(() => [])).map((p) => p.period).sort().slice(-2);

try {
  ok &&= await step("relais local sur le LAN, preuve d'application exigée", async () => {
    relay = await startLanRelay({
      root: join(RUN, "relay"), ip: LAN_IP, port: RELAY_PORT,
      release: { kid: env("CROSS_RELEASE_KID"), pub: env("CROSS_RELEASE_PUB") },
    });
    const required = relaySetting(relay.persist, "app_proof_required");
    if (Number(required) !== 1) throw new Error(`app_proof_required = ${required}`);
    return relay.url;
  });

  ok &&= await step("Mac : instance isolée, sauvegarde (copie) restaurée", async () => {
    mac = await startInstance("mac", { env: { RADEXPAIERH_TELEMETRY_URL: "http://127.0.0.1:9/" } });
    ui = await mac.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    await ui.call("RestoreDatabase", env("CROSS_BACKUP_COPY"));
    await waitFor("session réinitialisée", async () => !(await ui.call("GetAuthState")).authenticated, { timeout: 120000 });
    const r = spawnSync(env("CROSS_SANDBOXADMIN"), ["-data", mac.dataDir, "-user", MAC_ADMIN.username, "-display", MAC_ADMIN.displayName],
      { env: { ...process.env, CROSS_ADMIN_PASSWORD: MAC_ADMIN.password }, encoding: "utf8" });
    if (r.status !== 0) throw new Error((r.stderr || r.stdout).trim().slice(0, 300));
    await ui.reload();
    await ui.call("Login", MAC_ADMIN.username, MAC_ADMIN.password);
    // The copy must not open the MCP port of the real installation.
    await ui.call("SetMCPServer", false, 47811).catch(() => {});
    const employees = (await ui.call("ListEmployees", "", "", 1)).total;
    const periods = (await ui.call("ListPeriods")).length;
    await ui.shot("restored");
    return `${r.stdout.trim().replace(/^sandboxadmin: /, "")}; ${employees} salariés, ${periods} mois`;
  });

  ok &&= await step("Mac : compte du PC créé dans la base (synchronisé avec le groupe)", async () => {
    await ui.call("CreateUser", WIN_ADMIN);
  });

  if (ok) await step("Mac : parcours cachet + signature (sélecteurs, setInputFiles)", async () => {
    const dir = join(PRIVATE, "mac-images");
    mkdirSync(dir, { recursive: true });
    const files = images(dir, 4242);
    const got = await letterheadAssets(ui, {
      ...files, signatory: "Signataire Cross Mac",
      pick: async (_label, input, file) => input.setInputFiles(file),
    });
    await ui.page.screenshot({ path: join(SHOTS, "mac-letterhead-assets.png") });
    return `cachet ${got.stamp.split(":")[0]}, signature ${got.signature.split(":")[0]}`;
  });

  ok &&= await step("Mac : groupe créé sur le relais LAN (preuve d'application acceptée)", async () => {
    await ui.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Banc Mac-Windows", instanceLabel: "Mac (copie)" });
    await waitFor("Mac en ligne", async () => (await ui.call("RelayStatus")).state === "online", { timeout: 180000, interval: 1000 });
    token = (await ui.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 6 })).token;
    writeFileSync(join(PRIVATE, "join-token"), token, { mode: 0o600 });
    const s = await ui.call("RelayStatus");
    return `seq ${s.lastSeq}/${s.headSeq}; jeton dans ${join(PRIVATE, "join-token")}`;
  });

  pc = windowsPC({ ...WIN, privateDir: join(PRIVATE, "ssh") });
  const reachable = pc.reachable();
  if (!reachable) {
    note(`WAIT PC ${WIN.user}@${WIN.host} injoignable en SSH (réseau, sshd, ou WIN_PASSWORD / clé)`);
  } else {
    await step("PC : préflight (relais joignable, session de bureau, WebView2)", async () => {
      pc.pushScript();
      const lines = pc.ps("probe", `-RelayUrl ${relay.url}`);
      const skew = pc.clockSkewMs();
      note(`CLOCK PC − Mac = ${(skew / 1000).toFixed(1)} s (la preuve d'application tolère ±120 s, les horloges de synchro sont en UTC avec départage rang puis kid)`);
      const probe = Object.fromEntries(lines.filter((l) => l.startsWith("PROBE ")).map((l) => l.slice(6).split("=")));
      if (probe.relay !== "True") throw new Error(`le PC n'atteint pas ${relay.url} (pare-feu macOS ? routage ${WIN.host} → ${LAN_IP} ?)`);
      if (!probe.desktopUser) throw new Error("aucune session de bureau ouverte sur le PC");
      if (Math.abs(skew) > 60000) throw new Error(`horloge du PC décalée de ${Math.round(skew / 1000)} s`);
      return lines.map((l) => l.replace(/^PROBE /, "")).join(", ");
    });
  }

  if (MODE === "full" && ok && reachable) {
    const winDir = join(PRIVATE, "win-images");
    mkdirSync(winDir, { recursive: true });
    const files = images(winDir, 9001);
    let root = "";

    ok &&= await step("PC : profil dev effacé puis installé", async () => {
      pc.ps("wipe", "", { timeout: 120000 });
      pc.pushScript();
      const stage = [env("CROSS_WIN_EXE"), env("CROSS_WIN_PG_ARCHIVE"), env("CROSS_WINCTL_EXE"), files.cachet, files.signature];
      if (!pc.winctlUp()) {
        const tok = join(PRIVATE, "winctl-token");
        copyFileSync(env("WINCTL_TOKEN_FILE", join(process.env.HOME, ".radexpaierh-winctl-token")), tok);
        stage.push(tok);
      }
      pc.scp(stage, "radex-cross/");
      root = pc.ps("install").find((l) => l.startsWith("INSTALLED ")).slice(10);
      return root;
    });

    ok &&= await step("PC : winctl joignable", async () => {
      if (!pc.winctlUp()) {
        pc.ps("winctl-start");
        await waitFor("winctl", async () => pc.winctlUp(), { timeout: 30000, interval: 1000 });
      }
      return pc.winctl("info");
    });

    ok &&= await step("PC : application lancée, WebView2 pilotée par CDP", async () => {
      pc.ps("launch");
      win = await pc.connect();
      const auth = await win.ready();
      if (auth.setupRequired) await win.call("CreateInitialAdmin", WIN_LOCAL);
      else throw new Error("le profil dev n'était pas vierge");
      await win.reload();
      await win.shot(SHOTS, "fresh");
      pc.winctl("shot", join(SHOTS, "win-desktop-fresh.png"), "1280");
    });

    ok &&= await step("PC : adhésion au groupe (jeton ; « Repartir » si le PC a des données)", async () => {
      const preview = await win.call("RelayJoinPreview", token);
      const mode = preview.needsChoice ? "replace" : "";
      await win.call("RelayJoin", { token, instanceLabel: "PC Windows (dev)", mode, targetSiteId: "", targetSiteName: "" });
      await waitFor("adhésion terminée", async () => {
        const s = await win.call("RelayStatus");
        if (s.join?.error) throw new Error(s.join.error);
        return (!s.join && s.configured && s.state === "online") || s.join?.phase === "done";
      }, { timeout: SETTLE_MS, interval: 2000 });
      return mode ? "mode replace" : "PC vierge, adhésion simple";
    });

    const signIn = async () => {
      const auth = await win.call("GetAuthState");
      if (auth.authenticated) return auth.user?.username;
      for (const user of [WIN_LOCAL, WIN_ADMIN]) {
        try {
          await win.call("Login", user.username, user.password);
          return user.username;
        } catch {}
      }
      throw new Error("aucun compte du banc n'ouvre de session sur le PC");
    };

    ok &&= await step("convergence initiale : dumps complets identiques", async () => {
      const who = await signIn();
      const sizesText = await converge("convergence initiale", ui, win);
      await win.reload();
      await win.shot(SHOTS, "after-join");
      return `session PC ${who}; ${sizesText}`;
    });

    if (ok) await step("édition Mac → PC puis PC → Mac", async () => {
      const site = (await ui.call("ListSites")).find((s) => s.enabled !== false)?.id;
      await ui.call("SaveEmployee", newEmployee("XM-0001", site, { jobTitle: "Créé sur le Mac" }));
      await waitFor("XM-0001 sur le PC", async () => (await win.call("ListEmployees", "", "XM-0001", 1)).total === 1, { timeout: 120000, interval: 1000 });
      await win.call("SaveEmployee", newEmployee("XW-0001", site, { jobTitle: "Créé sur le PC" }));
      const mine = (await win.call("ListEmployees", "", "XM-0001", 1)).items[0];
      await win.call("SaveEmployee", { ...mine, jobTitle: "Modifié sur le PC" });
      const theirs = (await ui.call("ListEmployees", "", "XW-0001", 1)).items[0]
        || await waitFor("XW-0001 sur le Mac", async () => (await ui.call("ListEmployees", "", "XW-0001", 1)).items[0], { timeout: 120000, interval: 1000 });
      await ui.call("SaveEmployee", { ...theirs, jobTitle: "Modifié sur le Mac" });
      await waitFor("modifications croisées", async () => {
        const [a, b] = await Promise.all([
          ui.call("ListEmployees", "", "XM-0001", 1), win.call("ListEmployees", "", "XW-0001", 1)]);
        return a.items[0]?.jobTitle === "Modifié sur le PC" && b.items[0]?.jobTitle === "Modifié sur le Mac";
      }, { timeout: 120000, interval: 1000 });
      return await converge("après éditions", ui, win, { months: await months(ui) });
    });

    if (ok) await step("PC : cachet PNG + signature JPG par la vraie boîte de dialogue Windows (winctl)", async () => {
      const winPath = (name) => `${root}\\inbox\\${name}`;
      let n = 0;
      const got = await letterheadAssets(win, {
        cachet: "cachet.png", signature: "signature.jpg", signatory: "Signataire Cross PC",
        pick: async (label) => {
          await label.scrollIntoViewIfNeeded();
          const box = await label.boundingBox();
          await win.page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
          await sleep(2500); // the native dialog opens on the desktop
          n++;
          pc.winctl("shot", join(SHOTS, `win-file-dialog-${n}.png`), "1280");
          pc.winctl("type", winPath(n === 1 ? "cachet.png" : "signature.jpg"));
          await sleep(300);
          pc.winctl("key", "enter");
          await sleep(1500);
        },
      });
      await win.shot(SHOTS, "letterhead-assets");
      await waitFor("cachet et signature sur le Mac", async () => {
        const l = await ui.call("GetLetterhead");
        const s = (l.signatories || []).find((x) => x.id === got.signatoryId);
        return digest(l.stampPng) === got.stamp && s && digest(s.imagePng) === got.signature;
      }, { timeout: 180000, interval: 2000 });
      return `cachet ${got.stamp.split(":")[0]} et signature ${got.signature.split(":")[0]} identiques sur le Mac`;
    });

    if (ok) await step("PC : application arrêtée en pleine synchro puis relancée", async () => {
      const site = (await ui.call("ListSites")).find((s) => s.enabled !== false)?.id;
      const ids = Array.from({ length: 30 }, (_, i) => `XM-R${String(i + 1).padStart(3, "0")}`);
      for (const [i, id] of ids.entries()) {
        await ui.call("SaveEmployee", newEmployee(id, site, { jobTitle: "Rafale avant redémarrage" }));
        if (i === 9) {
          await win.close();
          pc.ps("stop", "", { timeout: 60000 });
        }
      }
      const status = pc.ps("status").join(" ");
      await sleep(3000);
      pc.ps("launch");
      win = await pc.connect();
      await win.ready();
      await win.reload();
      await signIn();
      await waitFor("rafale complète sur le PC", async () => (await win.call("ListEmployees", "", "XM-R", 50)).total === ids.length, { timeout: SETTLE_MS, interval: 2000 });
      const sizesText = await converge("après redémarrage", ui, win, { months: await months(ui) });
      await win.shot(SHOTS, "after-restart");
      return `${status}; ${sizesText}`;
    });

    if (ok) await step("convergence finale : dumps complets identiques", async () => converge("finale", ui, win));
    const skew = pc.clockSkewMs();
    note(`CLOCK fin : PC − Mac = ${(skew / 1000).toFixed(1)} s`);
  } else if (MODE === "full" && !reachable) {
    ok = false;
  }
} catch (error) {
  ok = false;
  note(`FAIL inattendu — ${String(error.message).split("\n")[0].slice(0, 300)}`);
} finally {
  note("NOTE horloges : la synchro range les écritures par horodatage UTC (dernier écrivain gagne, départage rang puis kid) ; " +
    "un PC décalé fait gagner ses écritures à tort ou perdre les siennes, et au-delà de ±120 s le relais refuse en silence (404) ses requêtes signées (preuve d'application, X-Paie-Ts). " +
    "Mesure ci-dessus (CLOCK) ; à corriger par w32tm /resync sur le PC avant de conclure sur un écart d'ordre.");
  writeReport();
  await win?.close().catch(() => {});
  if (pc && MODE === "full" && env("CROSS_KEEP_WIN", "0") !== "1" && pc.reachable()) {
    try {
      pc.ps("wipe", "", { timeout: 120000 });
      note("PC : profil dev effacé (données synchronisées comprises)");
    } catch (error) {
      note(`PC : effacement du profil dev impossible — ${String(error.message).slice(0, 200)}`);
    }
  }
  pc?.closeTunnels();
  await mac?.stop().catch(() => {});
  await relay?.stop().catch(() => {});
  await closeBrowser();
  writeReport();
  console.log(`cross: rapport ${join(SHOTS, "report.txt")}`);
  process.exit(ok && !report.some((l) => l.startsWith("FAIL")) ? 0 : 1);
}
