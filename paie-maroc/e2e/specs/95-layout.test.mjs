// Layout audit of the screens the browser demo cannot reach (real backend):
// first-run wizard, login, the template editor, the letterhead designer, and
// the conditional states of the native screens (lib/layout-states.mjs):
// every Documents RH kind with an employee, the STC calculation table, each
// departure reason and the validation errors, a long name; the site dialogs;
// the user dialogs and the remove-user confirmation; payroll control issues,
// the payslip dialog, export and CNSS feedback with long warning lists, the
// CNSS situations; the Sage accounts (errors, reset), MCP with a key created,
// snapshots; the sync group through a LOCAL relay only (create, invitation,
// join preview and collision report, members); the updater notices against
// the local test update server; the collapsed sidebar (⌃⌘S).
// Same in-page checks as `npm run audit:layout`
// (frontend/scripts/layout-inspect.mjs): no horizontal page scroll, no
// clipped control, no control outside its panel, dialogs inside the window,
// no interface text below 12 px, at every window size / zoom, in French and
// Arabic (RTL).
// Not part of `make e2e`; run with  make e2e SPEC=layout
// (E2E_SHOTS_DIR=<dir> keeps the screenshots: <name>--<size>-<lang>.png at
// 1120x700 and 1440x900).
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { existsSync, mkdirSync, openSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { ADMIN, RUN_DIR, closeBrowser, firstRunWizard, startInstance, stopProcess, track, waitFor } from "../lib/harness.mjs";
import { startRelay } from "../lib/relay.mjs";
import { allPages, cnssWithKey, preEstablishedAll, ribWithKey } from "../lib/data.mjs";
import {
  accessStates, cnssStates, exportsStates, hrdocsStates, payrollStates, setSidebar, settingsStates, sitesStates,
  syncBeforeGroupStates, syncGroupStates, syncJoinStates, syncJoinedStates, updaterReadyStates, updaterStates,
} from "../lib/layout-states.mjs";
import { inspect, issueId, SIZES, sizeKey, viewportOf } from "../../frontend/scripts/layout-inspect.mjs";

const OUT = join(process.env.E2E_SHOTS_DIR || join(tmpdir(), "radex-layout-shots"), "native");
const SHOT_SIZES = new Set(["1120x700", "1440x900"]);
const UPDATESERVER = process.env.E2E_UPDATESERVER;
const LANGS = ["fr", "ar"];
// States audited again with the sidebar collapsed (⌃⌘S): the content gets ~240 px more.
const COLLAPSED = /^(hrdocs-stc-reason0|hrdocs-stc-errors|sites-setup-dialog|access-list|payroll-control-issues|exports-warnings-f0|cnss-situations|settings-sage-errors|settings-mcp-key)$/;
let app;
let ui;
let updates;
let updateServer;
const data = {};
const problems = new Map();

/** Runs the checks at every size; screenshots two; records issues under `name`. */
async function audit(view, name, lang, el) {
  const p = view.page;
  for (const size of SIZES) {
    await p.setViewportSize(viewportOf(size));
    await p.waitForTimeout(250);
    // The state's own block in view (inner scroller): the screenshot shows it.
    if (el) await p.locator(el).first().scrollIntoViewIfNeeded().catch(() => {});
    for (const issue of await p.evaluate(inspect)) {
      const id = `${lang} ${name}: ${issueId(issue)}`;
      if (!problems.has(id)) problems.set(id, []);
      problems.get(id).push(sizeKey(size));
    }
    if (SHOT_SIZES.has(sizeKey(size))) await p.screenshot({ path: join(OUT, `${name}--${sizeKey(size)}-${lang}.png`) });
  }
  await p.setViewportSize({ width: 1366, height: 768 });
}

/** Drives each state then audits it; a state not reached is an issue too (never a silent pass). */
async function auditStates(states, lang, { suffix = "", ctx = {} } = {}) {
  for (const state of states) {
    const name = state.name + suffix;
    const view = state.on === "B" ? ctx.uiB : ui;
    try {
      // One retry: a loaded machine can miss a timeout once; twice means the state is not reached.
      await state.drive({ ui, app, data, lang, updates, ...ctx }).catch(() => state.drive({ ui, app, data, lang, updates, ...ctx }));
    } catch (error) {
      problems.set(`${lang} ${name}: state not reached: ${String(error.message).split("\n")[0]}`, ["-"]);
      await view.page.screenshot({ path: join(OUT, `FAIL-${name}-${lang}.png`) }).catch(() => {});
      continue;
    }
    await audit(view, name, lang, state.el);
  }
}

async function setLanguage(view, lang) {
  await view.page.evaluate((l) => localStorage.setItem("radex.locale", l), lang);
  if (lang === "fr") await view.page.evaluate(() => localStorage.removeItem("radex.locale"));
}

/** The signed-in user's language (saved on the account), then a reload. */
async function useLanguage(view, lang) {
  await view.call("SetMyLanguage", lang).catch(() => {});
  await setLanguage(view, lang);
  await view.reload();
}

/** Fails with the issues recorded since `from` (ids starting with one of `prefixes`). */
function assertClean(label, prefixes) {
  const lines = [...problems]
    .filter(([id]) => prefixes.some((prefix) => id.replace(/^(fr|ar) /, "").startsWith(prefix)))
    .map(([id, sizes]) => `${id} @ ${sizes.join(" ")}`)
    .sort();
  for (const line of lines) console.log("  " + line);
  console.log(`${label}: ${lines.length} distinct layout issue(s); screenshots in ${OUT}`);
  assert.equal(lines.length, 0, `layout issues:\n${lines.join("\n")}`);
}

describe("layout: screens behind the real backend", () => {
  before(async () => {
    mkdirSync(OUT, { recursive: true });
    // Local test update server (e2e/updateserver); « expired » until the
    // updater states, so that nothing is downloaded behind the other states.
    assert.ok(UPDATESERVER && existsSync(UPDATESERVER), "E2E_UPDATESERVER manquant (make e2e)");
    const work = join(RUN_DIR, "layout-updates");
    mkdirSync(work, { recursive: true });
    const out = openSync(join(work, "server.log"), "a");
    updateServer = track("layout-updates", spawn(UPDATESERVER, ["-version", "1.0.1", "-work", work,
      "-pubkey-out", join(work, "pubkey"), "-addr-out", join(work, "addr")], { stdio: ["ignore", out, out] }));
    const addr = await waitFor("serveur de mises à jour", () => existsSync(join(work, "addr")) && readFileSync(join(work, "addr"), "utf8"));
    updates = `http://${addr}/`;
    assert.equal((await fetch(`${updates}__mode?m=expired`)).status, 200);
    app = await startInstance("layout", {
      bundle: true, // swap layout: the updater is enabled (spec 40)
      env: { PAIEMAROC_E2E_UPDATE_URL: updates, PAIEMAROC_E2E_UPDATE_PUBKEY: readFileSync(join(work, "pubkey"), "utf8") },
    });
    ui = await app.open();
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    if (updateServer) await stopProcess(updateServer);
    await closeBrowser();
  });

  it("first-run wizard, login, template editor and letterhead fit every size", async () => {
    const p = ui.page;
    for (const lang of ["ar", "fr"]) {
      await setLanguage(ui, lang);
      await ui.reload();
      await p.locator(".first-run, .wizard, form, main").first().waitFor({ timeout: 20000 });
      await p.waitForTimeout(800);
      await audit(ui, "first-run", lang);
    }
    // French: the wizard helper drives French labels.
    await firstRunWizard(p, ADMIN);
    await p.waitForSelector(".sidebar nav button", { timeout: 60000 });

    for (const lang of LANGS) {
      await ui.call("Logout");
      await setLanguage(ui, lang);
      await ui.reload();
      await p.locator("form input[type=password]").first().waitFor({ timeout: 20000 });
      await p.waitForTimeout(600);
      await audit(ui, "login", lang);
      await ui.call("Login", ADMIN.username, ADMIN.password);
      await useLanguage(ui, lang);
      await p.waitForSelector(".sidebar nav button", { timeout: 20000 });
      await p.waitForTimeout(600);
      // Settings › templates (index 2) and › company (letterhead designer).
      const settings = p.locator(".sidebar nav button").last();
      await settings.click();
      await p.locator(".settings-tabs [role=tab]").nth(1).click();
      await p.locator(".wd-page").first().waitFor({ timeout: 30000 });
      await p.waitForTimeout(800);
      await audit(ui, "template-editor", lang);
      await p.locator(".settings-tabs [role=tab]").nth(0).click();
      await p.waitForTimeout(800);
      await audit(ui, "company-letterhead", lang);
      // Documents RH (second entry of the sidebar).
      await p.locator(".sidebar nav button").nth(1).click();
      await p.waitForTimeout(1200);
      await audit(ui, "hrdocs", lang);
    }
    assertClean("default screens", ["first-run", "login", "template-editor", "company-letterhead", "hrdocs:"]);
  });

  it("seeds the data the conditional states need", async () => {
    await ui.call("LoadDemoData", 12);
    const periods = await ui.call("ListPeriods");
    data.period = (periods.find((p) => p.status === "draft") || periods[0]).period;
    const roster = await allPages(ui, "ListPeriodEmployees", data.period);
    const base = roster.find((e) => e.rib) || roster[0];
    data.employee = roster[0].id;
    // A long name (Documents RH, payslip header, pickers).
    data.longEmployee = "LONG-0001";
    const long = { ...base, id: data.longEmployee, firstName: "Fatima-Zahra Oumaima Khadija", lastName: "El Idrissi Benabdellah Ouazzani Chahdi",
      cin: "ZZ998877", cnss: "", rib: "", jobTitle: "Responsable administrative et financière des opérations régionales" };
    await ui.call("SaveEmployee", long);
    await ui.call("SavePeriodEmployee", data.period, long);
    // Thirty more: twenty without RIB / CNSS (export warnings: long lists), ten insured.
    const names = ["Benjelloun", "Ouazzani Chahdi", "El Amrani", "Tazi", "Alaoui Mdaghri", "Berrada", "Chraibi", "Fassi Fihri", "Lahlou", "Sqalli"];
    for (let i = 0; i < 30; i++) {
      const broken = i < 20;
      const e = { ...base, id: `LAY-${100 + i}`, lastName: names[i % 10], firstName: `Salarié ${i + 1}`, cin: `LY${100000 + i}`,
        cnss: broken ? "" : cnssWithKey(String(30000000 + i)), rib: broken ? "" : ribWithKey(`0117800000${String(1000000000 + i)}11`.slice(0, 22)),
        paymentMethod: broken ? "" : base.paymentMethod };
      await ui.call("SaveEmployee", e);
      await ui.call("SavePeriodEmployee", data.period, e);
    }
    // CNSS pre-established file: the insured employees, minus two new hires,
    // plus three declared last month and absent from this payroll (situations).
    const ascii = (s) => s.normalize("NFD").replace(/[̀-ͯ]/g, "").toUpperCase();
    const insured = (await allPages(ui, "ListPeriodEmployees", data.period)).filter((e) => /^\d{9}$/.test(e.cnss || "")).slice(0, -2)
      .map((e) => ({ cnss: e.cnss, fullName: ascii(`${e.lastName} ${e.firstName}`) }));
    const departed = [["39000013", "EL IDRISSI BENABDELLAH OUAZZANI FATIMA ZAHRA"], ["39000021", "BENJELLOUN YOUSSEF"], ["39000039", "TAZI KARIM"]]
      .map(([first8, fullName]) => ({ cnss: cnssWithKey(first8), fullName }));
    data.preEstablished = join(app.root, "DS_PREETABLI.txt");
    writeFileSync(data.preEstablished, preEstablishedAll({ affiliate: "6389408", period: data.period, insured: [...insured, ...departed] }));
    // A site and a user with long names.
    data.longSite = "AGADIR-SOUSS";
    await ui.call("SaveSite", { id: data.longSite, name: "Complexe hôtelier Agadir Souss-Massa — Bâtiment des saisonniers", address: "Boulevard Mohammed V, Cité Founty, Agadir", cnssAffiliate: "", rib: "", isLocal: false, enabled: true, color: "" });
    data.longUser = "fz.elidrissi.benabdellah";
    await ui.call("CreateUser", { displayName: "Fatima-Zahra El Idrissi Benabdellah Ouazzani", username: data.longUser, password: "Long-User!2026-secure", role: "manager" });
  });

  it("conditional states of the native screens fit every size, sidebar open and collapsed", async () => {
    const states = [...hrdocsStates(), ...sitesStates(), ...accessStates(), ...payrollStates(), ...exportsStates(), ...cnssStates(), ...settingsStates()];
    for (const lang of LANGS) {
      await useLanguage(ui, lang);
      await auditStates(states, lang);
      await useLanguage(ui, lang); // a fresh page: no field keeps the keyboard
      await setSidebar(ui.page, false);
      await auditStates(states.filter((s) => COLLAPSED.test(s.name)), lang, { suffix: "-collapsed" });
      await setSidebar(ui.page, true);
    }
    assertClean("conditional states", ["hrdocs-", "sites-", "access-", "payroll-", "exports-", "cnss-", "settings-"]);
  });

  it("the overflow-box check catches the STC column overflow (fix reverted in the page)", async () => {
    const stc = hrdocsStates().find((s) => s.name === "hrdocs-stc-reason0");
    await useLanguage(ui, "fr");
    await stc.drive({ ui, app, data, lang: "fr" });
    const p = ui.page;
    // The composer and its STC block back to implicit `auto` columns, hints
    // beside 3-line labels, nowrap row labels, rates on one row.
    const tag = await p.addStyleTag({ content: ".hrdocs-form,.hrdocs-stc{grid-template-columns:none!important;min-width:auto!important}.hrdocs-stc .control-label{flex-direction:row!important;align-items:baseline!important}.hrdocs-stc .control-label small{white-space:nowrap!important}.hrdocs-stc-table th{white-space:nowrap!important;overflow-wrap:normal!important}" });
    await p.evaluate(() => { const td = document.querySelector(".hrdocs-stc-table tbody tr:nth-child(2) td"); if (td) td.textContent = "326,92 MAD / 43,59 MAD"; });
    await p.setViewportSize({ width: 1120, height: 700 });
    const reverted = (await p.evaluate(inspect)).filter((issue) => issue.kind === "overflow-box");
    await tag.evaluate((node) => node.remove());
    await p.setViewportSize({ width: 1366, height: 768 });
    assert.ok(reverted.some((issue) => /hrdocs-form/.test(issue.detail)), `overflow-box ne voit pas la colonne STC élargie: ${JSON.stringify(reverted)}`);
  });

  it("sync group through a local relay: create, invitation, join preview, collision report, members", async () => {
    const relay = await startRelay({ name: "layout-relay" });
    assert.match(relay.url, /^http:\/\/127\.0\.0\.1:\d+$/, "relais local uniquement");
    const b = await startInstance("layout-b");
    try {
      const uiB = await b.open();
      await uiB.ready();
      await uiB.loginApi(ADMIN);
      // B holds data: demo matricules also in A (collisions) and one of its own.
      await uiB.call("LoadDemoData", 3);
      const own = (await uiB.call("ListEmployees", "", "", 1)).items[0];
      await uiB.call("SaveEmployee", { ...own, id: "LOC-0001", firstName: "Samir", lastName: "Locale", cin: "ZX100001", cnss: "", rib: "" });
      const ctx = { relay, uiB };
      for (const lang of LANGS) {
        await useLanguage(ui, lang);
        await auditStates(syncBeforeGroupStates(), lang, { ctx });
      }
      // The group is created on the local relay through the binding (the form
      // defaults to the production relay: it is never submitted here).
      await ui.call("RelayCreateGroup", { relayUrl: relay.url, groupLabel: "Groupe hôtelier Atlas Souss-Massa — saison 2026-2027", instanceLabel: "Siège Casablanca" });
      await waitFor("groupe en ligne", async () => (await ui.call("RelayStatus")).state === "online", { timeout: 30000 });
      data.joinToken = (await ui.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 3, ttlHours: 2 })).token;
      for (const lang of LANGS) {
        await useLanguage(ui, lang);
        await useLanguage(uiB, lang);
        await auditStates([...syncGroupStates(), ...syncJoinStates()], lang, { ctx });
      }
      await uiB.call("RelayJoin", { token: data.joinToken, instanceLabel: "Réception principale du complexe d’Agadir (bâtiment B)", mode: "migrate", targetSiteId: "", targetSiteName: "Agence B Tanger" });
      await waitFor("migration de B terminée", async () => {
        const join = (await uiB.call("RelayStatus")).join;
        if (join?.error) throw new Error(join.error);
        return join?.phase === "done";
      }, { timeout: 180000, interval: 1000 });
      for (const lang of LANGS) {
        await useLanguage(ui, lang);
        await useLanguage(uiB, lang);
        await auditStates([...syncJoinedStates(), ...syncGroupStates().filter((s) => s.name === "sync-members")], lang, { suffix: "", ctx });
      }
    } finally {
      // A leaves the group while the relay is up: the next states never see a
      // « relais injoignable » that this spec caused.
      await ui.call("RelayReset").catch(() => {});
      await b.stop();
      await relay.stop();
    }
    assertClean("sync", ["sync-"]);
  });

  it("updater notices against the local test update server", async () => {
    for (const lang of LANGS) {
      await useLanguage(ui, lang);
      await auditStates(updaterStates(), lang);
    }
    // Downloaded and verified: the « prête » banner stays until a restart.
    for (const lang of LANGS) {
      await useLanguage(ui, lang);
      await auditStates(updaterReadyStates(), lang);
    }
    assertClean("updater", ["updates-"]);
  });
});
