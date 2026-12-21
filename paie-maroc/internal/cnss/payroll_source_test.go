package cnss

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestPayrollSourceInfersExistingEmployeesAndEntrants(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{
		{ID: "EMP-001", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720", DaysWorked: 26, GrossCentimes: 800_000},
		{ID: "EMP-002", FirstName: "Sara", LastName: "Bennani", CIN: "BE123456", DaysWorked: 20, GrossCentimes: 500_000},
	}
	source, stats, err := OpenPayrollSource(context.Background(), t.TempDir()+"/cnss.db", employeeWalker(employees))
	if err != nil {
		t.Fatalf("OpenPayrollSource() error = %v", err)
	}
	defer source.Close()
	if stats.Imported != 2 {
		t.Fatalf("Imported = %d, want 2", stats.Imported)
	}
	existing, found, err := source.Existing("168764720")
	if err != nil || !found || existing.GrossCentimes != 800_000 {
		t.Fatalf("Existing() = %+v, %v, %v", existing, found, err)
	}
	var entrants []Declaration
	if err := source.WalkEntrants(func(declaration Declaration) error {
		entrants = append(entrants, declaration)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(entrants) != 1 || entrants[0].CNSS != "000000000" || entrants[0].FullName != "Sara Bennani" {
		t.Fatalf("entrants = %+v", entrants)
	}
}

func TestPayrollSourceRejectsDuplicateCNSSDuringMatching(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{
		{ID: "EMP-001", CNSS: "168764720"},
		{ID: "EMP-002", CNSS: "168764720"},
	}
	source, _, err := OpenPayrollSource(context.Background(), t.TempDir()+"/cnss.db", employeeWalker(employees))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	// Left out with a warning (not a refusal of the whole declaration).
	declaration, found, err := source.Existing("168764720")
	if err != nil || !found || !strings.Contains(declaration.problem, "plusieurs salariés") || declaration.EmployeeID != "EMP-001, EMP-002" {
		t.Fatalf("Existing() = %+v, %v, %v", declaration, found, err)
	}
	// Both are consumed: neither becomes an entrant B04.
	if err := source.WalkEntrants(func(declaration Declaration) error {
		t.Fatalf("entrant %+v", declaration)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func employeeWalker(employees []payroll.Employee) PayrollWalker {
	return func(yield func(payroll.Employee) error) error {
		for _, employee := range employees {
			if err := yield(employee); err != nil {
				return err
			}
		}
		return nil
	}
}

func TestDeclarationOptionsFloorAndDays(t *testing.T) {
	options := DeclarationOptions{CapDays: true, MinimumMonthlyCentimes: 342_272}
	if got := options.floorSalary(200_000, 26); got != 342_272 {
		t.Fatalf("full month floor = %d", got)
	}
	if got := options.floorSalary(500_000, 26); got != 500_000 {
		t.Fatalf("salary above SMIG changed: %d", got)
	}
	if got := options.floorSalary(100_000, 13); got != 171_136 {
		t.Fatalf("half month floor = %d", got)
	}
	if got := (DeclarationOptions{}).floorSalary(100_000, 26); got != 100_000 {
		t.Fatalf("no floor changed the salary: %d", got)
	}
}

// « Plafonner à 26 jours » caps, it never raises: 20 days stay 20, 30 days
// become 26. Without the option the cap still applies (the e-BDS holds at
// most 26) but the capped employee is reported as a warning.
func TestCapDaysNeverRaisesPartialMonths(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{
		{ID: "PART", FirstName: "Sara", LastName: "Bennani", CIN: "BE123456", CNSS: "111111111", DaysWorked: 20, GrossCentimes: 500_000},
		{ID: "FULL", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "222222222", DaysWorked: 30, GrossCentimes: 800_000},
	}
	for _, capDays := range []bool{true, false} {
		source, stats, err := OpenPayrollSourceWith(context.Background(), t.TempDir()+"/cnss.db", employeeWalker(employees), DeclarationOptions{CapDays: capDays})
		if err != nil {
			t.Fatal(err)
		}
		part, _, _ := source.Existing("111111111")
		full, _, _ := source.Existing("222222222")
		source.Close()
		if part.Days != 20 {
			t.Fatalf("cap=%v: a 20-day month was declared with %d days", capDays, part.Days)
		}
		if full.Days != 26 {
			t.Fatalf("cap=%v: a 30-day month was declared with %d days, want 26", capDays, full.Days)
		}
		if capDays && len(stats.DaysCapped) != 0 {
			t.Fatalf("cap on: unexpected warning %v", stats.DaysCapped)
		}
		if !capDays && (len(stats.DaysCapped) != 1 || stats.DaysCapped[0] != "FULL") {
			t.Fatalf("cap off: warning = %v, want [FULL]", stats.DaysCapped)
		}
	}
}
