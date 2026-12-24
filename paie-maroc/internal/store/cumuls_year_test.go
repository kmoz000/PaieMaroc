package store_test

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The payslip « Année » row: every column is the sum of the months of the
// same year up to the period (charges salariales, base CNSS, IGR, déduction
// pour charges de famille and days included), and a later year starts again.
func TestEmployeeCumulsSumEveryColumnOverTheYear(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	ctx := context.Background()
	employee := validEmployee("EMP-001", "168764720")
	employee.Dependants = 2 // IR and family relief both above zero; CNSS base capped below gross
	if err := database.Upsert(ctx, employee); err != nil {
		t.Fatal(err)
	}
	for i, period := range []string{"2025-12", "2026-01", "2026-02", "2026-03"} {
		input := store.CreatePeriodInput{Period: period}
		if i > 0 {
			input.CopyFrom = []string{"2025-12", "2026-01", "2026-02"}[i-1]
		}
		if _, err := database.CreatePeriod(ctx, input); err != nil {
			t.Fatal(err)
		}
	}
	month, err := database.EmployeeCumuls(ctx, "2026-01", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	employee.Period = "2026-01"
	row, err := payroll.Calculate(employee)
	if err != nil {
		t.Fatal(err)
	}
	want := store.Cumuls{Year: "2026", Months: 1, Gross: row.Employee.GrossCentimes, NetTaxable: row.NetTaxable,
		EmployeeSocial: row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee,
		CNSSBase:       min(row.TaxableGross, 600_000), IncomeTax: row.IncomeTax, FamilyRelief: row.FamilyRelief,
		DaysWorked: float64(row.Employee.DaysWorked), NetPay: row.NetPay, EmployerCharges: row.EmployerCost - row.Employee.GrossCentimes}
	if month != want {
		t.Fatalf("one month = %+v, want %+v", month, want)
	}
	if want.IncomeTax == 0 || want.FamilyRelief == 0 || want.CNSSBase == want.Gross || want.EmployeeSocial == 0 {
		t.Fatalf("fixture must exercise every column: %+v", want)
	}
	year, err := database.EmployeeCumuls(ctx, "2026-03", "EMP-001")
	if err != nil {
		t.Fatal(err)
	}
	three := store.Cumuls{Year: "2026", Months: 3, Gross: 3 * want.Gross, NetTaxable: 3 * want.NetTaxable, EmployeeSocial: 3 * want.EmployeeSocial,
		CNSSBase: 3 * want.CNSSBase, IncomeTax: 3 * want.IncomeTax, FamilyRelief: 3 * want.FamilyRelief, DaysWorked: 3 * want.DaysWorked,
		NetPay: 3 * want.NetPay, EmployerCharges: 3 * want.EmployerCharges}
	if year != three {
		t.Fatalf("year to date = %+v, want %+v (December 2025 excluded)", year, three)
	}
}
