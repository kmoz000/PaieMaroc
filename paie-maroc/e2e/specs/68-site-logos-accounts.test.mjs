// Fixes reported on the old build (v0.5.23), on a fresh instance with two sites:
// site picker falls back to the site's letterhead logo (trigger and list),
// refreshed after saving a site identity and after SetSiteLogo; « Rétablir les
// comptes CGNC par défaut » fills the 8-digit accounts (and lifts a shorter
// « longueur des comptes »); users « Supprimer » with its guards; no « → » on
// any button of the visited pages.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { ADMIN, closeBrowser, firstRunWizard, startInstance, waitFor, withShots } from "../lib/harness.mjs";

const SECOND = "SITE-02";
const CGNC = ["61710000", "61740000", "44320000", "34310000", "44410000", "44410000", "44430000", "44480000", "44525000", "44870000"];
const MANAGER = { username: "suppr.e2e", displayName: "Compte À Supprimer", password: "Suppr-Paie-2026!", role: "manager" };

let app;
let ui;

/** A big noisy PNG drawn in the page (600 × 300, like a scanned letterhead logo) as a data URL. */
function bigPNG(color) {
  return ui.page.evaluate((fill) => {
    const canvas = document.createElement("canvas");
    canvas.width = 600;
    canvas.height = 300;
    const ctx = canvas.getContext("2d");
    ctx.fillStyle = fill;
    ctx.fillRect(0, 0, 600, 300);
    // Noise so the PNG weighs what a real scan does (hundreds of KB, not 2 KB).
    const image = ctx.getImageData(0, 0, 600, 300);
    for (let i = 0; i < image.data.length; i += 4) image.data[i + 1] = Math.floor(Math.random() * 256);
    ctx.putImageData(image, 0, 0);
    return canvas.toDataURL("image/png");
  }, color);
}

/** Logo src of a site in the picker trigger (selected site) or its list option. */
async function pickerLogos() {
  const { page } = ui;
  await page.locator(".site-picker-trigger").click();
  const option = page.locator(".site-picker-list [role=option]").filter({ hasText: SECOND }).first();
  await option.waitFor();
  const listSrc = await option.locator("img").getAttribute("src", { timeout: 500 }).catch(() => null);
  await page.keyboard.press("Escape");
  return listSrc;
}

async function noArrowButtons(where) {
  const texts = await ui.page.locator("button:visible").allInnerTexts();
  const arrows = texts.filter((text) => /[→←]/.test(text));
  assert.deepEqual(arrows, [], `boutons avec flèche (${where})`);
}

describe("site logos, CGNC defaults, users « Supprimer »", () => {
  before(async () => {
    app = await startInstance("site-logos-accounts");
    ui = await app.open();
    await ui.ready();
    await firstRunWizard(ui.page, ADMIN);
    await ui.page.waitForSelector(".sidebar nav button", { timeout: 20000 });
    const [first] = await ui.call("ListSites");
    await ui.call("SaveSite", { ...first, id: SECOND, name: "Agadir", isLocal: false, color: "", logo: "", syncToken: "", hasSyncToken: false });
    await ui.reload();
    await ui.page.waitForSelector(".site-picker-trigger", { timeout: 20000 });
    ui.errors(); // setup noise is not under test
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("site picker shows the letterhead logo, refreshed after an identity save and SetSiteLogo", withShots("site-logo", async () => {
    const { page } = ui;
    // Same site selected before and after the logos: the trigger must not change size.
    await page.locator(".site-picker-trigger").click();
    await page.locator(".site-picker-list [role=option]").filter({ hasText: SECOND }).first().click();
    const boxBefore = await page.locator(".site-picker-trigger").boundingBox();
    assert.equal(await pickerLogos(), null, "pas encore de logo");

    // A letterhead logo saved behind the UI's back: no refresh until the identity is saved.
    const letterhead = await ui.call("GetLetterhead");
    const upload = await bigPNG("#1d4ed8");
    assert.ok(upload.length > 100000, `PNG de test trop petit (${upload.length})`);
    const logoPng = await ui.call("NormalizeLogo", upload);
    await ui.call("SaveSiteIdentity", SECOND, { legalName: "", address: "", city: "", ice: "", if: "", rc: "", patente: "", affiliateCnss: "", letterhead: { ...letterhead, logoPng } });
    assert.equal(await pickerLogos(), null, "pas de rechargement sans enregistrement");

    // Saving the identity in « Multi-Sites & Synchro » refreshes the picker.
    await ui.nav("Multi-Sites & Synchro");
    const panel = page.locator(".site-identity");
    await panel.waitFor();
    await panel.locator(".ds-select-trigger").first().click();
    await page.locator(".ds-select-list").getByRole("option", { name: new RegExp(SECOND) }).click();
    // The identities load asynchronously: saving before would send no letterhead.
    await waitFor("en-tête du site chargé", async () => panel.getByRole("checkbox", { name: "En-tête et pied de page propres à ce site" }).isChecked());
    await panel.getByRole("button", { name: "Enregistrer l’identité du site" }).click();
    const expected = `data:image/png;base64,${logoPng}`;
    await waitFor("logo d'en-tête dans la liste", async () => (await pickerLogos()) === expected);

    // Trigger: the selected site shows the same logo, contained (not cropped), no layout shift.
    const triggerImg = page.locator(".site-picker-trigger img");
    assert.equal(await triggerImg.getAttribute("src"), expected);
    assert.equal(await triggerImg.evaluate((img) => getComputedStyle(img).objectFit), "contain");
    await waitFor("logo décodé", async () => triggerImg.evaluate((img) => img.complete && img.naturalWidth > 0));
    assert.deepEqual(await page.locator(".site-picker-trigger").boundingBox(), boxBefore, "le sélecteur change de taille");

    // « Logo du site » (picker logo, via the site form) wins at once; « Retirer » falls back to the letterhead logo.
    await page.getByRole("button", { name: "Modifier Agadir" }).click();
    const field = page.locator(".picture-field").filter({ hasText: "Logo du site" });
    const red = (await bigPNG("#b91c1c")).split(",")[1];
    // The OS dialog is opened by Go (App.PickFiles); the e2e hook answers it.
    const logoFile = join(app.root, "logo.png");
    writeFileSync(logoFile, Buffer.from(red, "base64"));
    app.answerOpen(logoFile);
    await field.getByRole("button", { name: /Choisir une image|Remplacer/ }).click();
    await waitFor("logo du sélecteur appliqué", async () => {
      const src = await pickerLogos();
      return Boolean(src) && src !== expected;
    });
    const stored = (await ui.call("ListSites")).find((s) => s.id === SECOND).logo;
    assert.equal(await pickerLogos(), `data:image/png;base64,${stored}`);
    await field.getByRole("button", { name: "Retirer" }).click();
    await waitFor("retour au logo d'en-tête", async () => (await pickerLogos()) === expected);
    assert.equal(await triggerImg.getAttribute("src"), expected);
    assert.deepEqual(ui.errors(), []);
  }));

  it("« Rétablir les comptes CGNC par défaut » fills 8-digit accounts and a matching length", withShots("cgnc", async () => {
    const { page } = ui;
    // Old settings: 6-character accounts (what users had before v0.5.23).
    const settings = await ui.call("GetCompanySettings");
    const old = Object.fromEntries(Object.entries(settings.sage).map(([k, v]) => [k, v && typeof v === "object" && "account" in v ? { ...v, account: "4441" } : v]));
    await ui.call("SaveCompanySettings", { ...settings, sage: { ...old, accountLength: 6 } });
    await ui.nav("Paramètres société");
    const accounts = page.locator(".settings-accounts tbody tr td:nth-child(3) input");
    await waitFor("comptes chargés", async () => (await accounts.first().inputValue()) === "4441");
    await page.getByRole("button", { name: "Rétablir les comptes CGNC par défaut" }).click();
    await waitFor("comptes CGNC", async () => JSON.stringify(await accounts.evaluateAll((els) => els.map((e) => e.value))) === JSON.stringify([...CGNC, "47100000"]));
    assert.equal(await page.getByLabel("Longueur des comptes").inputValue(), "8");
    assert.equal(await page.locator(".settings-accounts input[aria-invalid=true]").count(), 0);
    await noArrowButtons("Paramètres société");
    await page.locator("form.settings-page button[type=submit]").first().click();
    await waitFor("comptes enregistrés", async () => (await ui.call("GetCompanySettings")).sage.gross.account === "61710000");
    const saved = (await ui.call("GetCompanySettings")).sage;
    assert.equal(saved.accountLength, 8);
    assert.deepEqual([saved.gross, saved.employerSocial, saved.netPay, saved.advances, saved.cnss, saved.amo, saved.cimr, saved.mutuelle, saved.incomeTax, saved.otherDeductions, saved.suspense].map((a) => a.account), [...CGNC, "47100000"]);
  }));

  it("users « Supprimer »: never oneself (UI and backend), deletes another account", withShots("users-delete", async () => {
    const { page } = ui;
    const me = (await ui.call("GetAuthState")).user;
    const other = await ui.call("CreateUser", MANAGER);
    assert.match(await ui.callError("DeleteUser", me.id), /.+/);
    await ui.nav("Accès & utilisateurs");
    const rows = page.locator(".users-panel .user-row");
    const own = rows.filter({ hasText: ADMIN.displayName });
    await own.waitFor();
    assert.equal(await own.locator("button.user-remove").isDisabled(), true, "pas de suppression de soi-même");
    await noArrowButtons("Accès & utilisateurs");
    const row = rows.filter({ hasText: MANAGER.displayName });
    await row.locator("button.user-remove").click();
    const dialog = page.getByRole("alertdialog");
    await dialog.getByRole("button", { name: "Supprimer" }).click();
    await row.waitFor({ state: "detached" });
    assert.equal((await ui.call("ListUsers")).some((u) => u.id === other.id), false);
    assert.equal((await ui.call("ListUsers")).some((u) => u.id === me.id), true);
    assert.deepEqual(ui.errors(), []);
  }));
});
