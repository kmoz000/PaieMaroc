// Performance suite (make e2e-perf; not part of the default make e2e).
// Drives the real app at 0 / 2000 / 5000 employees, records wall times
// (p50/p95), process RSS (app + PostgreSQL) and UI responsiveness, writes
// e2e/perf/results/<date>-perf.{json,md} and fails when a budget of
// e2e/perf/budgets.json is exceeded. Dataset sizes shrink automatically when
// free memory is low (see lib/perf.mjs datasetScale).
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { preEstablished } from "../lib/data.mjs";
import {
  Recorder, availableMemoryMB, datasetScale, loadIntoPage, postgresRssMB, rssMB, scaled, seeder, timeCall, timeit,
} from "../lib/perf.mjs";
import { startRelay } from "../lib/relay.mjs";
import { startProxy } from "../lib/proxy.mjs";

const MONTH = "2026-10";
const REPS = Number(process.env.PERF_REPS || 3);
const memoryAtStart = availableMemoryMB();
const SCALE = datasetScale();
const N2 = scaled(2000, SCALE);
const N5 = scaled(5000, SCALE);
const PUNCHES = scaled(100000, SCALE);
const rec = new Recorder("perf");
if (SCALE !== 1) rec.note(`données réduites (échelle ${SCALE}) : mémoire disponible ${memoryAtStart} MB`);

/** RSS of the app and its cluster, recorded under `${id}.rss.app|pg`. */
function sampleRss(app, id, size) {
  rec.add(`${id}.rss.app`, rssMB(app.child.pid), { unit: "MB", size });
  rec.add(`${id}.rss.pg`, postgresRssMB(app.postmasterPid()), { unit: "MB", size });
}

const DASHBOARD = "text=/Évolution du coût employeur|Aucune donnée à afficher/";

/** Waits (25 ms steps, in the page) until the backend answers GetAuthState. */
async function waitBackend(ui) {
  await ui.page.evaluate(async () => {
    for (let i = 0; i < 4800; i++) {
      try {
        await window.go.main.App.GetAuthState();
        return;
      } catch {
        await new Promise((r) => setTimeout(r, 25));
      }
    }
    throw new Error("base jamais prête");
  });
}

/**
 * Cold start: app and cluster stopped → launch → « Se connecter » shown, then
 * login through the form → dashboard rendered. Returns the running instance.
 */
async function coldStart(name, dataDir) {
  const t0 = performance.now();
  const app = await startInstance(name, { dataDir, servePoll: 25 });
  const ui = await app.open();
  await waitBackend(ui);
  const heading = ui.page.getByRole("heading", { name: "Se connecter" });
  if (!(await heading.isVisible().catch(() => false))) {
    await ui.page.waitForTimeout(150);
    if (!(await heading.isVisible().catch(() => false))) await ui.reload();
  }
  await heading.waitFor({ timeout: 60000 });
  const launch = performance.now() - t0;
  const t1 = performance.now();
  await ui.page.getByLabel("Identifiant").fill(ADMIN.username);
  await ui.page.getByLabel("Mot de passe", { exact: true }).fill(ADMIN.password);
  await ui.page.getByRole("button", { name: /Continuer/ }).click();
  await ui.page.locator(DASHBOARD).first().waitFor({ timeout: 60000 });
  const login = performance.now() - t1;
  return { app, ui, launch, login };
}

/** REPS cold starts on dataDir; records startup.launch / startup.login; returns the last running one. */
async function measureColdStarts(prefix, dataDir, size, reps = REPS) {
  const launch = [];
  const login = [];
  let last;
  for (let i = 0; i < reps; i++) {
    last = await coldStart(`${prefix}-cold${i}`, dataDir);
    launch.push(last.launch);
    login.push(last.login);
    if (i < reps - 1) await last.app.stop();
  }
  const stats = (values) => ({ p50: [...values].sort((a, b) => a - b)[Math.ceil(values.length / 2) - 1], p95: Math.max(...values), n: values.length });
  rec.timing("startup.launch_to_login", stats(launch), { size });
  rec.timing("startup.login_to_dashboard", stats(login), { size });
  return last;
}

/** Instance with an admin and LoadDemoData(n) (timed), then stopped: returns its data dir. */
async function seedInstance(name, n) {
  const app = await startInstance(name);
  const ui = await app.open();
  await ui.ready();
  await ui.loginApi(ADMIN);
  if (n > 0) {
    const t = await timeit(() => ui.call("LoadDemoData", n));
    rec.timing("seed.load_demo_data", t, { size: n, unit: "ms" });
  }
  return { app, ui };
}

/** UI: Collaborateurs → first row, all rows, search, scroll to end, open/save an employee. */
async function measureEmployeesPage(ui, size, reps = REPS) {
  const { page } = ui;
  const first = [], all = [], search = [], clearSearch = [], scroll = [], open = [], save = [];
  const surname = (await ui.call("ListPeriodEmployees", MONTH, "", "", 1)).items[0].lastName;
  for (let i = 0; i < reps; i++) {
    await ui.nav("Vue d");
    // Let the dashboard query finish: the app has one PostgreSQL connection, and
    // a save issued while GetDashboard (≈1 s at 2000) still runs waits behind it.
    await page.getByText("Évolution du coût employeur").first().waitFor({ timeout: 60000 });
    let t = performance.now();
    await page.locator(".sidebar nav button", { hasText: "Collaborateurs" }).first().click();
    await page.locator(".payroll-table tbody tr[aria-rowindex]").first().waitFor({ timeout: 60000 });
    first.push(performance.now() - t);
    // The table is virtualised above 200 rows: the full count is data-total-rows.
    await page.waitForFunction((n) => Number(document.querySelector(".payroll-table")?.dataset.totalRows) >= n, size, { timeout: 120000 });
    all.push(performance.now() - t);

    // Search typed in the page (input event → rows filtered, measured per frame), then cleared.
    const [typed, cleared] = await page.evaluate(async ([query, n]) => {
      const input = document.querySelector("[role=search] input");
      const setValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
      const until = async (done) => {
        const started = performance.now();
        for (;;) {
          await new Promise((r) => requestAnimationFrame(() => r()));
          if (done(Number(document.querySelector(".payroll-table")?.dataset.totalRows ?? 0))) return performance.now() - started;
          if (performance.now() - started > 60000) throw new Error("recherche: délai dépassé");
        }
      };
      setValue.call(input, query);
      input.dispatchEvent(new Event("input", { bubbles: true }));
      const a = await until((c) => c > 0 && c < n);
      setValue.call(input, "");
      input.dispatchEvent(new Event("input", { bubbles: true }));
      const b = await until((c) => c >= n);
      return [a, b];
    }, [surname, size]);
    search.push(typed);
    clearSearch.push(cleared);

    scroll.push(await page.evaluate(async () => {
      const el = document.querySelector(".payroll-table")?.closest(".table-scroll") || document.scrollingElement;
      const started = performance.now();
      el.scrollTop = el.scrollHeight;
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
      const rows = document.querySelectorAll(".payroll-table tbody tr[aria-rowindex]");
      rows[rows.length - 1].getBoundingClientRect();
      const ms = performance.now() - started;
      el.scrollTop = 0;
      return ms;
    }));

    t = performance.now();
    await page.locator(".payroll-table tbody tr[aria-rowindex]").first().locator("button[title='Modifier la fiche']").click();
    const form = page.locator("form").filter({ has: page.locator("input[name=cin]") });
    await form.locator("input[name=cin]").waitFor();
    open.push(performance.now() - t);
    t = performance.now();
    await form.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await form.locator("input[name=cin]").waitFor({ state: "detached", timeout: 60000 });
    await page.getByText(/enregistré·e dans|Fiche de .* enregistrée/).first().waitFor({ timeout: 60000 });
    save.push(performance.now() - t);
  }
  const s = (values) => {
    const sorted = [...values].sort((a, b) => a - b);
    return { p50: sorted[Math.ceil(sorted.length / 2) - 1], p95: sorted[sorted.length - 1], n: sorted.length };
  };
  rec.timing("employees.first_row", s(first), { size });
  rec.timing("employees.all_rows", s(all), { size });
  rec.timing("employees.search", s(search), { size });
  rec.timing("employees.search_clear", s(clearSearch), { size });
  rec.timing("employees.scroll_to_end", s(scroll), { size });
  rec.timing("employees.open_form", s(open), { size });
  rec.timing("employees.save_form", s(save), { size });
}

async function companyInput(ui) {
  const settings = await ui.call("GetCompanySettings");
  return { name: settings.name, affiliateCnss: settings.affiliateCnss, rib: settings.rib, participant: settings.participant };
}

const fileSize = (path) => (existsSync(path) ? statSync(path).size : 0);

describe("perf: performance of the real app", () => {
  after(async () => {
    await closeBrowser();
  });

  describe("0 employees: first run and cold start", () => {
    let dataDir;
    let running;
    after(async () => {
      await running?.app.stop();
    });

    it("first run (initdb) and cold starts on an empty company", withShots("perf-empty", async () => {
      const t0 = performance.now();
      const { app, ui } = await seedInstance("perf-empty", 0);
      rec.add("startup.first_run_initdb", performance.now() - t0, { size: 0 });
      dataDir = app.dataDir;
      await app.stop();
      running = await measureColdStarts("perf-empty", dataDir, 0);
      sampleRss(running.app, "idle", 0);
      assert.ok(running.ui);
      void ui;
    }));
  });

  describe(`${N2} employees: payroll, navette, exports, UI`, () => {
    let app;
    let ui;
    let dataDir;
    after(async () => {
      await app?.stop();
    });

    it("seed and 12 months of history", withShots("perf-2000-seed", async () => {
      const seeded = await seedInstance("perf-2000", N2);
      dataDir = seeded.app.dataDir;
      app = seeded.app;
      ui = seeded.ui;
      // 9 more months before the demo ones: created from the master file, then closed.
      const create = [], close = [];
      for (let m = 11; m <= 19; m++) {
        const period = m <= 12 ? `2025-${String(m).padStart(2, "0")}` : `2026-${String(m - 12).padStart(2, "0")}`;
        let t = performance.now();
        await ui.call("CreatePeriod", { period });
        create.push(performance.now() - t);
        t = performance.now();
        await ui.call("ClosePeriod", period);
        close.push(performance.now() - t);
      }
      const periods = await ui.call("ListPeriods");
      assert.ok(periods.length >= 12, `${periods.length} mois`);
      const stats = (v) => {
        const sorted = [...v].sort((a, b) => a - b);
        return { p50: sorted[Math.ceil(sorted.length / 2) - 1], p95: sorted[Math.ceil(sorted.length * 0.95) - 1], n: sorted.length };
      };
      rec.timing("period.create_from_master", stats(create), { size: N2 });
      rec.timing("period.close_month", stats(close), { size: N2 });
      sampleRss(app, "seeded", N2);
      await app.stop();
    }));

    it("cold start with the full history", withShots("perf-2000-cold", async () => {
      const started = await measureColdStarts("perf-2000", dataDir, N2);
      app = started.app;
      ui = started.ui;
      sampleRss(app, "idle", N2);
    }));

    it("employees list: first page, search, scroll to end, open/save", withShots("perf-2000-employees", async () => {
      await measureEmployeesPage(ui, N2);
    }));

    it("payroll: calculate, list periods, dashboard, close/reopen, copy month", withShots("perf-2000-payroll", async () => {
      const count = await loadIntoPage(ui, "__emps", "ListPeriodEmployees", MONTH);
      assert.equal(count, N2);
      const calc = await timeCall(ui, "CalculatePayroll", ["$win:__emps"], { reps: 5, pick: ["rows.length"] });
      assert.equal(calc.summary["rows.length"], N2);
      rec.timing("payroll.calculate", calc, { size: N2 });
      sampleRss(app, "after_calculate", N2);
      rec.timing("payroll.list_periods", await timeCall(ui, "ListPeriods", [], { reps: 10 }), { size: N2 });
      const dash = await timeCall(ui, "GetDashboard", [12], { reps: 5, pick: ["trend.length"] });
      assert.ok(dash.summary["trend.length"] >= 12, `tendance ${dash.summary["trend.length"]} mois`);
      rec.timing("payroll.dashboard_12_months", dash, { size: N2 });

      // Dashboard page rendered from another page.
      const render = [];
      for (let i = 0; i < REPS; i++) {
        await ui.nav("Collaborateurs");
        const t = performance.now();
        await ui.page.locator(".sidebar nav button", { hasText: "Vue d" }).first().click();
        await ui.page.getByText("Évolution du coût employeur").first().waitFor({ timeout: 60000 });
        render.push(performance.now() - t);
      }
      render.sort((a, b) => a - b);
      rec.timing("ui.dashboard_render", { p50: render[Math.ceil(render.length / 2) - 1], p95: render[render.length - 1], n: render.length }, { size: N2 });

      const close = await timeit(() => ui.call("ClosePeriod", MONTH).then(() => ui.call("ReopenPeriod", MONTH)), REPS);
      rec.timing("period.close_and_reopen", close, { size: N2 });
      const facts = seeder(dataDir, "inspect");
      const month = facts.periods.find((p) => p.period === MONTH);
      assert.equal(month.status, "draft");
      const copy = await timeit(async () => {
        const created = await ui.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
        assert.equal(created.employeeCount, N2);
        await ui.call("DeletePeriod", "2026-11");
      }, REPS);
      rec.timing("period.copy_month_and_delete", copy, { size: N2 });
    }));

    it("navette: bulk save 26 days, list, apply; grid render, keyboard, paste", withShots("perf-2000-navette", async () => {
      const moved = seeder(dataDir, "one-site", "-site", "SIEGE");
      assert.ok(moved.moved >= 0);
      const days = 26;
      await ui.page.evaluate(([month, d]) => {
        window.__nav = [];
        for (const e of window.__emps) {
          for (let day = 1; day <= d; day++) {
            window.__nav.push({ siteId: "SIEGE", month, employeeId: e.id, day, code: day % 13 === 0 ? "ABS" : "P" });
          }
        }
      }, [MONTH, days]);
      const bulk = await timeCall(ui, "SaveNavetteBulk", ["SIEGE", MONTH, "$win:__nav"], { pick: ["."] });
      rec.timing("navette.save_bulk_cells", bulk, { size: `${N2}x${days}`, changed: bulk.summary["."] });
      const list = await timeCall(ui, "ListNavette", ["SIEGE", MONTH], { reps: 3, pick: ["length"] });
      rec.timing("navette.list", list, { size: N2, rowsReturned: list.summary.length });
      rec.add("navette.rows_listed", list.summary.length, { unit: "rows", size: N2, budgetless: true });
      const apply = await timeCall(ui, "ApplyNavetteToPeriod", ["SIEGE", MONTH], { pick: ["."] });
      rec.timing("navette.apply_to_payroll", apply, { size: N2 });
      const applied = apply.summary["."];
      rec.add("navette.rows_applied", applied, { unit: "rows", size: N2, budgetless: true });
      // Every employee of the site is listed and applied (no row cap).
      assert.equal(list.summary.length, N2, `ListNavette: ${list.summary.length} salariés sur ${N2}`);
      assert.equal(applied, N2, `ApplyNavetteToPeriod: ${applied} salariés sur ${N2}`);

      // UI grid on the same data.
      const { page } = ui;
      await ui.nav("Journal de pointage");
      let t = performance.now();
      await page.getByRole("button", { name: "État Navette" }).click();
      await page.locator(".ng-table tbody tr[data-row]").first().waitFor({ timeout: 60000 });
      const renderMs = performance.now() - t;
      // The grid shows every row ListNavette returns (virtualised): size = rows in the grid.
      const rowCount = Number(await page.locator("[role=grid][aria-label='Grille navette']").getAttribute("aria-rowcount")) - 2;
      assert.equal(rowCount, N2, `grille navette : ${rowCount} lignes sur ${N2}`);
      rec.add("navette.grid_render", renderMs, { size: rowCount });
      rec.add("navette.grid_rows", rowCount, { unit: "rows", size: N2, budgetless: true });

      await page.locator(".ng-table td[data-r='0'][data-c='1']").click();
      const moves = await page.evaluate(async () => {
        const grid = document.querySelector("[role=grid][aria-label='Grille navette']");
        const keys = ["ArrowDown", "ArrowDown", "ArrowRight", "ArrowDown", "ArrowDown", "ArrowLeft"];
        const samples = [];
        for (let i = 0; i < 100; i++) {
          const started = performance.now();
          grid.dispatchEvent(new KeyboardEvent("keydown", { key: keys[i % keys.length], bubbles: true, cancelable: true }));
          await new Promise((r) => requestAnimationFrame(() => r()));
          samples.push(performance.now() - started);
        }
        samples.sort((a, b) => a - b);
        return { p50: samples[49], p95: samples[94], n: 100 };
      });
      rec.timing("navette.keyboard_move", moves, { size: rowCount });

      // Back to the top (the moves scrolled the virtualised rows away).
      await page.evaluate(() => { document.querySelector("[role=grid][aria-label='Grille navette']").scrollTop = 0; });
      await page.locator(".ng-table td[data-r='0'][data-c='1']").click();
      t = performance.now();
      const pasted = await page.evaluate(([rows, cols]) => {
        // Codes absent from the grid so far (it holds P / ABS): every cell changes.
        const line = Array.from({ length: cols }, (_, i) => (i % 7 === 6 ? "CGE" : "MAL")).join("\t");
        const data = new DataTransfer();
        data.setData("text/plain", Array.from({ length: rows }, () => line).join("\n"));
        const grid = document.querySelector("[role=grid][aria-label='Grille navette']");
        grid.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, bubbles: true, cancelable: true }));
        return rows * cols;
      }, [N2, days]);
      await page.locator(".ng-save-saved").waitFor({ timeout: 120000 });
      rec.add("navette.grid_paste_and_save", performance.now() - t, { size: `${rowCount}x${days}`, cellsInClipboard: pasted });
      assert.deepEqual(ui.errors().filter((e) => !/ResizeObserver/.test(e)), []);
    }));

    it("attendance: 100k punches seeded, journal page, month summary", withShots("perf-2000-punches", async () => {
      const t = performance.now();
      const inserted = seeder(dataDir, "punches", "-n", String(PUNCHES), "-month", MONTH);
      rec.add("punches.seed_sql", performance.now() - t, { size: PUNCHES });
      assert.equal(inserted.inserted, PUNCHES);
      const filter = { from: `${MONTH}-01`, to: `${MONTH}-31`, employeeId: "", deviceId: 0, query: "", cursor: 0, limit: 100 };
      rec.timing("punches.journal_page", await timeCall(ui, "ListAttendancePunches", [filter], { reps: 5, pick: ["items.length"] }), { size: PUNCHES });
      rec.timing("punches.month_summary", await timeCall(ui, "SummarizeAttendancePeriod", [MONTH], { reps: 2, pick: ["length"] }), { size: PUNCHES });
      sampleRss(app, "after_punches", N2);
    }));

    it("exports: SIMT500, ISO 20022, Sage, CNSS e-BDS, livre PDF, payslips PDF/ZIP, HR documents", withShots("perf-2000-exports", async () => {
      await loadIntoPage(ui, "__emps", "ListPeriodEmployees", MONTH);
      const company = await companyInput(ui);
      const base = { company, period: MONTH, executionDate: "2026-10-31", batchNumber: 1 };
      for (const format of ["simt500", "iso20022", "sage100", "cnss-control", "livre"]) {
        const path = join(app.dialogs, `export-${format}.out`);
        app.answerSave(path);
        await ui.page.evaluate((input) => { window.__exportInput = { ...input, employees: window.__emps }; }, { ...base, format });
        const result = await timeCall(ui, "SaveExport", ["$win:__exportInput"]);
        rec.timing(`export.${format}`, result, { size: N2, bytes: fileSize(path) });
      }
      // CNSS e-BDS from a pre-established file (one insured known, the rest added).
      const insured = (await ui.call("ListPeriodEmployees", MONTH, "", "", 50)).items.find((e) => /^\d{9}$/.test(e.cnss || ""));
      const pre = join(app.root, "DS_PREETABLI.txt");
      writeFileSync(pre, preEstablished({ affiliate: "6389408", period: MONTH, cnss: insured.cnss, fullName: `${insured.lastName} ${insured.firstName}`.toUpperCase() }));
      const bds = join(app.dialogs, "bds.txt");
      app.answerOpen(pre);
      app.answerSave(bds);
      const ebds = await timeCall(ui, "GenerateCNSSBDS", [MONTH], { pick: ["employeeCount"] });
      assert.equal(ebds.summary.employeeCount, N2);
      rec.timing("export.cnss_ebds", ebds, { size: N2, bytes: fileSize(bds) });

      const livre = join(app.dialogs, "livre.pdf");
      app.answerSave(livre);
      rec.timing("pdf.livre_de_paie", await timeCall(ui, "SaveLivrePDF", [MONTH]), { size: N2, bytes: fileSize(livre) });

      const ids = await ui.page.evaluate(() => window.__emps.map((e) => e.id));
      for (const n of [500, N2]) {
        for (const zip of [false, true]) {
          const path = join(app.dialogs, `payslips-${n}.${zip ? "zip" : "pdf"}`);
          app.answerSave(path);
          const result = await timeCall(ui, "SavePayslipsPDF", [{ period: MONTH, employeeIds: ids.slice(0, n), zip }]);
          rec.timing(`pdf.payslips_${zip ? "zip" : "pdf"}`, result, { size: Math.min(n, N2), bytes: fileSize(path) });
        }
        sampleRss(app, "after_payslips", Math.min(n, N2));
      }

      const beforeHr = new Set(readdirSync(app.dialogs));
      const hr = await ui.page.evaluate(async (list) => {
        const samples = [];
        for (const employeeId of list) {
          const started = performance.now();
          await window.go.main.App.SaveHRDocumentPDF({ kind: "attestation_travail", employeeId, issueDate: "2026-10-31", exitDate: "", signatoryName: "Perf", signatoryTitle: "" });
          samples.push(performance.now() - started);
        }
        samples.sort((a, b) => a - b);
        return { p50: samples[Math.ceil(samples.length / 2) - 1], p95: samples[Math.ceil(samples.length * 0.95) - 1], n: samples.length, total: samples.reduce((a, b) => a + b, 0) };
      }, ids.slice(0, 100));
      rec.timing("pdf.hr_document", hr, { size: 100, totalMs: Math.round(hr.total) });
      const hrFiles = readdirSync(app.dialogs).filter((f) => !beforeHr.has(f) && f.endsWith(".pdf"));
      assert.ok(hrFiles.length > 0 && fileSize(join(app.dialogs, hrFiles[0])) > 1000, `attestations PDF absentes: ${hrFiles}`);
    }));

    it("UI responsiveness: long tasks, input latency, memory after 10 rounds of every page", withShots("perf-2000-ui", async () => {
      const { page } = ui;
      await page.addInitScript(() => {
        window.__perf = { longtasks: [], events: [] };
        try {
          new PerformanceObserver((list) => { for (const e of list.getEntries()) window.__perf.longtasks.push(e.duration); })
            .observe({ type: "longtask", buffered: true });
          new PerformanceObserver((list) => {
            for (const e of list.getEntries()) if (e.interactionId) window.__perf.events.push({ name: e.name, d: e.duration, id: e.interactionId });
          }).observe({ type: "event", durationThreshold: 16, buffered: true });
        } catch { /* older engine */ }
      });
      await ui.reload();
      await page.waitForSelector(".sidebar nav button");
      // innerText carries a numbered badge ("01\nSigner un document"): keep the label line.
      const labels = (await ui.navLabels()).map((l) => l.trim().split("\n").pop().trim()).filter(Boolean);
      const cdp = await page.context().newCDPSession(page);
      const heap = async () => {
        await cdp.send("HeapProfiler.collectGarbage");
        return Math.round((await cdp.send("Runtime.getHeapUsage")).usedSize / 1048576 * 10) / 10;
      };
      const later = page.getByRole("button", { name: "Plus tard" });
      // Long tasks attributed to the page being opened (worst per page over all rounds).
      const worstByPage = {};
      const visitAll = async () => {
        for (const label of labels) {
          // The printer prompt of « Signer un document » can open after the 250 ms below.
          if (await later.isVisible().catch(() => false)) await later.click();
          const seen = await page.evaluate(() => window.__perf.longtasks.length);
          await page.locator(".sidebar nav button", { hasText: label }).first().click();
          await page.waitForTimeout(250);
          if (await later.isVisible().catch(() => false)) await later.click();
          const fresh = await page.evaluate((n) => window.__perf.longtasks.slice(n), seen);
          if (fresh.length) worstByPage[label] = Math.max(worstByPage[label] || 0, ...fresh);
        }
      };
      await visitAll();
      const heap1 = await heap();
      const rss1 = rssMB(app.child.pid);
      for (let round = 2; round <= 10; round++) await visitAll();
      const heap10 = await heap();
      const rss10 = rssMB(app.child.pid);
      rec.add("ui.heap_after_round1", heap1, { unit: "MB", size: N2 });
      rec.add("ui.heap_growth_10_rounds", Math.max(0, heap10 - heap1), { unit: "MB", size: N2, heap10 });
      // App RSS moves ±100 MB with Go's GC: recorded, bounded like the soak (150 MB), not budgeted.
      rec.add("ui.app_rss_growth_10_rounds", Math.max(0, rss10 - rss1), { unit: "MB", size: N2, rss1, rss10, budgetless: true });
      assert.ok(rss10 - rss1 <= 150, `RSS de l'application +${rss10 - rss1} MB après 10 tours`);

      for (const [label, ms] of Object.entries(worstByPage).sort((x, y) => y[1] - x[1]).slice(0, 4)) {
        rec.add(`ui.longtask_on_open.${label.replace(/[^\p{L}\d]+/gu, "_")}`, ms, { size: N2, budgetless: true });
      }
      // Input latency on the key pages: typing in the employee search, navette keys.
      await page.evaluate(() => { window.__perf.events = []; window.__perf.longtasks = []; });
      await ui.nav("Collaborateurs");
      await page.locator(".payroll-table tbody tr[aria-rowindex]").first().waitFor({ timeout: 60000 });
      await page.getByLabel("Rechercher un salarié").pressSequentially("BENNANI", { delay: 60 });
      await page.waitForTimeout(500);
      await page.getByLabel("Rechercher un salarié").fill("");
      const searchEvents = await page.evaluate(() => window.__perf.events.splice(0));
      const worst = (events) => {
        const byId = new Map();
        for (const e of events) byId.set(e.id, Math.max(byId.get(e.id) || 0, e.d));
        const v = [...byId.values()].sort((a, b) => a - b);
        return { p95: v.length ? v[Math.min(v.length - 1, Math.ceil(0.95 * v.length) - 1)] : 0, max: v.at(-1) || 0, n: v.length };
      };
      const typing = worst(searchEvents);
      rec.add("ui.input_latency_search_p95", typing.p95, { size: N2, max: typing.max, interactionsOver16ms: typing.n });
      await ui.nav("Journal de pointage");
      await page.getByRole("button", { name: "État Navette" }).click();
      await page.locator(".ng-table td[data-r='0'][data-c='1']").click();
      for (let i = 0; i < 20; i++) await page.keyboard.press(i % 2 ? "ArrowRight" : "ArrowDown");
      await page.waitForTimeout(500);
      const perf = await page.evaluate(() => window.__perf);
      const byInteraction = new Map();
      for (const e of perf.events) byInteraction.set(e.id, Math.max(byInteraction.get(e.id) || 0, e.d));
      const latencies = [...byInteraction.values()].sort((a, b) => a - b);
      const p = (q) => (latencies.length ? latencies[Math.min(latencies.length - 1, Math.ceil(q * latencies.length) - 1)] : 0);
      rec.add("ui.input_latency_navette_p95", p(0.95), { size: N2, interactionsOver16ms: latencies.length, max: latencies.at(-1) || 0 });
      const longtasks = perf.longtasks;
      rec.add("ui.longtask_count_during_input", longtasks.length, { unit: "count", size: N2, budgetless: true });
      rec.add("ui.longtask_max_during_input", longtasks.length ? Math.max(...longtasks) : 0, { size: N2, budgetless: true, totalMs: Math.round(longtasks.reduce((a, b) => a + b, 0)) });
      await cdp.detach();
      sampleRss(app, "after_ui_rounds", N2);
      assert.deepEqual(ui.errors().filter((e) => !/ResizeObserver/.test(e)), []);
    }));
  });

  describe(`${N5} employees: cold start, list, payroll, backup/restore`, () => {
    let app;
    let ui;
    after(async () => {
      await app?.stop();
    });

    it("seed, cold start, list and calculate", withShots("perf-5000", async () => {
      const seeded = await seedInstance("perf-5000", N5);
      const dataDir = seeded.app.dataDir;
      await seeded.app.stop();
      const started = await measureColdStarts("perf-5000", dataDir, N5, Math.max(2, REPS - 1));
      app = started.app;
      ui = started.ui;
      sampleRss(app, "idle", N5);
      await measureEmployeesPage(ui, N5, 1);
      await loadIntoPage(ui, "__emps", "ListPeriodEmployees", MONTH);
      const calc = await timeCall(ui, "CalculatePayroll", ["$win:__emps"], { reps: 3, pick: ["rows.length"] });
      assert.equal(calc.summary["rows.length"], N5);
      rec.timing("payroll.calculate", calc, { size: N5 });
      rec.timing("payroll.dashboard_12_months", await timeCall(ui, "GetDashboard", [12], { reps: 3 }), { size: N5 });
      rec.timing("period.close_and_reopen", await timeit(() => ui.call("ClosePeriod", MONTH).then(() => ui.call("ReopenPeriod", MONTH)), 1), { size: N5 });
      sampleRss(app, "after_calculate", N5);
    }));

    it(".paiebak backup and restore", withShots("perf-5000-backup", async () => {
      const path = join(app.dialogs, "perf.paiebak");
      app.answerSave(path);
      const backup = await timeCall(ui, "BackupDatabase", []);
      const size = fileSize(path);
      assert.ok(size > 10000, `sauvegarde ${size} o`);
      rec.timing("backup.paiebak", backup, { size: N5 });
      rec.add("backup.paiebak_size", Math.round(size / 1048576 * 10) / 10, { unit: "MB", size: N5 });
      const restore = await timeCall(ui, "RestoreDatabase", [path]);
      rec.timing("backup.restore", restore, { size: N5 });
      await ui.call("Login", ADMIN.username, ADMIN.password);
      assert.equal((await ui.call("ListEmployees", "", "", 1)).total, N5);
      sampleRss(app, "after_restore", N5);
    }));
  });

  describe(`sync throughput: ${N2} employees through the local relay`, () => {
    let relay, proxy, a, b, ua, ub;
    after(async () => {
      await a?.stop();
      await b?.stop();
      await proxy?.stop();
      await relay?.stop();
    });

    it("initial push converges, the 100 KB/s per-instance limit holds, back-off honours Retry-After", withShots("perf-sync", async () => {
      relay = await startRelay();
      proxy = await startProxy(relay.url);
      a = await startInstance("perf-sync-a");
      b = await startInstance("perf-sync-b");
      ua = await a.open();
      ub = await b.open();
      await ua.ready();
      await ub.ready();
      await ua.loginApi(ADMIN);
      await ub.loginApi(ADMIN);
      await ua.call("LoadDemoData", N2);
      const t0 = performance.now();
      const status = await ua.call("RelayCreateGroup", { relayUrl: proxy.url, groupLabel: "Perf", instanceLabel: "Perf A" });
      assert.equal(status.configured, true);
      const invite = await ua.call("RelayIssueJoinToken", { role: "admin", sites: [], maxUses: 1, ttlHours: 1 });
      await ub.call("RelayJoin", { token: invite.token, instanceLabel: "Perf B" });
      const methods = await ua.page.evaluate(() => Object.keys(window.go.main.App));
      const admit = methods.find((m) => /^Relay(Admit|Approve|Accept)/.test(m));
      if (admit) {
        const member = await waitFor("B visible chez A", async () => (await ua.call("RelayMembers")).find((m) => m.label === "Perf B"));
        if (member.status !== "active") await ua.call(admit, member.kid);
      }
      const rateBps = (await ua.call("RelayStatus")).rateLimitBps || 100 * 1024;
      // Converged: B has every employee and the draft month, A has nothing pending.
      await waitFor("convergence", async () => {
        const [stA, total, month] = await Promise.all([
          ua.call("RelayStatus"),
          ub.call("ListEmployees", "", "", 1).then((p) => p.total),
          ub.call("ListPeriodEmployees", MONTH, "", "", 1).then((p) => p.total).catch(() => 0),
        ]);
        return stA.pending === 0 && total === N2 && month === N2;
      }, { timeout: 600000, interval: 1000 });
      const seconds = (performance.now() - t0) / 1000;
      const stB = await ub.call("RelayStatus");
      rec.add("sync.initial_push_converge", seconds, { unit: "s", size: N2 });
      rec.add("sync.events_per_s", stB.lastSeq / seconds, { unit: "events/s", size: N2, budgetless: true, events: stB.lastSeq });
      const kidA = (await ua.call("RelayStatus")).kid;
      const statA = proxy.stats.get(kidA);
      assert.ok(statA, "aucun envoi de A vu par le proxy");
      const posts = statA.posts.filter((p) => p.status === 200 || p.status === 201);
      const throttled = statA.posts.filter((p) => p.status === 429);
      const span = posts.length > 1 ? (posts.at(-1).t - posts[0].t) / 1000 : 1;
      const uploaded = posts.reduce((sum, p) => sum + p.bytes, 0);
      rec.add("sync.upload_kbps", uploaded / 1024 / Math.max(span, 1), { unit: "KB/s", size: N2, budgetless: true, uploadedKB: Math.round(uploaded / 1024), posts: posts.length, rateLimited: throttled.length });
      // Token bucket: capacity 5 × rate, refilled at rate. Accepted bytes never exceed capacity + rate × t (10 % slack).
      const capacity = Math.max(rateBps * 5, 1024 * 1024); // relay/src/rules.ts bucketCapacity (minBucketBytes 1 MiB)
      let worst = 0;
      for (const p of posts) {
        const accepted = posts.filter((q) => q.t <= p.t).reduce((sum, q) => sum + q.bytes, 0);
        worst = Math.max(worst, accepted / (capacity + rateBps * ((p.t - posts[0].t) / 1000)));
      }
      rec.add("sync.rate_limit_ratio", worst, { unit: "ratio", size: N2, budgetless: true });
      assert.ok(worst <= 1.1, `débit accepté au-delà du seau à jetons (${worst.toFixed(2)})`);
      // Each 429 is followed by a retry no earlier than its Retry-After (300 ms slack).
      for (const p of throttled) {
        const next = statA.posts.find((q) => q.t > p.t);
        if (next) assert.ok(next.t - p.t >= p.retryAfter * 1000 - 300, `nouvel envoi ${next.t - p.t} ms après un 429 Retry-After ${p.retryAfter}s`);
      }
      if (!throttled.length) rec.note(`sync : aucun 429 du relais pendant l'envoi initial (${Math.round(uploaded / 1024)} KB envoyés en ${span.toFixed(0)} s)`);
      sampleRss(a, "sync_sender", N2);
    }));
  });

  describe("results", () => {
    it("results written; budgets respected", () => {
      const { violations, file } = rec.write({ scale: SCALE, availableMemoryMBAtStart: memoryAtStart, sizes: { N2, N5, PUNCHES }, reps: REPS });
      assert.ok(existsSync(file));
      assert.deepEqual(violations, [], `budgets dépassés:\n${violations.join("\n")}`);
    });
  });
});
