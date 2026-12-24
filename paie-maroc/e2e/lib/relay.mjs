// Local sync relay: the Cloudflare Worker in ../../relay run by
// `wrangler dev --local` (workerd + simulated D1 / Durable Objects / R2,
// state in the run dir). Never --remote, never logged in.
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, openSync, readFileSync, rmSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { RUN_DIR, freePort, stopProcess, track, waitFor } from "./harness.mjs";

const RELAY_DIR = resolve(fileURLToPath(import.meta.url), "../../../../relay");
const WRANGLER = join(RELAY_DIR, "node_modules", ".bin", "wrangler");
const ENV = {
  ...process.env,
  CI: "1", // no prompts
  WRANGLER_HIDE_BANNER: "true",
  WRANGLER_SEND_METRICS: "false",
  CLOUDFLARE_API_TOKEN: "", // make sure nothing remote can be reached
  CLOUDFLARE_ACCOUNT_ID: "",
};

// relay/.wrangler is removed at stop when the suite created it (also after a restart).
const wranglerDir = join(RELAY_DIR, ".wrangler");
const hadWranglerDir = existsSync(wranglerDir);

// The D1 database is addressed by its binding ("DB"), which survives renames
// of database_name in wrangler.jsonc.
export async function startRelay({ name = "relay", port: fixedPort } = {}) {
  const root = join(RUN_DIR, name);
  const persist = join(root, "state");
  mkdirSync(persist, { recursive: true });
  const logFile = join(root, "wrangler.log");
  const migrate = spawnSync(WRANGLER, ["d1", "migrations", "apply", "DB", "--local", "--persist-to", persist], {
    cwd: RELAY_DIR, env: ENV, encoding: "utf8", timeout: 120000,
  });
  if (migrate.status !== 0) throw new Error(`migrations D1 locales: ${migrate.stderr || migrate.stdout}`);
  // wrangler writes relay/.wrangler/tmp even with --persist-to: removed at stop if we created it.
  const port = fixedPort || await freePort();
  const inspector = await freePort();
  const out = openSync(logFile, "a");
  const child = track(name, spawn(WRANGLER, [
    "dev", "--local", "--ip", "127.0.0.1", "--port", String(port), "--inspector-port", String(inspector),
    "--persist-to", persist, "--show-interactive-dev-session=false", "--var", "IP_HASH_SALT:e2e-local-salt",
  ], { cwd: RELAY_DIR, env: ENV, stdio: ["ignore", out, out], detached: true }));
  const url = `http://127.0.0.1:${port}`;
  try {
    await waitFor(`relais local ${url}`, async () => {
      const response = await fetch(url + "/").catch(() => null);
      return response !== null;
    }, { timeout: 300000, interval: 500 }); // wrangler dev first runs the Rust worker build (relay/rust, cargo)
  } catch (error) {
    // The caller never gets the relay to stop: a live wrangler would keep the spec process alive.
    try { process.kill(-child.pid, "SIGKILL"); } catch {}
    throw error;
  }
  let stopped = false;
  const relay = {
    url, port, logFile,
    log: () => readFileSync(logFile, "utf8"),
    async stop() {
      if (stopped) return;
      stopped = true;
      // wrangler spawns workerd: kill the whole process group.
      try { process.kill(-child.pid, "SIGTERM"); } catch {}
      await stopProcess(child, 5000);
      try { process.kill(-child.pid, "SIGKILL"); } catch {}
      if (!hadWranglerDir) rmSync(wranglerDir, { recursive: true, force: true });
    },
    /** Stops the relay and starts it again on the same port with the same state (D1, Durable Objects, R2). */
    async restart({ downMs = 0 } = {}) {
      await relay.stop();
      await waitFor(`port ${port} libéré`, async () => (await fetch(url + "/").catch(() => null)) === null, { timeout: 20000 });
      if (downMs) await new Promise((r) => setTimeout(r, downMs));
      return startRelay({ name, port });
    },
  };
  return relay;
}
