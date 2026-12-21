package exporter_test

import (
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestGenerateSIMT500(t *testing.T) {
	t.Parallel()

	file, err := exporter.Generate(validRequest(exporter.FormatSIMT500))
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(file.Content), "\r\n"), "\r\n")
	if len(lines) != 4 {
		t.Fatalf("line count = %d, want 4", len(lines))
	}
	for index, line := range lines {
		if len(line) != 500 {
			t.Errorf("line %d length = %d, want 500", index+1, len(line))
		}
	}
	if !strings.HasPrefix(lines[0], "1000000000000000701120261010091500MAD232") {
		t.Errorf("unexpected header prefix: %q", lines[0][:40])
	}
	if got := lines[3][:27]; got != "110000200000000000001211500" {
		t.Errorf("footer control fields = %q", got)
	}
}

func TestGenerateCSVPreventsFormulaInjection(t *testing.T) {
	t.Parallel()

	request := validRequest(exporter.FormatCSV)
	request.Payroll.Rows[0].Employee.FirstName = "=cmd"
	file, err := exporter.Generate(request)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if !strings.Contains(string(file.Content), "'=cmd") {
		t.Fatal("expected formula-like employee name to be escaped")
	}
}

func TestGenerateISO20022IsWellFormed(t *testing.T) {
	t.Parallel()

	file, err := exporter.Generate(validRequest(exporter.FormatISO20022))
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	var value any
	if err := xml.Unmarshal(file.Content, &value); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	if !strings.Contains(string(file.Content), "12115.00") {
		t.Fatal("control sum missing")
	}
}

func TestGenerateRejectsControlTotalMismatch(t *testing.T) {
	t.Parallel()

	request := validRequest(exporter.FormatSIMT500)
	request.Payroll.NetTotalCentimes++
	_, err := exporter.Generate(request)
	if err == nil {
		t.Fatal("Generate() error = nil, want control total error")
	}
}

func validRequest(format exporter.Format) exporter.Request {
	rows := []payroll.Result{
		{
			Employee: payroll.Employee{
				ID: "EMP-001", FirstName: "Amine", LastName: "Alaoui", CNSS: "168764720",
				CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 700_000,
			},
			NetPay: 621_500,
		},
		{
			Employee: payroll.Employee{
				ID: "EMP-002", FirstName: "Sara", LastName: "Bennani", CNSS: "213456785",
				CIN: "BE654321", RIB: "022780000098765432109887", DaysWorked: 26, GrossCentimes: 700_000,
			},
			NetPay: 590_000,
		},
	}
	return exporter.Request{
		Format: format,
		Company: exporter.Company{
			Name: "Atlas Conseil", AffiliateCNSS: "1234567", RIB: "011780000000000000000150", Participant: "011",
		},
		Payroll:     payroll.BatchResult{Rows: rows, NetTotalCentimes: 1_211_500, GrossTotalCentimes: 1_400_000},
		Period:      "2026-10",
		ExecutionAt: time.Date(2026, 10, 10, 9, 15, 0, 0, time.UTC),
		BatchNumber: 7,
	}
}

func TestBankTransferSkipsZeroNetEmployees(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatISO20022} {
		request := validRequest(format)
		request.Payroll.Rows[1].NetPay = 0 // advance = net
		request.Payroll.NetTotalCentimes = request.Payroll.Rows[0].NetPay
		file, err := exporter.Generate(request)
		if err != nil {
			t.Fatalf("%s: zero-net employee blocked the transfer file: %v", format, err)
		}
		if file.RecordCount != 1 || file.TotalCentimes != 621_500 {
			t.Fatalf("%s: records=%d total=%d, want 1 / 621500", format, file.RecordCount, file.TotalCentimes)
		}
	}
}

// Cash (Espèces) and cheque employees are paid outside the transfer file; the
// control total is the sum of the transfers kept.
func TestBankTransferLeavesOutCashAndCheque(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatISO20022} {
		for _, method := range []string{"Espèces", "Chèque"} {
			request := validRequest(format)
			request.Payroll.Rows[1].Employee.PaymentMethod = method
			request.Payroll.Rows[1].Employee.RIB = "" // no RIB needed
			file, err := exporter.Generate(request)
			if err != nil {
				t.Fatalf("%s/%s: %v", format, method, err)
			}
			if file.TotalCentimes != 621_500 {
				t.Fatalf("%s/%s: total %d", format, method, file.TotalCentimes)
			}
			if strings.Contains(string(file.Content), "BENNANI") || strings.Contains(string(file.Content), "Bennani") {
				t.Fatalf("%s/%s: cash employee in the transfer file", format, method)
			}
		}
	}
}

// Only cash employees: a clear message instead of an empty file.
func TestBankTransferWithOnlyCashEmployees(t *testing.T) {
	t.Parallel()
	request := validRequest(exporter.FormatSIMT500)
	for i := range request.Payroll.Rows {
		request.Payroll.Rows[i].Employee.PaymentMethod = "Espèces"
	}
	if _, err := exporter.Generate(request); err == nil || !strings.Contains(err.Error(), "aucun salarié payé par virement") {
		t.Fatalf("error = %v", err)
	}
}

// A transfer employee without a RIB is left out with a warning; the others
// are still paid. Only when nobody is left is the export refused, naming them.
func TestBankTransferSkipsMissingRIBWithWarnings(t *testing.T) {
	t.Parallel()
	for _, format := range []exporter.Format{exporter.FormatSIMT500, exporter.FormatISO20022} {
		request := validRequest(format)
		request.Payroll.Rows[0].Employee.RIB = ""
		file, err := exporter.Generate(request)
		if err != nil {
			t.Fatalf("%s: one missing RIB blocked the file: %v", format, err)
		}
		if file.RecordCount != 1 || file.TotalCentimes != 590_000 {
			t.Fatalf("%s: records=%d total=%d, want 1 / 590000", format, file.RecordCount, file.TotalCentimes)
		}
		if len(file.Warnings) != 1 || file.Warnings[0].EmployeeID != "EMP-001" || file.Warnings[0].Field != "rib" || file.Warnings[0].Action != exporter.ActionExcluded {
			t.Fatalf("%s: warnings = %+v", format, file.Warnings)
		}

		request = validRequest(format)
		request.Payroll.Rows[0].Employee.RIB = ""
		request.Payroll.Rows[1].Employee.RIB = "1234"
		file, err = exporter.Generate(request)
		if err == nil {
			t.Fatalf("%s: a file with no transfer line was produced", format)
		}
		for _, want := range []string{"EMP-001", "EMP-002", "Espèces"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q misses %q", format, err, want)
			}
		}
		if len(file.Warnings) != 2 {
			t.Errorf("%s: warnings = %+v", format, file.Warnings)
		}
	}
}
