// Scenarios 1–6 and 11 on one fresh instance, in order: first run, employees,
// payroll month, exports, HR documents, dashboard, settings pages.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, closeBrowser, firstRunWizard, startInstance, waitFor, withShots, nativeSelect, pickOption } from "../lib/harness.mjs";
import { allPages, cnssWithKey, madPattern, normalizeSpaces, preEstablished, ribWithBadKey, ribWithKey } from "../lib/data.mjs";

const MONTH = "2026-10"; // draft month of the demo data (2026-08 and 2026-09 are closed)
const RESTRICTED = { username: "rh.agadir", displayName: "RH Agadir", password: "Agadir-Paie-2026!", role: "manager" };

let app;
let ui;
const state = {};

describe("core: one instance, demo company", () => {
  before(async () => {
    app = await startInstance("core");
    ui = await app.open();
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("1a first run: the setup wizard creates the administrator, company and main site", withShots("first-run", async () => {
    const { page } = ui;
    assert.equal((await ui.call("GetAuthState")).setupRequired, true);
    await firstRunWizard(page, ADMIN);
    await page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    const auth = await ui.call("GetAuthState");
    assert.equal(auth.authenticated, true);
    assert.equal(auth.user.role, "admin");
    assert.equal((await ui.call("GetCompanySettings")).name, "Société E2E SARL");
    assert.equal((await ui.call("ListSites")).find((s) => s.id === "SITE-01")?.name, "Siège principal");

    const seed = await ui.call("LoadDemoData", 150);
    assert.equal(seed.employees, 150);
    assert.deepEqual(seed.periods, ["2026-08", "2026-09", MONTH]);
    await ui.reload();
    await page.waitForSelector(".sidebar nav button");
  }));

  it("1b company settings are saved from the settings page and validated server-side", withShots("company", async () => {
    const { page } = ui;
    await ui.nav("Paramètres société");
    const name = page.getByLabel("Raison sociale");
    await name.fill("Atlas Conseil E2E SARL");
    await page.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await waitFor("raison sociale enregistrée", async () =>
      (await ui.call("GetCompanySettings")).name === "Atlas Conseil E2E SARL");
    const settings = await ui.call("GetCompanySettings");
    const error = await ui.callError("SaveCompanySettings", { ...settings, ice: "12AB" });
    assert.match(error, /ICE/);
  }));

  it("1c a site is added from the sites page", withShots("sites", async () => {
    const { page } = ui;
    await ui.nav("Multi-Sites");
    await page.getByLabel("Code site").fill("E2E-FES");
    await page.getByLabel("Nom du site").fill("Agence Fès E2E");
    await page.getByRole("button", { name: "Enregistrer le site" }).click();
    await waitFor("site créé", async () => (await ui.call("ListSites")).some((s) => s.id === "E2E-FES"));
    const sites = await ui.call("ListSites");
    state.sites = sites.map((s) => s.id);
    assert.ok(sites.length >= 4, `sites: ${state.sites}`);
  }));

  it("1d a restricted user only sees and changes its modules and site", withShots("restricted-user", async () => {
    const { page } = ui;
    await ui.nav("Accès & utilisateurs");
    await page.getByLabel("Nom complet").fill(RESTRICTED.displayName);
    await page.getByLabel("Identifiant").fill(RESTRICTED.username);
    await page.getByLabel("Mot de passe temporaire").fill(RESTRICTED.password);
    await page.getByRole("button", { name: "Créer le compte" }).click();
    const user = await waitFor("compte créé", async () =>
      (await ui.call("ListUsers")).find((u) => u.username === RESTRICTED.username));
    assert.equal(user.role, "manager");

    // Pick the demo site with employees that is not the first one.
    const employees = await allPages(ui, "ListEmployees");
    const siteCounts = {};
    for (const e of employees) siteCounts[e.siteId] = (siteCounts[e.siteId] || 0) + 1;
    const site = Object.keys(siteCounts).sort()[1];
    state.restrictedSite = site;
    await ui.call("SetUserPermissions", user.id, ["employees", "payroll"], [site]);

    await ui.call("Logout");
    await ui.reload();
    await page.getByRole("heading", { name: "Se connecter" }).waitFor();
    await page.getByLabel("Identifiant").fill(RESTRICTED.username);
    await page.getByLabel("Mot de passe", { exact: true }).fill(RESTRICTED.password);
    await page.getByRole("button", { name: /Continuer/ }).click();
    await page.waitForSelector(".sidebar nav button", { timeout: 20000 });

    const labels = (await ui.navLabels()).map(normalizeSpaces).join(" | ");
    assert.match(labels, /Collaborateurs/);
    for (const hidden of ["Vue d’ensemble", "Exports bancaires", "Déclaration CNSS", "Accès & utilisateurs", "Multi-Sites"]) {
      assert.ok(!labels.includes(hidden), `${hidden} ne doit pas être visible: ${labels}`);
    }
    // Server-side enforcement, whatever the UI shows.
    assert.match(await ui.callError("GetDashboard", 12), /accès restreint|refus|autoris/i);
    assert.match(await ui.callError("PreviewExport", { format: "csv", employees: [], period: MONTH, executionDate: "2026-10-31", batchNumber: 1, company: {} }), /accès restreint|tous les sites|refus|autoris/i);
    const visible = await allPages(ui, "ListEmployees");
    assert.ok(visible.length > 0 && visible.length === siteCounts[site], `${visible.length} vs ${siteCounts[site]}`);
    assert.ok(visible.every((e) => e.siteId === site));
    const foreign = employees.find((e) => e.siteId !== site);
    assert.match(await ui.callError("SaveEmployee", { ...foreign, jobTitle: "Piraté" }), /site|accès/i);
    assert.match(await ui.callError("CreateUser", { ...RESTRICTED, username: "intrus.e2e" }), /administrat|accès|refus/i);

    await ui.call("Logout");
    await ui.call("Login", ADMIN.username, ADMIN.password);
    await ui.reload();
    await page.waitForSelector(".sidebar nav button");
  }));

  it("2a an employee is created from the form; invalid identifiers are refused", withShots("employee-form", async () => {
    const { page } = ui;
    await ui.nav("Collaborateurs");
    await page.getByRole("button", { name: "Nouveau collaborateur", exact: true }).click();
    const form = page.locator("form").filter({ has: page.locator("input[name=cin]") });
    await form.locator("input[name=firstName]").fill("Yasmine");
    await form.locator("input[name=lastName]").fill("Tazi");
    await form.locator("input[name=id]").fill("E2E-001");
    await form.locator("input[name=cin]").fill("BK123456");
    await form.locator("input[name=cnss]").fill(cnssWithKey(12345678));
    await form.locator("input[name=dependants]").fill("1");
    await form.locator("input[name=rib]").fill(ribWithKey("0117800000123456789012"));
    await form.locator("input[name=grossCentimes]").fill("9000");
    await form.getByRole("button", { name: "Enregistrer" }).click();
    const created = await waitFor("salarié créé", async () =>
      (await ui.call("ListPeriodEmployees", MONTH, "", "E2E-001", 5)).items.find((e) => e.id === "E2E-001"));
    assert.equal(created.grossCentimes, 900000);
    assert.equal(created.cin, "BK123456");

    // The UI refuses an invalid CIN and shows the reason.
    await page.getByRole("button", { name: "Nouveau collaborateur", exact: true }).click();
    await form.locator("input[name=firstName]").fill("Bad");
    await form.locator("input[name=lastName]").fill("Cin");
    await form.locator("input[name=id]").fill("E2E-BAD");
    await form.locator("input[name=cin]").fill("123");
    await form.locator("input[name=rib]").fill(ribWithKey("0117800000123456789013"));
    await form.locator("input[name=grossCentimes]").fill("5000");
    await form.getByRole("button", { name: "Enregistrer" }).click();
    await page.getByText(/CIN/).filter({ hasText: /lettres|invalide|chiffres/ }).first().waitFor({ timeout: 5000 });
    assert.equal((await ui.call("ListEmployees", "", "E2E-BAD", 5)).items.length, 0);
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: "Annuler" }).click().catch(() => {});

    const base = { ...created };
    assert.match(await ui.callError("SaveEmployee", { ...base, id: "E2E-002", cin: "12345" }), /^cin:/);
    assert.match(await ui.callError("SaveEmployee", { ...base, id: "E2E-002", cin: "BK999999", cnss: "12345678" }), /^cnss:/);
    // No CNSS check digit since 0a5d384 (the weighted key rejected genuine
    // numbers): any 9 digits pass the CNSS check (here the duplicate RIB refuses).
    assert.doesNotMatch(await ui.callError("SaveEmployee", { ...base, id: "E2E-002", cin: "BK999999", cnss: "123456789" }), /^cnss:/);
    // A wrong RIB key warns, never blocks (239d123): saved with a « rib » warning.
    const badRib = await ui.call("SaveEmployee", { ...base, id: "E2E-002", cin: "BK999999", cnss: "", rib: ribWithBadKey("0117800000999999999999") });
    assert.ok(badRib.warnings.some((w) => w.field === "rib" && /clé du RIB/.test(w.message)), JSON.stringify(badRib.warnings));
    await ui.call("DeleteEmployee", "E2E-002");
  }));

  it("2b an employee is edited and deleted", withShots("employee-edit", async () => {
    const [employee] = (await ui.call("ListEmployees", "", "E2E-001", 1)).items;
    await ui.call("SaveEmployee", { ...employee, jobTitle: "Comptable senior" });
    assert.equal((await ui.call("ListEmployees", "", "E2E-001", 1)).items[0].jobTitle, "Comptable senior");
    await ui.call("SaveEmployee", { ...employee, id: "E2E-DEL", cin: "BK555555", cnss: "", rib: ribWithKey("0117800000555555555555") });
    await ui.call("DeleteEmployee", "E2E-DEL");
    assert.equal((await ui.call("ListEmployees", "", "E2E-DEL", 5)).items.length, 0);
    // E2E-001 is in the month's payroll: refused with a readable reason, not a SQLSTATE.
    const refusal = await ui.callError("DeleteEmployee", "E2E-001");
    assert.match(refusal, /bulletins enregistrés/);
    assert.doesNotMatch(refusal, /SQLSTATE/);
  }));

  it("2c employees are imported from CSV (valid rows imported, invalid rejected)", withShots("csv-import", async () => {
    const before = (await ui.call("ListEmployees", "", "", 1)).total;
    const csv = [
      "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad",
      `CSV-001;Nadia;Berrada;CD100001;;${ribWithKey("0117800000100000000001")};26;0;6500,00`,
      `CSV-002;Karim;Lahlou;CD100002;${cnssWithKey(22334455)};${ribWithKey("0117800000100000000002")};24;2;7200.50`,
      `CSV-003;Sara;Idrissi;CD100003;;${ribWithKey("0117800000100000000003")};26;1;12000`,
      `CSV-BAD;Bad;Row;123;;${ribWithKey("0117800000100000000004")};26;0;5000`,
    ].join("\r\n");
    const file = join(app.root, "import.csv");
    writeFileSync(file, "﻿" + csv);
    app.answerOpen(file);
    const stats = await ui.call("ImportEmployeesCSV");
    assert.equal(stats.imported, 3, JSON.stringify(stats));
    assert.equal(stats.rejected, 1, JSON.stringify(stats));
    assert.equal((await ui.call("ListEmployees", "", "", 1)).total, before + 3);
    const karim = (await ui.call("ListEmployees", "", "CSV-002", 1)).items[0];
    assert.equal(karim.grossCentimes, 720050);
  }));

  it("3a monthly variables: overtime, pay items and net → gross target", withShots("variables", async () => {
    const employees = await allPages(ui, "ListPeriodEmployees", MONTH);
    const found = employees.find((e) => e.baseSalaryCentimes > 0 && e.id !== "E2E-001");
    assert.ok(found, "un salarié à rubriques est attendu dans la démo");
    const itemized = { ...found, overtimeHours25: 0, overtimeHours50: 0, overtimeHours100: 0, items: [], targetNetCentimes: 0 };
    state.itemized = itemized.id;
    const [plain] = (await ui.call("CalculatePayroll", [itemized])).rows;
    const withVariables = {
      ...itemized, overtimeHours25: 6,
      items: [{ code: "3100", label: "Prime de rendement", kind: "gain", amountCentimes: 50000, taxable: true }],
    };
    await ui.call("SavePeriodEmployee", MONTH, withVariables);
    const saved = (await ui.call("ListPeriodEmployees", MONTH, "", itemized.id, 1)).items[0];
    assert.equal(saved.overtimeHours25, 6);
    assert.equal(saved.items.length, 1);
    const [calculated] = (await ui.call("CalculatePayroll", [saved])).rows;
    assert.ok(calculated.employee.grossCentimes > plain.employee.grossCentimes + 50000,
      `brut ${calculated.employee.grossCentimes} vs ${plain.employee.grossCentimes}`);

    // The contractual net is defined for a full month without advances.
    const target = { ...saved, items: [], overtimeHours25: 0, daysWorked: 26, advanceCentimes: 0, targetNetCentimes: 650000 };
    await ui.call("SavePeriodEmployee", MONTH, target);
    const targeted = (await ui.call("ListPeriodEmployees", MONTH, "", itemized.id, 1)).items[0];
    assert.equal(targeted.targetNetCentimes, 650000);
    const [solved] = (await ui.call("CalculatePayroll", [targeted])).rows;
    assert.ok(Math.abs(solved.netPay - 650000) <= 1, `net ${solved.netPay}`);
  }));

  it("3b navette grid: edits are saved, shown in the grid and applied to the payroll", withShots("navette", async () => {
    const { page } = ui;
    const employee = (await ui.call("ListPeriodEmployees", MONTH, "", "E2E-001", 1)).items[0];
    const site = employee.siteId || "SIEGE";
    await ui.call("FillNavetteDefaults", site, MONTH, employee.id);
    const changed = await ui.call("SaveNavetteBulk", site, MONTH, [
      { siteId: site, month: MONTH, employeeId: employee.id, day: 6, code: "ABS" },
      { siteId: site, month: MONTH, employeeId: employee.id, day: 7, code: "ABS" },
      { siteId: site, month: MONTH, employeeId: employee.id, day: 8, code: "MAL" },
      ...[9, 10, 11].map((day) => ({ siteId: site, month: MONTH, employeeId: employee.id, day, code: "ABS" })),
    ]);
    assert.equal(changed, 6);
    const row = (await ui.call("ListNavette", site, MONTH)).find((r) => r.employeeId === employee.id);
    assert.equal(row.days[6], "ABS");
    assert.equal(row.abs, 5);
    const applied = await ui.call("ApplyNavetteToPeriod", site, MONTH);
    assert.ok(applied >= 1);
    const after = (await ui.call("ListPeriodEmployees", MONTH, "", employee.id, 1)).items[0];
    assert.equal(after.daysWorked, row.paidDays);
    // A new fiche has no weekly rest day (« Aucun »): October is P every day but
    // the 6 codes above (25 present, under the 26-day cap).
    assert.equal(row.present, 25, `présents ${row.present}`);
    assert.equal(after.daysWorked, 25, `jours ${after.daysWorked}`);

    await ui.nav("Journal de pointage");
    await page.getByRole("button", { name: "État Navette" }).click();
    await page.waitForTimeout(800);
    const gridText = await page.locator(".app-main").innerText();
    assert.match(gridText, /Tazi/);
    assert.match(gridText, /ABS/);
    const csv = await ui.call("ExportNavetteCSV", site, MONTH);
    assert.match(csv, /E2E-001/);
  }));

  it("3c payslip renders, prints, and matches the calculation", withShots("payslip", async () => {
    const { page } = ui;
    await ui.nav("Préparer la paie");
    await page.getByLabel("Rechercher un salarié").fill("Tazi");
    await page.waitForTimeout(600);
    const row = page.locator("tr, .row, li").filter({ hasText: "Yasmine Tazi" }).first();
    await row.getByRole("button", { name: "Bulletin" }).click();
    const sheet = page.locator("article.payslip-sheet");
    await sheet.waitFor();
    const employee = (await ui.call("ListPeriodEmployees", MONTH, "", "E2E-001", 1)).items[0];
    const [result] = (await ui.call("CalculatePayroll", [employee])).rows;
    const text = normalizeSpaces(await sheet.innerText());
    assert.match(text, madPattern(result.netPay), "net à payer du bulletin");
    // Privacy trim: no CIN, birth date or full RIB on the payslip; the account is masked to its last 4 digits.
    assert.doesNotMatch(text, /BK123456/, "le CIN ne doit pas figurer sur le bulletin");
    assert.doesNotMatch(text.replace(/\s/g, ""), /0117800000123456789012/, "le RIB complet ne doit pas figurer sur le bulletin");
    assert.match(text, /•••• \d{4}/, "compte masqué « •••• 1234 »");
    // window.print() does nothing in WKWebView: the payslip is saved as a backend-generated PDF.
    const payslipPDF = join(app.dialogs, "bulletin-e2e.pdf");
    app.answerSave(payslipPDF);
    await page.locator("[role=dialog]").getByRole("button", { name: "Enregistrer en PDF" }).click();
    await waitFor("bulletin PDF enregistré", async () => existsSync(payslipPDF) && readFileSync(payslipPDF).subarray(0, 5).toString() === "%PDF-");
    await page.emulateMedia({ media: "print" });
    await page.evaluate(() => document.body.classList.add("printing-payslip"));
    assert.equal(await page.locator(".sidebar").isVisible(), false, "la barre latérale ne doit pas être imprimée");
    assert.equal(await sheet.isVisible(), true);
    await ui.shot("payslip-print");
    await page.evaluate(() => document.body.classList.remove("printing-payslip"));
    await page.emulateMedia({ media: "screen" });
    await page.locator("[role=dialog]").getByRole("button", { name: "Fermer", exact: true }).click();
    await sheet.waitFor({ state: "detached" });
  }));

  it("3d close month (UI), reopen keeps frozen snapshots, copy to next month", withShots("close-reopen", async () => {
    const { page } = ui;
    const before = (await ui.call("ListPeriodEmployees", MONTH, "", "E2E-001", 1)).items[0];
    await ui.nav("Préparer la paie");
    await page.getByRole("button", { name: "Clôturer le mois" }).click();
    await page.getByRole("button", { name: "Confirmer la clôture" }).click();
    await waitFor("mois clôturé", async () =>
      (await ui.call("ListPeriods")).find((p) => p.period === MONTH)?.status === "closed");
    await page.getByRole("button", { name: "Rouvrir la période" }).waitFor();
    assert.match(await ui.callError("SavePeriodEmployee", MONTH, { ...before, daysWorked: 10 }), /clôtur/i);

    // A raise on the master record after closing must not rewrite the issued month.
    const master = (await ui.call("ListEmployees", "", "E2E-001", 1)).items[0];
    await ui.call("SaveEmployee", { ...master, grossCentimes: 1500000 });
    await page.getByRole("button", { name: "Rouvrir la période" }).click();
    await waitFor("mois rouvert", async () =>
      (await ui.call("ListPeriods")).find((p) => p.period === MONTH)?.status === "draft");
    const reopened = (await ui.call("ListPeriodEmployees", MONTH, "", "E2E-001", 1)).items[0];
    assert.equal(reopened.grossCentimes, before.grossCentimes);
    assert.equal(reopened.daysWorked, before.daysWorked);

    const created = await ui.call("CreatePeriod", { period: "2026-11", copyFrom: MONTH });
    assert.equal(created.copiedFrom, MONTH);
    // A new month takes every employee of the master file (the CSV imports too).
    assert.equal(created.employeeCount, (await ui.call("ListEmployees", "", "", 1)).total);
    // Copy carries the previous month's amounts (not the later master raise); days come
    // from the master record and advances restart at 0.
    const copied = (await ui.call("ListPeriodEmployees", "2026-11", "", "E2E-001", 1)).items[0];
    assert.equal(copied.grossCentimes, before.grossCentimes);
    assert.equal(copied.daysWorked, master.daysWorked);
    assert.equal(copied.advanceCentimes, 0);
  }));

  it("4 exports: every format has the expected encoding and structure", withShots("exports", async () => {
    const { page } = ui;
    const employees = await allPages(ui, "ListPeriodEmployees", MONTH);
    const settings = await ui.call("GetCompanySettings");
    const company = { name: settings.name, affiliateCnss: settings.affiliateCnss, rib: settings.rib, participant: settings.participant };
    const input = (format) => ({ format, company, employees, period: MONTH, executionDate: "2026-10-31", batchNumber: 1 });
    const bytes = async (format) => {
      const preview = await ui.call("PreviewExport", input(format));
      return { preview, content: Buffer.from(preview.contentBase64, "base64") };
    };
    const BOM = Buffer.from([0xef, 0xbb, 0xbf]);

    const simt = await bytes("simt500");
    const lines = simt.content.toString("latin1").replace(/\r\n$/, "").split("\r\n");
    assert.ok(lines.every((line) => line.length === 500), "SIMT500: 500 caractères par ligne");
    assert.equal(simt.preview.recordCount, employees.length);

    const iso = (await bytes("iso20022")).content.toString("utf8");
    assert.match(iso, /^<\?xml version="1.0" encoding="UTF-8"\?>/);
    assert.match(iso, /xmlns="urn:iso:std:iso:20022:tech:xsd:pain\.001\.001\.03"/);
    assert.equal((iso.match(/<CdtTrfTxInf>/g) || []).length, employees.length);

    const csv = (await bytes("csv")).content;
    assert.ok(csv.subarray(0, 3).equals(BOM), "CSV: BOM UTF-8");
    assert.equal(csv.toString("utf8").trim().split(/\r?\n/).length, employees.length + 1);

    const control = (await bytes("cnss-control")).content;
    assert.ok(control.length > 0);

    const sage = (await bytes("sage100"));
    assert.ok(!sage.content.subarray(0, 3).equals(BOM), "Sage: pas de BOM (ANSI)");
    assert.match(sage.preview.name, /^SAGE100_I7_PAIE_202610/);
    let debit = 0, credit = 0;
    const amount = (v) => (v ? Math.round(Number(v.replace(",", ".")) * 100) : 0);
    for (const row of sage.content.toString("latin1").split(/\r?\n/).filter(Boolean).map((l) => l.split(";"))) {
      if (row[0] !== settings.sage.journal && row[0] !== "OD") continue;
      debit += amount(row[9]);
      credit += amount(row[10]);
    }
    assert.ok(debit > 0 && debit === credit, `écriture Sage déséquilibrée ${debit} / ${credit}`);
    assert.ok(sage.content.includes(0xe0) || sage.content.includes(0xe9), "Sage: accents Windows-1252");

    const livre = (await bytes("livre")).content;
    assert.ok(livre.subarray(0, 3).equals(BOM));
    assert.match(livre.toString("utf8"), /Livre de paie/);
    assert.match(livre.toString("utf8"), /31\/10\/26/);

    // UI path: pick SIMT 500 then "Contrôler et exporter" saves through the (e2e) dialog.
    await ui.nav("Exports bancaires");
    // Scoped to the format picker: the « ? » help button also mentions SIMT 500.
    await page.getByRole("group", { name: "Format d’export" }).getByRole("button", { name: /SIMT 500/ }).click();
    await page.getByRole("button", { name: "Contrôler et exporter" }).click();
    const saved = await waitFor("fichier SIMT500 enregistré", async () =>
      readdirSync(app.dialogs).find((f) => /SIMT500.*\.txt$/i.test(f)));
    assert.ok(readFileSync(join(app.dialogs, saved)).toString("latin1").split("\r\n")[0].length === 500);

    // Streaming export (ZIP) and annual summary.
    const zipPath = join(app.dialogs, "massif.zip");
    app.answerSave(zipPath);
    const stream = await ui.call("SaveAllEmployeesExport", { format: "simt500", company, period: MONTH, executionDate: "2026-10-31", batchNumber: 2 });
    assert.ok(stream.recordCount ?? stream.records ?? 1);
    assert.equal(readFileSync(zipPath).subarray(0, 2).toString(), "PK");
    const annualPath = join(app.dialogs, "annuel.csv");
    app.answerSave(annualPath);
    await ui.call("SaveAnnualSummary", "2026");
    const annual = readFileSync(annualPath);
    assert.ok(annual.subarray(0, 3).equals(BOM));
    assert.match(annual.toString("utf8"), /^﻿Matricule;Nom;Prénom;CIN;N° CNSS/);

    // CNSS DAMANCOM: pre-established file + period values → BDS.
    const insured = employees.find((e) => /^\d{9}$/.test(e.cnss || ""));
    const pre = join(app.root, "DS_PREETABLI.txt");
    // The demo company's affiliate number (6389408) carries a valid CNSS key.
    writeFileSync(pre, preEstablished({ affiliate: "6389408", period: MONTH, cnss: insured.cnss, fullName: `${insured.lastName} ${insured.firstName}`.toUpperCase() }));
    const bds = join(app.dialogs, `DS_CNSS_${MONTH}.txt`);
    app.answerOpen(pre);
    app.answerSave(bds);
    const result = await ui.call("GenerateCNSSBDS", MONTH);
    assert.equal(result.employeeCount, employees.length);
    assert.equal(result.existingCount, 1);
    const bdsText = readFileSync(bds, "latin1");
    assert.match(bdsText, /^B00/m);
    assert.match(bdsText, /^B04/m);
    assert.doesNotMatch(bdsText, /^A02/m);
  }));

  it("5 HR documents, template editor and STC", withShots("hrdocs", async () => {
    const { page } = ui;
    await ui.nav("Documents RH");
    // Documents RH uses one combobox: type, then choose under the field.
    const picker = page.getByRole("combobox", { name: "Rechercher un collaborateur" });
    await picker.fill("E2E-001");
    await page.getByRole("option", { name: /Tazi/ }).first().click();
    assert.match(await picker.inputValue(), /E2E-001/);
    await page.getByLabel("Signataire").fill("Admin E2E");
    await page.getByRole("button", { name: "Générer" }).click();
    await page.locator(".hrdocs-preview .docout-page").first().waitFor({ timeout: 20000 });
    const preview = await ui.call("RenderHRDocumentPDF", { kind: "attestation_travail", employeeId: "E2E-001", issueDate: "2026-10-31", exitDate: "", signatoryName: "Admin E2E", signatoryTitle: "" });
    assert.ok(preview.pages >= 1 && Buffer.from(preview.pdfBase64, "base64").subarray(0, 5).toString() === "%PDF-");
    assert.match((await ui.call("GenerateHRDocument", { kind: "attestation_travail", employeeId: "E2E-001", issueDate: "2026-10-31", exitDate: "", signatoryName: "Admin E2E", signatoryTitle: "" })).html, /BK123456/);

    const catalog = await ui.call("ListDocumentTemplates");
    const templates = catalog.templates || catalog;
    assert.ok(templates.length >= 4);
    const custom = { id: "attestation_e2e", title: "Attestation E2E", body: "Nous certifions que **{{salarie.nom}} {{salarie.prenom}}** (CIN {{salarie.cin}}) travaille chez {{societe.nom}}.", needsExitDate: false };
    await ui.call("SaveDocumentTemplate", custom);
    const doc = await ui.call("GenerateHRDocument", { kind: custom.id, employeeId: "E2E-001", issueDate: "2026-10-31", exitDate: "", signatoryName: "Admin", signatoryTitle: "Gérant" });
    assert.match(doc.html, /<strong>TAZI Yasmine<\/strong>/i);
    assert.match(doc.html, /Atlas Conseil E2E SARL/);
    assert.match(await ui.callError("SaveDocumentTemplate", { ...custom, body: "Bonjour {{champ.inconnu}} — texte assez long" }), /champ inconnu/);
    await ui.call("DeleteDocumentTemplate", custom.id);

    const stc = await ui.call("ComputeSTC", { hireDate: "2020-01-01", exitDate: "2026-10-31", reason: "licenciement", monthlyGrossCentimes: 900000, daysWorkedLastMonth: 26, remainingLeaveDays: 10, noticeDaysPaid: 0, otherCentimes: 0, advancesCentimes: 100000 });
    assert.equal(stc.seniorityYears, 6);
    assert.ok(stc.leaveIndemnity > 0 && stc.severanceIndemnity > 0);
    assert.equal(stc.total, stc.lastSalary + stc.leaveIndemnity + stc.noticeIndemnity + stc.severanceIndemnity + stc.other - stc.advances);
  }));

  it("6 dashboard numbers match the payroll totals", withShots("dashboard", async () => {
    const { page } = ui;
    const periods = await ui.call("ListPeriods");
    const month = periods.find((p) => p.period === MONTH);
    const employees = await allPages(ui, "ListPeriodEmployees", MONTH);
    const batch = await ui.call("CalculatePayroll", employees);
    const dashboard = await ui.call("GetDashboard", 12);
    const trend = dashboard.trend.find((t) => t.period === MONTH);
    assert.equal(trend.headcount, employees.length);
    assert.equal(trend.gross, batch.grossTotalCentimes);
    assert.equal(trend.net, batch.netTotalCentimes);
    assert.equal(trend.incomeTax, batch.incomeTaxTotal);
    assert.equal(trend.employerCost, batch.employerCostCentimes);

    await ui.reload(); // bindings above changed data behind the UI's back
    await page.waitForSelector(".sidebar nav button");
    await ui.nav("Préparer la paie");
    // 2026-11 exists now: the UI opens the latest month, pick 2026-10 again.
    await pickOption(page, "Période active", MONTH);
    await page.waitForTimeout(800);
    const kpis = normalizeSpaces(await page.locator(".app-main").innerText());
    assert.match(kpis, madPattern(batch.grossTotalCentimes), "masse salariale affichée");
    assert.match(kpis, madPattern(batch.netTotalCentimes), "net à payer affiché");
    await ui.nav("Vue d");
    await page.getByRole("heading", { name: "Évolution du coût employeur" }).waitFor();
  }));

  it("6b month list total (Mois & clôtures) equals the calculated gross", async () => {
    const month = (await ui.call("ListPeriods")).find((p) => p.period === MONTH);
    const batch = await ui.call("CalculatePayroll", await allPages(ui, "ListPeriodEmployees", MONTH));
    assert.equal(month.grossCentimes, batch.grossTotalCentimes);
  });

  it("11 settings pages and permissions panel render without console errors", withShots("settings-pages", async () => {
    const { page } = ui;
    ui.errors();
    await ui.nav("Paramètres société");
    for (const tab of ["Modèles de documents", "Autorisations système", "Sauvegarde & données", "Synchronisation", "Société & comptabilité"]) {
      await page.getByRole("tab", { name: tab }).click();
      await page.waitForTimeout(500);
      const text = await page.locator(".app-main").innerText();
      assert.ok(text.length > 100, `${tab} vide`);
    }
    await page.getByRole("tab", { name: "Autorisations système" }).click();
    const checks = await ui.call("GetSystemPermissions");
    assert.ok(Array.isArray(checks));
    for (const label of ["Collaborateurs", "Mois & clôtures", "Déclaration CNSS", "Exports bancaires", "Journal de pointage", "Pointeuses ZKTeco", "Multi-Sites", "Accès & utilisateurs", "Documents RH", "Signer un document", "Vue d"]) {
      await ui.nav(label);
      await page.waitForTimeout(300);
      // First visit of "Signer un document" asks for a printer.
      const later = page.getByRole("button", { name: "Plus tard" });
      if (await later.isVisible()) await later.click();
    }
    assert.deepEqual(ui.errors(), []);
  }));
});
