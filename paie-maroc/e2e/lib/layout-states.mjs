// Conditional states of the screens behind the real backend, driven for the
// layout spec (specs/95-layout.test.mjs). Every driver starts from a reload,
// uses selectors that hold in French and Arabic (classes, roles, indexes,
// the sidebar's « 01 … 14 » codes) and throws when its state is not reached:
// a state that is not on screen would read as « no layout issue ».

import { readFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

/** Sidebar entry by its number (stable across languages). */
export async function navCode(page, code) {
  const entry = page.locator(".sidebar nav button", { has: page.locator(`.nav-code:text-is("${code}")`) });
  // Sidebar collapsed (⌃⌘S): an entry may be out of view, the route is the same.
  if (await entry.isVisible()) await entry.click();
  else await entry.evaluate((el) => el.click());
  await page.waitForTimeout(500);
}

/** Fresh page on the screen of `code`. */
export async function fresh(ui, code) {
  await ui.reload();
  await ui.page.waitForSelector(".sidebar nav button", { state: "attached", timeout: 60000 });
  await dismissBanners(ui.page);
  if (code) await navCode(ui.page, code);
}

/** First-run banners (telemetry opt-in) would cover the bottom of every screen. */
async function dismissBanners(page) {
  const banner = page.locator(".telemetry-banner button");
  if (await banner.count()) {
    await banner.last().click().catch(() => {});
    await page.locator(".telemetry-banner").waitFor({ state: "detached", timeout: 3000 }).catch(() => {});
  }
}

/** Settings tab by index (company 0, templates 1, system 2, data 3, sync 4, mcp 5, …). */
export async function settingsTab(ui, index) {
  await fresh(ui, "14");
  await ui.page.locator(".settings-tabs [role=tab]").nth(index).click();
  await ui.page.waitForTimeout(600);
}

/** Opens a design-system select (`scope` locator) and picks the option at `index`. */
export async function dsPick(page, scope, index) {
  await scope.locator(".ds-select-trigger").first().click();
  await page.locator(".ds-select-list [role=option]").nth(index).click();
  await page.waitForTimeout(300);
}

// ---------------------------------------------------------------- Documents RH

async function hrdocs(ui, kind, employeeId, { exitDate = "", stc } = {}) {
  const { page } = ui;
  await fresh(ui, "02");
  await page.locator(".hrdocs-kind").nth(kind).click();
  if (employeeId) {
    await page.locator(".employee-picker [role=combobox]").fill(employeeId);
    await page.locator(".employee-picker-list [role=option]").first().click();
  }
  if (exitDate) {
    const exit = page.locator(".hrdocs-row").first().locator("input").nth(1);
    await exit.fill(exitDate);
    await exit.blur();
  }
  if (stc) {
    const inputs = page.locator(".hrdocs-stc input");
    for (let i = 0; i < stc.length; i++) if (stc[i] !== null) await inputs.nth(i).fill(stc[i]);
    await page.waitForTimeout(800);
  }
}

const STC_AMOUNTS = ["8500", "26", "", "30", "1200", "500"];

/** @returns {{ name: string, el?: string, drive: (ctx) => Promise<void> }[]} */
export function hrdocsStates() {
  const states = [];
  for (const kind of [0, 1, 2]) {
    states.push({
      name: `hrdocs-kind${kind}`,
      drive: async ({ ui, data }) => {
        await hrdocs(ui, kind, data.employee, { exitDate: kind === 2 ? "31/10/2026" : "" });
        await ui.page.locator(".hrdocs-employee").waitFor();
      },
    });
  }
  // STC: exit date and amounts, the calculation table rendered; each reason.
  for (const reason of [0, 1, 2, 3, 4]) {
    states.push({
      name: `hrdocs-stc-reason${reason}`,
      el: ".hrdocs-stc-table",
      drive: async ({ ui, data }) => {
        await hrdocs(ui, 3, data.employee, { exitDate: "31/10/2026", stc: STC_AMOUNTS });
        if (reason) await dsPick(ui.page, ui.page.locator(".hrdocs-stc"), reason);
        await ui.page.locator(".hrdocs-stc-table tfoot").waitFor({ timeout: 15000 });
      },
    });
  }
  states.push({
    name: "hrdocs-stc-errors",
    el: ".hrdocs-stc",
    drive: async ({ ui, data }) => {
      await hrdocs(ui, 3, data.employee, { exitDate: "31/10/2026", stc: ["8 5OO,x", "40", "abc", "-3", "1,2,3", "deux cents"] });
      if ((await ui.page.locator(".hrdocs-stc .field-error").count()) < 3) throw new Error("STC: messages d’erreur absents");
    },
  });
  states.push({
    name: "hrdocs-stc-stress",
    el: ".hrdocs-stc-table",
    drive: async ({ ui, data }) => {
      await hrdocs(ui, 3, data.longEmployee, { exitDate: "31/10/2026", stc: ["9999999,99", "26", "18", "30", "1234567,89", "250000"] });
      await ui.page.locator(".hrdocs-stc-table tfoot").waitFor({ timeout: 15000 });
    },
  });
  states.push({
    name: "hrdocs-long-name",
    drive: async ({ ui, data }) => {
      await hrdocs(ui, 2, data.longEmployee, { exitDate: "31/10/2026" });
      await ui.page.locator(".hrdocs-employee").waitFor();
    },
  });
  states.push({
    name: "hrdocs-no-employee",
    drive: async ({ ui }) => {
      await hrdocs(ui, 3, "");
      await ui.page.locator(".hrdocs-stc").waitFor();
    },
  });
  return states;
}

// ---------------------------------------------------------------- Multi-Sites

/** Row of the site list whose code is `id`. */
const siteRow = (page, id) => page.locator(".site-row", { has: page.locator(`small:text-matches("^${id} ·")`) });

export function sitesStates() {
  return [
    { name: "sites-list", drive: async ({ ui }) => { await fresh(ui, "12"); await ui.page.locator(".site-row").nth(2).waitFor(); } },
    {
      name: "sites-form-errors",
      el: ".pm-side-form .field-error",
      drive: async ({ ui, data }) => {
        const { page } = ui;
        await fresh(ui, "12");
        await siteRow(page, data.longSite).locator(".button.secondary.small").last().click();
        const form = page.locator("form.pm-side-form");
        const inputs = form.locator("input:not([type]), input[type=text]");
        // name, address, CNSS affiliate, RIB: too long / invalid.
        await inputs.nth(1).fill("");
        await inputs.nth(2).fill("x".repeat(3));
        for (const [i, v] of [[3, "12AB"], [4, "0117800000123456789012XX"]]) await inputs.nth(i).fill(v).catch(() => {});
        await form.locator("button.primary.wide").click();
        await page.waitForTimeout(500);
        if (!(await form.locator(".field-error").count())) throw new Error("site: pas d’erreur affichée");
      },
    },
    {
      name: "sites-setup-dialog",
      drive: async ({ ui, data }) => {
        const { page } = ui;
        await fresh(ui, "12");
        await siteRow(page, data.longSite).locator(".button.secondary.small").first().click();
        const dialog = page.locator(".site-setup-dialog");
        await dialog.waitFor();
        const inputs = dialog.locator(".site-setup-fields input");
        await inputs.first().waitFor();
        await page.waitForTimeout(300);
        await inputs.nth(0).fill("12");
        await inputs.nth(1).fill("123");
        await dialog.locator(".dialog-actions .button.primary").click();
        await dialog.locator(".setup-message").waitFor();
      },
    },
  ];
}

// ---------------------------------------------------------------- Accès & utilisateurs

const userRow = (page, username) => page.locator(".user-row", { hasText: username });

export function accessStates() {
  return [
    { name: "access-list", drive: async ({ ui, data }) => { await fresh(ui, "13"); await userRow(ui.page, data.longUser).waitFor(); } },
    {
      name: "access-create-errors",
      drive: async ({ ui }) => {
        const { page } = ui;
        await fresh(ui, "13");
        const form = page.locator("form.pm-side-form").first();
        const inputs = form.locator("input");
        await inputs.nth(0).fill("A");
        await inputs.nth(1).fill("x");
        await inputs.nth(2).fill("court");
        await form.locator("button.primary.wide").click();
        await page.waitForTimeout(800);
      },
    },
    {
      name: "access-modules-dialog",
      drive: async ({ ui, data }) => {
        await fresh(ui, "13");
        await userRow(ui.page, data.longUser).locator(".pm-row-actions .button.secondary.small").nth(0).click();
        await ui.page.locator("form.dialog").waitFor();
      },
    },
    {
      name: "access-password-dialog",
      drive: async ({ ui, data }) => {
        await fresh(ui, "13");
        await userRow(ui.page, data.longUser).locator(".pm-row-actions .button.secondary.small").nth(1).click();
        const dialog = ui.page.locator("form.dialog");
        await dialog.waitFor();
        await dialog.locator("input").first().fill("court");
        await dialog.locator(".dialog-actions .button.primary").click();
        await ui.page.waitForTimeout(600);
      },
    },
    {
      name: "access-remove-confirm",
      drive: async ({ ui, data }) => {
        await fresh(ui, "13");
        await userRow(ui.page, data.longUser).locator(".user-remove").click();
        await ui.page.locator("[role=alertdialog] .dialog").waitFor();
      },
      after: async ({ ui }) => { await ui.page.keyboard.press("Escape"); },
    },
  ];
}

// ---------------------------------------------------------------- i18n

const LOCALES = resolve(fileURLToPath(import.meta.url), "../../../frontend/src/i18n/locales");
const catalogs = {};
/** Interface text of `key` in `lang` (frontend/src/i18n/locales/<lang>.ts), without {params}. */
export function tr(lang, key) {
  catalogs[lang] ??= readFileSync(join(LOCALES, `${lang}.ts`), "utf8");
  const escaped = key.replace(/[.]/g, "\\.");
  const match = catalogs[lang].match(new RegExp(`"${escaped}":\\s*"((?:[^"\\\\]|\\\\.)*)"`));
  if (!match) throw new Error(`clé i18n introuvable: ${lang} ${key}`);
  return JSON.parse(`"${match[1]}"`);
}
const button = (page, lang, key, scope = page) => scope.getByRole("button", { name: tr(lang, key), exact: true });

// ---------------------------------------------------------------- Paie, exports, CNSS

export function payrollStates() {
  return [
    {
      name: "payroll-control-issues",
      el: ".control-issues",
      drive: async ({ ui, lang }) => {
        await fresh(ui, "06");
        await ui.page.locator("tbody tr .badge").first().waitFor({ timeout: 20000 });
        // Saved records always pass the blocking checks (store.SaveEmployee): the
        // control result is answered here, for real employees, as the Go
        // validation words it (internal/payroll Validate).
        await ui.page.evaluate(() => {
          window.go.main.App.ValidatePayroll = async (employees) => employees.slice(0, 30).flatMap((e, i) => [
            { employeeId: e.id, field: "cnss", severity: "error", message: "Le numéro CNSS doit contenir exactement 9 chiffres, ou rester vide pour un nouvel entrant." },
            ...(i % 3 ? [] : [{ employeeId: e.id, field: "cimrRateBp", severity: "error", message: "Le taux CIMR doit être compris entre 0% et 10%." }]),
          ]);
        });
        await button(ui.page, lang, "app.controler").click();
        await ui.page.locator(".control-issues li").nth(5).waitFor({ timeout: 20000 });
      },
    },
    {
      name: "payroll-payslip-dialog",
      drive: async ({ ui, data, lang }) => {
        const { page } = ui;
        await fresh(ui, "06");
        await page.locator(".search-control input").first().fill(data.longEmployee);
        await page.waitForTimeout(600);
        await page.locator("tbody tr").first().getByRole("button", { name: tr(lang, "app.bulletin"), exact: true }).click();
        await page.locator(".payslip-dialog").waitFor();
        await page.waitForTimeout(800);
      },
    },
    {
      name: "payroll-close-confirm",
      drive: async ({ ui, lang }) => {
        await fresh(ui, "06");
        await ui.page.locator("tbody tr .badge").first().waitFor({ timeout: 20000 });
        await button(ui.page, lang, "app.cloturerLeMois").click();
        await button(ui.page, lang, "app.confirmerLaCloture").waitFor();
      },
    },
  ];
}

/** Each export format: « Contrôler et exporter » with employees missing data (warnings listed). */
export function exportsStates() {
  const states = [];
  for (const format of [0, 1, 2, 3]) {
    states.push({
      name: `exports-warnings-f${format}`,
      el: "[data-testid=export-feedback]",
      drive: async ({ ui, lang }) => {
        const { page } = ui;
        await fresh(ui, "09");
        const formats = page.locator(".format-picker button");
        if (format >= (await formats.count())) return;
        await formats.nth(format).click();
        await button(page, lang, "app.controlerEtExporter").click();
        await page.getByTestId("export-feedback").waitFor({ timeout: 30000 });
        await page.waitForTimeout(400);
      },
    });
  }
  states.push({
    name: "exports-cancelled",
    el: "[data-testid=export-feedback]",
    drive: async ({ ui, app, lang }) => {
      await fresh(ui, "09");
      app.answerSave("");
      await button(ui.page, lang, "app.controlerEtExporter").click();
      await ui.page.getByTestId("export-feedback").waitFor({ timeout: 30000 });
    },
  });
  return states;
}

export function cnssStates() {
  return [
    {
      name: "cnss-workbench",
      drive: async ({ ui }) => { await fresh(ui, "08"); await ui.page.getByTestId("cnss-workbench").waitFor(); },
    },
    {
      name: "cnss-cancelled",
      drive: async ({ ui, app }) => {
        await fresh(ui, "08");
        app.answerOpen("");
        await ui.page.getByTestId("cnss-workbench").locator(".button.primary").first().click();
        await ui.page.waitForTimeout(1200);
      },
    },
    {
      name: "cnss-situations",
      el: ".cnss-situations",
      drive: async ({ ui, app, data }) => {
        await fresh(ui, "08");
        app.answerOpen(data.preEstablished);
        await ui.page.getByTestId("cnss-workbench").locator(".button.primary").first().click();
        await ui.page.locator(".cnss-situations").waitFor({ timeout: 30000 });
        await ui.page.waitForTimeout(600);
      },
    },
  ];
}

// ---------------------------------------------------------------- Paramètres

export function settingsStates() {
  return [
    {
      name: "settings-letterhead",
      el: ".letterhead-preview",
      drive: async ({ ui }) => { await settingsTab(ui, 0); await ui.page.locator("fieldset.settings-grid").first().waitFor(); },
    },
    {
      name: "settings-sage-accounts",
      el: ".settings-accounts",
      drive: async ({ ui }) => { await settingsTab(ui, 0); await ui.page.locator(".settings-accounts").scrollIntoViewIfNeeded(); },
    },
    {
      name: "settings-sage-errors",
      el: ".settings-accounts",
      drive: async ({ ui }) => {
        const { page } = ui;
        await settingsTab(ui, 0);
        const inputs = page.locator(".settings-accounts tbody input");
        await inputs.nth(0).fill("ABC-123-XYZ-LONG");
        await inputs.nth(2).fill("4");
        await inputs.nth(4).fill("");
        await page.locator(".page-title .button.primary, .settings-save .button.primary").first().click().catch(() => {});
        await page.waitForTimeout(600);
      },
    },
    {
      name: "settings-sage-reset",
      el: ".settings-accounts",
      drive: async ({ ui }) => {
        const { page } = ui;
        await settingsTab(ui, 0);
        await page.locator(".settings-accounts tbody input").nth(0).fill("999");
        await page.locator(".settings-actions .button.secondary").first().click();
        await page.waitForTimeout(600);
        if ((await page.locator(".settings-accounts tbody input").nth(0).inputValue()) === "999") throw new Error("Sage: comptes non rétablis");
      },
    },
    {
      name: "settings-mcp-key",
      el: ".mcp-secret",
      drive: async ({ ui, lang }) => {
        const { page } = ui;
        await settingsTab(ui, 5);
        const form = page.locator(".mcp-key-form");
        await form.locator(".mcp-name input").fill(`Clé ${lang} — assistant comptable du siège (lecture seule, tous sites)`);
        await form.locator("button[type=submit]").click();
        await page.locator(".mcp-secret").waitFor({ timeout: 15000 });
        await page.waitForTimeout(500);
      },
    },
    {
      name: "settings-mcp-keys-list",
      el: ".mcp-table",
      drive: async ({ ui }) => { await settingsTab(ui, 5); await ui.page.locator(".mcp-table tbody tr").first().waitFor({ timeout: 15000 }); },
    },
    {
      name: "settings-snapshots",
      el: ".snapshots-panel",
      drive: async ({ ui }) => {
        const { page } = ui;
        await settingsTab(ui, 3);
        const panel = page.locator(".snapshots-panel");
        await panel.waitFor();
        if (!(await panel.locator(".snapshots-table tbody tr").count())) {
          await panel.locator(":scope > * .button.secondary").last().click();
          await panel.locator(".snapshots-table tbody tr").first().waitFor({ timeout: 60000 });
        }
      },
    },
    {
      name: "settings-snapshot-restore-confirm",
      el: ".snapshots-panel .button.danger",
      drive: async ({ ui }) => {
        const { page } = ui;
        await settingsTab(ui, 3);
        const panel = page.locator(".snapshots-panel");
        await panel.locator(".snapshots-table tbody tr").first().waitFor({ timeout: 60000 });
        await panel.locator(".snapshots-table tbody tr .button.secondary.small").first().click();
        await panel.locator(".button.danger").waitFor();
      },
    },
    {
      name: "settings-data",
      drive: async ({ ui }) => { await settingsTab(ui, 3); },
    },
    {
      // « Restaurer une sauvegarde »: the summary of the chosen file (name,
      // date, accounts, last month, navettes) before the confirmation.
      name: "settings-backup-restore-confirm",
      el: ".settings-confirm",
      drive: async ({ ui, app }) => {
        const path = join(app.dialogs, "layout-backup.paiebak");
        app.answerSave(path);
        const saved = await ui.call("BackupDatabase");
        app.answerOpen(saved || path);
        await settingsTab(ui, 3);
        await ui.page.locator(".settings-actions:has(.button.primary) .button.secondary").first().click();
        await ui.page.locator(".settings-confirm").waitFor({ timeout: 30000 });
      },
    },
  ];
}

// ---------------------------------------------------------------- Synchronisation (relais local)

const syncSection = (page, id) => page.locator(`section[aria-labelledby="${id}"]`);
const LONG_GROUP = "Groupe hôtelier Atlas Souss-Massa — saison 2026-2027";
const LONG_POSTE = "Réception principale du complexe d’Agadir (bâtiment B)";

/** Instance A, before any group: create form and the « join by device ID » form. */
export function syncBeforeGroupStates() {
  return [
    {
      name: "sync-create-form",
      el: 'section[aria-labelledby="relay-create-title"]',
      drive: async ({ ui, relay }) => {
        await settingsTab(ui, 4);
        const create = syncSection(ui.page, "relay-create-title");
        const inputs = create.locator("input");
        await inputs.nth(0).fill(relay.url);
        await inputs.nth(1).fill(LONG_GROUP);
        await inputs.nth(2).fill(LONG_POSTE);
      },
    },
    {
      name: "sync-device-join-form",
      el: 'section[aria-labelledby="relay-device-join-title"]',
      drive: async ({ ui }) => {
        await settingsTab(ui, 4);
        const join = syncSection(ui.page, "relay-device-join-title");
        await join.getByTestId("device-id").filter({ hasText: /^[A-Z0-9]{4}-/ }).waitFor({ timeout: 15000 });
        await join.locator("input").first().fill(LONG_POSTE);
      },
    },
  ];
}

/** Instance A in a group: status, « Autoriser un poste » (unknown ID, then B's request), members. */
export function syncGroupStates() {
  return [
    {
      name: "sync-group-status",
      drive: async ({ ui }) => { await settingsTab(ui, 4); await syncSection(ui.page, "relay-status-title").waitFor(); },
    },
    {
      name: "sync-authorize-unknown",
      el: 'section[aria-labelledby="relay-device-authorize-title"]',
      drive: async ({ ui }) => {
        await settingsTab(ui, 4);
        const box = syncSection(ui.page, "relay-device-authorize-title");
        await box.locator("input").first().fill("ZZZZ-ZZZZ-ZZZZ");
        await box.locator(".settings-actions .button.secondary").first().click();
        await box.locator(".form-error, [role=alert]").first().waitFor({ timeout: 15000 });
      },
    },
    {
      name: "sync-authorize-record",
      el: 'section[aria-labelledby="relay-device-authorize-title"]',
      drive: async ({ ui, data }) => {
        await settingsTab(ui, 4);
        const box = syncSection(ui.page, "relay-device-authorize-title");
        await box.locator("input").first().fill(data.deviceB);
        await box.locator(".settings-actions .button.secondary").first().click();
        await box.getByTestId("record-fingerprint").waitFor({ timeout: 15000 });
      },
    },
    {
      name: "sync-members",
      el: 'section[aria-labelledby="relay-members-title"]',
      drive: async ({ ui }) => { await settingsTab(ui, 4); await syncSection(ui.page, "relay-members-title").waitFor(); },
    },
  ];
}

/** Instance B (with its own data) joining A's group: the choice, then the report with collisions. */
export function syncJoinStates() {
  return [
    {
      name: "sync-join-preview",
      on: "B",
      el: 'section[aria-labelledby="relay-device-join-title"]',
      drive: async ({ uiB: ui }) => {
        await settingsTab(ui, 4);
        // B is authorised by its device ID: asking again shows the data choice.
        const join = syncSection(ui.page, "relay-device-join-title");
        await join.getByTestId("device-id").filter({ hasText: /^[A-Z0-9]{4}-/ }).waitFor({ timeout: 15000 });
        const choice = join.locator("input[type=radio]");
        // The window's poll may already show the choice (the ask button is then disabled).
        if (!(await choice.count())) {
          await join.locator("input").first().fill(LONG_POSTE);
          await join.locator(".settings-actions .button.primary").first().click();
        }
        await choice.first().waitFor({ timeout: 30000 });
        await choice.first().check();
        await ui.page.waitForTimeout(400);
      },
    },
  ];
}

/** Instance B after its « migrer » join: the outcome with the collision report. */
export function syncJoinedStates() {
  return [
    {
      name: "sync-join-report",
      on: "B",
      el: 'section[aria-labelledby="relay-status-title"]',
      drive: async ({ uiB: ui }) => {
        await settingsTab(ui, 4);
        await syncSection(ui.page, "relay-status-title").locator(".rx-alert.unavailable li").first().waitFor({ timeout: 30000 });
      },
    },
  ];
}

// ---------------------------------------------------------------- Mises à jour (serveur de test local)

/** « Rechercher maintenant » against the fake update server in `mode` (e2e/updateserver). */
async function checkUpdates({ ui, updates }, mode) {
  const { page } = ui;
  const response = await fetch(`${updates}__mode?m=${mode}`);
  if (!response.ok) throw new Error(`serveur de mises à jour: mode ${mode}`);
  await settingsTab(ui, 3);
  const panel = page.locator('section[aria-labelledby="updates-title"]');
  await panel.locator(".button.secondary").last().click();
  const deadline = Date.now() + 60000;
  for (;;) {
    const state = (await ui.call("GetUpdateStatus")).state;
    if (!["checking", "downloading", "idle"].includes(state)) break;
    if (Date.now() > deadline) throw new Error(`mise à jour: toujours « ${state} »`);
    await page.waitForTimeout(400);
  }
  await page.waitForTimeout(400);
  await panel.locator("summary").click(); // journal open: the longest panel
  await page.waitForTimeout(300);
}

/** Refused manifests: the status line of each failure, journal open. */
export function updaterStates() {
  return ["tampered", "expired", "html"].map((mode) => ({
    name: `updates-${mode}`,
    el: 'section[aria-labelledby="updates-title"]',
    drive: (ctx) => checkUpdates(ctx, mode),
  }));
}

/** A newer signed version downloaded: the panel and the « prête » banner (stays until restart). */
export function updaterReadyStates() {
  return [{
    name: "updates-ready",
    el: 'section[aria-labelledby="updates-title"]',
    drive: async (ctx) => {
      await checkUpdates(ctx, "ok");
      await ctx.ui.page.locator(".update-banner").first().waitFor({ timeout: 20000 });
    },
  }];
}

// ---------------------------------------------------------------- Barre latérale

/** Opens or collapses the sidebar with ⌃⌘S (macOS; Ctrl+Shift+S elsewhere), as a user does. */
export async function setSidebar(page, open) {
  // Collapsed: `.app-shell.sidebar-closed` (an icon rail, or nothing, depending on the release).
  const isOpen = async () => !(await page.locator(".app-shell.sidebar-closed").count());
  if ((await isOpen()) === open) return;
  await page.keyboard.press("Control+Meta+KeyS");
  await page.waitForTimeout(400);
  if ((await isOpen()) !== open) {
    await page.keyboard.press("Control+Shift+KeyS");
    await page.waitForTimeout(400);
  }
  // Keyboard focus lost (e.g. inside a closed popover): the title-bar button, as a user would.
  if ((await isOpen()) !== open) {
    await page.locator("button.sidebar-toggle").click();
    await page.waitForTimeout(400);
  }
  if ((await isOpen()) !== open) throw new Error(`barre latérale: ⌃⌘S sans effet (voulue ${open ? "ouverte" : "repliée"})`);
}
