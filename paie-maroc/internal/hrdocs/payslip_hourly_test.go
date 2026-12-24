package hrdocs

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// testdata/payslip-lines-hourly.json pins the lines of an hourly employee
// (« Salaire horaire »: hours × rate) shared with frontend/src/payslip.tsx
// (payslip-fixture.test.ts). Regenerate with UPDATE_FIXTURES=1.
func TestPayslipLinesHourlyMatchSharedFixture(t *testing.T) {
	path := "testdata/payslip-lines-hourly.json"
	if os.Getenv("UPDATE_FIXTURES") == "1" {
		e := payroll.Employee{ID: "00077", FirstName: "Sara", LastName: "Amrani", CIN: "BK654321", CNSS: "123456789",
			PaymentMethod: "Espèces", BankName: "CIH Bank", RIB: "230780000012345678907408",
			Period: "2026-11", HireDate: "2024-03-01", DaysWorked: 22, HalfDay: true, HourlyPaid: true,
			HourlyRateCentimes: 2_050, HoursWorked: 162.5, OvertimeHours25: 4}
		row, err := payroll.Calculate(e)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.MarshalIndent(payslipFixture{Row: row, Lines: PayslipLines(row), Name: PayslipName(row.Employee), Identity: PayslipIdentity(row.Employee)}, "", "  ")
		if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture payslipFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	lines := PayslipLines(fixture.Row)
	if !reflect.DeepEqual(lines, fixture.Lines) {
		t.Fatalf("lines drifted from the fixture:\n got %+v\nwant %+v", lines, fixture.Lines)
	}
	if first := lines[0]; first.Label != "Salaire horaire" || first.Number != "162,50" || first.Rate != "20,50" || first.Gain != 333_125 {
		t.Fatalf("hourly line = %+v", first)
	}
	checkIdentity(t, fixture)
}

// Half days print on the base line and in the period cumuls (25,50).
func TestPayslipHalfDayNumber(t *testing.T) {
	row, err := payroll.Calculate(payroll.Employee{ID: "1", FirstName: "A", LastName: "B", Period: "2026-11",
		BaseSalaryCentimes: 520_000, DaysWorked: 25, HalfDay: true})
	if err != nil {
		t.Fatal(err)
	}
	if line := PayslipLines(row)[0]; line.Number != "25,50" || line.Gain != 510_000 {
		t.Fatalf("base line = %+v", line)
	}
}

// The « Année » cumul row keeps the half days of the year.
func TestPayslipYearCumulHalfDays(t *testing.T) {
	row, err := payroll.Calculate(payroll.Employee{ID: "1", FirstName: "A", LastName: "B", Period: "2026-11",
		BaseSalaryCentimes: 520_000, DaysWorked: 25, HalfDay: true})
	if err != nil {
		t.Fatal(err)
	}
	view := ViewOf(Payslip{Period: "2026-11", Row: row, Cumuls: &PayslipCumuls{DaysWorked: 280.5}})
	if len(view.Cumuls) != 2 || view.Cumuls[0].Days != 25.5 || view.Cumuls[1].Days != 280.5 {
		t.Fatalf("cumul rows = %+v", view.Cumuls)
	}
}
