// Remote control of a dev build on the Windows test PC (e2e/cross, see
// ../README.md « Mac ↔ Windows »):
//   - SSH / scp with the password from WIN_PASSWORD given through SSH_ASKPASS
//     (as windows/winctl.sh does), never on a command line or in a log;
//   - windows/cross.ps1 for everything on the PC (wipe / install / launch /
//     stop of the dev profile %LOCALAPPDATA%\RadexPaieRH-dev, never a real install);
//   - WebView2's Chrome DevTools Protocol (the app is launched with
//     --remote-debugging-port) tunnelled over SSH and driven with
//     playwright-core's chromium.connectOverCDP: the same `view.call()` as the
//     Mac harness, so lib/sync-matrix.mjs dump() works on both sides;
//   - winctl (windows/winctl.sh) for what the page cannot do: native dialogs.
import { spawnSync } from "node:child_process";
import { chmodSync, mkdirSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { setTimeout as sleep } from "node:timers/promises";
import { chromiumApi } from "./browser.mjs";

const HERE = resolve(fileURLToPath(import.meta.url), "..");
const WINDOWS_DIR = resolve(HERE, "../windows");
export const REMOTE_PS = "radex-cross-ps\\cross.ps1";

/**
 * A handle on the PC. `privateDir` (0700, under the run dir) holds the askpass
 * helper and the SSH control sockets.
 */
export function windowsPC({ host, user, privateDir, cdpLocalPort = 19222, cdpRemotePort = 9222, pgPort = 55491 }) {
  mkdirSync(privateDir, { recursive: true, mode: 0o700 });
  const env = { ...process.env, WIN_HOST: host, WIN_USER: user };
  const opts = ["-o", "ConnectTimeout=10", "-o", "ServerAliveInterval=30", "-o", "BatchMode=" + (process.env.WIN_PASSWORD ? "no" : "yes")];
  if (process.env.WIN_PASSWORD) {
    const askpass = join(privateDir, "askpass");
    writeFileSync(askpass, '#!/bin/sh\nprintf "%s\\n" "$WIN_PASSWORD"\n');
    chmodSync(askpass, 0o700);
    Object.assign(env, { SSH_ASKPASS: askpass, SSH_ASKPASS_REQUIRE: "force", DISPLAY: env.DISPLAY || ":0" });
    opts.push("-o", "PreferredAuthentications=password", "-o", "PubkeyAuthentication=no");
  }
  const target = `${user}@${host}`;
  const cdpSock = join(privateDir, "cdp.sock");

  const run = (cmd, args, { timeout = 120000, input } = {}) => {
    const r = spawnSync(cmd, args, { env, encoding: "utf8", timeout, input });
    return { status: r.status ?? 1, stdout: r.stdout || "", stderr: (r.stderr || "").trim() || (r.error ? String(r.error.message) : "") };
  };
  const pc = {
    host, user, cdpLocalPort, cdpRemotePort, pgPort,
    /** Runs a command on the PC; throws with the remote stderr on failure. */
    ssh(command, options) {
      const r = run("ssh", [...opts, target, command], options);
      if (r.status !== 0) throw new Error(`ssh ${host}: ${r.stderr.split("\n").slice(-3).join(" ") || `code ${r.status}`}`);
      return r.stdout;
    },
    /** True when SSH answers (auth included). */
    reachable() {
      return run("ssh", [...opts, "-o", "ConnectTimeout=6", target, "echo ok"], { timeout: 20000 }).stdout.includes("ok");
    },
    scp(files, remoteDir) {
      const r = run("scp", ["-q", ...opts, ...files, `${target}:${remoteDir}`], { timeout: 600000 });
      if (r.status !== 0) throw new Error(`scp vers ${host}: ${r.stderr.split("\n").slice(-2).join(" ")}`);
    },
    /** windows/cross.ps1 -Action <action>; returns its stdout lines. */
    ps(action, extra = "", options) {
      return pc.ssh(`powershell -NoProfile -ExecutionPolicy Bypass -File ${REMOTE_PS} -Action ${action} -CdpPort ${cdpRemotePort} -PgPort ${pgPort} ${extra}`, options)
        .split(/\r?\n/).filter(Boolean);
    },
    /** Copies windows/cross.ps1 (every run: the PC never keeps a stale copy). */
    pushScript() {
      pc.ssh('powershell -NoProfile -Command "New-Item -ItemType Directory -Force radex-cross,radex-cross-ps | Out-Null"');
      pc.scp([join(WINDOWS_DIR, "cross.ps1")], "radex-cross-ps/");
    },
    /** PC clock minus Mac clock in ms (midpoint of the SSH round trip). */
    clockSkewMs() {
      const before = Date.now();
      const line = pc.ps("clock").find((l) => l.startsWith("CLOCK "));
      const after = Date.now();
      return Number(line.slice(6)) - Math.round((before + after) / 2);
    },
    tunnelCdp() {
      if (run("ssh", ["-S", cdpSock, "-O", "check", target]).status === 0) return;
      const r = run("ssh", [...opts, "-o", "ExitOnForwardFailure=yes", "-M", "-S", cdpSock, "-f", "-N",
        "-L", `${cdpLocalPort}:127.0.0.1:${cdpRemotePort}`, target], { timeout: 30000 });
      if (r.status !== 0) throw new Error(`tunnel CDP: ${r.stderr.split("\n").slice(-2).join(" ")}`);
    },
    closeTunnels() {
      run("ssh", ["-S", cdpSock, "-O", "exit", target], { timeout: 10000 });
      winctlRaw(["close"]);
    },
    /** windows/winctl.sh <args…> (its own tunnel); throws on failure. */
    winctl(...args) {
      const r = winctlRaw(args);
      if (r.status !== 0) throw new Error(`winctl ${args[0]}: ${r.stderr.split("\n").slice(-2).join(" ") || `code ${r.status}`}`);
      return r.stdout.trim();
    },
    winctlUp: () => winctlRaw(["info"]).status === 0,
    /**
     * Connects to the app's WebView2 over the tunnel and returns a view with
     * the harness API (call, shot, nav, reload, ready, login).
     */
    async connect({ timeout = 180000 } = {}) {
      pc.tunnelCdp();
      const base = `http://127.0.0.1:${cdpLocalPort}`;
      const deadline = Date.now() + timeout;
      let browser, page;
      while (Date.now() < deadline) {
        try {
          if (!browser) browser = await chromiumApi().connectOverCDP(base, { timeout: 10000 });
          page = browser.contexts().flatMap((c) => c.pages()).find((p) => !p.url().startsWith("devtools://"));
          if (page) break;
        } catch {
          browser = undefined;
        }
        await sleep(1000);
      }
      if (!page) throw new Error(`WebView2 de ${host} injoignable via CDP (${base}) : l'application tourne-t-elle dans le bureau ?`);
      page.setDefaultTimeout(20000);
      page.on("dialog", (d) => d.accept().catch(() => {}));
      return remoteView(page, browser, "windows");
    },
  };
  function winctlRaw(args) {
    return run(join(WINDOWS_DIR, "winctl.sh"), args, { timeout: 60000 });
  }
  return pc;
}

/** Harness-like view over a page reached through CDP. */
export function remoteView(page, browser, name) {
  const view = {
    instance: { name }, page, browser,
    async call(method, ...args) {
      return page.evaluate(async ([m, a]) => {
        try {
          return await window.go.main.App[m](...a);
        } catch (error) {
          throw new Error(`${m}: ${typeof error === "string" ? error : error?.message || JSON.stringify(error)}`);
        }
      }, [method, args]);
    },
    async ready({ timeout = 240000 } = {}) {
      const deadline = Date.now() + timeout;
      while (Date.now() < deadline) {
        try {
          await page.waitForFunction(() => window.go?.main?.App?.GetAuthState, null, { timeout: 5000 });
          return await view.call("GetAuthState");
        } catch {
          await sleep(1000);
        }
      }
      throw new Error("base de données du PC jamais prête");
    },
    async reload() {
      await page.reload({ waitUntil: "domcontentloaded" });
      await page.waitForFunction(() => window.go?.main?.App?.GetAuthState, null, { timeout: 30000 });
    },
    async nav(label) {
      await page.locator(".sidebar nav button", { hasText: label }).first().click();
      await page.waitForTimeout(500);
    },
    async shot(dir, label) {
      const path = join(dir, `${name}-${label}.png`.replace(/[^\w.-]+/g, "_"));
      await page.screenshot({ path }).catch(() => {});
      return path;
    },
    /** Disconnects playwright only: the app keeps running. */
    async close() {
      await browser?.close().catch(() => {});
    },
  };
  return view;
}
