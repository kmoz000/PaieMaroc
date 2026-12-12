package store_test

// QA red-team tests. Each TestQA_F<n> proves finding F-<n> in $TMPDIR/qa/findings.md
// and is EXPECTED TO FAIL until the bug is fixed.

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/demo"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func qaPeriodEmployee(t *testing.T, database *store.Store, period, id string) payroll.Employee {
	t.Helper()
	var found payroll.Employee
	ok := false
	if err := database.WalkPeriodEmployees(context.Background(), period, func(e payroll.Employee) error {
		if e.ID == id {
			found, ok = e, true
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("%s not in %s", id, period)
	}
	return found
}

// F-11: editing a monthly value (base salary / mutuelle / CIMR / net cible) inside one
// draft month rewrites the employee master profile, so every OTHER draft month changes too,
// although the screen says "Les modifications sont enregistrées uniquement dans ce mois".
func TestQA_F11_PeriodEditLeaksIntoOtherDraftMonths(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.GrossCentimes = 0
	e.BaseSalaryCentimes = 500_000
	e.MutuelleEmployeeCentimes = 10_000
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"2026-09", "2026-10"} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: p}); err != nil {
			t.Fatal(err)
		}
	}
	edited := e
	edited.BaseSalaryCentimes = 900_000
	edited.MutuelleEmployeeCentimes = 0
	if err := database.SavePeriodEmployee(ctx, "2026-10", edited); err != nil {
		t.Fatal(err)
	}
	sept := qaPeriodEmployee(t, database, "2026-09", "EMP-001")
	if sept.BaseSalaryCentimes != 500_000 || sept.MutuelleEmployeeCentimes != 10_000 {
		t.Fatalf("2026-09 changed by an edit made in 2026-10: base=%d mutuelle=%d (want 500000/10000)",
			sept.BaseSalaryCentimes, sept.MutuelleEmployeeCentimes)
	}
}

// F-12: ReopenPeriod discards the closing snapshot of EVERY employee, so reopening a month
// to fix one payslip silently recomputes all the others with today's master data.
func TestQA_F12_ReopenRecomputesWholeMonthFromCurrentMaster(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	a := validEmployee("EMP-001", "168764721")
	a.GrossCentimes, a.BaseSalaryCentimes = 0, 500_000
	b := validEmployee("EMP-002", "213456785")
	b.RIB = "022780000098765432109887"
	b.GrossCentimes, b.BaseSalaryCentimes = 0, 600_000
	for _, e := range []payroll.Employee{a, b} {
		if err := database.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-08"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ClosePeriod(ctx, "2026-08"); err != nil {
		t.Fatal(err)
	}
	// Later raise for B, recorded on the master record.
	b.BaseSalaryCentimes = 800_000
	if err := database.Upsert(ctx, b); err != nil {
		t.Fatal(err)
	}
	if got := qaPeriodEmployee(t, database, "2026-08", "EMP-002").BaseSalaryCentimes; got != 600_000 {
		t.Fatalf("closed snapshot already broken: %d", got)
	}
	// Reopen August only to correct A.
	if err := database.ReopenPeriod(ctx, "2026-08"); err != nil {
		t.Fatal(err)
	}
	if got := qaPeriodEmployee(t, database, "2026-08", "EMP-002").BaseSalaryCentimes; got != 600_000 {
		t.Fatalf("reopening August rewrote B's August base salary with the later raise: %d (want 600000)", got)
	}
}

// F-17: month values saved in a period (days worked, overtime-inflated gross) are written
// back to the employee master, so the next month created "from employee defaults"
// (CreatePeriod without CopyFrom) inherits last month's absences.
func TestQA_F17_NewMonthInheritsPreviousAbsences(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.GrossCentimes, e.BaseSalaryCentimes = 0, 500_000
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	october := e
	october.DaysWorked = 20
	october.OvertimeHours25 = 10
	if err := database.SavePeriodEmployee(ctx, "2026-10", october); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	november := qaPeriodEmployee(t, database, "2026-11", "EMP-001")
	if november.DaysWorked != 26 {
		t.Fatalf("new month 2026-11 starts with %d days (October absence carried over), want 26", november.DaysWorked)
	}
}

// F-18: ListPeriods / GetPeriod "masse brute" sums the stored gross_centimes, which is stale
// for itemized employees in a month created from defaults (it still holds the last saved
// month's gross incl. its overtime), so it differs from the computed batch gross.
func TestQA_F18_PeriodGrossDiffersFromComputedGross(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.GrossCentimes, e.BaseSalaryCentimes = 0, 500_000
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	october := e
	october.OvertimeHours50 = 20
	if err := database.SavePeriodEmployee(ctx, "2026-10", october); err != nil {
		t.Fatal(err)
	}
	period, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"})
	if err != nil {
		t.Fatal(err)
	}
	var computed int64
	_ = database.WalkPeriodEmployees(ctx, "2026-11", func(emp payroll.Employee) error {
		r, err := payroll.Calculate(emp)
		if err != nil {
			t.Fatal(err)
		}
		computed += r.Employee.GrossCentimes
		return nil
	})
	if period.GrossCentimes != computed {
		t.Fatalf("period card gross %d != computed gross %d", period.GrossCentimes, computed)
	}
}

// F-20: with SQLite, a backup written onto the live database file unlinked it and lost
// every later write. The PostgreSQL base is no file the user can pick, but the guarantee
// stays: a backup never affects live data, even when it replaces an earlier backup.
func TestQA_F20_BackupOntoLiveDatabaseLosesLaterWrites(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764721")); err != nil {
		t.Fatal(err)
	}
	backup := t.TempDir() + "/paie-maroc" + store.BackupExtension
	if err := os.WriteFile(backup, []byte("ancienne sauvegarde"), 0o600); err != nil {
		t.Fatal(err)
	}
	backupErr := database.Backup(ctx, backup)
	later := validEmployee("EMP-002", "213456785")
	later.RIB = "022780000098765432109887"
	if err := database.Upsert(ctx, later); err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	reopened, err := store.Open(dsn)
	if err != nil {
		t.Fatalf("live database unusable after backup (backup err=%v): %v", backupErr, err)
	}
	defer reopened.Close()
	page, err := reopened.List(ctx, "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("backup (err=%v): after restart %d employee(s) instead of 2 — later write lost", backupErr, len(page.Items))
	}
	if info, err := store.InspectBackup(ctx, backup); err != nil || info.Employees != 1 {
		t.Fatalf("replaced backup = %+v / %v", info, err)
	}
}

// F-20 (sibling): with SQLite, RestoreFile(live, live) truncated the live database. A
// restore from anything that is not a complete backup must leave the live data intact.
func TestQA_F20_RestoreFromLivePathTruncatesDatabase(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.DSN(t)
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764721")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	empty := dir + "/vide" + store.BackupExtension
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{empty, dir + "/absente.db", dir} {
		if _, err := database.Restore(ctx, path); err == nil {
			t.Fatalf("Restore(%s) accepted", path)
		}
	}
	_ = database.Close()
	reopened, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	page, _ := reopened.List(ctx, "", "", 10)
	if len(page.Items) != 1 {
		t.Fatalf("a refused restore wiped the base: %d employees left", len(page.Items))
	}
}

// F-21: the navette CSV export (Excel FR) writes employee names and site title raw:
// a name such as =HYPERLINK(...) becomes a live formula when the sheet is opened.
func TestQA_F21_NavetteCSVFormulaInjection(t *testing.T) {
	content, err := store.BuildNavetteCSV("=cmd|' /C calc'!A0", "2026-10", []store.NavetteRow{{
		EmployeeID: "EMP-001", EmployeeName: "=HYPERLINK(\"http://x\",\"pwn\")", Days: map[int]string{1: "P"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimPrefix(content, "\uFEFF"), "\r\n") {
		for _, cell := range strings.Split(line, ";") {
			cell = strings.Trim(cell, "\"")
			if cell != "" && strings.ContainsRune("=+-@", rune(cell[0])) {
				t.Fatalf("unescaped formula cell in navette CSV: %q", cell)
			}
		}
	}
}

// F-24: DeletePeriod has no status check: a CLOSED (paid, declared) month and all its
// frozen payslips are deleted in one call, without reopening first.
func TestQA_F24_DeleteClosedPeriod(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764721")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-08"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ClosePeriod(ctx, "2026-08"); err != nil {
		t.Fatal(err)
	}
	if err := database.DeletePeriod(ctx, "2026-08"); err == nil {
		t.Fatal("closed period 2026-08 deleted without being reopened")
	}
}

// F-25: the annual statement (état 9421 basis) counts DRAFT months (e.g. a month prepared in
// advance) and one month whose payroll cannot be calculated aborts the whole year.
func TestQA_F25_AnnualSummaryDraftsAndAbort(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-01"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ClosePeriod(ctx, "2026-01"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-02", CopyFrom: "2026-01"}); err != nil {
		t.Fatal(err)
	}
	rows, err := database.AnnualSummary(ctx, "2026")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Months != 1 {
		t.Errorf("annual summary counts the draft month 2026-02: months=%d (want 1 closed month)", rows[0].Months)
	}
	// A draft whose payroll does not compute (retenue > brut passes Validate at save time).
	bad := e
	bad.Items = []payroll.PayItem{{Label: "Prêt", Kind: payroll.ItemDeduction, AmountCentimes: 5_000_000}}
	if err := database.SavePeriodEmployee(ctx, "2026-02", bad); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := database.AnnualSummary(ctx, "2026"); err != nil {
		t.Errorf("one uncomputable draft row aborts the whole annual statement: %v", err)
	}
}

// F-26: employeeArgs turns an empty SiteID into "SITE-01" before the upsert, so the
// "keep previous site when empty" CASE never triggers: re-importing a salary CSV (no site
// column) silently moves every existing employee to SITE-01.
func TestQA_F26_CSVReimportMovesEmployeesToSite01(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.SiteID = "AGADIR"
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	csvBody := "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n" +
		"EMP-001;Amine;Alaoui;AB123456;168764721;011780000012345678901296;26;0;9000,00\n"
	if _, err := database.ImportCSV(ctx, strings.NewReader(csvBody)); err != nil {
		t.Fatal(err)
	}
	page, err := database.List(ctx, "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].SiteID != "AGADIR" {
		t.Fatalf("salary CSV re-import moved EMP-001 from AGADIR to %q", page.Items[0].SiteID)
	}
}

// F-27: leave records are not checked against their own dates nor against each other:
// 200 days on a single calendar day and the same approved leave twice are both accepted,
// driving the paid-leave balance deeply negative.
func TestQA_F27_LeaveDaysAndOverlapUnchecked(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.HireDate = "2020-01-01"
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	in := store.LeaveInput{EmployeeID: "EMP-001", LeaveType: "conge_paye", StartDate: "2026-10-05", EndDate: "2026-10-05", Days: 200, Status: "approved"}
	if _, err := database.SaveLeave(ctx, in); err == nil {
		t.Errorf("200 days accepted for a 1-day leave (2026-10-05 → 2026-10-05)")
	}
	in.Days = 1
	if _, err := database.SaveLeave(ctx, in); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveLeave(ctx, in); err == nil {
		t.Errorf("overlapping duplicate approved leave accepted")
	}
}

// F-31: multi-site sync trusts the remote completely: (a) the snapshot SENT to a remote site
// contains every site's sync bearer token (sites[].syncToken) and the whole payroll master;
// (b) a snapshot RECEIVED from site AGADIR may overwrite any employee of any other site
// (e.g. change the RIB of a headquarters employee → salary diverted at next transfer).
func TestQA_F31_SyncSnapshotTrustAndTokenLeak(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	if _, err := database.SaveSite(ctx, store.Site{ID: "AGADIR", Name: "Agadir", SyncEndpoint: "10.0.0.2:8080", SyncToken: "secret-agadir-token", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	hq := validEmployee("EMP-001", "168764721")
	hq.SiteID = "SIEGE"
	if err := database.Upsert(ctx, hq); err != nil {
		t.Fatal(err)
	}
	snap, err := database.ExportSyncSnapshot(ctx, "SITE-01")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range snap.Sites {
		if s.SyncToken != "" {
			t.Errorf("outgoing snapshot leaks sync token of site %s: %q", s.ID, s.SyncToken)
		}
	}
	evil := hq
	evil.RIB = "022780000098765432109887"
	if _, err := database.ApplySyncSnapshot(ctx, store.SyncSnapshot{OriginSiteID: "AGADIR", Employees: []payroll.Employee{evil}}); err != nil {
		t.Fatal(err)
	}
	page, _ := database.List(ctx, "", "", 10)
	if page.Items[0].RIB != hq.RIB {
		t.Errorf("snapshot from AGADIR rewrote the RIB of SIEGE employee EMP-001 to %s", page.Items[0].RIB)
	}
}

// F-32: for itemized employees, saving a month stores the computed exempt total (which
// already includes non-taxable rubric items) into exempt_centimes; on the next read the
// items are added again, so every non-taxable indemnity (transport, panier…) is paid TWICE.
func TestQA_F32_ExemptItemsDoubleCountedAfterSave(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	e := validEmployee("EMP-001", "168764721")
	e.GrossCentimes, e.BaseSalaryCentimes = 0, 500_000
	if err := database.Upsert(ctx, e); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	e.Period = "2026-10"
	e.Items = []payroll.PayItem{{Code: "5010", Label: "Indemnité de transport", Kind: payroll.ItemGain, AmountCentimes: 30_000}}
	if err := database.SavePeriodEmployee(ctx, "2026-10", e); err != nil {
		t.Fatal(err)
	}
	saved := qaPeriodEmployee(t, database, "2026-10", "EMP-001")
	r, err := payroll.Calculate(saved)
	if err != nil {
		t.Fatal(err)
	}
	if r.Employee.GrossCentimes != 530_000 {
		t.Fatalf("gross after save = %d, want 530000 (base 5000 + transport 300); exemptCentimes read back = %d",
			r.Employee.GrossCentimes, saved.ExemptCentimes)
	}
	// Closing must not change anything either.
	if err := database.ClosePeriod(ctx, "2026-10"); err != nil {
		t.Fatal(err)
	}
	closed, _ := payroll.Calculate(qaPeriodEmployee(t, database, "2026-10", "EMP-001"))
	if closed.Employee.GrossCentimes != 530_000 {
		t.Fatalf("closed payslip gross = %d, want 530000", closed.Employee.GrossCentimes)
	}
}

// Large-data timing (skipped with -short): 3 000 demo employees, 12 months; dashboard,
// period listing and annual summary must stay interactive (< 2 s each).
func TestQA_LargeDashboardTiming(t *testing.T) {
	if testing.Short() || os.Getenv("PAIEMAROC_HEAVY_TESTS") == "" {
		t.Skip("heavy load test: set PAIEMAROC_HEAVY_TESTS=1 (without -race) to run")
	}
	database := openStore(t)
	ctx := context.Background()
	for _, e := range demo.Employees(3000) {
		if err := database.Upsert(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	prev := ""
	for m := 1; m <= 12; m++ {
		p := fmt.Sprintf("2026-%02d", m)
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: p, CopyFrom: prev}); err != nil {
			t.Fatal(err)
		}
		prev = p
	}
	for name, fn := range map[string]func() error{
		"Dashboard(12)":       func() error { _, err := database.Dashboard(ctx, 12); return err },
		"ListPeriods":         func() error { _, err := database.ListPeriods(ctx); return err },
		"AnnualSummary":       func() error { _, err := database.AnnualSummary(ctx, "2026"); return err },
		"EmployeeCumuls":      func() error { _, err := database.EmployeeCumuls(ctx, "2026-12", "00001"); return err },
		"ListPeriodEmployees": func() error { _, err := database.ListPeriodEmployees(ctx, "2026-12", "", "", 200); return err },
	} {
		started := time.Now()
		if err := fn(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		elapsed := time.Since(started)
		t.Logf("%s: %s", name, elapsed)
		if elapsed > 2*time.Second {
			t.Errorf("%s took %s with 3000 employees × 12 months", name, elapsed)
		}
	}
}

// F-36: "Nouveau mois" copied from the previous month (CopyFrom) (a) carries last month's
// absences (days_worked) although overtime and advances are reset, and (b) silently leaves
// out every employee hired after the source month — they are simply not paid.
func TestQA_F36_CopiedMonthCarriesAbsencesAndDropsNewHires(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	a := validEmployee("EMP-001", "168764721")
	if err := database.Upsert(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	sept := a
	sept.DaysWorked = 18
	if err := database.SavePeriodEmployee(ctx, "2026-09", sept); err != nil {
		t.Fatal(err)
	}
	hire := validEmployee("EMP-002", "213456785")
	hire.RIB = "022780000098765432109887"
	hire.HireDate = "2026-10-01"
	if err := database.Upsert(ctx, hire); err != nil {
		t.Fatal(err)
	}
	october, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10", CopyFrom: "2026-09"})
	if err != nil {
		t.Fatal(err)
	}
	if october.EmployeeCount != 2 {
		t.Errorf("copied month has %d employee(s); new hire EMP-002 (2026-10-01) missing", october.EmployeeCount)
	}
	if got := qaPeriodEmployee(t, database, "2026-10", "EMP-001").DaysWorked; got != 26 {
		t.Errorf("copied month starts with %d days (September absence carried over), want 26", got)
	}
}

// F-41: the navette CSV parser takes the first row whose first cell starts with "NOM" as the
// header. The export's own title row is "<SITE NAME> <MOIS> <ANNÉE>", so a site called
// e.g. "Nomad Riad" (or any name starting with Nom…) cannot re-import its own export.
func TestQA_F41_NavetteRoundTripSiteNamedNom(t *testing.T) {
	content, err := store.BuildNavetteCSV("Nomad Riad", "2026-10", []store.NavetteRow{{
		EmployeeID: "EMP-001", EmployeeName: "Amine Alaoui", Days: map[int]string{1: "P", 2: "ABS"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := store.ParseNavetteCSV(content, 31)
	if err != nil {
		t.Fatalf("re-import of the app's own navette export fails: %v", err)
	}
	if len(rows) != 1 || rows[0].Days[2] != "ABS" {
		t.Fatalf("rows = %+v", rows)
	}
}

// F-42: the employee CSV import only accepts its exact technical dialect: a comma-separated
// file, accented headers ("Prénom") or amounts in the French format the app displays
// ("9 000,00") are refused with misleading errors.
func TestQA_F42_EmployeeCSVDialects(t *testing.T) {
	database := openStore(t)
	ctx := context.Background()
	for name, body := range map[string]string{
		"comma":    "matricule,prenom,nom,cin,cnss,rib,jours,personnes_a_charge,salaire_brut_mad\nE2,A,B,AB123456,168764721,011780000012345678901296,26,0,9000.00\n",
		"accents":  "Matricule;Prénom;Nom;CIN;CNSS;RIB;Jours;Personnes à charge;Salaire brut MAD\r\nE3;A;B;AB123456;168764721;011780000012345678901296;26;0;9000,00\r\n",
		"fr-space": "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\nE4;A;B;AB123456;168764721;011780000012345678901296;26;0;9 000,00\n",
	} {
		stats, err := database.ImportCSV(ctx, strings.NewReader(body))
		if err != nil || stats.Imported != 1 {
			t.Errorf("%s: imported=%d err=%v errors=%v", name, stats.Imported, err, stats.Errors)
		}
	}
}
