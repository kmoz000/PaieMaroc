// « Préparer la paie » per site, part-month payslip and « Mois & clôtures »
// shortcuts, on one instance seeded like spec 65 (seeder `year`: 3 sites,
// 12 closed months of 2026, plus an open 2027-01 copied from December) and one
// extra site without employees:
// - the payroll table, counter, search, metric tiles, « Paie de … » and the
//   empty state follow the header site picker; « Tous les sites » shows all;
//   a short line says the close covers every site, without moving the buttons;
// - the payslip dialog « Partie du mois »: 15 jours from the 16th runs to the
//   month end, 7 jours from the 8th is 8–14, both prorated like the transfer
//   (1–15 + 16–fin = the monthly net);
// - the selected month of « Mois & clôtures » opens the exports or the payroll
//   with that month active.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { ADMIN, closeBrowser, nativeSelect, pickOption, pickSite, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { madPattern, normalizeSpaces } from "../lib/data.mjs";
import { seeder } from "../lib/perf.mjs";

const MONTH = "2027-01"; // open month (copied from 2026-12)
const CLOSED = "2026-12";
const EMPTY_SITE = { id: "SITE-E2E-VIDE", name: "Site sans salarié" };

let app;
let ui;
let employees = []; // employees of MONTH
let netById = new Map();

const siteOf = (employee) => employee.siteId || "SITE-01";

async function periodEmployees(period) {
  const all = [];
  let cursor = "";
  do {
    const page = await ui.call("ListPeriodEmployees", period, cursor, "", 500);
    all.push(...page.items);
    cursor = page.nextCursor;
  } while (cursor);
  return all;
}

function footer() {
  return ui.page.locator(".table-panel .panel-foot span").first();
}

async function waitFooter(count, total) {
  const want = `${count} affiché(s) sur ${total}`;
  return waitFor(`compteur « ${want} »`, async () => ((await footer().innerText()).trim() === want ? true : null));
}

function metric(label) {
  return ui.page.locator(".metrics .metric").filter({ hasText: label }).locator("strong");
}

/** Boxes of the « Contrôler » / « Clôturer le mois » buttons and the close-scope line (no layout shift on site switch). */
function actionBoxes() {
  return ui.page.evaluate(() =>
    [...document.querySelectorAll('[data-tour="payroll-actions"] > *, [data-testid="close-scope-note"]')].map((el) => {
      const b = el.getBoundingClientRect();
      return [el.tagName, ...[b.left, b.top, b.width, b.height].map((v) => Math.round(v * 2) / 2)];
    }),
  );
}

async function search(text) {
  await ui.page.getByLabel("Rechercher un salarié").fill(text);
}

describe("site payroll, part-month payslip, Mois & clôtures shortcuts", () => {
  before(async () => {
    app = await startInstance("site-payroll");
    ui = await app.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    const seeded = seeder(app.dataDir, "year", "-year", "2026");
    assert.equal(seeded.months.length, 12);
    await ui.call("CreatePeriod", { period: MONTH, copyFrom: CLOSED });
    await ui.call("SaveSite", { id: EMPTY_SITE.id, name: EMPTY_SITE.name, address: "Agadir", cnssAffiliate: "", rib: "", isLocal: false, enabled: true, color: "" });
    employees = await periodEmployees(MONTH);
    const { rows } = await ui.call("CalculatePayroll", employees);
    netById = new Map(rows.map((row) => [row.employee.id, row.netPay]));
    await ui.reload();
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    ui.errors(); // setup noise is not under test
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("Préparer la paie follows the site picker; « Tous les sites » shows everything", withShots("site-payroll", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1366, height: 768 });
    await ui.nav("Préparer la paie");
    await pickOption(page, "Période active", MONTH);
    await pickSite(page, "ALL");
    const total = employees.length;
    assert.ok(total > 3, `employés seedés : ${total}`);
    await waitFooter(total, total);
    const note = page.getByTestId("close-scope-note");
    assert.equal(await note.isVisible(), false, "pas de phrase de clôture sur « Tous les sites »");
    await page.waitForTimeout(400);
    const reference = await actionBoxes();
    assert.ok(reference.length >= 3, JSON.stringify(reference));

    const sites = (await ui.call("ListSites")).filter((s) => employees.some((e) => siteOf(e) === s.id));
    assert.ok(sites.length >= 2, `sites avec salariés : ${sites.map((s) => s.id)}`);
    for (const site of sites.slice(0, 2)) {
      const mine = employees.filter((e) => siteOf(e) === site.id);
      const others = employees.filter((e) => siteOf(e) !== site.id);
      await pickSite(page, site.id);
      await waitFooter(mine.length, mine.length);
      assert.equal((await metric("COLLABORATEURS").innerText()).trim(), String(mine.length));
      const net = mine.reduce((sum, e) => sum + (netById.get(e.id) ?? 0), 0);
      assert.match(normalizeSpaces(await metric("NET À PAYER").innerText()), madPattern(net), `net du site ${site.id}`);
      await page.getByRole("heading", { name: `Paie de ${MONTH} · ${site.name}` }).waitFor();
      await waitFor("phrase de clôture visible", () => note.isVisible());
      assert.match(await note.innerText(), new RegExp(`tous les sites.*${site.name}`));
      assert.ok(await note.evaluate((el) => el.scrollWidth <= el.clientWidth), "phrase de clôture entière (pas tronquée)");
      assert.deepEqual(await actionBoxes(), reference, `boutons immobiles (${site.id})`);
      // Search stays inside the site: its own employee is found, another site's is not.
      await search(mine[0].id);
      await waitFooter(1, mine.length);
      await search(others[0].id);
      await waitFooter(0, mine.length);
      await page.getByText("Aucun salarié dans cette période.").waitFor();
      await search("");
      await waitFooter(mine.length, mine.length);
    }

    // « Contrôler » still checks every site (the close covers them all).
    await page.getByRole("button", { name: "Contrôler", exact: true }).click();
    await waitFor("résultat du contrôle", async () => {
      const text = await page.locator(".table-panel .panel-foot span").nth(1).innerText();
      return /anomalie/i.test(text) ? text : null;
    });

    // A site without employees: its own empty text, zero tiles.
    await pickSite(page, EMPTY_SITE.id);
    await waitFooter(0, 0);
    await page.getByText("Aucun salarié pour ce site.").waitFor();
    assert.equal((await metric("COLLABORATEURS").innerText()).trim(), "0");
    assert.deepEqual(await actionBoxes(), reference, "boutons immobiles (site vide)");

    await pickSite(page, "ALL");
    await waitFooter(total, total);
    await page.getByRole("heading", { name: `Paie de ${MONTH}`, exact: true }).waitFor();
    await waitFor("phrase de clôture masquée", async () => !(await note.isVisible()));
    assert.deepEqual(await actionBoxes(), reference, "boutons immobiles (retour à tous les sites)");
    assert.deepEqual(ui.errors(), []);
  }));

  it("payslip « Partie du mois »: 15 jours from the 16th to the month end, 7 jours from the 8th", withShots("payslip-slice", async () => {
    const { page } = ui;
    await ui.nav("Préparer la paie");
    await pickOption(page, "Période active", MONTH);
    await pickSite(page, "ALL");
    // Employed the whole month: the slice is a plain share of 31 days.
    const employee = employees.find((e) => !e.exitDate && (!e.hireDate || e.hireDate < `${MONTH}-01`));
    assert.ok(employee, "un salarié présent tout le mois");
    await search(employee.id);
    await waitFooter(1, employees.length);
    await page.locator(".payroll-table tbody tr").filter({ hasText: employee.id }).first().getByRole("button", { name: "Bulletin" }).click();
    const dialog = page.locator("[role=dialog]").filter({ has: page.locator("article.payslip-sheet") });
    const sheet = dialog.locator("article.payslip-sheet");
    await sheet.waitFor();
    const slice = dialog.getByTestId("transfer-slice");
    const start = slice.getByRole("spinbutton", { name: "Jour de début" });
    const end = slice.getByRole("spinbutton", { name: "Jour de fin" });
    const preview = (startDay, endDay) => ui.call("PreviewPayslip", { period: MONTH, employeeIds: [employee.id], startDay, endDay });
    const shows = async (label, view) => {
      await waitFor(`bulletin ${label}`, async () => {
        const text = normalizeSpaces(await sheet.innerText());
        return text.includes(view.from) && text.includes(view.to) && madPattern(view.netPay).test(text) ? text : null;
      });
    };

    await slice.getByRole("radio", { name: "Partie du mois" }).check();
    await slice.getByLabel("Durée").selectOption({ label: "15 jours" });
    await start.fill("16");
    assert.equal(await end.inputValue(), "31", "16 + 15 jours → fin du mois");
    const second = await preview(16, 31);
    assert.ok(second.partial && second.from === "16/01/27" && second.to === "31/01/27", JSON.stringify(second.from + second.to));
    await shows("16–31", second);
    assert.match(await sheet.innerText(), /Bulletin partiel/);
    const first = await preview(1, 15);
    assert.equal(first.netPay + second.netPay, netById.get(employee.id), "1–15 + 16–31 = net du mois");
    assert.ok(second.netPay > 0 && second.netPay < netById.get(employee.id));

    await slice.getByLabel("Durée").selectOption({ label: "7 jours" });
    await start.fill("8");
    assert.equal(await end.inputValue(), "14", "8 + 7 jours → 14");
    const week = await preview(8, 14);
    assert.ok(week.from === "08/01/27" && week.to === "14/01/27", week.from + week.to);
    await shows("8–14", week);
    // The end typed: the start follows (7 jours ending on the 21st start on the 15th).
    await end.fill("21");
    assert.equal(await start.inputValue(), "15");

    await slice.getByRole("radio", { name: "Mois entier" }).check();
    await waitFor("bulletin du mois entier", async () => madPattern(netById.get(employee.id)).test(normalizeSpaces(await sheet.innerText())));
    await dialog.getByRole("button", { name: "Fermer", exact: true }).click();
    await sheet.waitFor({ state: "detached" });
    await search("");
    assert.deepEqual(ui.errors(), []);
  }));

  it("Mois & clôtures: the selected month opens the exports or the payroll with that month active", withShots("periods-open", async () => {
    const { page } = ui;
    await pickSite(page, "ALL");
    const period = nativeSelect(page, "Période active");
    const actions = page.locator(".period-detail-actions");
    // By its own label: « 2027-01 · Repris depuis 2026-12 » also contains 2026-12.
    const periodButton = (p) => page.locator(".period-list > button").filter({ has: page.locator("strong", { hasText: new RegExp(`^${p}$`) }) });

    // A closed month: exports only (« Rouvrir » comes first for the payroll).
    await ui.nav("Mois & clôtures");
    await periodButton(CLOSED).click();
    await page.locator(".period-layout h2", { hasText: CLOSED }).waitFor();
    assert.equal(await actions.getByRole("button", { name: "Préparer la paie" }).count(), 0);
    await actions.getByRole("button", { name: "Ouvrir les exports" }).click();
    await page.getByRole("heading", { level: 1, name: "Exports bancaires" }).waitFor();
    assert.equal(await period.inputValue(), CLOSED);

    // The open month: « Préparer la paie » lands on its table.
    await ui.nav("Mois & clôtures");
    await periodButton(MONTH).click();
    await page.locator(".period-layout h2", { hasText: MONTH }).waitFor();
    await actions.getByRole("button", { name: "Préparer la paie" }).click();
    await page.getByRole("heading", { level: 1, name: "Préparer la paie" }).waitFor();
    await page.getByRole("heading", { name: `Paie de ${MONTH}`, exact: true }).waitFor();
    assert.equal(await period.inputValue(), MONTH);
    await waitFooter(employees.length, employees.length);

    // Same from the open month to the exports.
    await ui.nav("Mois & clôtures");
    await actions.getByRole("button", { name: "Ouvrir les exports" }).click();
    await page.getByRole("heading", { level: 1, name: "Exports bancaires" }).waitFor();
    assert.equal(await period.inputValue(), MONTH);
    assert.deepEqual(ui.errors(), []);
  }));
});
