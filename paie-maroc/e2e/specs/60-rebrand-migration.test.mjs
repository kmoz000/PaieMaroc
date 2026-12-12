// Rename PaieMaroc → Radex Paie & RH: an installation laid out the
// pre-rename way (<config>/PaieMaroc with its PostgreSQL cluster, left
// running) starts the renamed application, which moves everything to
// <config>/RadexPaieRH and keeps every byte of payroll data.
import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { allPages } from "../lib/data.mjs";
import { ADMIN, RUN_DIR, closeBrowser, startInstance, stopProcess, waitFor, withShots } from "../lib/harness.mjs";

const config = join(RUN_DIR, "rebrand", "config");
const legacy = join(config, "PaieMaroc");
const current = join(config, "RadexPaieRH");

describe("rebrand: data folder migration", () => {
  let before;
  let old;
  let instance;
  after(async () => {
    if (old && old.child.exitCode === null) await stopProcess(old.child);
    await instance?.stop();
    await closeBrowser();
  });

  it("11a a pre-rename installation holds data in <config>/PaieMaroc", withShots("rebrand-legacy", async () => {
    // A sandbox data dir is never migrated: this lays out the legacy folder.
    old = await startInstance("rebrand-legacy", { env: { PAIEMAROC_DATA_DIR: legacy } });
    const ui = await old.open();
    await ui.ready();
    await ui.loginApi();
    assert.equal((await ui.call("LoadDemoData", 20)).employees, 20);
    const [first] = (await ui.call("ListEmployees", "", "", 1)).items;
    assert.ok(first, "données de démonstration absentes");
    await ui.call("SaveEmployee", { ...first, jobTitle: "Avant changement de nom" });
    const employees = await allPages(ui, "ListEmployees");
    before = { count: employees.length, id: first.id };
    writeFileSync(join(legacy, "e2e-sentinel.txt"), "pre-rename");
    await ui.close();
    // Quit the app but leave its PostgreSQL running, as an update would.
    await stopProcess(old.child);
    assert.ok(existsSync(join(legacy, "postgres", "pgdata", "postmaster.pid")), "PostgreSQL devrait tourner encore");
    assert.ok(!existsSync(current));
  }));

  it("11b the renamed application migrates it on start and finds every record", withShots("rebrand-migrated", async () => {
    instance = await startInstance("rebrand-new", { configDir: config });
    const ui = await instance.open();
    await ui.ready();
    assert.ok(!existsSync(legacy), "l'ancien dossier doit avoir été déplacé");
    assert.ok(existsSync(join(current, "postgres", "pgdata", "PG_VERSION")), "cluster absent du nouveau dossier");
    assert.equal(readFileSync(join(current, "e2e-sentinel.txt"), "utf8"), "pre-rename");
    const marker = JSON.parse(readFileSync(join(current, "migration-radex.json"), "utf8"));
    assert.equal(marker.method, "rename");
    const state = await ui.call("Login", ADMIN.username, ADMIN.password);
    assert.equal(state.authenticated, true);
    const employees = await allPages(ui, "ListEmployees");
    assert.equal(employees.length, before.count);
    const [moved] = (await ui.call("ListEmployees", "", before.id, 1)).items;
    assert.equal(moved.jobTitle, "Avant changement de nom");
    const status = await ui.call("GetDatabaseStatus");
    assert.ok(status.dataDir.startsWith(current), status.dataDir);
    assert.deepEqual(ui.errors(), []);
  }));
});
