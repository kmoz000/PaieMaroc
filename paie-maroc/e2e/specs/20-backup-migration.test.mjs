// Scenarios 8 (SQLite → PostgreSQL on first start) and 7 (backup / restore,
// legacy .db restore) on an instance started from a legacy SQLite base.
import { after, before, describe, it } from "node:test";
import assert from "node:assert/strict";
import { argon2Sync, randomBytes } from "node:crypto";
import { copyFileSync, existsSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";
import { closeBrowser, startInstance, waitFor, withShots, writeLegacySQLiteSQL } from "../lib/harness.mjs";

const LEGACY_ADMIN = { username: "admin", password: "Legacy-Paie-2026!" };

/** Same argon2id encoding as internal/auth.HashPassword. */
function hashPassword(password) {
  const salt = randomBytes(16);
  const digest = argon2Sync("argon2id", { message: password, nonce: salt, parallelism: 2, tagLength: 32, memory: 64 * 1024, passes: 3 });
  const b64 = (buffer) => buffer.toString("base64").replace(/=+$/, "");
  return `$argon2id$v=19$m=65536,t=3,p=2$${b64(salt)}$${b64(digest)}`;
}

/** Schema and rows of the SQLite releases (port of internal/store writeLegacySQLite). */
function legacySQL() {
  return `PRAGMA journal_mode = WAL;
CREATE TABLE employees (
  id TEXT PRIMARY KEY, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
  search_last_name TEXT NOT NULL, cin TEXT NOT NULL, cnss TEXT NOT NULL, rib TEXT NOT NULL,
  days_worked INTEGER NOT NULL, dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL,
  exempt_centimes INTEGER NOT NULL, advance_centimes INTEGER NOT NULL,
  hire_date TEXT NOT NULL DEFAULT '', job_title TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
CREATE TABLE users (
  id INTEGER PRIMARY KEY, username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  display_name TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('admin', 'manager')),
  password_hash TEXT NOT NULL, enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0, 1)),
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_login_at TEXT) STRICT;
CREATE TABLE payroll_periods (
  period TEXT PRIMARY KEY, status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft', 'closed')),
  copied_from TEXT, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, closed_at TEXT,
  FOREIGN KEY(copied_from) REFERENCES payroll_periods(period) ON DELETE SET NULL) STRICT;
CREATE TABLE payroll_entries (
  period TEXT NOT NULL, employee_id TEXT NOT NULL, days_worked INTEGER NOT NULL,
  dependants INTEGER NOT NULL, gross_centimes INTEGER NOT NULL, exempt_centimes INTEGER NOT NULL,
  advance_centimes INTEGER NOT NULL, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  variables_json TEXT NOT NULL DEFAULT '{}',
  PRIMARY KEY(period, employee_id)) STRICT;
CREATE TABLE attendance_devices (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, model TEXT NOT NULL, protocol TEXT NOT NULL,
  host TEXT NOT NULL, port INTEGER NOT NULL, enabled INTEGER NOT NULL DEFAULT 1,
  last_status TEXT NOT NULL DEFAULT 'never', last_checked_at TEXT,
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE(host, port)) STRICT;
CREATE TABLE employee_leaves (
  id INTEGER PRIMARY KEY AUTOINCREMENT, employee_id TEXT NOT NULL, leave_type TEXT NOT NULL,
  start_date TEXT NOT NULL, end_date TEXT NOT NULL, days REAL NOT NULL,
  status TEXT NOT NULL DEFAULT 'approved', note TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
CREATE TABLE app_settings (key TEXT PRIMARY KEY, value_json TEXT NOT NULL,
  updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP) STRICT;
INSERT INTO employees (id, first_name, last_name, search_last_name, cin, cnss, rib, days_worked,
  dependants, gross_centimes, exempt_centimes, advance_centimes, hire_date, job_title) VALUES
  ('EMP-001', 'Amine', 'Alaoui', 'ALAOUI', 'AB123456', '168764721', '011780000012345678901296', 26, 2, 912345, 0, 0, '2020-01-06', 'Comptable'),
  ('EMP-002', 'Salma', 'Bennani', 'BENNANI', 'AB654321', '213456785', '022780000098765432109887', 26, 0, 650000, 0, 0, '', '');
INSERT INTO users (id, username, display_name, role, password_hash) VALUES (7, 'admin', 'Admin', 'admin', '${hashPassword(LEGACY_ADMIN.password)}');
INSERT INTO payroll_periods (period, status, closed_at) VALUES ('2026-09', 'closed', '2026-10-01 08:00:00');
INSERT INTO payroll_periods (period, status, copied_from) VALUES ('2026-10', 'draft', '2026-09');
INSERT INTO payroll_entries (period, employee_id, days_worked, dependants, gross_centimes, exempt_centimes, advance_centimes, variables_json) VALUES
  ('2026-09', 'EMP-001', 26, 2, 912345, 0, 0, '{}'), ('2026-09', 'EMP-002', 26, 0, 650000, 0, 0, '{}'),
  ('2026-10', 'EMP-001', 20, 2, 912345, 0, 15000, '{"overtimeHours25": 4}'), ('2026-10', 'EMP-002', 26, 0, 650000, 0, 0, '{}');
INSERT INTO attendance_devices (id, name, model, protocol, host, port) VALUES (5, 'Entrée', 'MB10-VL', 'adms', '10.0.0.5', 8088);
INSERT INTO employee_leaves (id, employee_id, leave_type, start_date, end_date, days) VALUES (3, 'EMP-001', 'conge_paye', '2026-08-03', '2026-08-07', 4.5);
INSERT INTO app_settings (key, value_json) VALUES ('company', '{"name":"Société Héritée SARL"}');
`;
}

let app, ui, legacyCopy;

async function loginUI(view, user) {
  const { page } = view;
  await page.getByRole("heading", { name: "Se connecter" }).waitFor();
  await page.getByLabel("Identifiant").fill(user.username);
  await page.getByLabel("Mot de passe", { exact: true }).fill(user.password);
  await page.getByRole("button", { name: /Continuer/ }).click();
  await page.waitForSelector(".sidebar nav button", { timeout: 20000 });
}

describe("backup & migration: instance started from a legacy SQLite base", () => {
  before(async () => {
    app = await startInstance("legacy", {
      prepare: (dataDir) => {
        writeLegacySQLiteSQL(join(dataDir, "paie-maroc.db"), legacySQL());
        legacyCopy = join(dataDir, "..", "legacy-copy.db");
        copyFileSync(join(dataDir, "paie-maroc.db"), legacyCopy);
      },
    });
    ui = await app.open();
    await ui.ready();
  });
  after(async () => {
    await app?.stop();
    await closeBrowser();
  });

  it("8 first start imports the SQLite base into PostgreSQL and keeps the original", withShots("sqlite-migration", async () => {
    assert.equal((await ui.call("GetAuthState")).setupRequired, false, "les utilisateurs SQLite doivent être repris");
    await loginUI(ui, LEGACY_ADMIN);
    const page = await ui.call("ListPeriodEmployees", "2026-10", "", "", 50);
    assert.equal(page.items.length, 2);
    const [first] = page.items;
    assert.equal(first.id, "EMP-001");
    assert.equal(first.grossCentimes, 912345);
    assert.equal(first.daysWorked, 20);
    assert.equal(first.advanceCentimes, 15000);
    assert.equal(first.overtimeHours25, 4);
    assert.equal((await ui.call("ListPeriods")).find((p) => p.period === "2026-09").status, "closed");
    assert.equal((await ui.call("GetCompanySettings")).name, "Société Héritée SARL");
    assert.equal((await ui.call("ListEmployeeLeaves", "EMP-001"))[0].days, 4.5);
    const status = await ui.call("GetDatabaseStatus");
    assert.match(JSON.stringify(status), /postgres/i);
    const kept = readdirSync(app.dataDir).filter((f) => f.startsWith("paie-maroc.db"));
    assert.ok(kept.some((f) => f.includes("pre-postgres")) || kept.includes("paie-maroc.db"), `fichiers: ${kept}`);
    const user = await ui.call("CreateUser", { username: "gestion.e2e", displayName: "Gestion", password: "Gestion-Paie-2026!", role: "manager" });
    assert.ok(user.id > 7, `séquence des utilisateurs non recalée: ${user.id}`);
  }));

  it("7a a .paiebak backup is written from the settings page", withShots("backup", async () => {
    const { page } = ui;
    await ui.nav("Paramètres société");
    await page.getByRole("tab", { name: "Sauvegarde & données" }).click();
    await page.getByRole("button", { name: "Sauvegarder maintenant" }).click();
    await page.getByRole("status").filter({ hasText: "Sauvegarde enregistrée" }).waitFor();
    const file = readdirSync(app.dialogs).find((f) => f.endsWith(".paiebak"));
    assert.ok(file, `aucune .paiebak dans ${readdirSync(app.dialogs)}`);
    app.backup = join(app.dialogs, file);
    assert.ok(statSync(app.backup).size > 1000);
  }));

  it("7b restoring the backup undoes later changes (UI, with confirmation)", withShots("restore", async () => {
    const { page } = ui;
    // Deleting EMP-002 is refused with a readable reason: it has payroll history.
    assert.match(await ui.callError("DeleteEmployee", "EMP-002"), /bulletins enregistrés/);
    const settings = await ui.call("GetCompanySettings");
    await ui.call("SaveCompanySettings", { ...settings, name: "Après sauvegarde SARL" });
    const amine = (await ui.call("ListEmployees", "", "EMP-001", 1)).items[0];
    // The legacy base holds a CNSS number with a wrong key (168764721): it still
    // lists and calculates, but saving the employee asks to correct it.
    assert.match(await ui.callError("SaveEmployee", { ...amine, jobTitle: "Après sauvegarde" }), /^cnss:.*clé/);
    await ui.call("SaveEmployee", { ...amine, cnss: "168764720", jobTitle: "Après sauvegarde" });
    app.answerOpen(app.backup);
    await page.getByRole("button", { name: "Restaurer une sauvegarde…" }).click();
    const confirm = page.getByRole("alertdialog", { name: "Confirmer la restauration" });
    await confirm.getByText(/2 salarié\(s\)/).waitFor();
    await confirm.getByRole("button", { name: "Restaurer", exact: true }).click();
    await waitFor("session réinitialisée", async () => !(await ui.call("GetAuthState")).authenticated, { timeout: 60000 });
    await ui.reload();
    await loginUI(ui, LEGACY_ADMIN);
    assert.equal((await ui.call("GetCompanySettings")).name, "Société Héritée SARL");
    assert.equal((await ui.call("ListEmployees", "", "EMP-001", 1)).items[0].jobTitle, "Comptable");
    assert.equal((await ui.call("ListEmployees", "", "", 10)).total, 2);
    assert.equal((await ui.call("ListUsers")).filter((u) => u.username === "gestion.e2e").length, 1);
  }));

  it("7c a legacy SQLite .db can be restored", withShots("restore-legacy", async () => {
    await ui.call("SaveEmployee", { ...(await ui.call("ListEmployees", "", "EMP-001", 1)).items[0], cnss: "168764720", jobTitle: "Modifié avant restauration" });
    const safety = await ui.call("RestoreDatabase", legacyCopy);
    assert.ok(safety && existsSync(safety), `copie de sécurité absente: ${safety}`);
    await ui.call("Login", LEGACY_ADMIN.username, LEGACY_ADMIN.password);
    const restored = (await ui.call("ListEmployees", "", "EMP-001", 1)).items[0];
    assert.equal(restored.jobTitle, "Comptable");
    assert.equal((await ui.call("ListUsers")).filter((u) => u.username === "gestion.e2e").length, 0);
  }));
});
