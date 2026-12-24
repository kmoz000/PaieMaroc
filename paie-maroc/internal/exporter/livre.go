package exporter

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// FormatLivrePaie is the monthly "Livre de paie — ventilation par salarié" (rubrics × employees).
const FormatLivrePaie Format = "livre"

type livreLine struct {
	code  string
	label string
	value func(payroll.Result) int64
	days  bool
	bold  bool
}

func livreLines() []livreLine {
	return []livreLine{
		{"10", "Jours travaillés", func(r payroll.Result) int64 { return int64(r.Employee.DaysWorkedHalves()) * 50 }, true, false},
		{"30", "Salaire de base", func(r payroll.Result) int64 {
			if r.BaseProrated > 0 {
				return r.BaseProrated
			}
			// Employee.ExemptCentimes already includes the exempt gain items.
			return r.Employee.GrossCentimes - r.Employee.ExemptCentimes - r.TaxableGains
		}, false, false},
		{"100", "Heures supplémentaires", func(r payroll.Result) int64 { return r.OvertimePay }, false, false},
		{"200", "Prime d'ancienneté", func(r payroll.Result) int64 { return r.SeniorityBonus }, false, false},
		{"300", "Primes et gains imposables", func(r payroll.Result) int64 { return r.TaxableGains }, false, false},
		{"5010", "Indemnités exonérées", func(r payroll.Result) int64 { return r.Employee.ExemptCentimes }, false, false},
		{"", "Total Brut", func(r payroll.Result) int64 { return r.Employee.GrossCentimes }, false, true},
		{"7010", "Cotisation CNSS", func(r payroll.Result) int64 { return r.EmployeeCNSS }, false, false},
		{"7020", "Cotisation AMO", func(r payroll.Result) int64 { return r.EmployeeAMO }, false, false},
		{"7030", "Cotisation CIMR", func(r payroll.Result) int64 { return r.EmployeeCIMR }, false, false},
		{"7040", "Mutuelle", func(r payroll.Result) int64 { return r.MutuelleEmployee }, false, false},
		{"7950", "Frais professionnels", func(r payroll.Result) int64 { return r.ProfessionalExpense }, false, false},
		{"", "Total Cotisations", func(r payroll.Result) int64 {
			return r.EmployeeCNSS + r.EmployeeAMO + r.EmployeeCIMR + r.MutuelleEmployee
		}, false, true},
		{"", "Net imposable", func(r payroll.Result) int64 { return r.NetTaxable }, false, false},
		{"90510", "Déduction charges de famille", func(r payroll.Result) int64 { return r.FamilyRelief }, false, false},
		{"8010", "Prélèvement IGR", func(r payroll.Result) int64 { return r.IncomeTax }, false, false},
		{"9000", "Avance sur salaire", func(r payroll.Result) int64 { return r.Employee.AdvanceCentimes }, false, false},
		{"9100", "Retenues diverses", func(r payroll.Result) int64 { return r.OtherDeductions }, false, false},
		{"90540", "Net à payer", func(r payroll.Result) int64 { return r.NetPay }, false, true},
		{"", "Cotisation CNSS patronale", func(r payroll.Result) int64 { return r.EmployerCNSS }, false, false},
		{"", "Allocations familiales", func(r payroll.Result) int64 { return r.FamilyAllowance }, false, false},
		{"", "Taxe formation professionnelle", func(r payroll.Result) int64 { return r.TrainingTax }, false, false},
		{"", "AMO patronale", func(r payroll.Result) int64 { return r.EmployerAMO }, false, false},
		{"", "CIMR patronale", func(r payroll.Result) int64 { return r.EmployerCIMR }, false, false},
		{"", "Mutuelle patronale", func(r payroll.Result) int64 { return r.MutuelleEmployer }, false, false},
		{"", "Cotisations patronales", func(r payroll.Result) int64 { return r.EmployerCost - r.Employee.GrossCentimes }, false, true},
		{"", "Coût total", func(r payroll.Result) int64 { return r.EmployerCost }, false, true},
	}
}

func frenchAmount(centimes int64) string {
	return strings.Replace(fmt.Sprintf("%.2f", float64(centimes)/100.0), ".", ",", 1)
}

func generateLivrePaie(request Request) (File, error) {
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF}) // Excel-friendly UTF-8
	writer := csv.NewWriter(&buf)
	writer.Comma = ';'
	writer.UseCRLF = true
	end := PeriodEndDate(request.Period, request.ExecutionAt)
	rows := request.Payroll.Rows

	write := func(record ...string) error { return writer.Write(record) }
	if err := write("Livre de paie MENSUEL", "Période du 01/"+end.Format("01/06")+" au "+end.Format("02/01/06"),
		"Société", safeSpreadsheetCell(request.Company.Name), "N° CNSS", request.Company.AffiliateCNSS); err != nil {
		return File{}, err
	}
	header := []string{"Code", "Rubrique"}
	names := []string{"", ""}
	for _, row := range rows {
		header = append(header, safeSpreadsheetCell(row.Employee.ID))
		names = append(names, safeSpreadsheetCell(strings.TrimSpace(row.Employee.LastName+" "+row.Employee.FirstName)))
	}
	header = append(header, "Total")
	names = append(names, "")
	if err := write(header...); err != nil {
		return File{}, err
	}
	if err := write(names...); err != nil {
		return File{}, err
	}
	for _, line := range livreLines() {
		record := []string{line.code, line.label}
		var total int64
		nonZero := false
		for _, row := range rows {
			value := line.value(row)
			total += value
			if value != 0 {
				nonZero = true
			}
			record = append(record, frenchAmount(value))
		}
		if !nonZero && !line.bold {
			continue
		}
		record = append(record, frenchAmount(total))
		if err := write(record...); err != nil {
			return File{}, err
		}
	}
	if err := write("", "Nombre de salariés", fmt.Sprint(len(rows))); err != nil {
		return File{}, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("livre de paie: %w", err)
	}
	return File{
		Name:          fmt.Sprintf("LIVRE_PAIE_%s.csv", strings.ReplaceAll(request.Period, "-", "")),
		MediaType:     "text/csv; charset=utf-8",
		Content:       buf.Bytes(),
		RecordCount:   len(rows),
		TotalCentimes: request.Payroll.GrossTotalCentimes,
		Contract:      "Livre de paie mensuel — ventilation par salarié (rubriques × salariés)",
	}, nil
}
