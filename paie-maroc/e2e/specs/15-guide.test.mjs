// In-app guide on a fresh instance: first-run wizard → « Configuration de
// l'entreprise » checklist with its progress → one site's sub-checklist
// completed from the UI (CNSS affiliate + RIB ticked) → a manual step →
// the first-visit overview tour (opted in for this spec only) run to the end.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { ADMIN, closeBrowser, firstRunWizard, startInstance, waitFor, withShots } from "../lib/harness.mjs";
import { ribWithKey } from "../lib/data.mjs";

const AFFILIATE = "1773341";
const RIB = ribWithKey("0117800000123456789012");

let app;
let ui;

describe("guide: setup checklist and tours", () => {
  before(async () => {
    app = await startInstance("guide");
    ui = await app.open({ guideTours: true });
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("runs the first-visit overview tour once, from Suivant to Terminer", withShots("guide-tour", async () => {
    const { page } = ui;
    await firstRunWizard(page, ADMIN);
    await page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    const tour = page.locator(".tour-popover");
    await tour.waitFor({ timeout: 15000 });
    assert.match(await tour.innerText(), /Étape 1 sur \d+/);
    let steps = 1;
    for (; steps < 20; steps++) {
      const finish = tour.getByRole("button", { name: "Terminer" });
      if (await finish.isVisible()) break;
      await tour.getByRole("button", { name: "Suivant" }).click();
    }
    assert.ok(steps >= 3, `visite trop courte (${steps} étapes)`);
    await tour.getByRole("button", { name: "Terminer" }).click();
    await tour.waitFor({ state: "detached" });
    const seen = await page.evaluate((user) => localStorage.getItem(`radex.guide.seen.${user}.overview`), ADMIN.username);
    assert.equal(seen, "1");
    // Not again on the next visit.
    await ui.reload();
    await page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    await page.waitForTimeout(1500);
    assert.equal(await tour.count(), 0);
  }));

  it("shows the checklist progress and ticks a site from its sub-checklist", withShots("guide-checklist", async () => {
    const { page } = ui;
    const panel = page.getByRole("region", { name: "Configuration de l’entreprise" });
    await panel.waitFor();
    const progress = async () => Number((await panel.locator(".setup-progress-label").innerText()).match(/^(\d+)\/12 étapes$/)?.[1] ?? NaN);
    assert.match(await panel.locator(".setup-progress-label").innerText(), /^\d+\/12 étapes$/);
    const before = await progress();
    assert.ok(Number.isInteger(before), "progression lisible");
    // A dropdown since v0.5.23: closed by default, the header keeps the progress.
    const steps = panel.locator(".setup-steps");
    assert.equal(await steps.isVisible(), false, "étapes repliées par défaut");
    await panel.getByRole("button", { name: "Afficher les étapes" }).click();
    await steps.waitFor();
    assert.equal(await panel.getByRole("button", { name: "Replier les étapes" }).getAttribute("aria-expanded"), "true");
    assert.ok((await panel.locator('li[data-step="sites"]').getAttribute("class")) !== "done");

    await panel.getByRole("button", { name: "Terminer la configuration du site Siège principal" }).click();
    const dialog = page.locator(".site-setup-dialog");
    await dialog.waitFor();
    assert.equal(await dialog.locator('li[data-item="cnss"].done').count(), 0);
    await dialog.getByLabel("N° d’affiliation CNSS du site").fill(AFFILIATE);
    await dialog.getByLabel("RIB du site (24 chiffres)").fill(RIB);
    await dialog.getByRole("button", { name: "Enregistrer CNSS et RIB" }).click();
    await dialog.getByText("Site enregistré.").waitFor();
    await dialog.locator('li[data-item="cnss"].done').waitFor();
    await dialog.locator('li[data-item="rib"].done').waitFor();
    assert.equal(await dialog.locator('li[data-item="employees"].done').count(), 0, "aucun salarié rattaché");
    const site = (await ui.call("ListSites")).find((s) => s.id === "SITE-01");
    assert.equal(site.cnssAffiliate, AFFILIATE);
    assert.equal(site.rib, RIB);
    await dialog.getByRole("button", { name: "Fermer la fenêtre" }).click();

    await panel.getByRole("button", { name: "Marquer comme fait : Paramètres de paie vérifiés" }).click();
    await waitFor("étape manuelle enregistrée", async () => (await ui.call("GetSetupChecklist")).confirmed.includes("payroll"));
    await panel.locator('li[data-step="payroll"].done').waitFor();
    assert.ok((await progress()) > before, "progression");
    // The wizard's default CGNC accounts do not tick « Comptabilité Sage » by themselves.
    assert.equal((await ui.call("GetSetupChecklist")).facts.sageMapped, false);
  }));

  it("offers the site sub-checklist on the Sites page", withShots("guide-sites", async () => {
    const { page } = ui;
    await ui.nav("Multi-Sites");
    // First visit of the page: its tour starts; Escape closes it.
    const tour = page.locator(".tour-popover");
    await tour.waitFor({ timeout: 10000 });
    await page.keyboard.press("Escape");
    await tour.waitFor({ state: "detached" });
    await page.getByRole("button", { name: "Terminer la configuration du site Siège principal" }).click();
    await page.locator('.site-setup-dialog li[data-item="rib"].done').waitFor();
    await page.locator(".site-setup-dialog").getByRole("button", { name: "Fermer la fenêtre" }).click();

    // Saving the company page with the default Sage accounts keeps the Sage
    // mapping unticked. « Enregistrer » is enabled only once the form differs
    // from the saved one, so another field is changed first.
    await ui.nav("Paramètres société");
    await tour.waitFor({ timeout: 10000 });
    await page.keyboard.press("Escape");
    await tour.waitFor({ state: "detached" });
    const save = page.getByRole("button", { name: "Enregistrer", exact: true });
    assert.equal(await save.isDisabled(), true, "formulaire inchangé : Enregistrer désactivé");
    await page.getByLabel("Ville", { exact: true }).fill("Casablanca");
    await save.click();
    await page.waitForTimeout(800);
    assert.equal((await ui.call("GetSetupChecklist")).facts.sageMapped, false);
    assert.deepEqual(ui.errors(), []);
  }));
});
