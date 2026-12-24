// Local sync relay reachable from the LAN, for the Mac ↔ Windows rig: the
// Worker in ../../relay run by `wrangler dev --local` (workerd + simulated
// D1 / Durable Objects / R2), bound to the Mac's LAN address, state persisted
// under the rig's $TMPDIR run dir. Never --remote, no Cloudflare credentials
// (the API token is blanked), the production route in wrangler.jsonc is only
// used as a name: --local-upstream makes the Worker see the LAN authority, the
// one the app signs in its release proof.
//
// App release proof (relay/PROTOCOL.md V3.8): the rig injects a throwaway
// Ed25519 release key into both builds; its public key is written into the
// local D1 `app_releases` and `app_proof_required` is switched on, so a
// request without a valid proof gets the silent 404 exactly as in production.
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, openSync, rmSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { freePort, stopProcess, track, waitFor } from "../lib/harness.mjs";

const RELAY_DIR = resolve(fileURLToPath(import.meta.url), "../../../../relay");
const WRANGLER = join(RELAY_DIR, "node_modules", ".bin", "wrangler");
const ENV = {
  ...process.env,
  CI: "1",
  WRANGLER_HIDE_BANNER: "true",
  WRANGLER_SEND_METRICS: "false",
  CLOUDFLARE_API_TOKEN: "",
  CLOUDFLARE_ACCOUNT_ID: "",
};
const wranglerDir = join(RELAY_DIR, ".wrangler");
const hadWranglerDir = existsSync(wranglerDir);

function wrangler(args, what) {
  const r = spawnSync(WRANGLER, args, { cwd: RELAY_DIR, env: ENV, encoding: "utf8", timeout: 180000 });
  if (r.status !== 0) throw new Error(`${what}: ${(r.stderr || r.stdout || "").split("\n").slice(-8).join("\n")}`);
  return r.stdout;
}

/**
 * Starts the relay on http://<ip>:<port>. `release` = { kid, pub } registers
 * the rig's release key and makes the app proof mandatory.
 */
export async function startLanRelay({ root, ip, port, release }) {
  const persist = join(root, "state");
  mkdirSync(persist, { recursive: true });
  wrangler(["d1", "migrations", "apply", "DB", "--local", "--persist-to", persist], "migrations D1 locales");
  if (release) {
    if (!/^[0-9a-f]{32}$/.test(release.kid) || !/^[A-Za-z0-9_-]{43}$/.test(release.pub)) throw new Error("clé de version invalide");
    wrangler(["d1", "execute", "DB", "--local", "--persist-to", persist, "--command",
      `INSERT OR REPLACE INTO app_releases (kid, version, pub, active, added_at) VALUES ('${release.kid}', 'cross-rig', '${release.pub}', 1, ${Date.now()});` +
      ` INSERT INTO relay_settings (key, value) VALUES ('app_proof_required', 1) ON CONFLICT (key) DO UPDATE SET value = 1;`],
    "clé de version dans D1");
  }
  const inspector = await freePort();
  const logFile = join(root, "wrangler.log");
  const out = openSync(logFile, "a");
  const child = track("relay-lan", spawn(WRANGLER, [
    "dev", "--local", "--ip", ip, "--port", String(port), "--local-upstream", `${ip}:${port}`,
    "--inspector-port", String(inspector), "--persist-to", persist, "--show-interactive-dev-session=false",
    "--var", "IP_HASH_SALT:cross-local-salt",
  ], { cwd: RELAY_DIR, env: ENV, stdio: ["ignore", out, out], detached: true }));
  const url = `http://${ip}:${port}`;
  try {
    // The first start builds the Rust Worker (relay/rust, cargo): up to a few minutes.
    await waitFor(`relais local ${url}`, async () => (await fetch(url + "/").catch(() => null)) !== null, { timeout: 420000, interval: 1000 });
  } catch (error) {
    try { process.kill(-child.pid, "SIGKILL"); } catch {}
    throw error;
  }
  let stopped = false;
  return {
    url, logFile, persist,
    async stop() {
      if (stopped) return;
      stopped = true;
      try { process.kill(-child.pid, "SIGTERM"); } catch {}
      await stopProcess(child, 5000);
      try { process.kill(-child.pid, "SIGKILL"); } catch {}
      if (!hadWranglerDir) rmSync(wranglerDir, { recursive: true, force: true });
    },
  };
}

/** Reads one relay setting back from the local D1 (sanity check of the proof switch). */
export function relaySetting(persist, key) {
  const raw = wrangler(["d1", "execute", "DB", "--local", "--persist-to", persist, "--json", "--command",
    `SELECT value FROM relay_settings WHERE key = '${key.replace(/[^a-z_]/g, "")}'`], "lecture D1");
  try {
    return JSON.parse(raw)[0].results[0]?.value;
  } catch {
    return undefined;
  }
}
