package exporter_test

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestLivrePaieVentilationParSalarie(t *testing.T) {
	t.Parallel()
	employees := []payroll.Employee{
		{ID: "00002", FirstName: "Said", LastName: "Zarah", CIN: "BK654321", RIB: "022780000098765432109876",
			DaysWorked: 26, Dependants: 3, Period: "2026-10", HireDate: "2026-01-01",
			TargetNetCentimes: 350_000, AdvanceCentimes: 150_000,
			Items: []payroll.PayItem{{Code: "5010", Label: "Transport", Kind: payroll.ItemGain, AmountCentimes: 30_000}}},
		{ID: "00003", FirstName: "Salah", LastName: "El Arbaoui", CIN: "BK654322", RIB: "022780000098765432109877",
			DaysWorked: 26, GrossCentimes: 477_463, ExemptCentimes: 70_000, Period: "2026-10"},
	}
	batch, issues := payroll.CalculateBatch(employees)
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	file, err := exporter.Generate(exporter.Request{
		Format: exporter.FormatLivrePaie, Payroll: batch, Period: "2026-10",
		Company:     exporter.Company{Name: "SEVEN_WAVES", AffiliateCNSS: "6389401", RIB: "011780000000000000000123", Participant: "011"},
		ExecutionAt: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(file.Content, []byte{0xEF, 0xBB, 0xBF})))
	r.Comma = ';'
	r.FieldsPerRecord = -1
	records, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	byLabel := map[string][]string{}
	for _, record := range records {
		if len(record) > 1 {
			byLabel[record[1]] = record
		}
	}
	if !strings.Contains(records[0][1], "31/10/26") {
		t.Errorf("period header = %v", records[0])
	}
	if got := byLabel["Salaire de base"]; got == nil || got[2] != "3431,27" {
		t.Errorf("salaire de base row = %v", got)
	}
	if got := byLabel["Net à payer"]; got == nil || got[2] != "2000,00" {
		t.Errorf("net row = %v", got)
	}
	if got := byLabel["Avance sur salaire"]; got == nil || got[4] != "1500,00" {
		t.Errorf("advance total = %v", got)
	}
}
