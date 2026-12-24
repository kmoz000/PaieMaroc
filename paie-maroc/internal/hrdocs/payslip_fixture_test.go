package hrdocs

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// testdata/payslip-lines.json pins the payslip rubric lines shared by the Go
// PDF (PayslipLines) and the on-screen payslip (frontend/src/payslip.tsx,
// checked by payslip-fixture.test.ts). Regenerate with UPDATE_FIXTURES=1.
type payslipFixture struct {
	Row      payroll.Result `json:"row"`
	Lines    []PayslipLine  `json:"lines"`
	Name     string         `json:"name"`
	Identity []PayslipField `json:"identity"`
}

// checkIdentity pins the employee band and identity grid of the fixture.
func checkIdentity(t *testing.T, fixture payslipFixture) {
	t.Helper()
	if got := PayslipName(fixture.Row.Employee); got != fixture.Name {
		t.Fatalf("name = %q, want %q", got, fixture.Name)
	}
	if got := PayslipIdentity(fixture.Row.Employee); !reflect.DeepEqual(got, fixture.Identity) {
		t.Fatalf("identity drifted from the fixture:\n got %+v\nwant %+v", got, fixture.Identity)
	}
}

func TestPayslipLinesMatchSharedFixture(t *testing.T) {
	path := "testdata/payslip-lines.json"
	if os.Getenv("UPDATE_FIXTURES") == "1" {
		e := payroll.Employee{ID: "00042", FirstName: "Omar", LastName: "Haddad", CIN: "BK123456", CNSS: "123456789", RIB: "011780000012345678901234",
			Gender: "M", PaymentMethod: "Virement", BankName: "Attijariwafa bank", MutuelleNumber: "MU-20481", CIMRNumber: "0",
			Period: "2026-11", HireDate: "2012-03-01", DaysWorked: 26, Dependants: 3, BaseSalaryCentimes: 1_200_000, OvertimeHours25: 6,
			CIMRRateBP: 600, MutuelleEmployeeCentimes: 15_000, MutuelleEmployerCentimes: 15_000, AdvanceCentimes: 50_000,
			Items: []payroll.PayItem{{Code: "2100", Label: "Prime de rendement", Kind: "gain", AmountCentimes: 80_000, Taxable: true},
				{Code: "5020", Label: "Indemnité de panier", Kind: "gain", AmountCentimes: 30_000},
				{Code: "9100", Label: "Prêt logement", Kind: "deduction", AmountCentimes: 40_000}}}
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
	if got := PayslipLines(fixture.Row); !reflect.DeepEqual(got, fixture.Lines) {
		t.Fatalf("lines drifted from the fixture:\n got %+v\nwant %+v", got, fixture.Lines)
	}
	checkIdentity(t, fixture)
}
