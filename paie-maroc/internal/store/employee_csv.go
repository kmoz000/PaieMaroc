package store

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// EmployeeCSVHeader is the register export header. It is readable back by
// ImportCSV (csvColumnKey maps every label to its import key), so an export
// can be edited in Excel and re-imported.
var EmployeeCSVHeader = []string{
	"Matricule", "Prénom", "Nom", "CIN", "CNSS", "RIB", "Jours", "Personnes à charge",
	"Salaire brut MAD", "Exonéré MAD", "Avance MAD",
	"Ville", "Nationalité", "Type pièce", "N° pièce", "Expiration pièce",
	"Catégorie", "Centre de coût", "Site", "Date de sortie", "Motif de sortie",
	"Taux horaire MAD", "Taux journalier MAD", "Date d'embauche",
}

func csvAmount(centimes int64) string {
	sign := ""
	if centimes < 0 {
		sign, centimes = "-", -centimes
	}
	return fmt.Sprintf("%s%d,%02d", sign, centimes/100, centimes%100)
}

// hourlyRateCSV is the « Taux horaire MAD » cell: empty unless paid by the hour.
func hourlyRateCSV(e payroll.Employee) string {
	if !e.HourlyPaid || e.HourlyRateCentimes <= 0 {
		return ""
	}
	return csvAmount(e.HourlyRateCentimes)
}

// dailyRateCSV is the « Taux journalier MAD » cell: empty unless paid by the day.
func dailyRateCSV(e payroll.Employee) string {
	if !e.DailyPaid || e.DailyRateCentimes <= 0 {
		return ""
	}
	return csvAmount(e.DailyRateCentimes)
}

// csvText neutralises spreadsheet formulas in free text (=, +, -, @).
func csvText(value string) string {
	value = strings.TrimSpace(value)
	if value != "" && strings.ContainsRune("=+-@", rune(value[0])) {
		return "'" + value
	}
	return value
}

// WriteEmployeesCSV writes the employee register of the given sites (nil =
// every site) as a semicolon CSV with a UTF-8 BOM (Excel FR). It returns the
// number of employees written.
func (store *Store) WriteEmployeesCSV(ctx context.Context, output io.Writer, sites []string) (int, error) {
	if _, err := output.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		return 0, err
	}
	writer := csv.NewWriter(output)
	writer.Comma = ';'
	writer.UseCRLF = true
	if err := writer.Write(EmployeeCSVHeader); err != nil {
		return 0, err
	}
	count, cursor := 0, ""
	for {
		page, err := store.ListInSites(ctx, cursor, "", maxPageSize, sites)
		if err != nil {
			return count, err
		}
		for _, e := range page.Items {
			record := []string{
				e.ID, csvText(e.FirstName), csvText(e.LastName), e.CIN, e.CNSS, e.RIB,
				strconv.Itoa(e.DaysWorked), strconv.Itoa(e.Dependants),
				csvAmount(e.GrossCentimes), csvAmount(e.ExemptCentimes), csvAmount(e.AdvanceCentimes),
				csvText(e.City), csvText(e.Nationality), e.IDDocType, e.IDDocNumber, e.IDDocExpiry,
				csvText(e.Category), csvText(e.CostCenter), e.SiteID, e.ExitDate, e.ExitReason,
				hourlyRateCSV(e), dailyRateCSV(e), e.HireDate,
			}
			if err := writer.Write(record); err != nil {
				return count, err
			}
			count++
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	writer.Flush()
	return count, writer.Error()
}
