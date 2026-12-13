#!/usr/bin/env node
// Visual review: screenshots of every page at 1366 and 390 px wide, light and
// dark, plus the transferred weight of the home page (all lazy images
// scrolled into view). Needs a running site: `npx wrangler dev` (default
// http://localhost:8787) or pass --base <url>. Output: $TMPDIR/site-review/.

import { mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { chromium } from "playwright-core";

const args = process.argv.slice(2);
const base = args.includes("--base") ? args[args.indexOf("--base") + 1] : "http://localhost:8787";
const out = path.join(process.env.TMPDIR ?? tmpdir(), "site-review");
mkdirSync(out, { recursive: true });

const pages = ["/", "/fonctionnalites/", "/alternative-sage-100-paie/", "/articles/", "/articles/calcul-ir-2026-bareme-maroc/", "/telecharger/", "/support/", "/faq/", "/contact/", "/confidentialite/", "/conditions/", "/mentions-legales/", "/securite/", "/changelog/", "/nexiste-pas/"];
const only = args.includes("--pages") ? args[args.indexOf("--pages") + 1].split(",") : pages;
const widths = [1366, 390];
const themes = ["light", "dark"];

const browser = await chromium.launch({ headless: true });
const report = [];
try {
  for (const theme of themes) {
    for (const width of widths) {
      const context = await browser.newContext({ viewport: { width, height: width > 800 ? 768 : 844 }, colorScheme: theme, deviceScaleFactor: 1 });
      const page = await context.newPage();
      const consoleErrors = [];
      page.on("console", (m) => m.type() === "error" && consoleErrors.push(m.text()));
      page.on("pageerror", (e) => consoleErrors.push(e.message));
      for (const p of only) {
        let bytes = 0;
        const onResp = async (r) => {
          try { bytes += (await r.body()).length; } catch {}
        };
        page.on("response", onResp);
        await page.goto(base + p, { waitUntil: "load" });
        await page.waitForTimeout(400);
        // Scroll through so lazy images load (realistic total weight).
        await page.evaluate(async () => {
          for (let y = 0; y < document.body.scrollHeight; y += 600) { window.scrollTo(0, y); await new Promise((r) => setTimeout(r, 60)); }
          window.scrollTo(0, 0);
        });
        await page.waitForTimeout(600);
        page.off("response", onResp);
        const name = `${p === "/" ? "home" : p.replace(/\//g, "") || "home"}-${width}-${theme}.png`;
        await page.screenshot({ path: path.join(out, name), fullPage: true });
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth);
        report.push({ page: p, width, theme, kb: Math.round(bytes / 1024), overflow, errors: consoleErrors.splice(0) });
      }
      await context.close();
    }
  }
} finally {
  await browser.close();
}
for (const r of report) {
  console.log(`${r.page.padEnd(20)} ${String(r.width).padStart(4)} ${r.theme.padEnd(5)} ${String(r.kb).padStart(5)} KB${r.overflow ? "  HORIZONTAL OVERFLOW" : ""}${r.errors.length ? "  errors: " + r.errors.join(" | ").slice(0, 200) : ""}`);
}
console.log(`Screenshots: ${out}`);
