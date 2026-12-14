// Layout audit of the screens the browser demo cannot reach (real backend):
// first-run wizard, login, the template editor, the letterhead designer and
// documents RH. Same in-page checks as `npm run audit:layout`
// (frontend/scripts/layout-inspect.mjs): no horizontal page scroll, no
// clipped control, dialogs inside the window, no interface text below 12 px,
// at every window size / zoom, in French and Arabic (RTL).
// Not part of `make e2e`; run with  make e2e SPEC=layout
// (E2E_SHOTS_DIR=<dir> keeps the screenshots).
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { mkdirSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { ADMIN, closeBrowser, firstRunWizard, startInstance } from "../lib/harness.mjs";
import { inspect, issueId, SIZES, sizeKey, viewportOf } from "../../frontend/scripts/layout-inspect.mjs";

const OUT = join(process.env.E2E_SHOTS_DIR || join(tmpdir(), "radex-layout-shots"), "native");
const SHOT_SIZES = new Set(["1120x700", "1280x720", "1366x768"]);
let app;
let ui;
const problems = new Map();

/** Runs the checks at every size; screenshots a few; records issues. */
async function audit(name, lang) {
  const p = ui.page;
  for (const size of SIZES) {
    await p.setViewportSize(viewportOf(size));
    await p.waitForTimeout(250);
    for (const issue of await p.evaluate(inspect)) {
      const id = `${lang} ${name}: ${issueId(issue)}`;
      if (!problems.has(id)) problems.set(id, []);
      problems.get(id).push(sizeKey(size));
    }
    if (SHOT_SIZES.has(sizeKey(size))) await p.screenshot({ path: join(OUT, `${name}--${sizeKey(size)}-${lang}.png`) });
  }
  await p.setViewportSize({ width: 1366, height: 768 });
}

async function setLanguage(lang) {
  await ui.page.evaluate((l) => localStorage.setItem("radex.locale", l), lang);
  if (lang === "fr") await ui.page.evaluate(() => localStorage.removeItem("radex.locale"));
}

describe("layout: screens behind the real backend", () => {
  before(async () => {
    mkdirSync(OUT, { recursive: true });
    app = await startInstance("layout");
    ui = await app.open();
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("first-run wizard, login, template editor and letterhead fit every size", async () => {
    const p = ui.page;
    for (const lang of ["ar", "fr"]) {
      await setLanguage(lang);
      await ui.reload();
      await p.locator(".first-run, .wizard, form, main").first().waitFor({ timeout: 20000 });
      await p.waitForTimeout(800);
      await audit("first-run", lang);
    }
    // French: the wizard helper drives French labels.
    await firstRunWizard(p, ADMIN);
    await p.waitForSelector(".sidebar nav button", { timeout: 60000 });

    for (const lang of ["fr", "ar"]) {
      await ui.call("Logout");
      await setLanguage(lang);
      await ui.reload();
      await p.locator("form input[type=password]").first().waitFor({ timeout: 20000 });
      await p.waitForTimeout(600);
      await audit("login", lang);
      await ui.call("Login", ADMIN.username, ADMIN.password);
      await ui.call("SetMyLanguage", lang).catch(() => {});
      await ui.reload();
      await p.waitForSelector(".sidebar nav button", { timeout: 20000 });
      await p.waitForTimeout(600);
      // Settings › templates (index 2) and › company (letterhead designer).
      const settings = p.locator(".sidebar nav button").last();
      await settings.click();
      await p.locator(".settings-tabs [role=tab]").nth(1).click();
      await p.locator(".wd-page").first().waitFor({ timeout: 30000 });
      await p.waitForTimeout(800);
      await audit("template-editor", lang);
      await p.locator(".settings-tabs [role=tab]").nth(0).click();
      await p.waitForTimeout(800);
      await audit("company-letterhead", lang);
      // Documents RH (second entry of the sidebar).
      await p.locator(".sidebar nav button").nth(1).click();
      await p.waitForTimeout(1200);
      await audit("hrdocs", lang);
    }
    const lines = [...problems].map(([id, sizes]) => `${id} @ ${sizes.join(" ")}`).sort();
    for (const line of lines) console.log("  " + line);
    console.log(`${lines.length} distinct layout issue(s); screenshots in ${OUT}`);
    assert.equal(lines.length, 0, `layout issues:\n${lines.join("\n")}`);
  });
});
