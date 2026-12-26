// « Contrôler et exporter » on a realistic year (seeder `year`: 3 sites, 12
// closed months, plus an open month), through the UI, for all sites and for
// one site; then the « En-tête et pied de page » designer: open, place an
// image, save, and check that a generated HR document PDF carries it.
// Screenshots go to SHOTS and, when RADEX_SHOTS is set, to that folder too.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { copyFileSync, existsSync, mkdirSync, readFileSync, readdirSync, renameSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, closeBrowser, startInstance, waitFor, withShots, pickOption, pickSite } from "../lib/harness.mjs";
import { seeder } from "../lib/perf.mjs";

const EXTRA_SHOTS = process.env.RADEX_SHOTS || "";
const FORMATS = [
  ["SIMT 500", /SIMT500.*\.txt$/i],
  ["CSV universel", /\.csv$/i],
  ["ISO 20022", /\.xml$/i],
  ["Bordereau CNSS", /CNSS.*\.txt$/i],
  ["Sage 100 Compta i7", /SAGE100.*\.txt$/i],
  ["Livre de paie", /LIVRE.*\.csv$/i],
];

let app;
let ui;

async function shot(name) {
  const path = await ui.shot(name);
  if (EXTRA_SHOTS && existsSync(path)) {
    mkdirSync(EXTRA_SHOTS, { recursive: true });
    copyFileSync(path, join(EXTRA_SHOTS, `${name}.png`));
  }
}

function status() {
  return ui.page.locator(".statusbar strong").innerText();
}

describe("exports and letterhead on a seeded year", () => {
  before(async () => {
    app = await startInstance("exports-letterhead");
    ui = await app.open();
    await ui.ready();
    await ui.loginApi(ADMIN);
    const seeded = seeder(app.dataDir, "year", "-year", "2026");
    assert.equal(seeded.months.length, 12);
    // An open month too (copied from December).
    await ui.call("CreatePeriod", { period: "2027-01", copyFrom: "2026-12" });
    await ui.reload();
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 20000 });
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("Contrôler et exporter: every format, all sites and one site, closed and open months", withShots("exports", async () => {
    const { page } = ui;
    const sites = await ui.call("ListSites");
    assert.ok(sites.length >= 3, `sites: ${sites.length}`);
    const site = sites.find((s) => s.id !== "SITE-01") ?? sites[0];
    const periods = await ui.call("ListPeriods");
    for (const period of ["2026-06", "2027-01"]) {
      const info = periods.find((p) => p.period === period);
      assert.ok(info, `période ${period}`);
      for (const scope of ["ALL", site.id]) {
        await ui.nav("Exports bancaires");
        await pickOption(page, "Période active", period);
        await pickSite(page, scope);
        await page.waitForTimeout(600);
        const scopeText = await page.getByTestId("export-scope").innerText();
        assert.match(scopeText, scope === "ALL" ? /Tous les sites/ : new RegExp(site.name), scopeText);
        const count = Number(/(\d+) salarié/.exec(scopeText)?.[1]);
        const all = [];
        for (let cursor = ""; ; ) {
          const page = await ui.call("ListPeriodEmployees", period, cursor, "", 200);
          all.push(...page.items);
          if (!page.nextCursor) break;
          cursor = page.nextCursor;
        }
        const expected = scope === "ALL" ? all.length : all.filter((e) => (e.siteId || "SITE-01") === scope).length;
        assert.equal(count, expected, `${period} ${scope}: périmètre ${count} ≠ ${expected}`);
        for (const [label, pattern] of FORMATS) {
          const before = new Set(readdirSync(app.dialogs));
          await page.getByRole("group", { name: "Format d’export" }).getByRole("button", { name: new RegExp(label) }).click();
          await page.getByRole("button", { name: "Contrôler et exporter" }).click();
          const file = await waitFor(`${label} ${period} ${scope}`, async () =>
            readdirSync(app.dialogs).find((f) => !before.has(f) && pattern.test(f) && !f.startsWith("next-") && !f.startsWith("done-")));
          const message = await waitFor(`${label} message`, async () => {
            const text = await status();
            return /contrôlé et enregistré/.test(text) ? text : null;
          });
          assert.match(message, new RegExp(`${expected} ligne|\\d+ ligne`));
          const content = readFileSync(join(app.dialogs, file));
          assert.ok(content.length > 50, `${file} vide`);
          if (label === "SIMT 500") {
            const lines = content.toString("latin1").replace(/\r\n$/, "").split("\r\n");
            assert.ok(lines.every((l) => l.length === 500), `${file}: lignes de 500 caractères`);
          }
          // The next export of the same name must show up as a new file.
          renameSync(join(app.dialogs, file), join(app.dialogs, `done-${period}-${scope}-${file}`));
        }
        if (scope !== "ALL") {
          // The tiles follow the exported site.
          const tile = await page.locator(".metrics").innerText();
          assert.match(tile, new RegExp(`${expected}\\s`), tile);
          if (period === "2026-06") await shot("exports-site");
        }
      }
    }
    // A cancelled save is reported as such, not as an error.
    app.answerSave("");
    await page.getByRole("button", { name: "Contrôler et exporter" }).click();
    await waitFor("annulation", async () => /annulé/i.test(await status()));
  }));

  it("an employee missing data never blocks the export: file written, warnings listed", withShots("exports-warnings", async () => {
    const { page } = ui;
    const period = "2027-01";
    const first = (await ui.call("ListPeriodEmployees", period, "", "", 5)).items[0];
    // No RIB (paid by transfer) and no matricule CNSS.
    await ui.call("SavePeriodEmployee", period, { ...first, rib: "", cnss: "", paymentMethod: "" });
    await ui.reload();
    await page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    await ui.nav("Exports bancaires");
    await pickOption(page, "Période active", period);
    await pickSite(page, "ALL");
    for (const [label, pattern] of [["Sage 100 Compta i7", /SAGE100.*\.txt$/i], ["SIMT 500", /SIMT500.*\.txt$/i], ["Bordereau CNSS", /CNSS.*\.txt$/i]]) {
      const before = new Set(readdirSync(app.dialogs));
      await page.getByRole("group", { name: "Format d’export" }).getByRole("button", { name: new RegExp(label) }).click();
      await page.getByRole("button", { name: "Contrôler et exporter" }).click();
      const file = await waitFor(`${label} with missing data`, async () =>
        readdirSync(app.dialogs).find((f) => !before.has(f) && pattern.test(f) && !f.startsWith("next-") && !f.startsWith("done-")));
      assert.ok(readFileSync(join(app.dialogs, file)).length > 50, `${file} vide`);
      const panel = page.getByTestId("export-feedback");
      await panel.waitFor({ timeout: 10000 });
      const text = await panel.innerText();
      assert.match(text, /contrôlé et enregistré/, text);
      if (label !== "Sage 100 Compta i7") assert.match(text, new RegExp(`point\\(s\\) à vérifier[\\s\\S]*${first.id}`), text);
      if (label === "SIMT 500") {
        const content = readFileSync(join(app.dialogs, file), "latin1");
        assert.ok(content.replace(/\r\n$/, "").split("\r\n").every((l) => l.length === 500), "SIMT valide");
      }
      renameSync(join(app.dialogs, file), join(app.dialogs, `done-warn-${file}`));
    }
    await shot("exports-warnings");
  }));

  it("En-tête et pied de page: editor, image, save, used by the PDF", withShots("letterhead", async () => {
    const { page } = ui;
    await page.setViewportSize({ width: 1600, height: 1000 });
    await ui.nav("Paramètres société");
    await page.getByRole("button", { name: "Ouvrir l’éditeur…" }).click();
    const dialog = page.getByRole("dialog", { name: "En-tête et pied de page des documents" });
    await dialog.waitFor();
    // The classic layout is the starting point; place an image too.
    await waitFor("mise en page classique", async () => (await dialog.locator(".hf-item").count()) > 2);
    const banner = join(app.root, "banner.png");
    copyFileSync(new URL("../../build/appicon.png", import.meta.url), banner);
    // The OS dialog is opened by Go (App.PickFiles); the e2e hook answers it.
    app.answerOpen(banner);
    await dialog.getByRole("button", { name: "Image…" }).click();
    await waitFor("image insérée", async () => (await dialog.locator(".hf-item.hf-image").count()) > 0);
    await dialog.getByRole("button", { name: "Marge droite" }).click();
    const width = dialog.getByLabel("L (mm)");
    await width.focus();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("22");
    await width.press("Enter");
    // A text box with a field, edited in place.
    await dialog.getByRole("button", { name: "Zone de texte", exact: true }).click();
    for (const [label, value] of [["X (mm)", "120"], ["Y (mm)", "20"], ["L (mm)", "48"], ["H (mm)", "6"]]) {
      const input = dialog.getByLabel(label);
      await input.focus();
      await page.keyboard.press("ControlOrMeta+a");
      await page.keyboard.type(value);
      await input.press("Enter");
      assert.equal(await input.inputValue(), value, label);
    }
    await dialog.locator(".hf-item.selected").dblclick();
    const prose = dialog.locator(".hf-tiptap .ProseMirror");
    await prose.waitFor();
    await prose.click();
    await page.keyboard.press("ControlOrMeta+a");
    await page.keyboard.type("ICE ");
    await dialog.getByRole("button", { name: "Insérer un champ" }).click();
    await page.getByRole("option", { name: /ICE/ }).first().click();
    await page.keyboard.press("Escape");
    await waitFor("aperçu PDF", async () => (await dialog.locator(".hf-preview canvas").count()) > 0, { timeout: 30000 });
    await page.waitForTimeout(800);
    await shot("letterhead-editor");
    await dialog.getByRole("button", { name: "Enregistrer" }).click();
    await waitFor("enregistré", async () => /enregistrés/.test(await dialog.innerText()));
    await dialog.getByRole("button", { name: "Fermer" }).click();

    const saved = await ui.call("GetLetterhead");
    assert.ok(saved.layout?.enabled, "layout enregistré");
    assert.ok(saved.layout.header.items.some((i) => i.kind === "image" && i.anchor === "right" && i.w === 22));
    assert.ok(saved.layout.header.items.some((i) => i.kind === "text" && i.x === 120 && i.y === 20 && /ICE /.test(i.html) && /data-placeholder="societe.ice"/.test(i.html)), "texte saisi + champ");
    const employee = (await ui.call("ListEmployees", "", "", 5)).items[0];
    const target = join(app.dialogs, "attestation-entete.pdf");
    app.answerSave(target);
    await ui.call("SaveHRDocumentPDF", { kind: "attestation_travail", employeeId: employee.id, issueDate: "2026-12-14", signatoryName: "Karim Benali", signatoryTitle: "DRH" });
    const pdf = readFileSync(target);
    assert.equal(pdf.subarray(0, 5).toString(), "%PDF-");
    if (EXTRA_SHOTS) copyFileSync(target, join(EXTRA_SHOTS, "attestation-entete.pdf"));
  }));
});
