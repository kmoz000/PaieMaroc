#!/usr/bin/env node
// Quick visual check of one screen in the browser demo (no Go backend):
// starts Vite on a free port, opens a page, optionally clicks through to a
// state, screenshots it at each width / language / theme and runs the layout
// inspector (frontend/scripts/layout-inspect.mjs) on each.
//
//   e2e/heavy.sh node e2e/shot.mjs --page=hrdocs --sidebar=closed
//   e2e/heavy.sh node e2e/shot.mjs --page=employees --click=.person-open --lang=fr,ar --theme=light,dark
//
// Options:
//   --page=<id>        sidebar route (nav.<id> catalog key), default overview
//   --click=<css>      click a selector after opening the page (repeatable, in order)
//   --sidebar=closed   collapse the sidebar to the icon rail first
//   --widths=1100,1440 window widths (height --height=800)
//   --lang=fr,ar  --theme=light,dark
//   --out=<dir>        default $TMPDIR/radex-shots (printed at the end)
//   --full             full-page screenshots
//   --headed           visible Chromium window, actions slowed down (E2E_SLOWMO)
// Exit code 1 when the inspector reports an issue.
import { spawn } from "node:child_process";
import { mkdirSync, readFileSync } from "node:fs";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { launchBrowser } from "./lib/browser.mjs";
import { inspect, issueId } from "../frontend/scripts/layout-inspect.mjs";

const frontend = fileURLToPath(new URL("../frontend", import.meta.url));
const argv = process.argv.slice(2);
const opt = (name, def) => argv.find((a) => a.startsWith(`--${name}=`))?.split("=").slice(1).join("=") ?? def;
const list = (name, def) => opt(name, def).split(",").filter(Boolean);
const page = opt("page", "overview");
const clicks = argv.filter((a) => a.startsWith("--click=")).map((a) => a.slice(8));
const closed = opt("sidebar", "open") === "closed";
const widths = list("widths", "1100,1440").map(Number);
const height = Number(opt("height", "800"));
const langs = list("lang", "fr");
const themes = list("theme", "light");
const full = argv.includes("--full");
if (argv.includes("--headed")) process.env.E2E_HEADED = "1";
const out = opt("out", join(tmpdir(), "radex-shots"));
mkdirSync(out, { recursive: true });

const freePort = () =>
  new Promise((resolve) => {
    const s = createServer();
    s.listen(0, () => {
      const { port } = s.address();
      s.close(() => resolve(port));
    });
  });

function label(lang, key) {
  const src = readFileSync(join(frontend, `src/i18n/locales/${lang}.ts`), "utf8");
  const m = src.match(new RegExp(`^\\s+"${key.replace(".", "\\.")}": ("(?:[^"\\\\]|\\\\.)*"),?$`, "m"));
  return m ? JSON.parse(m[1]) : null;
}

const port = await freePort();
const vite = spawn("npx", ["vite", "--port", String(port), "--strictPort", "--logLevel", "warn"], { cwd: frontend, stdio: "ignore", detached: true });
const stopVite = () => {
  try {
    process.kill(-vite.pid, "SIGTERM");
  } catch {}
};
process.on("exit", stopVite);
process.on("SIGINT", () => process.exit(130));
process.on("SIGTERM", () => process.exit(143));

let browser;
let issues = 0;
try {
  const deadline = Date.now() + 60000;
  for (;;) {
    try {
      if ((await fetch(`http://localhost:${port}/`)).ok) break;
    } catch {}
    if (Date.now() > deadline) throw new Error("Vite n’a pas démarré en 60 s");
    await new Promise((r) => setTimeout(r, 300));
  }
  browser = await launchBrowser();
  for (const lang of langs)
    for (const theme of themes) {
      const ctx = await browser.newContext({ viewport: { width: widths[0], height } });
      await ctx.addInitScript(([l, th]) => {
        if (l === "fr") localStorage.removeItem("radex.locale");
        else localStorage.setItem("radex.locale", l);
        localStorage.setItem("paiemaroc.theme", th);
        localStorage.setItem("radex.guide.autoTours", "off");
      }, [lang, theme]);
      const p = await ctx.newPage();
      await p.goto(`http://localhost:${port}/`);
      await p.waitForSelector("nav[aria-label] button", { timeout: 30000 });
      await p.waitForTimeout(800);
      const name = label(lang, `nav.${page}`);
      if (!name) throw new Error(`page inconnue : nav.${page}`);
      await p.locator(".sidebar nav button", { hasText: name }).first().click();
      if (closed && (await p.getAttribute("#sidebar-toggle", "aria-expanded")) === "true") await p.click("#sidebar-toggle");
      for (const sel of clicks) {
        await p.locator(sel).first().click({ timeout: 8000 });
        await p.waitForTimeout(300);
      }
      await p.waitForTimeout(500);
      for (const w of widths) {
        await p.setViewportSize({ width: w, height });
        await p.waitForTimeout(300);
        const file = join(out, `${page}${closed ? "-rail" : ""}${clicks.length ? "-state" : ""}--${w}-${lang}-${theme}.png`);
        await p.screenshot({ path: file, fullPage: full });
        const found = await p.evaluate(inspect);
        issues += found.length;
        console.log(`${file}${found.length ? "" : "  ok"}`);
        for (const i of found) console.log(`  ${i.kind}: ${issueId(i)}`);
      }
      await ctx.close();
    }
} finally {
  await browser?.close();
  stopVite();
}
process.exit(issues ? 1 : 0);
