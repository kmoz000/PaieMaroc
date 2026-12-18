// Recent features without other e2e coverage, on one instance seeded like
// spec 55 (seeder `year`: 3 sites, 12 closed months of 2026, plus an open
// 2027-01 copied from December):
// Talents & stagiaires (create, edit, onboarding, report cards, documents,
// « Passer collaborateur », delete), Paramètres › Modifications, part-month
// bank transfer, top bar / row actions stability, sidebar sign-out button and
// busy buttons keeping their width.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, renameSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots, pickOption, pickSite } from "../lib/harness.mjs";
import { allPages } from "../lib/data.mjs";
import { seeder } from "../lib/perf.mjs";
import { inspect, issueId } from "../../frontend/scripts/layout-inspect.mjs";

const MONTH = "2027-01"; // open month (copied from 2026-12)
const CLOSED = "2026-12"; // last closed month of the seeded year
const TALENT = { first: "Salma", last: "Bennani", cin: "AB123456", job: "Assistante RH" };
const STAGIAIRE = { first: "Yassine", last: "Alaoui", school: "ENCG Agadir" };
const MATRICULE = "E2E-TAL-01";

let app;
let ui;

/** Local date `days` from today as AAAA-MM-JJ (the UI compares with today()). */
function isoDay(days) {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function status() {
  return ui.page.locator(".statusbar strong").innerText();
}

/** « net à payer 1 234,56 MAD » in an export status line → centimes. */
function totalOf(message) {
  const match = /net à payer\D*?(\d[\d\s  .,]*\d)\s*MAD/.exec(message);
  assert.ok(match, `total introuvable : ${message}`);
  return Number(match[1].replace(/\D/g, ""));
}

/** Files of the dialog dir that are new exports (not hook files, not archived ones). */
function exportsSince(before, pattern) {
  return readdirSync(app.dialogs).filter((f) => !before.has(f) && pattern.test(f) && !f.startsWith("next-") && !f.startsWith("done-"));
}

/** Value of one report card of the talents page. */
async function card(label) {
  return (await ui.page.locator(".talents-report article").filter({ hasText: label }).locator("strong").innerText()).trim();
}

function talentRow(name) {
  return ui.page.locator(".talents-table tbody tr").filter({ hasText: name });
}

/** Fills a DateField (frontend/src/date-picker.tsx) of `scope` by its label; ISO is accepted. */
async function fillDate(scope, label, iso) {
  const input = scope.locator(".date-field").filter({ hasText: label }).locator("input").first();
  await input.fill(iso);
  await input.press("Tab");
}

describe("new features: talents, modifications, part-month transfer, layout, sign-out, busy buttons", () => {
  before(async () => {
    app = await startInstance("new-features");
    ui = await app.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    const seeded = seeder(app.dataDir, "year", "-year", "2026");
    assert.equal(seeded.months.length, 12);
    await ui.call("CreatePeriod", { period: MONTH, copyFrom: CLOSED });
    await ui.reload();
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    ui.errors(); // setup noise is not under test
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("Talents & stagiaires: create, edit, onboarding, report, documents, conversion, delete", withShots("talents", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1366, height: 768 });
    await ui.nav("Talents & stagiaires");
    await page.getByRole("heading", { name: "Talents & stagiaires" }).waitFor();
    // Baseline: the seeded data may already hold talents.
    const base = await ui.call("TalentReport", 30);
    const n = (v) => String(v);
    await waitFor("synthèse chargée", async () => (await card("Fiches")) === n(base.total));

    // A talent.
    await page.getByRole("button", { name: "Nouveau talent" }).click();
    let form = page.getByRole("form", { name: "Nouvelle fiche" });
    await form.waitFor();
    await form.getByLabel("Nom", { exact: true }).fill(TALENT.last);
    await form.getByLabel("Prénom", { exact: true }).fill(TALENT.first);
    await form.getByLabel("CIN", { exact: true }).fill(TALENT.cin);
    // An explicit seeded site (the seeder's sites are SIEGE/AGADIR/TANGER).
    const sites = await ui.call("ListSites");
    const site = sites.find((x) => x.id === "SIEGE") ?? sites[0];
    await pickOption(page, "Site", site.id);
    await form.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await form.waitFor({ state: "detached" });
    await talentRow(`${TALENT.last} ${TALENT.first}`).waitFor();

    // A stagiaire with its convention dates (ends within the 30-day report window).
    const start = isoDay(-20);
    const end = isoDay(10);
    await page.getByRole("tablist", { name: "Talents ou stagiaires" }).getByRole("tab", { name: /^Stagiaires/ }).click();
    await page.getByRole("button", { name: "Nouveau stagiaire" }).click();
    form = page.getByRole("form", { name: "Nouvelle fiche" });
    await form.waitFor();
    await form.getByLabel("Nom", { exact: true }).fill(STAGIAIRE.last);
    await form.getByLabel("Prénom", { exact: true }).fill(STAGIAIRE.first);
    await form.getByLabel("Établissement", { exact: true }).fill(STAGIAIRE.school);
    await fillDate(form, "Début du stage", start);
    await fillDate(form, "Fin du stage", end);
    await form.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await form.waitFor({ state: "detached" });
    const stagiaireRow = talentRow(`${STAGIAIRE.last} ${STAGIAIRE.first}`);
    await stagiaireRow.waitFor();
    assert.match(await stagiaireRow.innerText(), new RegExp(STAGIAIRE.school));
    const all = (await ui.call("ListTalents", "", "", "", "", 200)).items;
    const stagiaire = all.find((x) => x.kind === "stagiaire" && x.lastName === STAGIAIRE.last);
    assert.ok(stagiaire, "stagiaire enregistré");
    assert.equal(stagiaire.stage?.startDate, start);
    assert.equal(stagiaire.stage?.endDate, end);
    assert.equal(stagiaire.stage?.etablissement, STAGIAIRE.school);

    // Report cards follow the two records.
    await waitFor("synthèse à jour", async () => (await card("Fiches")) === n(base.total + 2));
    assert.equal(await card("Stagiaires actifs"), n(base.activeStagiaires + 1));
    assert.equal(await card("Devenus collaborateurs"), n(base.converted));
    const soon = page.locator(".talents-report article.talents-soon");
    assert.equal((await soon.locator("strong").innerText()).trim(), n((base.stagesEndingSoon?.length ?? 0) + 1));
    assert.match(await soon.innerText(), new RegExp(`${STAGIAIRE.last} ${STAGIAIRE.first}`));

    // Edit: the job title is saved and shown in the row.
    await stagiaireRow.getByRole("button", { name: "Modifier", exact: true }).click();
    form = page.getByRole("form", { name: "Modifier la fiche" });
    await form.waitFor();
    await form.getByLabel("Fonction", { exact: true }).fill("Stagiaire paie");
    await form.getByRole("button", { name: "Enregistrer", exact: true }).click();
    await form.waitFor({ state: "detached" });
    await waitFor("fonction modifiée", async () => /Stagiaire paie/.test(await stagiaireRow.innerText()));

    // Onboarding: tick the first step; progress and stored checklist follow.
    await stagiaireRow.getByRole("button", { name: `${STAGIAIRE.last} ${STAGIAIRE.first}` }).click();
    const side = page.getByRole("complementary", { name: "Intégration" });
    await side.waitFor();
    const progress = side.getByRole("progressbar");
    await waitFor("liste d’intégration", async () => (await side.getByRole("checkbox").count()) > 0);
    assert.equal(await progress.getAttribute("aria-valuenow"), "0");
    const step = side.getByRole("checkbox").first();
    await step.check();
    await waitFor("étape cochée", async () => (await progress.getAttribute("aria-valuenow")) === "1");
    await waitFor("étape enregistrée", async () =>
      (await ui.call("GetTalentOnboarding", stagiaire.id)).steps.filter((s) => s.done).length === 1);
    assert.match(await side.innerText(), /1 étape\(s\) sur \d+/);
    await side.getByRole("button", { name: "Fermer", exact: true }).click();

    // Documents: attestation de fin de stage and lettre de recommandation, saved as PDF.
    await stagiaireRow.getByRole("button", { name: "Documents", exact: true }).click();
    const docs = page.getByRole("dialog", { name: "Documents" });
    await docs.waitFor();
    await docs.getByLabel("Signataire").fill("Karim Benali");
    for (const [kind, file] of [["Attestation de fin de stage", "attestation-fin-stage.pdf"], ["Lettre de recommandation", "lettre-recommandation.pdf"]]) {
      await docs.getByRole("radiogroup", { name: "Type de document" }).getByRole("radio", { name: kind }).click();
      if (kind === "Lettre de recommandation") {
        await docs.getByLabel("Appréciation").fill("Stagiaire rigoureux et autonome, à recommander.");
      }
      await docs.getByRole("button", { name: "Générer", exact: true }).click();
      const save = docs.getByRole("button", { name: "Enregistrer en PDF" });
      await save.waitFor({ timeout: 30000 });
      const target = join(app.root, file);
      app.answerSave(target);
      await save.click();
      await waitFor(`${file} enregistré`, async () => existsSync(target) && readFileSync(target).length > 1000, { timeout: 30000 });
      const pdf = readFileSync(target);
      assert.equal(pdf.subarray(0, 5).toString(), "%PDF-", file);
      assert.match(pdf.subarray(-1024).toString("latin1"), /%%EOF/, file);
    }
    await docs.getByRole("button", { name: "Fermer la fenêtre" }).click();
    await docs.waitFor({ state: "detached" });

    // « Passer collaborateur »: the talent becomes employee MATRICULE.
    await page.getByRole("tablist", { name: "Talents ou stagiaires" }).getByRole("tab", { name: /^Talents/ }).click();
    const talentLine = talentRow(`${TALENT.last} ${TALENT.first}`);
    await talentLine.getByRole("button", { name: "Passer collaborateur" }).click();
    const upgrade = page.getByRole("form", { name: "Créer le collaborateur" });
    await upgrade.waitFor();
    await upgrade.getByLabel("Matricule", { exact: true }).fill(MATRICULE);
    await upgrade.getByLabel("Salaire brut mensuel (MAD)").fill("6000");
    await upgrade.getByRole("button", { name: "Créer le collaborateur" }).click();
    const done = page.getByRole("dialog", { name: "Collaborateur créé" });
    await done.waitFor({ timeout: 30000 });
    assert.equal((await done.getByTestId("created-matricule").innerText()).trim(), MATRICULE);
    await done.getByRole("button", { name: "Fermer", exact: true }).click();
    const employee = (await allPages(ui, "ListEmployees")).find((e) => e.id === MATRICULE);
    assert.ok(employee, `collaborateur ${MATRICULE} créé`);
    assert.equal(employee.lastName, TALENT.last);
    assert.equal(employee.siteId || "SITE-01", site.id);
    await waitFor("talent converti", async () => /Devenu collaborateur/.test(await talentLine.innerText()));
    assert.match(await talentLine.innerText(), new RegExp(`Matricule ${MATRICULE}`));
    assert.equal(await talentLine.getByRole("button", { name: "Passer collaborateur" }).count(), 0, "plus de conversion proposée");
    await waitFor("carte « Devenus collaborateurs »", async () => (await card("Devenus collaborateurs")) === n(base.converted + 1));
    assert.deepEqual(ui.errors(), []);

    // A second conversion is refused before anything is written.
    const talent = (await ui.call("ListTalents", "", "", "", "", 200)).items.find((x) => x.lastName === TALENT.last);
    assert.equal(talent.status, "converted");
    assert.equal(talent.convertedEmployeeId, MATRICULE);
    const refused = await ui.callError("UpgradeTalentToEmployee", talent.id,
      { Matricule: "E2E-TAL-02", HireDate: isoDay(0), ContractType: "CDI", GrossCentimes: 600000, BaseSalaryCentimes: 0, Period: isoDay(0).slice(0, 7) });
    assert.match(refused, /déjà été converti/);
    assert.equal((await allPages(ui, "ListEmployees")).some((e) => e.id === "E2E-TAL-02"), false, "aucun second collaborateur");
    ui.errors(); // a refused binding may log; not a UI error

    // Delete asks for confirmation: cancel keeps the record, confirm removes it.
    await page.getByRole("tablist", { name: "Talents ou stagiaires" }).getByRole("tab", { name: /^Stagiaires/ }).click();
    await stagiaireRow.getByRole("button", { name: "Supprimer", exact: true }).click();
    let confirm = page.getByRole("alertdialog", { name: "Supprimer la fiche" });
    await confirm.waitFor();
    assert.match(await confirm.innerText(), new RegExp(`${STAGIAIRE.last} ${STAGIAIRE.first}`));
    await confirm.getByRole("button", { name: "Annuler" }).click();
    await confirm.waitFor({ state: "detached" });
    assert.equal(await stagiaireRow.count(), 1, "annulation : fiche conservée");
    await stagiaireRow.getByRole("button", { name: "Supprimer", exact: true }).click();
    confirm = page.getByRole("alertdialog", { name: "Supprimer la fiche" });
    await confirm.getByRole("button", { name: "Supprimer", exact: true }).click();
    await stagiaireRow.waitFor({ state: "detached" });
    await waitFor("synthèse après suppression", async () => (await card("Fiches")) === n(base.total + 1));
    assert.equal((await ui.call("ListTalents", "", "", "", "", 200)).items.some((x) => x.id === stagiaire.id), false);
    assert.deepEqual(ui.errors(), []);
  }));

  it("Paramètres › Modifications: rows or empty note, filter and « Actualiser » without layout errors", withShots("modifications", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1366, height: 768 });
    await ui.nav("Paramètres société");
    await page.getByRole("tab", { name: "Modifications" }).click();
    const tab = page.getByRole("region", { name: "Modifications" });
    await tab.waitFor();
    const refresh = tab.getByRole("button", { name: "Actualiser" });
    await waitFor("journal chargé", async () => (await refresh.getAttribute("aria-busy")) === null);

    const expected = await ui.call("ListChangeLog", { kind: "", site: "", author: "", limit: 200, cursor: "" });
    const rows = tab.locator(".modifications-table").first().locator("tbody tr");
    const empty = tab.getByRole("note").filter({ hasText: "Aucune modification à afficher" });
    if (expected.length > 0) {
      await waitFor("lignes du journal", async () => (await rows.count()) === Math.min(expected.length, 200));
    } else {
      await empty.waitFor();
    }
    await tab.getByRole("heading", { name: "Mes modifications (cette session)" }).waitFor();

    // A filter nothing matches → the empty-state note after « Actualiser ».
    await tab.getByRole("form", { name: "Filtres" }).getByLabel("Type").fill("e2e.aucun-type");
    await refresh.click();
    await empty.waitFor();
    assert.equal(await tab.locator(".modifications-table").filter({ has: page.locator("th", { hasText: "Origine" }) }).count(), 0);
    // Cleared again → back to the first result.
    await tab.getByRole("form", { name: "Filtres" }).getByLabel("Type").fill("");
    await refresh.click();
    await waitFor("filtre retiré", async () => (await refresh.getAttribute("aria-busy")) === null);
    if (expected.length > 0) await waitFor("lignes rétablies", async () => (await rows.count()) > 0);

    for (const size of [{ width: 1366, height: 768 }, { width: 1280, height: 720 }]) {
      await page.setViewportSize(size);
      await page.waitForTimeout(300);
      const issues = (await page.evaluate(inspect)).map(issueId);
      assert.deepEqual(issues, [], `${size.width}x${size.height} : ${issues.join("; ")}`);
    }
    await page.setViewportSize({ width: 1366, height: 768 });
    assert.deepEqual(ui.errors(), []);
  }));

  it("Exports bancaires: part-month SIMT 500, non-bank format ignores the slice, invalid range refused", withShots("part-month", async () => {
    const { page } = ui;
    await ui.nav("Exports bancaires");
    await pickOption(page, "Période active", MONTH);
    await pickSite(page, "ALL");
    await page.waitForTimeout(600);
    const formats = page.getByRole("group", { name: "Format d’export" });
    const slice = page.getByTestId("transfer-slice");
    const run = page.getByRole("button", { name: "Contrôler et exporter" });

    async function exportOnce(label, pattern) {
      const before = new Set(readdirSync(app.dialogs));
      const previous = await status().catch(() => "");
      await run.click();
      const file = await waitFor(`${label} enregistré`, async () => exportsSince(before, pattern)[0]);
      const message = await waitFor(`${label} message`, async () => {
        const text = await status();
        return text !== previous && /contrôlé et enregistré/.test(text) ? text : null;
      });
      const content = readFileSync(join(app.dialogs, file));
      renameSync(join(app.dialogs, file), join(app.dialogs, `done-${file}`));
      return { file, message, content };
    }

    // Whole month first.
    await formats.getByRole("button", { name: /SIMT 500/ }).click();
    await slice.getByRole("radio", { name: "Mois entier" }).check();
    const whole = await exportOnce("SIMT 500 mois entier", /SIMT500.*\.txt$/i);
    assert.doesNotMatch(whole.file, /J\d\dA\d\d/);
    const wholeTotal = totalOf(whole.message);
    assert.ok(wholeTotal > 0, whole.message);

    // « Partie du mois » 1–15.
    await slice.getByRole("radio", { name: "Partie du mois" }).check();
    await slice.getByRole("spinbutton", { name: "Jour de début" }).fill("1");
    await slice.getByRole("spinbutton", { name: "Jour de fin" }).fill("15");
    await slice.getByRole("alert").waitFor(); // « Virement partiel = acompte … »
    const part = await exportOnce("SIMT 500 1–15", /SIMT500.*\.txt$/i);
    assert.match(part.file, /J01A15/);
    const lines = part.content.toString("latin1").replace(/\r\n$/, "").split("\r\n");
    assert.ok(lines.every((l) => l.length === 500), `${part.file}: lignes de 500 caractères`);
    const partTotal = totalOf(part.message);
    assert.ok(partTotal > 0 && partTotal < wholeTotal, `partie ${partTotal} < mois ${wholeTotal}`);

    // A non-bank format: the slice is unavailable and ignored.
    await formats.getByRole("button", { name: /Bordereau CNSS/ }).click();
    await waitFor("tranche indisponible", async () => /is-unavailable/.test((await slice.getAttribute("class")) ?? ""));
    assert.notEqual(await slice.getAttribute("disabled"), null, "tranche désactivée");
    const cnss = await exportOnce("Bordereau CNSS", /CNSS.*\.txt$/i);
    assert.doesNotMatch(cnss.file, /J\d\dA\d\d/);
    assert.ok(cnss.content.length > 50, `${cnss.file} vide`);

    // Invalid range 16 → 15: an error, no file.
    await formats.getByRole("button", { name: /SIMT 500/ }).click();
    await slice.getByRole("radio", { name: "Partie du mois" }).check();
    // « Jours libres »: with 15 or 7 days the other day follows, so no inverted range.
    await slice.getByLabel("Durée").selectOption({ label: "Jours libres" });
    await slice.getByRole("spinbutton", { name: "Jour de début" }).fill("16");
    await slice.getByRole("spinbutton", { name: "Jour de fin" }).fill("15");
    const before = new Set(readdirSync(app.dialogs));
    const previous = await status().catch(() => "");
    await run.click();
    const error = await waitFor("erreur de tranche", async () => {
      const text = await status();
      return text !== previous && /après le jour de fin/i.test(text) ? text : null;
    });
    assert.doesNotMatch(error, /contrôlé et enregistré/);
    await page.waitForTimeout(1500);
    assert.deepEqual(exportsSince(before, /./), [], "aucun fichier enregistré");
    await slice.getByRole("radio", { name: "Mois entier" }).check();
    ui.errors(); // the refused export may log through the binding
  }));

  it("layout: the top bar does not move on site/period switch; row actions stay visible", withShots("layout-stability", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1366, height: 768 });
    await ui.nav("Préparer la paie");
    await pickOption(page, "Période active", MONTH);
    await pickSite(page, "ALL");
    await page.locator(".payroll-table tbody tr td.col-actions").first().waitFor({ timeout: 30000 });
    await page.waitForTimeout(600);

    const boxes = () => page.evaluate(() => {
      const r = (el) => {
        const b = el.getBoundingClientRect();
        return [b.left, b.top, b.width, b.height].map((v) => Math.round(v * 2) / 2);
      };
      const out = {};
      // Keyed by position + first class (state classes such as « open » must not count).
      const key = (el, i) => `${i}:${el.tagName.toLowerCase()}.${el.classList[0] ?? ""}`;
      document.querySelectorAll(".topbar > *").forEach((el, i) => { out[`topbar>${key(el, i)}`] = r(el); });
      document.querySelectorAll(".top-actions > *").forEach((el, i) => { out[`top-actions>${key(el, i)}`] = r(el); });
      return out;
    });
    const reference = await boxes();
    assert.ok(Object.keys(reference).length >= 5, JSON.stringify(reference));

    const sites = await ui.call("ListSites");
    const other = sites.find((s) => s.id !== "SITE-01") ?? sites[0];
    await pickSite(page, other.id);
    await page.waitForTimeout(800);
    assert.deepEqual(await boxes(), reference, `changement de site (${other.id})`);
    await pickOption(page, "Période active", CLOSED);
    await page.waitForTimeout(800);
    assert.deepEqual(await boxes(), reference, "changement de période");
    await pickSite(page, "ALL");
    await pickOption(page, "Période active", MONTH);
    await page.waitForTimeout(800);
    assert.deepEqual(await boxes(), reference, "retour Tous les sites / période ouverte");

    // Row actions fully inside the visible table area.
    for (const size of [{ width: 1280, height: 720 }, { width: 1366, height: 768 }]) {
      await page.setViewportSize(size);
      await page.waitForTimeout(400);
      const problems = await page.evaluate(() => {
        const table = document.querySelector(".payroll-table");
        const scroll = table?.closest(".table-scroll") ?? table?.parentElement;
        if (!table || !scroll) return ["tableau introuvable"];
        const box = scroll.getBoundingClientRect();
        // Playwright's --hide-scrollbars in full Chromium: a `scrollbar-gutter: stable`
        // box keeps the gutter out of clientWidth, yet sticky cells use it and nothing
        // is painted there, so the visible area is the whole box. A painted scrollbar
        // bounds sticky cells, and then clientWidth is the limit (the probe tells which).
        const probe = document.createElement("div");
        probe.style.cssText = "position:fixed;top:0;left:0;width:100px;height:40px;overflow:auto;scrollbar-gutter:stable;visibility:hidden";
        probe.innerHTML = '<table style="width:300px;height:80px;border-collapse:collapse"><tr><td></td><td style="position:sticky;right:0;width:10px;padding:0"></td></tr></table>';
        document.body.append(probe);
        const hiddenBars = probe.querySelector("td:last-child").getBoundingClientRect().right > probe.clientWidth + 1;
        probe.remove();
        const right = Math.min(hiddenBars ? box.right : box.left + scroll.clientWidth, window.innerWidth);
        const out = [];
        if (scroll.scrollLeft !== 0) out.push(`scrollLeft ${scroll.scrollLeft}`);
        const rows = [...table.querySelectorAll("tbody tr")].filter((tr) => tr.cells.length > 1).slice(0, 8);
        if (!rows.length) out.push("aucune ligne");
        for (const tr of rows) {
          const cell = tr.querySelector("td.col-actions") ?? tr.lastElementChild;
          for (const el of [cell, ...cell.querySelectorAll("button")]) {
            const b = el.getBoundingClientRect();
            if (b.left < box.left - 1 || b.right > right + 1) out.push(`${el.tagName}.${el.className} ${Math.round(b.left)}→${Math.round(b.right)} hors ${Math.round(box.left)}→${Math.round(right)}`);
          }
        }
        return out;
      });
      assert.deepEqual(problems, [], `${size.width}x${size.height}`);
    }
    await page.setViewportSize({ width: 1366, height: 768 });
    assert.deepEqual(ui.errors(), []);
  }));

  it("busy buttons keep their width while busy", withShots("busy-button", async () => {
    const { page } = ui;
    await ui.call("SaveTalent", { kind: "talent", status: "active", firstName: "Nadia", lastName: "Occupée" });
    await ui.nav("Préparer la paie");
    await ui.nav("Talents & stagiaires");
    await page.getByRole("tablist", { name: "Talents ou stagiaires" }).getByRole("tab", { name: /^Talents/ }).click();
    await page.getByRole("button", { name: "Actualiser", exact: true }).click();
    const row = talentRow("Occupée Nadia");
    await row.waitFor();
    await row.getByRole("button", { name: "Documents", exact: true }).click();
    const docs = page.getByRole("dialog", { name: "Documents" });
    await docs.waitFor();
    await docs.getByLabel("Signataire").fill("Karim Benali");
    const button = docs.getByRole("button", { name: "Générer", exact: true });
    const handle = await button.elementHandle();
    const width = () => handle.evaluate((el) => el.getBoundingClientRect().width);
    // The dialog opens with a scale(0.985) animation (motion.css rx-dialog-in): measure once it ended.
    await handle.evaluate((el) => Promise.all(el.closest(".dialog").getAnimations().map((a) => a.finished)));
    const idle = await width();

    // Slow the binding down (page side only) so the busy state can be measured.
    const slowed = await page.evaluate(() => {
      const bound = window.go.main.App;
      const real = bound.RenderTalentDocumentPDF;
      window.__e2eRender = real;
      bound.RenderTalentDocumentPDF = (...args) => new Promise((r) => setTimeout(r, 1500)).then(() => real(...args));
      return bound.RenderTalentDocumentPDF !== real;
    });
    try {
      await button.click();
      if (slowed) {
        await page.waitForFunction((el) => el.getAttribute("aria-busy") === "true", handle, { timeout: 5000, polling: "raf" });
        const busy = await width();
        assert.ok(Math.abs(busy - idle) < 0.5, `largeur ${idle} → ${busy} pendant aria-busy`);
      }
      // Structure of a busy button (form-controls.tsx BusyButton), caught or not.
      const shape = await page.waitForFunction((el) => el.getAttribute("aria-busy") === "true" ? {
        cls: el.className,
        hidden: el.querySelector(".busy-content")?.getAttribute("aria-hidden"),
        statusText: el.querySelector("[role=status]")?.textContent,
        disabled: el.disabled,
      } : null, handle, { timeout: 5000, polling: "raf" }).then((h) => h.jsonValue()).catch(() => null);
      if (shape) {
        assert.match(shape.cls, /\bis-busy\b/);
        assert.equal(shape.hidden, "true");
        assert.equal(shape.statusText, "Génération…");
        assert.equal(shape.disabled, true);
      } else {
        assert.ok(!slowed, "aria-busy jamais observé malgré la liaison ralentie");
      }
      await docs.getByRole("button", { name: "Enregistrer en PDF" }).waitFor({ timeout: 30000 });
      assert.equal(await handle.getAttribute("aria-busy"), null);
      assert.ok(Math.abs((await width()) - idle) < 0.5, "largeur après génération");
      assert.equal(await docs.locator(".busy-content").count(), 1);
    } finally {
      await page.evaluate(() => {
        if (window.__e2eRender) window.go.main.App.RenderTalentDocumentPDF = window.__e2eRender;
      });
    }
    await docs.getByRole("button", { name: "Fermer la fenêtre" }).click();
    assert.deepEqual(ui.errors(), []);
  }));

  it("sidebar sign-out: a 36 px circle next to the profile that logs out", withShots("sign-out", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1366, height: 768 });
    const logout = page.locator(".sidebar-bottom .account-logout");
    const account = page.locator(".sidebar-bottom .account");
    await logout.waitFor();
    assert.equal(await logout.getAttribute("aria-label"), "Se déconnecter");
    const [l, a] = [await logout.boundingBox(), await account.boundingBox()];
    assert.ok(Math.abs(l.width - 36) < 0.5 && Math.abs(l.height - 36) < 0.5, `taille ${l.width}x${l.height}`);
    const radius = await logout.evaluate((el) => getComputedStyle(el).borderTopLeftRadius);
    assert.ok(radius === "50%" || parseFloat(radius) >= 18, `rayon ${radius}`);
    // Same row as the profile, right after it.
    assert.ok(Math.abs((l.y + l.height / 2) - (a.y + a.height / 2)) <= 2, `centres ${l.y}/${a.y}`);
    assert.ok(l.x >= a.x + a.width - 1 && l.x - (a.x + a.width) <= 24, `écart ${l.x - (a.x + a.width)}`);

    await logout.click();
    await page.locator("form input[type=password]").first().waitFor({ timeout: 20000 });
    await page.getByRole("heading", { name: "Se connecter" }).waitFor();
    assert.equal(await page.locator(".sidebar nav button").count(), 0);
    assert.equal((await ui.call("GetAuthState")).authenticated, false);
    assert.deepEqual(ui.errors(), []);
  }));
});
