package main

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestHRDocumentAndPayslipPDFBindings(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "ATLAS SARL", City: "Rabat"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveLetterhead(hrdocs.Letterhead{Tagline: "Conseil", OnPayslips: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	for _, e := range []payroll.Employee{
		{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784", RIB: "011780000012345678901296",
			DaysWorked: 26, GrossCentimes: 800_000, HireDate: "2018-02-01", JobTitle: "Comptable"},
		{ID: "EMP-0002", FirstName: "Omar", LastName: "Haddad", CIN: "BK654321", CNSS: "", RIB: "011780000012345678909929",
			DaysWorked: 24, HireDate: "2009-05-01", BaseSalaryCentimes: 700_000, OvertimeHours25: 4, Dependants: 2,
			Items: []payroll.PayItem{{Code: "2100", Label: "Prime", Kind: "gain", AmountCentimes: 50_000, Taxable: true}}},
	} {
		if _, err := app.SaveEmployee(e); err != nil {
			t.Fatal(err)
		}
		if _, err := app.SavePeriodEmployee("2026-10", e); err != nil {
			t.Fatal(err)
		}
	}
	file, err := app.RenderHRDocumentPDF(HRDocumentInput{Kind: hrdocs.KindAttestationTravail, EmployeeID: "EMP-0001", IssueDate: "2026-12-12", SignatoryName: "Karim"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := base64.StdEncoding.DecodeString(file.PDFBase64)
	if !bytes.HasPrefix(data, []byte("%PDF-")) || file.Pages != 1 || file.Name != "Attestation_travail_IDRISSI_Nadia_2026-12-12.pdf" {
		t.Fatalf("file = %s, %d pages, %d bytes", file.Name, file.Pages, len(data))
	}
	batch, err := app.RenderPayslipsPDF(PayslipExportRequest{Period: "2026-10"})
	if err != nil {
		t.Fatal(err)
	}
	if batch.Pages != 2 || batch.Name != "Bulletins_de_paie_2026-10.pdf" {
		t.Fatalf("batch = %s, %d pages", batch.Name, batch.Pages)
	}
	single, err := app.RenderPayslipsPDF(PayslipExportRequest{Period: "2026-10", EmployeeIDs: []string{"EMP-0002"}})
	if err != nil || single.Pages != 1 || single.Name != "Bulletin_2026-10_HADDAD_Omar.pdf" {
		t.Fatalf("single = %+v, %v", single.Name, err)
	}
	// The PDF figures must equal what the payroll screen shows (ListPeriodEmployees → CalculatePayroll).
	page, err := app.ListPeriodEmployees("2026-10", "", "", 50)
	if err != nil {
		t.Fatal(err)
	}
	screen, err := app.CalculatePayroll(page.Items)
	if err != nil {
		t.Fatal(err)
	}
	slips, _, _, err := app.payslips(PayslipExportRequest{Period: "2026-10"})
	if err != nil || len(slips) != len(screen.Rows) {
		t.Fatalf("slips = %d, %v", len(slips), err)
	}
	for i, slip := range slips {
		want := screen.Rows[i]
		if slip.Row.NetPay != want.NetPay || slip.Row.Employee.GrossCentimes != want.Employee.GrossCentimes || slip.Row.IncomeTax != want.IncomeTax ||
			slip.Row.SeniorityBonus != want.SeniorityBonus || !reflect.DeepEqual(hrdocs.PayslipLines(slip.Row), hrdocs.PayslipLines(want)) {
			t.Errorf("%s: PDF row differs from the screen: net %d vs %d, seniority %d vs %d", want.Employee.ID, slip.Row.NetPay, want.NetPay, slip.Row.SeniorityBonus, want.SeniorityBonus)
		}
	}
	if screen.Rows[1].SeniorityBonus == 0 {
		t.Error("fixture must exercise seniority")
	}
	if _, err := app.RenderPayslipsPDF(PayslipExportRequest{Period: "2026-10", EmployeeIDs: []string{"NOPE"}}); err == nil {
		t.Fatal("unknown employee must fail")
	}
}
