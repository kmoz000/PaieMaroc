package main

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestModulePermissionsAreEnforcedServerSide(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	employee := payroll.Employee{
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000,
	}
	if _, err := app.SavePeriodEmployee("2026-10", employee); err != nil {
		t.Fatal(err)
	}
	for _, input := range []auth.CreateInput{
		{Username: "att.only", DisplayName: "Pointage", Password: password, Role: "manager", AllowedModules: []string{"attendance"}},
		{Username: "all.modules", DisplayName: "Tout", Password: password, Role: "manager"},
	} {
		if _, err := app.CreateUser(input); err != nil {
			t.Fatal(err)
		}
	}

	guarded := map[string]func() error{
		"CalculatePayroll":   func() error { _, err := app.CalculatePayroll([]payroll.Employee{employee}); return err },
		"GetCompanySettings": func() error { _, err := app.GetCompanySettings(); return err },
		"GetDashboard":       func() error { _, err := app.GetDashboard(6); return err },
		"GetAnnualSummary":   func() error { _, err := app.GetAnnualSummary("2026"); return err },
		"DeleteEmployee":     func() error { return app.DeleteEmployee("EMP-0001") },
		"ClosePeriod":        func() error { return app.ClosePeriod("2099-01") },
		"GenerateHRDocument": func() error {
			_, err := app.GenerateHRDocument(HRDocumentInput{Kind: "attestation_travail", EmployeeID: "EMP-0001"})
			return err
		},
		"RenderHRDocumentPDF": func() error {
			_, err := app.RenderHRDocumentPDF(HRDocumentInput{Kind: "attestation_travail", EmployeeID: "EMP-0001"})
			return err
		},
		"SaveHRDocumentPDF": func() error {
			_, err := app.SaveHRDocumentPDF(HRDocumentInput{Kind: "attestation_travail", EmployeeID: "EMP-0001"})
			return err
		},
		"PrintHRDocument": func() error {
			return app.PrintHRDocument(HRDocumentInput{Kind: "attestation_travail", EmployeeID: "EMP-0001"}, PrintOptions{Printer: "x"})
		},
		"SavePayslipsPDF": func() error { _, err := app.SavePayslipsPDF(PayslipExportRequest{Period: "2026-10"}); return err },
		"PrintPayslips": func() error {
			_, err := app.PrintPayslips(PayslipExportRequest{Period: "2026-10"}, PrintOptions{Printer: "x"})
			return err
		},
		"ListDocumentPrinters": func() error { _, err := app.ListDocumentPrinters(); return err },
		"GetLetterhead":        func() error { _, err := app.GetLetterhead(); return err },
		"SetDefaultPrinter":    func() error { _, err := app.SetDefaultPrinter("rt"); return err },
		"ListSignatureTemplates": func() error {
			_, err := app.ListSignatureTemplates()
			return err
		},
	}

	app.Logout()
	if _, err := app.Login("att.only", password); err != nil {
		t.Fatal(err)
	}
	for name, call := range guarded {
		if err := call(); err == nil || !strings.Contains(err.Error(), "accès restreint au module") {
			t.Errorf("attendance-only %s error = %v, want module restriction", name, err)
		}
	}
	page, err := app.ListPeriodEmployees("2026-10", "", "", 50)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("attendance-only ListPeriodEmployees = %+v, %v", page, err)
	}
	if got := page.Items[0]; got.LastName != "Idrissi" || got.CIN != "" || got.RIB != "" || got.GrossCentimes != 0 {
		t.Fatalf("attendance roster leaks payroll data: %+v", got)
	}
	periods, err := app.ListPeriods()
	if err != nil || len(periods) != 1 || periods[0].GrossCentimes != 0 {
		t.Fatalf("attendance-only ListPeriods = %+v, %v", periods, err)
	}
	if _, err := app.ListAttendanceHolidays("2026-10"); err != nil {
		t.Fatalf("attendance-only ListAttendanceHolidays error = %v", err)
	}

	app.Logout()
	if _, err := app.Login("all.modules", password); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CalculatePayroll([]payroll.Employee{employee}); err != nil {
		t.Fatalf("unrestricted manager CalculatePayroll error = %v", err)
	}
	page, err = app.ListPeriodEmployees("2026-10", "", "", 50)
	if err != nil || page.Items[0].RIB == "" {
		t.Fatalf("unrestricted manager should see full roster: %+v, %v", page, err)
	}
}

func TestSiteRestrictionsAreEnforcedServerSide(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	const password = "phrase secrète robuste"
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: password}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	casa := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "CASA"}
	rabat := casa
	rabat.ID, rabat.SiteID = "EMP-0002", "RABAT"
	rabat.CIN, rabat.CNSS, rabat.RIB = "BK654321", "213456785", "011780000099998888777797"
	for _, employee := range []payroll.Employee{casa, rabat} {
		if _, err := app.SavePeriodEmployee("2026-10", employee); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"EMP-0001", "EMP-0002"} {
		if _, err := app.SaveEmployeeLeave(store.LeaveInput{EmployeeID: id, LeaveType: "maladie",
			StartDate: "2026-10-05", EndDate: "2026-10-06", Days: 2}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "casa.rh", DisplayName: "RH Casa", Password: password,
		Role: "manager", SiteIDs: []string{"CASA"}}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	if _, err := app.Login("casa.rh", password); err != nil {
		t.Fatal(err)
	}
	page, err := app.ListPeriodEmployees("2026-10", "", "", 50)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != "EMP-0001" || page.Total != 1 {
		t.Fatalf("site-limited roster = %+v, %v", page, err)
	}
	master, err := app.ListEmployees("", "", 50)
	if err != nil || len(master.Items) != 1 || master.Total != 1 {
		t.Fatalf("site-limited master list = %+v, %v", master, err)
	}
	if _, err := app.SavePeriodEmployee("2026-10", rabat); err == nil {
		t.Fatal("editing an employee of another site was allowed")
	}
	moved := casa
	moved.SiteID = "RABAT"
	if _, err := app.SavePeriodEmployee("2026-10", moved); err == nil {
		t.Fatal("moving an employee to another site was allowed")
	}
	if err := app.DeleteEmployee("EMP-0002"); err == nil {
		t.Fatal("deleting an employee of another site was allowed")
	}
	if err := app.ClosePeriod("2026-10"); err == nil || !strings.Contains(err.Error(), "tous les sites") {
		t.Fatalf("company-wide ClosePeriod error = %v", err)
	}
	if _, err := app.ListNavette("", "2026-10"); err == nil {
		t.Fatal("all-sites navette allowed for a site-limited user")
	}
	if _, err := app.ListNavette("CASA", "2026-10"); err != nil {
		t.Fatalf("own-site navette error = %v", err)
	}
	if _, err := app.GetEmployeeNavette("EMP-0002", "2026-10"); err == nil {
		t.Fatal("another site's employee navette read by a site-limited user")
	}
	if journal, err := app.GetEmployeeNavette("EMP-0001", "2026-10"); err != nil || journal.Row.SiteID != "CASA" {
		t.Fatalf("own-site employee navette = %+v, %v", journal, err)
	}
	if _, err := app.SavePeriodEmployee("2026-10", casa); err != nil {
		t.Fatalf("own-site edit error = %v", err)
	}
	if err := app.SaveNavetteEntry(store.NavetteEntry{SiteID: "CASA", Month: "2026-10", EmployeeID: "EMP-0002", Day: 3, Code: "ABS"}); err == nil {
		t.Fatal("navette cell written for another site's employee")
	}
	if _, err := app.SaveNavetteBulk("CASA", "2026-10", []store.NavetteEntry{{EmployeeID: "EMP-0002", Day: 3, Code: "ABS"}}); err == nil {
		t.Fatal("navette bulk written for another site's employee")
	}
	if err := app.SaveNavetteEntry(store.NavetteEntry{SiteID: "CASA", Month: "2026-10", EmployeeID: "EMP-0001", Day: 3, Code: "ABS"}); err != nil {
		t.Fatalf("own-site navette cell error = %v", err)
	}
	leaves, err := app.ListEmployeeLeaves("")
	if err != nil || len(leaves) != 1 || leaves[0].EmployeeID != "EMP-0001" {
		t.Fatalf("site-limited leaves = %+v, %v", leaves, err)
	}
	periods, err := app.ListPeriods()
	if err != nil || periods[0].GrossCentimes != 0 {
		t.Fatalf("site-limited user sees company-wide gross: %+v, %v", periods, err)
	}
}

// hasWarning reports whether the issues carry a (non-blocking) warning on field.
func hasWarning(issues []payroll.ValidationIssue, field string) bool {
	for _, issue := range issues {
		if issue.Field == field && issue.Severity == payroll.SeverityWarning {
			return true
		}
	}
	return false
}

// Warn, never block: a wrong RIB key is surfaced but the record still saves (the
// transfer will be fixed; it was a hard refusal before the 2026 model change).
func TestSaveEmployeeWarnsOnBadRIBKey(t *testing.T) {
	t.Parallel()
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456",
		RIB: "011780000012345678901297", DaysWorked: 26, GrossCentimes: 800_000}
	_, warnings, err := prepareEmployeeForSave("", employee)
	if err != nil {
		t.Fatalf("bad RIB key must not block the save: %v", err)
	}
	if !hasWarning(warnings, "rib") {
		t.Fatalf("bad RIB key must surface a warning: %+v", warnings)
	}
	employee.RIB = "011780000012345678901296"
	if _, warnings, err := prepareEmployeeForSave("", employee); err != nil || hasWarning(warnings, "rib") {
		t.Fatalf("valid RIB: err = %v, warnings = %+v", err, warnings)
	}
}

func TestSaveEmployeeAcceptsAnyNineDigitCNSS(t *testing.T) {
	t.Parallel()
	employee := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456789", DaysWorked: 26, GrossCentimes: 800_000, PaymentMethod: "Espèces"}
	if _, _, err := prepareEmployeeForSave("", employee); err != nil {
		t.Fatalf("9-digit CNSS or missing RIB (cash) refused: %v", err)
	}
	// A malformed CNSS is a calculation-time (Validate) error: it still blocks.
	employee.CNSS = "1234"
	if _, _, err := prepareEmployeeForSave("", employee); err == nil || !strings.HasPrefix(err.Error(), "cnss:") {
		t.Fatalf("short CNSS error = %v, want a cnss: field error", err)
	}
}

// The plausibility checks became non-blocking warnings, and the corrupting text
// cases are sanitized in place instead of rejected.
func TestSaveSanitizesAndWarnsImplausibleData(t *testing.T) {
	t.Parallel()
	base := payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456",
		CNSS: "123456784", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000,
		HireDate: "2020-01-01", BirthDate: "1990-05-01"}
	// Six years of service in typed-gross mode: the only warning is the
	// seniority bonus (10 %) the engine does not add to a typed gross.
	if _, warnings, err := prepareEmployeeForSave("2026-10", base); err != nil || len(warnings) != 1 ||
		warnings[0].Field != "grossCentimes" || !strings.Contains(warnings[0].Message, "prime d'ancienneté (10 %, 6 ans de service)") {
		t.Fatalf("plausible employee: err = %v, warnings = %+v", err, warnings)
	}
	recent := base
	recent.HireDate = "2025-06-01" // under 2 years: no seniority bonus due, no warning
	if _, warnings, err := prepareEmployeeForSave("2026-10", recent); err != nil || len(warnings) != 0 {
		t.Fatalf("plausible employee without seniority: err = %v, warnings = %+v", err, warnings)
	}

	// Control characters are stripped and the record saves with a warning.
	control := base
	control.LastName = "Idr\x07issi"
	clean, warnings, err := prepareEmployeeForSave("2026-10", control)
	if err != nil {
		t.Fatalf("control char blocked the save: %v", err)
	}
	if clean.LastName != "Idrissi" || !hasWarning(warnings, "lastName") {
		t.Fatalf("control char not sanitized: name = %q, warnings = %+v", clean.LastName, warnings)
	}

	// Over-length text is truncated to the limit and the record saves.
	long := base
	long.LastName = strings.Repeat("A", 81)
	clean, warnings, err = prepareEmployeeForSave("2026-10", long)
	if err != nil {
		t.Fatalf("over-length name blocked the save: %v", err)
	}
	if len([]rune(clean.LastName)) != 80 || !hasWarning(warnings, "lastName") {
		t.Fatalf("name not truncated: len = %d, warnings = %+v", len([]rune(clean.LastName)), warnings)
	}

	// A worker under 15 at hire and a future hire date only warn, never block.
	for name, mutate := range map[string]func(*payroll.Employee){
		"hired at 12": func(e *payroll.Employee) { e.BirthDate = "2008-01-01" },
		"future hire": func(e *payroll.Employee) { e.HireDate = "2031-01-01" },
	} {
		employee := base
		mutate(&employee)
		if _, warnings, err := prepareEmployeeForSave("2026-10", employee); err != nil || len(warnings) == 0 {
			t.Errorf("%s: err = %v, warnings = %+v (want saved with a warning)", name, err, warnings)
		}
	}

	future := base
	future.HireDate = "2031-01-01"
	if _, _, err := prepareEmployeeForSave("", future); err != nil {
		t.Errorf("master record with a future hire date (onboarding) rejected: %v", err)
	}
}

func TestAnnualSummaryCSVPreventsFormulaInjection(t *testing.T) {
	t.Parallel()
	content, err := buildAnnualSummaryCSV([]store.AnnualRow{{EmployeeID: "E1", LastName: `=HYPERLINK("http://x")`,
		FirstName: "@SUM(1)", CIN: "AB1", Address: "+212 rue"}})
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	for _, raw := range []string{";=HYPERLINK", ";@SUM", ";+212"} {
		if strings.Contains(text, raw) {
			t.Fatalf("formula cell %q written unescaped:\n%s", raw, text)
		}
	}
}
