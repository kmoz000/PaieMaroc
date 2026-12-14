// Product screenshots for the public site and the Microsoft Store kit
// (site/config/screens.mjs). Not part of `make e2e`; run with
//   E2E_SHOTS_DIR=<dir> make e2e SPEC=screens
// then `cd site && npm run images -- --shots <dir>`. Captures land in
// <dir>/after/<name>--<W>x<H>-<light|dark>.png at 1366x768 and 1920x1080.
//
// Demo data: 12 months (2025-11 … 2026-10, the last one a draft) seeded by the
// e2e seeder through the application's own store code, four sites with their
// colours, a CNSS pre-established file declaring every registered employee
// and a varied attendance sheet.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, mkdirSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { closeBrowser, startInstance } from "../lib/harness.mjs";
import { allPages, preEstablishedAll } from "../lib/data.mjs";
import { seeder } from "../lib/perf.mjs";

const OUT = join(process.env.E2E_SHOTS_DIR || join(tmpdir(), "radex-screens"), "after");
const SIZES = [[1366, 768], [1920, 1080]];
const THEMES = ["light", "dark"];
const MONTH = "2026-10";
const MONTHS = Array.from({ length: 12 }, (_, i) => {
  const d = new Date(Date.UTC(2025, 10 + i, 1));
  return `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}`;
});
const BRAND = "Radex Paie & RH";
const FORMER_NAME = /paie[ _.-]?maroc(?!ain)/i;
const SAVE_DIR = "/tmp/Radex";
const ADMIN = { username: "s.benali", displayName: "Samira Benali", password: "Radex-Paie!2026-demo", role: "admin" };

let app;
let ui;
const taken = [];

describe("screens: site and Store screenshots", () => {
  before(async () => {
    rmSync(OUT, { recursive: true, force: true });
    mkdirSync(OUT, { recursive: true });
    mkdirSync(SAVE_DIR, { recursive: true });
    app = await startInstance("screens");
    ui = await app.open();
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
    rmSync(SAVE_DIR, { recursive: true, force: true });
  });

  async function setTheme(theme) {
    await ui.page.evaluate((t) => localStorage.setItem("paiemaroc.theme", t), theme);
  }

  /** Screenshot of the current state; fails on a wrong title or the former name. */
  async function shot(name, size, theme) {
    const p = ui.page;
    // First-run opt-in banner: answered once (« Non merci » is saved), so it
    // never covers the product screens.
    const consent = p.locator(".telemetry-banner").getByRole("button", { name: "Non merci" });
    if (await consent.isVisible().catch(() => false)) {
      await consent.click();
      await p.locator(".telemetry-banner").waitFor({ state: "detached" }).catch(() => {});
    }
    await p.waitForTimeout(700);
    assert.match(await p.title(), /^Radex Paie & RH/, `${name}: title`);
    const text = await p.evaluate(() => document.body.innerText);
    assert.doesNotMatch(text, FORMER_NAME, `${name}: former product name on screen`);
    const file = join(OUT, `${name}--${size[0]}x${size[1]}-${theme}.png`);
    await p.screenshot({ path: file });
    taken.push(file);
  }

  async function nav(label) {
    const p = ui.page;
    await p.locator(".sidebar nav button", { hasText: label }).first().click();
    await p.waitForTimeout(900);
    await p.locator(".app-main").evaluate((el) => el.scrollTo(0, 0)).catch(() => {});
  }

  async function closeDialogs() {
    const p = ui.page;
    await p.keyboard.press("Escape");
    await p.waitForTimeout(300);
    for (let k = 0; k < 3 && (await p.locator(".backdrop").count()); k++) {
      const close = p.locator(".backdrop button").filter({ hasText: /^\s*(Annuler|Fermer)\s*$/ });
      if (await close.count()) await close.first().click();
      else await p.locator(".backdrop button[aria-label='Fermer']").first().click();
      await p.waitForTimeout(300);
    }
  }

  it("first-run wizard and login", async () => {
    const p = ui.page;
    for (const size of SIZES) {
      await p.setViewportSize({ width: size[0], height: size[1] });
      for (const theme of THEMES) {
        await setTheme(theme);
        await ui.reload();
        await p.getByRole("heading", { name: `Bienvenue dans ${BRAND}` }).waitFor();
        await shot("90-first-run", size, theme);
      }
    }
    await setTheme("light");
    await ui.reload();
    // Administrator through the API: the wizard would add its own main site.
    await ui.loginApi(ADMIN);

    // Demo data over twelve months, then a fourth site; every site gets its colour.
    const seeded = seeder(app.dataDir, "demo", "-employees", "60", "-months", MONTHS.join(","));
    assert.equal(seeded.periods.length, 12);
    const company = await ui.call("GetCompanySettings");
    // SITE-01 (« Siège principal », always present) becomes the fourth site.
    await ui.call("SaveSite", { id: "SITE-01", name: "Plateforme Tanger Med", address: "Tanger", cnssAffiliate: company.affiliateCnss, rib: company.rib, isLocal: false, enabled: true, color: "" });
    const sites = await ui.call("ListSites");
    assert.equal(sites.length, 4, JSON.stringify(sites.map((x) => x.id)));
    assert.ok(sites.every((s) => s.color));

    await ui.call("Logout");
    for (const size of SIZES) {
      await p.setViewportSize({ width: size[0], height: size[1] });
      for (const theme of THEMES) {
        await setTheme(theme);
        await ui.reload();
        await p.getByLabel("Identifiant").waitFor();
        await p.getByLabel("Identifiant").fill(ADMIN.username);
        await shot("00-login", size, theme);
      }
    }
    await ui.loginApi(ADMIN);
  });

  it("product pages in both sizes and themes", async () => {
    const p = ui.page;
    const employees = await allPages(ui, "ListPeriodEmployees", MONTH);
    assert.ok(employees.length >= 40);

    // Payslip subject: two dependants and the longest seniority.
    const payslipOf = employees
      .filter((e) => e.dependants === 2 && e.hireDate && e.hireDate < "2020-01-01")
      .sort((a, b) => a.hireDate.localeCompare(b.hireDate))[0];
    assert.ok(payslipOf, "an employee with seniority and two dependants");

    // Attendance sheet: defaults, then varied codes for the first employees.
    await ui.call("FillNavetteDefaults", "", MONTH, "");
    // The grid lists employees by name: the first rows get the varied codes.
    const codes = [["CGE", 5, 9], ["MAL", 12, 14], ["RCP", 2, 3], ["ABS", 15, 15], ["CN", 7, 9], ["CGS", 15, 16], ["MAT", 1, 20], ["JF", 6, 6], ["CGE", 13, 17], ["ABS", 9, 9]];
    const byName = [...employees].sort((a, b) => `${a.lastName} ${a.firstName}`.localeCompare(`${b.lastName} ${b.firstName}`, "fr"));
    const entries = [];
    byName.slice(0, codes.length).forEach((e, i) => {
      const [code, from, to] = codes[i % codes.length];
      for (let day = from; day <= to; day++) entries.push({ siteId: e.siteId || "", month: MONTH, employeeId: e.id, day, code });
    });
    await ui.call("SaveNavetteBulk", "", MONTH, entries);

    // CNSS pre-established file: every registered employee is already
    // declared; only those without a CNSS number become new hires (B04).
    const insured = employees.filter((e) => /^\d{9}$/.test(e.cnss || ""));
    const newHires = employees.length - insured.length;
    assert.ok(insured.length > 0 && newHires > 0);
    const pre = join(app.root, "DS_PREETABLI.txt");
    writeFileSync(pre, preEstablishedAll({ affiliate: "6389408", period: MONTH,
      insured: insured.map((e) => ({ cnss: e.cnss, fullName: `${e.lastName} ${e.firstName}`.toUpperCase() })) }));

    // The setup checklist is captured in Paramètres; the dashboard shows the figures.
    await ui.reload();
    await nav("Vue d’ensemble");
    await p.getByRole("button", { name: "Masquer la liste" }).click();

    for (const size of SIZES) {
      await p.setViewportSize({ width: size[0], height: size[1] });
      for (const theme of THEMES) {
        await setTheme(theme);
        await ui.reload();
        await p.locator(".sidebar nav button").first().waitFor({ timeout: 20000 });

        await nav("Vue d’ensemble");
        await p.locator(".dashboard, [data-testid='dashboard']").first().waitFor().catch(() => {});
        await p.waitForTimeout(800);
        await shot("01-overview", size, theme);

        await nav("Préparer la paie");
        // Any row status (À contrôler / Contrôlé / À corriger / Clôturé) means the table is loaded.
        await p.locator("tbody tr .badge").first().waitFor();
        await shot("03-payroll", size, theme);

        await p.locator(".search-control input").first().fill(payslipOf.lastName);
        await p.waitForTimeout(600);
        await p.locator("tbody tr", { hasText: payslipOf.firstName }).getByRole("button", { name: "Bulletin" }).first().click();
        await p.locator(".backdrop").first().waitFor();
        await p.waitForTimeout(800);
        await shot("02d-payslip-dialog", size, theme);
        await closeDialogs();
        await p.locator(".search-control input").first().fill("");

        await nav("Déclaration CNSS");
        await p.getByText("Prêt à contrôler").first().waitFor();
        app.answerOpen(pre);
        // Short path: the result card shows where the file was written.
        app.answerSave(join(SAVE_DIR, `DS_CNSS_${MONTH}.txt`));
        await p.getByTestId("cnss-workbench").getByRole("button", { name: /Choisir et générer|Générer à nouveau/ }).first().click();
        await p.getByText(`${employees.length} salariés · ${newHires} entrant(s)`).first().waitFor();
        await p.waitForTimeout(600);
        await p.locator(".app-main").evaluate((el) => el.scrollTo(0, 0));
        await p.waitForTimeout(300);
        await shot("05-cnss", size, theme);

        await nav("Exports bancaires");
        await p.getByRole("group", { name: "Format d’export" }).getByRole("button", { name: /SIMT 500/ }).click();
        await shot("06-exports", size, theme);

        await nav("Journal de pointage");
        await p.locator(".workspace button", { hasText: "État Navette" }).first().click();
        await p.waitForTimeout(1200);
        await shot("07b-navette", size, theme);

        await nav("Multi-Sites");
        await p.getByRole("button", { name: "Enregistrer le site" }).waitFor();
        await shot("09-sites", size, theme);

        await nav("Paramètres société");
        await p.getByRole("tab", { name: "Modèles de documents" }).click();
        await p.getByLabel("Modèles").getByText("Attestation de travail", { exact: false }).first().click();
        await p.getByRole("tab", { name: "Champs" }).click();
        await p.waitForTimeout(1200);
        await shot("13-templates", size, theme);

        await p.getByRole("tab", { name: "Configuration de l’entreprise" }).click();
        await p.waitForTimeout(800);
        await shot("90-setup-checklist", size, theme);
      }
    }
    for (const file of taken) assert.ok(existsSync(file), file);
  });
});
