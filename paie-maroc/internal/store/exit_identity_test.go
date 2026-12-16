package store_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func periodIDs(t *testing.T, database *store.Store, period string) []string {
	t.Helper()
	page, err := database.ListPeriodEmployees(context.Background(), period, "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, item := range page.Items {
		ids = append(ids, item.ID)
	}
	slices.Sort(ids)
	return ids
}

// An employee who leaves is paid in the exit month and left out of every
// later month: new months (empty or copied) and draft months already open.
func TestExitExcludesEmployeeFromLaterMonths(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	stay, leave := validEmployee("EMP-001", ""), validEmployee("EMP-002", "")
	leave.HireDate = "2024-01-02"
	for _, employee := range []payroll.Employee{stay, leave} {
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatal(err)
		}
	}
	for _, period := range []string{"2026-03", "2026-05"} {
		if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: period}); err != nil {
			t.Fatal(err)
		}
	}
	leave.ExitDate, leave.ExitReason = "2026-03-15", "demission"
	if err := database.Upsert(ctx, leave); err != nil {
		t.Fatal(err)
	}
	if got := periodIDs(t, database, "2026-03"); !slices.Equal(got, []string{"EMP-001", "EMP-002"}) {
		t.Fatalf("exit month roster = %v, want both (paid in the exit month)", got)
	}
	if got := periodIDs(t, database, "2026-05"); !slices.Equal(got, []string{"EMP-001"}) {
		t.Fatalf("draft month after exit = %v, want EMP-001 only", got)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-04", CopyFrom: "2026-03"}); err != nil {
		t.Fatal(err)
	}
	if got := periodIDs(t, database, "2026-04"); !slices.Equal(got, []string{"EMP-001"}) {
		t.Fatalf("copied month after exit = %v", got)
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-06"}); err != nil {
		t.Fatal(err)
	}
	if got := periodIDs(t, database, "2026-06"); !slices.Equal(got, []string{"EMP-001"}) {
		t.Fatalf("new month after exit = %v", got)
	}
	// The picker cannot put back someone who left before the month.
	added, err := database.AddEmployeesToPeriod(ctx, "2026-06", []string{"EMP-002"})
	if err != nil || len(added) != 0 {
		t.Fatalf("AddEmployeesToPeriod(exited) = %v, %v; want nothing added", added, err)
	}
	// The exit is in the employee file and in the notifications.
	rows, err := database.EmployeeTimeline(ctx, "EMP-002", []string{store.TimelineHire, store.TimelineChange}, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	var exitRow, changeRow bool
	for _, row := range rows {
		exitRow = exitRow || (row.Ref == "exit" && row.At == "2026-03-15" && row.A == "demission")
		changeRow = changeRow || (row.Kind == store.TimelineChange && strings.Contains(row.A, `"exitDate"`))
	}
	if !exitRow || !changeRow {
		t.Fatalf("timeline misses the exit (row %v, change %v): %+v", exitRow, changeRow, rows)
	}
	notices, err := database.DataNotices(ctx, store.DataNoticeQuery{Periods: true})
	if err != nil {
		t.Fatal(err)
	}
	var exitNotice bool
	for _, notice := range notices.General {
		for _, field := range notice.Fields {
			exitNotice = exitNotice || (notice.EntityID == "2026-03" && field.Field == "exits")
		}
	}
	if !exitNotice {
		t.Fatalf("no exit notice for 2026-03: %+v", notices.General)
	}
}

// « Retirer de ce mois » is reversible (« Réintégrer »), journaled, and
// refused on a closed month.
func TestRemoveAndReintegrateEmployeeInMonth(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	for _, id := range []string{"EMP-001", "EMP-002"} {
		if err := database.Upsert(ctx, validEmployee(id, "")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-07"}); err != nil {
		t.Fatal(err)
	}
	removed, err := database.RemoveEmployeeFromPeriod(ctx, "2026-07", "EMP-002")
	if err != nil || !removed {
		t.Fatalf("remove = %v, %v", removed, err)
	}
	if again, err := database.RemoveEmployeeFromPeriod(ctx, "2026-07", "EMP-002"); err != nil || again {
		t.Fatalf("second remove = %v, %v (want idempotent)", again, err)
	}
	if got := periodIDs(t, database, "2026-07"); !slices.Equal(got, []string{"EMP-001"}) {
		t.Fatalf("after remove = %v", got)
	}
	// Next month: the removal is per month, EMP-002 is back by default.
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-08", CopyFrom: "2026-07"}); err != nil {
		t.Fatal(err)
	}
	if got := periodIDs(t, database, "2026-08"); !slices.Equal(got, []string{"EMP-001", "EMP-002"}) {
		t.Fatalf("next month = %v", got)
	}
	added, err := database.AddEmployeesToPeriod(ctx, "2026-07", []string{"EMP-002"})
	if err != nil || !slices.Equal(added, []string{"EMP-002"}) {
		t.Fatalf("reintegrate = %v, %v", added, err)
	}
	rows, err := database.EmployeeTimeline(ctx, "EMP-002", []string{store.TimelineChange}, nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	var out, in bool
	for _, row := range rows {
		out = out || strings.Contains(row.A, `"field":"payrollMonth","before":"2026-07","after":""`)
		in = in || strings.Contains(row.A, `"field":"payrollMonth","before":"","after":"2026-07"`)
	}
	if !out || !in {
		t.Fatalf("roster changes not journaled: %+v", rows)
	}
	if err := database.ClosePeriod(ctx, "2026-07"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.RemoveEmployeeFromPeriod(ctx, "2026-07", "EMP-001"); err == nil {
		t.Fatal("removal from a closed month accepted")
	}
}

func foreignWorker(id string) payroll.Employee {
	employee := validEmployee(id, "")
	employee.CIN, employee.Nationality = "", "Française"
	employee.IDDocType, employee.IDDocNumber, employee.IDDocExpiry = payroll.IDDocPassport, "18ab 12345", "2030-01-31"
	employee.City, employee.Category, employee.CostCenter = "Tanger", "Cadre", "Agence Nord"
	return employee
}

// A foreign worker is saved without CIN, with a passport validated per the
// moroccan-data-formats skill; a Moroccan without a CIN also saves now, with a
// non-blocking advisory (warn, never block).
func TestForeignWorkerWithoutCIN(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	worker := foreignWorker("EMP-010")
	// A missing CNSS now only warns; the save must not be blocked.
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(worker)); len(blocking) != 0 {
		t.Fatalf("foreign worker refused: %+v", blocking)
	}
	if err := database.Upsert(ctx, worker); err != nil {
		t.Fatal(err)
	}
	stored, err := database.GetEmployee(ctx, "EMP-010")
	if err != nil {
		t.Fatal(err)
	}
	if stored.CIN != "" || stored.IDDocNumber != "18AB12345" || stored.City != "Tanger" || stored.CostCenter != "Agence Nord" || stored.PersonUID == "" {
		t.Fatalf("stored = %+v", stored)
	}
	missing := worker
	missing.IDDocNumber = ""
	// A foreign worker with no identity document surfaces an idDocNumber advisory
	// (alongside the missing-CNSS advisory); order-independent check.
	hasDocAdvisory := false
	for _, issue := range payroll.ValidateForSave(missing) {
		if issue.Field == "idDocNumber" {
			hasDocAdvisory = true
		}
	}
	if !hasDocAdvisory {
		t.Fatalf("foreign worker without document: expected an idDocNumber advisory, got %+v", payroll.ValidateForSave(missing))
	}
	moroccan := validEmployee("EMP-011", "")
	moroccan.CIN = ""
	// A Moroccan without a CIN now saves with a non-blocking advisory (warn,
	// never block); Validate stays clean so the record still computes.
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(moroccan)); len(blocking) != 0 {
		t.Fatalf("Moroccan without CIN blocked: %+v", blocking)
	}
	cinAdvisory := false
	for _, issue := range payroll.ValidateForSave(moroccan) {
		if issue.Field == "cin" {
			cinAdvisory = true
		}
	}
	if cinAdvisory == false {
		t.Fatalf("Moroccan without CIN: expected a cin advisory, got %+v", payroll.ValidateForSave(moroccan))
	}
	// Same passport twice: refused like a duplicate CIN.
	twin := foreignWorker("EMP-012")
	if err := database.Upsert(ctx, twin); err == nil || !strings.HasPrefix(err.Error(), "idDocNumber:") {
		t.Fatalf("duplicate passport = %v", err)
	}
	// Search by passport number and by centre de coût.
	page, err := database.SearchEmployees(ctx, "18AB1", store.SearchOptions{MatchIdentifiers: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "EMP-010" {
		t.Fatalf("search by passport = %+v, %v", page.Items, err)
	}
	page, err = database.SearchEmployees(ctx, "agence nord", store.SearchOptions{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("search by centre de coût = %+v, %v", page.Items, err)
	}
	values, err := database.SuggestValues(ctx, store.SuggestCostCenter, "age", 8, nil)
	if err != nil || !slices.Equal(values, []string{"Agence Nord"}) {
		t.Fatalf("suggestions = %v, %v", values, err)
	}
}

// The register CSV export is read back by the import, new columns included;
// an import of a few profile columns keeps the rest of the profile.
func TestEmployeeCSVExportImportRoundTrip(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	worker := foreignWorker("EMP-020")
	worker.BirthDate, worker.ExitDate, worker.ExitReason, worker.HireDate = "1990-05-01", "2026-02-28", "fin_cdd", "2025-01-01"
	if err := database.Upsert(ctx, worker); err != nil {
		t.Fatal(err)
	}
	before, _ := database.GetEmployee(ctx, "EMP-020")
	var buffer bytes.Buffer
	count, err := database.WriteEmployeesCSV(ctx, &buffer, nil)
	if err != nil || count != 1 {
		t.Fatalf("export = %d, %v", count, err)
	}
	text := buffer.String()
	for _, want := range []string{"Ville;Nationalité;Type pièce;N° pièce", "Tanger;Française;passport;18AB12345;2030-01-31;Cadre;Agence Nord", "2026-02-28;fin_cdd"} {
		if !strings.Contains(text, want) {
			t.Fatalf("export misses %q:\n%s", want, text)
		}
	}
	edited := strings.Replace(text, "Tanger", "Tétouan", 1)
	stats, err := database.ImportCSV(ctx, strings.NewReader(edited))
	if err != nil || stats.Imported != 1 || stats.Rejected != 0 {
		t.Fatalf("re-import = %+v, %v", stats, err)
	}
	after, _ := database.GetEmployee(ctx, "EMP-020")
	if after.City != "Tétouan" || after.BirthDate != "1990-05-01" || after.PersonUID != before.PersonUID || after.ExitReason != "fin_cdd" {
		t.Fatalf("after re-import = %+v (person %s)", after, before.PersonUID)
	}
	// A foreign worker row with an empty CIN and a passport column.
	csvText := "prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad;nationalite;passeport;categorie\n" +
		"John;Smith;;;011780000012345678901296;26;0;9000;Britannique;P12345678;Ingénieur\n"
	stats, err = database.ImportCSV(ctx, strings.NewReader(csvText))
	if err != nil || stats.Imported != 1 {
		t.Fatalf("foreign import = %+v, %v", stats, err)
	}
}

// The person identity is set at creation and kept by saves that do not carry
// it; the relay refuses (and records once) another person under a known
// matricule, and accepts updates of the same person.
func TestRemoteEmployeeIdentityConflict(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	local, err := database.CreateEmployee(ctx, validEmployee("EMP-030", ""))
	if err != nil {
		t.Fatal(err)
	}
	if local.PersonUID == "" {
		t.Fatal("no person UID at creation")
	}
	update := local
	update.PersonUID, update.JobTitle = "", "Comptable"
	if err := database.Upsert(ctx, update); err != nil {
		t.Fatal(err)
	}
	if stored, _ := database.GetEmployee(ctx, "EMP-030"); stored.PersonUID != local.PersonUID {
		t.Fatalf("person UID changed by a save: %s → %s", local.PersonUID, stored.PersonUID)
	}
	// Same person from another installation (CIN corrected, same UID): applied.
	same := local
	same.CIN, same.JobTitle = "AB654321", "Chef comptable"
	if err := database.ApplyRemoteEmployee(ctx, same, "Agence Tanger"); err != nil {
		t.Fatalf("same person refused: %v", err)
	}
	// Another person under the same matricule: refused, local record intact.
	other := validEmployee("EMP-030", "")
	other.CIN, other.FirstName, other.PersonUID = "ZZ998877", "Karim", "ffffffff-0000-4000-8000-000000000000"
	for i := 0; i < 2; i++ { // replayed event: one conflict only
		if err := database.ApplyRemoteEmployee(ctx, other, "Agence Tanger"); !errors.Is(err, store.ErrIdentityConflict) {
			t.Fatalf("other person = %v, want ErrIdentityConflict", err)
		}
	}
	if err := database.CheckRemoteIdentity(ctx, other, "Agence Tanger"); !errors.Is(err, store.ErrIdentityConflict) {
		t.Fatalf("month record of another person = %v", err)
	}
	stored, _ := database.GetEmployee(ctx, "EMP-030")
	if stored.FirstName != "Amine" || stored.CIN != "AB654321" {
		t.Fatalf("local record overwritten: %+v", stored)
	}
	conflicts, err := database.OpenSyncConflicts(ctx)
	if err != nil || len(conflicts) != 1 || conflicts[0].EntityID != "EMP-030" || strings.Contains(conflicts[0].Detail, "Karim") {
		t.Fatalf("conflicts = %+v, %v", conflicts, err)
	}
	notices, err := database.DataNotices(ctx, store.DataNoticeQuery{Employees: true, Sites: []string{"SITE-02"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, notice := range notices.General {
		if notice.Scope == "sync" {
			t.Fatalf("conflict shown outside its site: %+v", notice)
		}
	}
	notices, _ = database.DataNotices(ctx, store.DataNoticeQuery{Employees: true})
	var shown bool
	for _, notice := range notices.General {
		shown = shown || (notice.Scope == "sync" && notice.Severity == store.NoticeBlocking)
	}
	if !shown {
		t.Fatalf("conflict not in the notifications: %+v", notices.General)
	}
	if err := database.ResolveSyncConflict(ctx, conflicts[0].ID); err != nil {
		t.Fatal(err)
	}
	if open, _ := database.OpenSyncConflicts(ctx); len(open) != 0 {
		t.Fatalf("resolved conflict still open: %+v", open)
	}
	// Received again after resolution (chain replay): stays resolved.
	_ = database.ApplyRemoteEmployee(ctx, other, "Agence Tanger")
	if open, _ := database.OpenSyncConflicts(ctx); len(open) != 0 {
		t.Fatalf("replay reopened the conflict: %+v", open)
	}
}

// Installation codes: first claim wins, a duplicate is a conflict; the
// numbering guard blocks automatic numbering.
func TestInstallationCodesAndNumberingGuard(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	if err := database.ApplyInstallationCodeClaim(ctx, "kid-a", "Siège", "SIEGE"); err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyInstallationCodeClaim(ctx, "kid-a", "Siège", "SIEGE"); err != nil {
		t.Fatalf("own claim again: %v", err)
	}
	if err := database.ApplyInstallationCodeClaim(ctx, "kid-b", "Agence", "siege"); !errors.Is(err, store.ErrInstallationCodeTaken) {
		t.Fatalf("duplicate claim = %v", err)
	}
	if owner, _ := database.InstallationCodeOwner(ctx, "SIEGE"); owner != "kid-a" {
		t.Fatalf("owner = %q", owner)
	}
	if conflicts, _ := database.OpenSyncConflicts(ctx); len(conflicts) != 1 || conflicts[0].Kind != store.ConflictInstallationCode {
		t.Fatalf("conflicts = %+v", conflicts)
	}
	// The scheme keeps the installation code apart from the shared part.
	scheme := store.DefaultMatriculeScheme()
	scheme.InstallationCode = "s02"
	saved, err := database.SaveMatriculeScheme(ctx, scheme)
	if err != nil || saved.InstallationCode != "S02" {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	shared := saved.SharedScheme()
	shared.Prefix = "RX"
	if err := database.SaveSharedMatriculeScheme(ctx, shared); err != nil {
		t.Fatal(err)
	}
	if got, _ := database.GetMatriculeScheme(ctx); got.Prefix != "RX" || got.InstallationCode != "S02" {
		t.Fatalf("scheme after relayed save = %+v", got)
	}
	created, err := database.CreateEmployee(ctx, validEmployee("", ""))
	if err != nil || !strings.HasPrefix(created.ID, "RX-S02-") {
		t.Fatalf("created = %q, %v", created.ID, err)
	}
	database.SetInstallationGuard(func(context.Context, string) error { return errors.New("installationCode: requis") })
	if _, err := database.CreateEmployee(ctx, validEmployee("", "")); err == nil {
		t.Fatal("guard ignored by CreateEmployee")
	}
	stats, err := database.ImportCSV(ctx, strings.NewReader("prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n"+
		"Sara;Bennani;CD123456;;011780000012345678901296;26;0;8000\n"))
	if err != nil || stats.Imported != 0 || stats.Rejected != 1 {
		t.Fatalf("guard ignored by import: %+v, %v", stats, err)
	}
}
