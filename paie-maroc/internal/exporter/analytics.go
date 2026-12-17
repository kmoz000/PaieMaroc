package exporter

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// FormatAnalytics is the per-site / per-period payroll summary. It is produced
// by GenerateAnalytics, not by Generate: it carries no beneficiary rows and so
// needs neither a RIB nor an execution date.
const FormatAnalytics Format = "analytics"

// AnalyticsRow is one (period, site) aggregate of a payroll analytics export.
// Amounts are in centimes.
type AnalyticsRow struct {
	Period          string `json:"period"`
	Site            string `json:"site"`
	Headcount       int    `json:"headcount"`
	Gross           int64  `json:"gross"`
	EmployeeSocial  int64  `json:"employeeSocial"`
	IncomeTax       int64  `json:"incomeTax"`
	Deductions      int64  `json:"deductions"` // brut - net, so the row reconciles
	Net             int64  `json:"net"`
	TransferNet     int64  `json:"transferNet"`
	CashNet         int64  `json:"cashNet"`
	EmployerCharges int64  `json:"employerCharges"`
	EmployerCost    int64  `json:"employerCost"`
}

// GenerateAnalytics renders the per-site / per-period payroll summary as an
// Excel-friendly CSV (BOM, ";", CRLF, comma decimals), following the same
// convention as the annual statement. The final TOTAL line sums the amounts but
// leaves the headcount blank: an employee may appear in several periods, so a
// summed headcount would overcount people.
func GenerateAnalytics(companyName string, rows []AnalyticsRow) (File, error) {
	if len(rows) == 0 {
		return File{}, errors.New("aucune paie à synthétiser dans cette sélection")
	}
	var buffer bytes.Buffer
	buffer.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(&buffer)
	writer.Comma = ';'
	writer.UseCRLF = true
	amount := func(centimes int64) string {
		return strings.Replace(fmt.Sprintf("%.2f", float64(centimes)/100), ".", ",", 1)
	}
	if err := writer.Write([]string{
		"Entreprise", "Période", "Site", "Effectif", "Brut", "Cotisations salariales", "IR retenu",
		"Total retenues", "Net à payer", "Net virement", "Net espèces/chèque", "Charges patronales", "Coût employeur",
	}); err != nil {
		return File{}, fmt.Errorf("écriture entête synthèse: %w", err)
	}
	var total AnalyticsRow
	minPeriod, maxPeriod := rows[0].Period, rows[0].Period
	for _, row := range rows {
		if err := writer.Write([]string{
			safeSpreadsheetCell(companyName),
			row.Period,
			safeSpreadsheetCell(row.Site),
			strconv.Itoa(row.Headcount),
			amount(row.Gross),
			amount(row.EmployeeSocial),
			amount(row.IncomeTax),
			amount(row.Deductions),
			amount(row.Net),
			amount(row.TransferNet),
			amount(row.CashNet),
			amount(row.EmployerCharges),
			amount(row.EmployerCost),
		}); err != nil {
			return File{}, fmt.Errorf("écriture ligne synthèse: %w", err)
		}
		total.Gross += row.Gross
		total.EmployeeSocial += row.EmployeeSocial
		total.IncomeTax += row.IncomeTax
		total.Deductions += row.Deductions
		total.Net += row.Net
		total.TransferNet += row.TransferNet
		total.CashNet += row.CashNet
		total.EmployerCharges += row.EmployerCharges
		total.EmployerCost += row.EmployerCost
		if row.Period < minPeriod {
			minPeriod = row.Period
		}
		if row.Period > maxPeriod {
			maxPeriod = row.Period
		}
	}
	if err := writer.Write([]string{
		"TOTAL", "", "", "",
		amount(total.Gross),
		amount(total.EmployeeSocial),
		amount(total.IncomeTax),
		amount(total.Deductions),
		amount(total.Net),
		amount(total.TransferNet),
		amount(total.CashNet),
		amount(total.EmployerCharges),
		amount(total.EmployerCost),
	}); err != nil {
		return File{}, fmt.Errorf("écriture total synthèse: %w", err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return File{}, fmt.Errorf("finalisation synthèse: %w", err)
	}
	span := minPeriod
	if maxPeriod != minPeriod {
		span = minPeriod + "_" + maxPeriod
	}
	return File{
		Name:          "SYNTHESE_PAIE_" + span + ".csv",
		MediaType:     "text/csv; charset=utf-8",
		Content:       buffer.Bytes(),
		RecordCount:   len(rows),
		TotalCentimes: total.Net,
		Contract:      "Synthèse analytique — totaux par site et par période (MAD)",
	}, nil
}
