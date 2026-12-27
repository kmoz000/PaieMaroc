// Upgrade safety, part 1: the working-tree build opens the data dir of every
// released version in e2e/upgrade/fixtures (made by that version, see
// fixture.mjs) in place: migrations, pre-upgrade backup, no first-run screen,
// same logins, settings, sync membership and cursor, same data, same payroll
// totals (open month recomputed, closed months frozen), same bank files.
import { after, describe, it } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync } from "node:fs";
import { join } from "node:path";
import { RUN_DIR, closeBrowser, startInstance, withShots } from "../../lib/harness.mjs";
import { reminderComparable } from "../../lib/data.mjs";
import {
  FIXTURES, FIXTURE_ADMIN, FIXTURE_MANAGER, NEW_VERSION, compareDumps, fixtureVersions, formatDiffs, readExpected, snapshot, triage,
} from "../lib.mjs";

const versions = fixtureVersions();
const only = process.env.UPGRADE_FIXTURES ? process.env.UPGRADE_FIXTURES.split(",") : null;

describe("upgrade: data dirs of released versions open in the new build", () => {
  after(closeBrowser);
  it("fixtures exist", () => assert.ok(versions.length > 0, `aucune fixture dans ${FIXTURES} (run.sh fixtures <version>)`));

  for (const version of versions.filter((v) => !only || only.includes(v))) {
    it(`${version} → ${NEW_VERSION}`, withShots(`db-${version}`, async () => {
      const expected = readExpected(version);
      const dataDir = join(RUN_DIR, `db-${version}`, "data");
      mkdirSync(dataDir, { recursive: true });
      const untar = spawnSync("/usr/bin/tar", ["-xJf", join(FIXTURES, `${version}.tar.xz`), "-C", dataDir], { encoding: "utf8" });
      assert.equal(untar.status, 0, untar.stderr);
      // Control: the data dir is the old version's (its marker), never backed up for the new one yet.
      const marker = () => JSON.parse(readFileSync(join(dataDir, "updates", "database-version.json"), "utf8")).version;
      assert.equal(marker(), version, "marqueur de version de la fixture");
      assert.ok(!existsSync(join(dataDir, "sauvegardes-mises-a-jour")), "sauvegarde déjà présente avant le démarrage");
      // The cluster keeps the port it was created with (postgresql.conf, pg-credentials.json), as at a client.

      const app = await startInstance(`db-${version}`, { dataDir });
      try {
        const ui = await app.open();
        await ui.ready();
        const auth = await ui.call("GetAuthState");
        assert.equal(!!auth.setupRequired, false, "écran de premier démarrage après la mise à jour");
        await ui.page.getByLabel("Identifiant", { exact: true }).waitFor({ timeout: 20000 });
        assert.equal(await ui.page.getByRole("heading", { name: /Bienvenue dans Radex/ }).count(), 0, "assistant de premier démarrage affiché");

        await ui.call("Login", FIXTURE_ADMIN.username, FIXTURE_ADMIN.password);
        // The upgrade ran: marker moved to the new version, pre-upgrade backup written, notice from the old version.
        assert.equal(marker(), NEW_VERSION, "marqueur de version après ouverture");
        const backups = readdirSync(join(dataDir, "sauvegardes-mises-a-jour"));
        assert.ok(backups.some((f) => f.startsWith(`RadexPaieRH-avant-${NEW_VERSION}-`)), `sauvegarde avant mise à jour : ${backups}`);
        const notice = await ui.call("GetUpgradeBackupNotice");
        assert.equal(notice?.fromVersion, version, JSON.stringify(notice));
        // Schema control: tables added after the fixture's version exist and answer
        // (relay quarantine since 0.5.33, employee documents after 0.5.33).
        assert.equal(await ui.call("RelayQuarantinedCount"), 0, "quarantaine après migration");
        const someone = (await ui.call("ListPeriodEmployees", "2026-12", "", "", 1)).items[0];
        assert.deepEqual((await ui.call("ListEmployeeDocuments", someone.id)) || [], [], "documents salarié après migration");

        await ui.reload();
        await ui.page.waitForSelector(".sidebar nav button", { timeout: 30000 });
        await ui.page.waitForTimeout(1500);
        const consoleErrors = ui.errors();
        assert.deepEqual(consoleErrors, [], `erreurs de la page : ${consoleErrors.join(" | ")}`);

        const now = await snapshot(ui, app);
        const problems = [];
        // Users: every account kept with its role and sites.
        for (const user of expected.users) {
          const same = now.users.find((u) => u.username === user.username);
          if (!same) problems.push({ section: "users", kind: "missing", line: user.username });
          else if (same.role !== user.role || JSON.stringify(same.siteIds) !== JSON.stringify(user.siteIds)) {
            problems.push({ section: "users", kind: "changed", line: user.username, detail: `${user.role}/${user.siteIds} → ${same.role}/${same.siteIds}` });
          }
        }
        // Sync membership and cursor.
        for (const key of ["configured", "enabled", "room", "roomLabel", "label", "role", "isOwner", "relayUrl"]) {
          if (JSON.stringify(now.relay[key]) !== JSON.stringify(expected.relay[key])) {
            problems.push({ section: "relay", kind: "changed", line: key, detail: `${JSON.stringify(expected.relay[key])} → ${JSON.stringify(now.relay[key])}` });
          }
        }
        // RelayStatus shows the cursor only once connected (the relay is gone): read the stored one.
        const inspected = spawnSync(process.env.E2E_SEEDER, ["-data", dataDir, "inspect"], { encoding: "utf8", timeout: 60000 });
        assert.equal(inspected.status, 0, inspected.stderr);
        const cursor = JSON.parse(inspected.stdout.trim().split("\n").pop()).relayCursorSeq;
        if (cursor !== expected.relay.lastSeq) problems.push({ section: "relay", kind: "changed", line: "curseur stocké (relay_cursor.seq)", detail: `${expected.relay.lastSeq} → ${cursor}` });
        // Data and payroll totals (fields added by the new version are allowed).
        // Yearly reminders are listed in a window around today (30 days before
        // the due date to 60 after): compare only those visible both on the day
        // the fixture was made and today, or the calendar alone makes diffs.
        const made = new Date(expected.generatedAt || Date.now());
        const visible = (dump) => !dump?.reminders ? dump : {
          ...dump,
          reminders: dump.reminders.filter(([, key]) => {
            const due = String(key).split("|")[3] || "";
            return reminderComparable(due, made) && reminderComparable(due, new Date());
          }),
        };
        problems.push(...compareDumps(visible(expected.dump), visible(now.dump)));
        // Bank files of a closed and the open month, generation time masked.
        for (const [key, old] of Object.entries(expected.exports)) {
          const neu = now.exports[key] || {};
          if (old.error || neu.error) {
            if (old.error !== neu.error) problems.push({ section: "exports", kind: "changed", line: key, detail: `${old.error || "ok"} → ${neu.error || "ok"}` });
          } else if (old.records !== neu.records || old.total !== neu.total) {
            problems.push({ section: "exports", kind: "changed", line: key, detail: `lignes ${old.records} → ${neu.records}, total ${old.total} → ${neu.total}` });
          } else if (old.sha256 !== neu.sha256) {
            problems.push({ section: "exports", kind: "changed", line: key, detail: `contenu différent (mêmes totaux), fichier : ${neu.file}` });
          }
        }
        // The manager account still signs in, with its sites.
        await ui.call("Logout");
        const manager = await ui.call("Login", FIXTURE_MANAGER.username, FIXTURE_MANAGER.password);
        if (!manager?.authenticated && !manager?.user) problems.push({ section: "users", kind: "changed", line: "connexion gestionnaire", detail: JSON.stringify(manager).slice(0, 120) });

        const { accepted, refused } = triage(problems, version);
        if (accepted.length) console.log(`  ${version}: ${accepted.length} différence(s) acceptée(s)\n${formatDiffs(accepted, 8)}`);
        assert.equal(refused.length, 0, `${version} → ${NEW_VERSION} : ${refused.length} différence(s)\n${formatDiffs(refused)}`);
      } finally {
        await app.stop();
        if (!process.env.E2E_KEEP) rmSync(join(RUN_DIR, `db-${version}`, "data"), { recursive: true, force: true });
      }
    }));
  }
});
