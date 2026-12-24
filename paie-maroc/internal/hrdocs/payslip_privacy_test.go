package hrdocs

import (
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
)

// The built-in payslip never prints the CIN, the birth date, the sex, the
// marital status or the full RIB: only the masked account (last 4 digits).
// Covers a full month, a part-month bulletin and a bulletin continued on a
// second page.
func TestPayslipPDFLeavesOutPersonalData(t *testing.T) {
	fill := func(s Payslip) Payslip {
		e := &s.Row.Employee
		e.CNSS, e.CIN, e.BirthDate, e.RIB, e.BankName = "987654321", "ZT918273", "1988-07-23", "011 780 0000123456789 07408", "Attijariwafa bank"
		e.PaymentMethod, e.Gender, e.MaritalStatus, e.ChildrenCount, e.Dependants = "Virement", "F", "Marié(e)", 4, 3
		e.MutuelleNumber, e.CIMRNumber = "0", ""
		return s
	}
	part := fill(slipWithItems(t, "Chraibi", 1))
	part.Slice = &PayslipSlice{StartDay: 1, EndDay: 15, Share: exporter.DayShare{Before: 0, Through: 15, Total: 30}}
	slips := []Payslip{fill(slipWithItems(t, "Alami", 2)), part, fill(slipWithItems(t, "Bennani", 70))}
	text := uncompressed(t, func() (PDF, error) { return RenderPayslipsPDF(testCompany(), Letterhead{}, slips) })
	for _, want := range []string{"987654321", "Attijariwafa bank \x95\x95\x95\x95 7408", "Mme ", "Nb déductions"} {
		if !strings.Contains(text, want) {
			t.Errorf("payslip misses %q", want)
		}
	}
	for _, banned := range []string{"ZT918273", "23/07/88", "23/07/1988", "1988-07-23", "01178000001234567890", "0000123456789", "Marié",
		"Féminin", "Sexe", "CIN", "Date naiss", "Nb Enf", "N\xb0 Mutuelle", "N\xb0 CIMR"} {
		if strings.Contains(text, banned) {
			t.Errorf("payslip prints %q", banned)
		}
	}
}

func TestPayslipIdentityRules(t *testing.T) {
	e := testEmployee()
	e.Gender, e.LastName, e.FirstName = "", "Faraj", "Latifa"
	if got := PayslipName(e); got != "FARAJ Latifa" {
		t.Errorf("no sex: name = %q", got)
	}
	e.Gender = "M"
	if got := PayslipName(e); got != "M. FARAJ Latifa" {
		t.Errorf("male: name = %q", got)
	}
	e.PaymentMethod, e.RIB, e.BankName = "Chèque", "011780000012345678907408", "CIH"
	for _, f := range PayslipIdentity(e) {
		if f.Label == "Compte" {
			t.Errorf("cheque prints an account: %q", f.Value)
		}
	}
	e.PaymentMethod, e.RIB = "", ""
	if got := maskedAccount(e); got != "CIH" {
		t.Errorf("transfer without RIB = %q", got)
	}
	e.MutuelleNumber, e.CIMRNumber = "MU-1", "00"
	labels := map[string]string{}
	for _, f := range PayslipIdentity(e) {
		labels[f.Label] = f.Value
	}
	if labels["N° Mutuelle"] != "MU-1" {
		t.Errorf("mutuelle number missing: %v", labels)
	}
	if _, ok := labels["N° CIMR"]; ok {
		t.Errorf("CIMR number 00 printed: %v", labels)
	}
}

// An empty employer identifier is left out, never printed as a dash.
func TestPayslipCompanyIDsOmitEmpty(t *testing.T) {
	c := testCompany()
	c.AffiliateCNSS = ""
	if got := companyIDs(c); strings.Contains(got, "CNSS") || strings.Contains(got, "—") || !strings.HasPrefix(got, "ICE : ") {
		t.Errorf("ids = %q", got)
	}
	if got := companyIDs(Company{}); got != "" {
		t.Errorf("empty ids = %q", got)
	}
}
