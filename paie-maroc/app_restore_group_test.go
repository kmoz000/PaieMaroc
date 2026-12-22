package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// navetteCell returns the code of one navette cell ("" when empty).
func navetteCell(t *testing.T, app *App, site, month, employee string, day int) string {
	t.Helper()
	rows, err := app.store.ListNavette(context.Background(), site, month)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.EmployeeID == employee {
			return row.Days[day]
		}
	}
	return ""
}

// restoreTestBackup writes a backup of the app's current data.
func restoreTestBackup(t *testing.T, app *App) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sauvegarde"+store.BackupExtension)
	if err := app.store.Backup(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	return path
}

// A restore on a poste that is in a sync group (or waiting to join one) is
// refused before anything changes: resumed sync would replay the group's
// chain from the backup's cursor (none here: from the start) over the
// restored data and silently put the group's records back.
func TestRestoreRefusedWhileInGroup(t *testing.T) {
	for _, pending := range []bool{false, true} {
		name := "member"
		if pending {
			name = "join-pending"
		}
		t.Run(name, func(t *testing.T) {
			app, _ := joinTestApp(t)
			ctx := context.Background()
			backup := restoreTestBackup(t, app)
			// Data after the backup: the restore would remove it.
			if err := app.store.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-01", Month: "2026-10", EmployeeID: "EMP-0003", Day: 5, Code: "CGE"}); err != nil {
				t.Fatal(err)
			}
			if pending {
				activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinReplace, Room: joinTestRoom, PrimarySite: "SITE-01", SafetySnapshot: "x", Phase: joinWaiting})
			} else {
				activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, Phase: joinDone})
			}
			candidate := mustChoose(t, app, backup)
			if candidate.Group == nil || candidate.Group.Room != joinTestRoom || candidate.Group.JoinPending != pending {
				t.Fatalf("restore dialog must show the group: %+v", candidate.Group)
			}

			_, err := app.RestoreDatabase(backup)
			if err == nil {
				// Before the fix: the restore went through with the room's cursor at
				// 0, and resumed sync replays the group's chain over it.
				seq, _, _, _ := app.store.RelayCursor(ctx, joinTestRoom)
				changes := groupData(t)
				groupApply(t, app, changes[0], changes[1], changes[3])
				sites, _ := app.store.ListSites(ctx)
				names := []string{}
				for _, site := range sites {
					names = append(names, site.ID+"="+site.Name)
				}
				t.Fatalf("restore accepted while in a group (room cursor %d: the chain replays from there); after sync: sites %v, EMP-0100 (group only) present = %v",
					seq, names, employeeIDs(t, app)["EMP-0100"] != "")
			}
			if !strings.Contains(err.Error(), "groupe") {
				t.Fatalf("refusal must name the group: %v", err)
			}
			if got := navetteCell(t, app, "SITE-01", "2026-10", "EMP-0003", 5); got != "CGE" {
				t.Fatalf("data changed by a refused restore: cell = %q", got)
			}
		})
	}
}

// Outside a group, the restored data stays as it is in the backup, and the
// sync position the backup carries (from the poste that wrote it) is
// dropped: joining that group afterwards with « Migrer mes données » must
// prepare the base instead of refusing « événements déjà appliqués », and no
// replay can start from another poste's cursor.
func TestRestoreKeepsDataAndDropsBackupSyncPosition(t *testing.T) {
	app, _ := joinTestApp(t)
	ctx := context.Background()
	if err := app.store.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-02", Month: "2026-10", EmployeeID: "EMP-0002", Day: 15, Code: "CGE"}); err != nil {
		t.Fatal(err)
	}
	// The backup was written on a member of the group (cursor at 11, epoch 3).
	if err := app.store.SaveRelayCursor(ctx, joinTestRoom, 11, strings.Repeat("ab", 32), 3); err != nil {
		t.Fatal(err)
	}
	if err := app.store.AdvanceEntityClocks(ctx, []string{"employee:EMP-0001"}, store.EntityClock{At: 1, Rank: 0, Kid: "owner"}); err != nil {
		t.Fatal(err)
	}
	backup := restoreTestBackup(t, app)
	info := mustChoose(t, app, backup).Info
	if info.Navette != 2 || info.CreatedAt == "" || len(info.Users) != 2 || info.LastMonthStatus == "" {
		t.Fatalf("backup summary lacks what tells two backups apart: %+v", info)
	}

	// Something else replaces the data before the restore.
	if _, err := app.SavePeriodEmployee("2026-10", payroll.Employee{ID: "EMP-0009", FirstName: "Autre", LastName: "Base", CIN: "CD123456",
		RIB: "011780000099999999999903", DaysWorked: 26, GrossCentimes: 500_000, SiteID: "SITE-01"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.RestoreDatabase(backup); err != nil {
		t.Fatal(err)
	}
	if got := navetteCell(t, app, "SITE-02", "2026-10", "EMP-0002", 15); got != "CGE" {
		t.Fatalf("restored navette lost: %q", got)
	}
	if got := navetteCell(t, app, "SITE-01", "2026-10", "EMP-0001", 3); got != "MAL" {
		t.Fatalf("restored navette lost: %q", got)
	}
	if ids := employeeIDs(t, app); len(ids) != 3 || ids["EMP-0009"] != "" {
		t.Fatalf("restored employees = %v", ids)
	}
	if seq, _, _, err := app.store.RelayCursor(ctx, joinTestRoom); err != nil || seq != 0 {
		t.Fatalf("backup's sync cursor kept after restore: seq %d, %v", seq, err)
	}
	if clocks, err := app.store.EntityClocks(ctx, []string{"employee:EMP-0001"}); err != nil || len(clocks) != 0 {
		t.Fatalf("record clocks kept after restore: %v, %v", clocks, err)
	}

	// Joining the group now migrates the restored data.
	if _, err := app.Login("admin.paie", resetTestPassword); err != nil {
		t.Fatal(err)
	}
	engine := activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, TargetSiteName: "Agence Tanger",
		PrimarySite: "SITE-01", SafetySnapshot: "x", Phase: joinWaiting})
	if err := (relayJoinHook{app: app}).BeforeApply(ctx, engine.Status(ctx)); err != nil {
		t.Fatalf("join after restore refused: %v", err)
	}
}

func mustChoose(t *testing.T, app *App, path string) BackupCandidate {
	t.Helper()
	candidate, err := app.inspectBackupCandidate(path)
	if err != nil {
		t.Fatal(err)
	}
	return candidate
}

// A snapshot restore follows the same rule as a backup restore: refused in a
// group or with a join pending; outside a group the snapshot's cursor and
// the record clocks are dropped and the data is the snapshot's.
func TestSnapshotRestoreGuardedAndDetached(t *testing.T) {
	ctx := context.Background()
	t.Run("in-group", func(t *testing.T) {
		app, _ := joinTestApp(t)
		snapshot, err := snapshotState.Load().manager.Take(ctx, store.SnapshotOperation, "manuel", "Snapshot manuel")
		if err != nil {
			t.Fatal(err)
		}
		if err := app.store.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-01", Month: "2026-10", EmployeeID: "EMP-0003", Day: 5, Code: "CGE"}); err != nil {
			t.Fatal(err)
		}
		activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinReplace, Room: joinTestRoom, PrimarySite: "SITE-01", SafetySnapshot: snapshot.Name, Phase: joinWaiting})
		if _, err := app.RestoreSnapshot(snapshot.Name); err == nil || !strings.Contains(err.Error(), "groupe") {
			t.Fatalf("snapshot restore in a group: %v", err)
		}
		if got := navetteCell(t, app, "SITE-01", "2026-10", "EMP-0003", 5); got != "CGE" {
			t.Fatalf("data changed by a refused snapshot restore: %q", got)
		}
	})
	t.Run("outside", func(t *testing.T) {
		app, _ := joinTestApp(t)
		if err := app.store.SaveRelayCursor(ctx, joinTestRoom, 7, strings.Repeat("cd", 32), 1); err != nil {
			t.Fatal(err)
		}
		snapshot, err := snapshotState.Load().manager.Take(ctx, store.SnapshotOperation, "manuel", "Snapshot manuel")
		if err != nil {
			t.Fatal(err)
		}
		if err := app.store.AdvanceEntityClocks(ctx, []string{"employee:EMP-0001"}, store.EntityClock{At: 1, Kid: "owner"}); err != nil {
			t.Fatal(err)
		}
		if err := app.store.SaveNavetteEntry(ctx, store.NavetteEntry{SiteID: "SITE-01", Month: "2026-10", EmployeeID: "EMP-0003", Day: 5, Code: "CGE"}); err != nil {
			t.Fatal(err)
		}
		if _, err := app.RestoreSnapshot(snapshot.Name); err != nil {
			t.Fatal(err)
		}
		if got := navetteCell(t, app, "SITE-01", "2026-10", "EMP-0003", 5); got != "" {
			t.Fatalf("snapshot not restored: cell = %q", got)
		}
		if got := navetteCell(t, app, "SITE-01", "2026-10", "EMP-0001", 3); got != "MAL" {
			t.Fatalf("snapshot navette lost: %q", got)
		}
		if seq, _, _, err := app.store.RelayCursor(ctx, joinTestRoom); err != nil || seq != 0 {
			t.Fatalf("snapshot's cursor kept: %d, %v", seq, err)
		}
		if clocks, err := app.store.EntityClocks(ctx, []string{"employee:EMP-0001"}); err != nil || len(clocks) != 0 {
			t.Fatalf("record clocks kept: %v, %v", clocks, err)
		}
	})
}

// A group backup restored on a member (RelayBackupRestore's path) keeps its
// cursor, the record clocks are emptied, and the chain after the cursor is
// replayed: the poste converges on the group's latest values.
func TestRelayBackupRestoreReplayConverges(t *testing.T) {
	app, _ := joinTestApp(t)
	ctx := context.Background()
	activeEngine(t, app, "*", &relayJoinPlan{Mode: JoinMigrate, Room: joinTestRoom, Phase: joinDone})
	if err := app.store.SaveRelayCursor(ctx, joinTestRoom, 5, strings.Repeat("ef", 32), 1); err != nil {
		t.Fatal(err)
	}
	backup := restoreTestBackup(t, app)
	// Event 6 of the chain, after the backup: the group raises EMP-0001.
	raise := groupChange(t, relaysync.KindEmployeeSave, "SITE-01", payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi",
		CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 950_000, SiteID: "SITE-01"})
	raise.At = time.Now().UnixMilli()
	groupApply(t, app, raise)
	if employee, err := app.store.GetEmployee(ctx, "EMP-0001"); err != nil || employee.GrossCentimes != 950_000 {
		t.Fatalf("group change not applied: %d, %v", employee.GrossCentimes, err)
	}
	if _, err := app.restoreDatabase(backup, false); err != nil {
		t.Fatal(err)
	}
	if seq, _, _, err := app.store.RelayCursor(ctx, joinTestRoom); err != nil || seq != 5 {
		t.Fatalf("group backup's cursor not kept: %d, %v", seq, err)
	}
	if employee, _ := app.store.GetEmployee(ctx, "EMP-0001"); employee.GrossCentimes != 800_000 {
		t.Fatalf("backup not restored: %d", employee.GrossCentimes)
	}
	// Event 7 raises again; the engine replays 6 then 7.
	again := groupChange(t, relaysync.KindEmployeeSave, "SITE-01", payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi",
		CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 990_000, SiteID: "SITE-01"})
	again.At = raise.At + 1
	groupApply(t, app, raise, again)
	if employee, err := app.store.GetEmployee(ctx, "EMP-0001"); err != nil || employee.GrossCentimes != 990_000 {
		t.Fatalf("replay after the restore did not converge: gross %d, %v", employee.GrossCentimes, err)
	}
}
