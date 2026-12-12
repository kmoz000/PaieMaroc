package hrdocs_test

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestRenderDocuments(t *testing.T) {
	t.Parallel()
	employee := payroll.Employee{ID: "00085", FirstName: "Majda", LastName: "Mrhaimimi", CIN: "JM53498",
		Gender: "F", HireDate: "2019-01-01", JobTitle: "Comptable", CNSS: "123453128"}
	company := hrdocs.Company{Name: "RSC_MAROC", City: "Agadir", AffiliateCNSS: "6389401"}
	for _, kind := range []string{hrdocs.KindAttestationTravail, hrdocs.KindAttestationSalaire, hrdocs.KindCertificatTravail, hrdocs.KindSoldeToutCompte} {
		request := hrdocs.Request{Kind: kind, Company: company, Employee: employee, IssueDate: "2026-12-11",
			ExitDate: "2026-12-31", MonthlyGross: 600_000, MonthlyNet: 540_000,
			STC: &hrdocs.STCInput{Reason: hrdocs.ReasonDismissal, MonthlyGrossCentimes: 600_000, DaysWorkedLastMonth: 26}}
		doc, err := hrdocs.Render(request)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		for _, want := range []string{"MRHAIMIMI", "RSC_MAROC", "Madame", "11 décembre 2026", "Agadir"} {
			if !strings.Contains(doc.HTML, want) {
				t.Errorf("%s: missing %q", kind, want)
			}
		}
	}
	doc, _ := hrdocs.Render(hrdocs.Request{Kind: hrdocs.KindAttestationSalaire, Company: company, Employee: employee, MonthlyGross: 1_234_567, MonthlyNet: 1})
	if !strings.Contains(doc.HTML, "12 345,67 MAD") {
		t.Errorf("amount formatting missing in salary attestation")
	}
	if _, err := hrdocs.Render(hrdocs.Request{Kind: hrdocs.KindCertificatTravail, Company: company, Employee: employee}); err == nil {
		t.Error("certificat without exit date must fail")
	}
	employee.LastName = "<script>"
	doc, _ = hrdocs.Render(hrdocs.Request{Kind: hrdocs.KindAttestationTravail, Company: company, Employee: employee})
	if strings.Contains(doc.HTML, "<SCRIPT>") {
		t.Error("employee data must be HTML-escaped")
	}
}
