package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestSummarizeNavetteDaysPaidDayRule(t *testing.T) {
	t.Parallel()
	days := map[int]string{1: "P", 2: "P", 3: "CGE", 4: "JF", 5: "RCP", 6: "CN", 7: "REPO",
		8: "MAT", 9: "MAL", 10: "CGS", 11: "ABS"}
	counts := store.SummarizeNavetteDays(days)
	if counts.PaidDays != 6 || counts.Present != 2 || counts.Total != 11 || counts.MAT != 1 || counts.CN != 1 {
		t.Fatalf("counts = %+v", counts)
	}
	full := map[int]string{}
	for day := 1; day <= 31; day++ {
		full[day] = "P"
	}
	if got := store.SummarizeNavetteDays(full).PaidDays; got != 26 {
		t.Fatalf("PaidDays cap = %v, want 26", got)
	}
}

func TestNormalizeNavetteCode(t *testing.T) {
	t.Parallel()
	cases := map[string]string{"RECP": "RCP", "abs": "ABS", "MATERNITE": "MAT", "CONGE NAISSANCE": "CN",
		"congé naissance": "CN", " p ": "P", "Repos": "REPO", "": ""}
	for input, want := range cases {
		if got, ok := store.NormalizeNavetteCode(input); !ok || got != want {
			t.Errorf("NormalizeNavetteCode(%q) = %q, %v; want %q", input, got, ok, want)
		}
	}
	if _, ok := store.NormalizeNavetteCode("XYZ"); ok {
		t.Error("unknown code accepted")
	}
}

func seedNavetteEmployee(t *testing.T, database *store.Store, id, cnss, restDay string) {
	t.Helper()
	employee := validEmployee(id, cnss)
	employee.RestDay = restDay
	if err := database.Upsert(context.Background(), employee); err != nil {
		t.Fatal(err)
	}
}

func TestSaveNavetteBulkAndFillDefaults(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "JEU")

	saved, err := database.SaveNavetteBulk(ctx, "ALL", "2026-12", []store.NavetteEntry{
		{EmployeeID: "EMP-001", Day: 1, Code: "cge"},
		{EmployeeID: "EMP-001", Day: 2, Code: "RECP"},
		{EmployeeID: "EMP-001", Day: 3, Code: "MAT"},
	})
	if err != nil || saved != 3 {
		t.Fatalf("SaveNavetteBulk() = %d, %v", saved, err)
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-12", []store.NavetteEntry{{EmployeeID: "EMP-001", Day: 4, Code: "BAD"}}); err == nil {
		t.Fatal("invalid code accepted")
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-11", []store.NavetteEntry{{EmployeeID: "EMP-001", Day: 31, Code: "P"}}); err == nil {
		t.Fatal("day 31 accepted in November")
	}

	filled, err := database.FillNavetteDefaults(ctx, "SITE-01", "2026-12", "")
	if err != nil || filled != 28 {
		t.Fatalf("FillNavetteDefaults() = %d, %v", filled, err)
	}
	rows, err := database.ListNavette(ctx, "SITE-01", "2026-12")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListNavette() = %v, %v", rows, err)
	}
	row := rows[0]
	// December 2026: Thursdays are 3, 10, 17, 24, 31; day 3 keeps its MAT code.
	if row.Days[1] != "CGE" || row.Days[2] != "RCP" || row.Days[3] != "MAT" || row.Days[10] != "REPO" || row.Days[31] != "REPO" || row.Days[4] != "P" {
		t.Fatalf("days = %v", row.Days)
	}
	if row.Repos != 4 || row.Present != 24 || row.Total != 31 || row.PaidDays != 26 {
		t.Fatalf("counts = %+v", row.NavetteCounts)
	}
	if again, _ := database.FillNavetteDefaults(ctx, "SITE-01", "2026-12", ""); again != 0 {
		t.Fatalf("second fill = %d, want 0", again)
	}
	if _, err := database.SaveNavetteBulk(ctx, "SITE-01", "2026-12", []store.NavetteEntry{{EmployeeID: "EMP-001", Day: 1, Code: ""}}); err != nil {
		t.Fatal(err)
	}
	rows, _ = database.ListNavette(ctx, "SITE-01", "2026-12")
	if _, ok := rows[0].Days[1]; ok {
		t.Fatal("empty code did not clear the cell")
	}
}

func TestApplyNavetteToPeriod(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "DIM")
	seedNavetteEmployee(t, database, "EMP-002", "168764722", "DIM")
	if _, err := database.ApplyNavetteToPeriod(ctx, "", "2026-09"); err == nil {
		t.Fatal("applied to a missing period")
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	entries := []store.NavetteEntry{}
	for day := 1; day <= 20; day++ {
		code := "P"
		if day > 15 {
			code = "ABS"
		}
		entries = append(entries, store.NavetteEntry{EmployeeID: "EMP-001", Day: day, Code: code})
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", entries); err != nil {
		t.Fatal(err)
	}
	updated, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09")
	if err != nil || updated != 1 {
		t.Fatalf("ApplyNavetteToPeriod() = %d, %v", updated, err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-09", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		want := 26 // EMP-002 has no navette and keeps its value.
		if item.ID == "EMP-001" {
			want = 15
		}
		if item.DaysWorked != want {
			t.Fatalf("%s DaysWorked = %d, want %d", item.ID, item.DaysWorked, want)
		}
	}
	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09"); err == nil {
		t.Fatal("applied to a closed period")
	}
}

func TestNavetteCSVRoundTrip(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "DIM")
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-02", []store.NavetteEntry{
		{EmployeeID: "EMP-001", Day: 1, Code: "REPO"},
		{EmployeeID: "EMP-001", Day: 2, Code: "P"},
		{EmployeeID: "EMP-001", Day: 28, Code: "CN"},
	}); err != nil {
		t.Fatal(err)
	}
	content, err := database.ExportNavetteCSV(ctx, "SITE-01", "2026-02")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(content, "\uFEFF") || !strings.Contains(content, "FEVRIER 2026") ||
		!strings.Contains(content, "NOM & PRENOM;JR Repos;1;2;") || !strings.Contains(content, ";LUN.;") {
		t.Fatalf("unexpected CSV:\n%s", content)
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-02", []store.NavetteEntry{
		{EmployeeID: "EMP-001", Day: 1, Code: ""}, {EmployeeID: "EMP-001", Day: 5, Code: "ABS"},
	}); err != nil {
		t.Fatal(err)
	}
	result, err := database.ImportNavetteCSV(ctx, "SITE-01", "2026-02", content)
	if err != nil || result.Rows != 1 || result.Cells != 28 || len(result.Unmatched) != 0 {
		t.Fatalf("ImportNavetteCSV() = %+v, %v", result, err)
	}
	rows, _ := database.ListNavette(ctx, "SITE-01", "2026-02")
	if len(rows[0].Days) != 3 || rows[0].Days[1] != "REPO" || rows[0].Days[28] != "CN" || rows[0].Days[5] != "" {
		t.Fatalf("days after round trip = %v", rows[0].Days)
	}

	// Spreadsheet-style file: no MATRICULE, name as "NOM PRENOM", lowercase codes.
	excel := "RSC NOBI FEVRIER 2026\n;;DIM.;LUN.\nNOM & PRENOM;JR Repos;1;2;3\nalaoui amine;DIM;repo;recp;abs\nINCONNU X;DIM;P;P;P\n"
	result, err = database.ImportNavetteCSV(ctx, "SITE-01", "2026-02", excel)
	if err != nil || result.Rows != 1 || len(result.Unmatched) != 1 {
		t.Fatalf("Excel-style import = %+v, %v", result, err)
	}
	rows, _ = database.ListNavette(ctx, "SITE-01", "2026-02")
	if rows[0].Days[2] != "RCP" || rows[0].Days[3] != "ABS" {
		t.Fatalf("days after Excel import = %v", rows[0].Days)
	}
	if _, err := database.ImportNavetteCSV(ctx, "SITE-01", "2026-02", "NOM;1\nALAOUI AMINE;ZZZ\n"); err == nil {
		t.Fatal("unknown code imported")
	}
}

func TestApplyNavetteToReopenedPeriodUpdatesFrozenRow(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	seedNavetteEmployee(t, database, "EMP-001", "168764720", "DIM")
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	if err := database.ClosePeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	if err := database.ReopenPeriod(ctx, "2026-09"); err != nil {
		t.Fatal(err)
	}
	entries := []store.NavetteEntry{}
	for day := 1; day <= 10; day++ {
		entries = append(entries, store.NavetteEntry{EmployeeID: "EMP-001", Day: day, Code: "P"})
	}
	if _, err := database.SaveNavetteBulk(ctx, "", "2026-09", entries); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09"); err != nil {
		t.Fatal(err)
	}
	page, err := database.ListPeriodEmployees(ctx, "2026-09", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].DaysWorked != 10 {
		t.Fatalf("navette ignored on a reopened month: days = %d, want 10", page.Items[0].DaysWorked)
	}
}

// A site larger than any former row cap: List returns every employee and
// Fill / Apply reach all of them (a LIMIT 500 used to drop the rest).
func TestNavetteFillAndApplyReachEveryEmployeeOfALargeSite(t *testing.T) {
	t.Parallel()
	const n = 2000
	database := openStore(t)
	ctx := context.Background()
	for i := 0; i < n; i++ {
		employee := validEmployee(fmt.Sprintf("BIG-%04d", i), "")
		employee.CIN = fmt.Sprintf("BK%06d", i)
		employee.LastName = fmt.Sprintf("Nom%04d", i)
		employee.RestDay = "DIM"
		if err := database.Upsert(ctx, employee); err != nil {
			t.Fatalf("Upsert %d: %v", i, err)
		}
	}
	if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-09"}); err != nil {
		t.Fatal(err)
	}
	// One pre-existing code must survive the fill.
	if _, err := database.SaveNavetteBulk(ctx, "SITE-01", "2026-09", []store.NavetteEntry{
		{EmployeeID: "BIG-1999", Day: 2, Code: "ABS"},
		{EmployeeID: "BIG-1999", Day: 3, Code: "MAL"},
		{EmployeeID: "BIG-1999", Day: 3, Code: ""}, // last value of a cell wins
	}); err != nil {
		t.Fatal(err)
	}
	filled, err := database.FillNavetteDefaults(ctx, "SITE-01", "2026-09", "")
	if err != nil || filled != n*30-1 {
		t.Fatalf("FillNavetteDefaults() = %d, %v; want %d", filled, err, n*30-1)
	}
	rows, err := database.ListNavette(ctx, "SITE-01", "2026-09")
	if err != nil || len(rows) != n {
		t.Fatalf("ListNavette() = %d rows, %v; want %d", len(rows), err, n)
	}
	last := rows[n-1]
	if last.EmployeeID != "BIG-1999" || last.Days[2] != "ABS" || last.Days[3] != "P" || last.Total != 30 {
		t.Fatalf("last row = %s days %v total %d", last.EmployeeID, last.Days, last.Total)
	}
	updated, err := database.ApplyNavetteToPeriod(ctx, "SITE-01", "2026-09")
	if err != nil || updated != n {
		t.Fatalf("ApplyNavetteToPeriod() = %d, %v; want %d", updated, err, n)
	}
	seen := 0
	if err := database.WalkPeriodEmployees(ctx, "2026-09", func(employee payroll.Employee) error {
		want := 26
		if employee.ID == "BIG-1999" {
			want = 25 // one ABS
		}
		if employee.DaysWorked != want {
			return fmt.Errorf("%s: days_worked = %d, want %d", employee.ID, employee.DaysWorked, want)
		}
		seen++
		return nil
	}); err != nil || seen != n {
		t.Fatalf("payroll entries checked = %d, %v", seen, err)
	}
}
