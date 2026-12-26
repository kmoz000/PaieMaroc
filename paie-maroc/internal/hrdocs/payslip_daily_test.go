package hrdocs

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// testdata/payslip-lines-daily.json pins the lines of an employee paid by
// the day (« Salaire journalier »: days × rate) shared with
// frontend/src/payslip.tsx (payslip-fixture.test.ts). Regenerate with
// UPDATE_FIXTURES=1.
func TestPayslipLinesDailyMatchSharedFixture(t *testing.T) {
	path := "testdata/payslip-lines-daily.json"
	if os.Getenv("UPDATE_FIXTURES") == "1" {
		e := payroll.Employee{ID: "00078", FirstName: "Nadia", LastName: "Idrissi", CIN: "BK654322", CNSS: "123456780",
			PaymentMethod: "Espèces", Period: "2026-11", HireDate: "2020-03-01", DaysWorked: 21, HalfDay: true,
			DailyPaid: true, DailyRateCentimes: 15_000, OvertimeHours25: 4}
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
	if first := lines[0]; first.Label != "Salaire journalier" || first.Number != "21,50" || first.Rate != "150,00" || first.Gain != 322_500 {
		t.Fatalf("daily line = %+v", first)
	}
	checkIdentity(t, fixture)
}
