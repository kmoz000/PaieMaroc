package store

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// NavetteImportResult summarizes a navette CSV import.
type NavetteImportResult struct {
	Rows      int      `json:"rows"`
	Cells     int      `json:"cells"`
	Unmatched []string `json:"unmatched"`
}

var navetteMonthNames = [...]string{"JANVIER", "FEVRIER", "MARS", "AVRIL", "MAI", "JUIN",
	"JUILLET", "AOUT", "SEPTEMBRE", "OCTOBRE", "NOVEMBRE", "DECEMBRE"}

var navetteLegend = []string{"P=Présent", "RCP=Récupération", "CGE=Congé", "JF=Jour férié",
	"REPO=Repos hebdo", "CGS=Congé sans solde", "MAL=Maladie", "ABS=Absence",
	"MAT=Maternité", "CN=Congé naissance"}

// navetteSummaryHeader follows the ETAT SYNTHESE block of the spreadsheet
// (NB J = number of P), then MAT/CN, paid days and the employee ID.
var navetteSummaryHeader = []string{"NB J", "P", "RCP", "CGE", "JF", "Repos", "CGS", "MAL", "ABS", "MAT", "CN", "Payés", "Total", "MATRICULE"}

// BuildNavetteCSV renders rows in the spreadsheet layout: title, legend,
// weekday row, header row, one line per employee, then a totals line.
// Semicolon separated, UTF-8 with BOM, CRLF line endings (Excel FR).
func BuildNavetteCSV(siteName, month string, rows []NavetteRow) (string, error) {
	month, lastDay, err := navetteMonth(month)
	if err != nil {
		return "", err
	}
	monthIndex, _ := strconv.Atoi(month[5:7])
	width := 2 + lastDay + len(navetteSummaryHeader)
	line := func(cells ...string) []string {
		out := make([]string, width)
		copy(out, cells)
		return out
	}
	var buffer bytes.Buffer
	buffer.WriteString("\uFEFF")
	writer := csv.NewWriter(&buffer)
	writer.Comma = ';'
	writer.UseCRLF = true

	title := strings.TrimSpace(strings.ToUpper(siteName) + " " + navetteMonthNames[monthIndex-1] + " " + month[:4])
	records := [][]string{line(safeNavetteCell(title)), line(append([]string{"LEGENDE"}, navetteLegend...)...)}
	weekdays := line("", "")
	header := line("NOM & PRENOM", "JR Repos")
	for day := 1; day <= lastDay; day++ {
		weekdays[1+day] = navetteWeekday(month, day) + "."
		header[1+day] = strconv.Itoa(day)
	}
	weekdays[2+lastDay] = "ETAT SYNTHESE"
	copy(header[2+lastDay:], navetteSummaryHeader)
	records = append(records, weekdays, header)

	totals := NavetteCounts{}
	for _, row := range rows {
		counts := SummarizeNavetteDaysFor(row.Days, row.DailyPaid)
		record := line(safeNavetteCell(row.EmployeeName), safeNavetteCell(row.RestDay))
		for day := 1; day <= lastDay; day++ {
			record[1+day] = row.Days[day]
		}
		copy(record[2+lastDay:], countCells(counts, row.EmployeeID))
		records = append(records, record)
		totals.Present += counts.Present
		totals.RCP += counts.RCP
		totals.CGE += counts.CGE
		totals.JF += counts.JF
		totals.Repos += counts.Repos
		totals.CGS += counts.CGS
		totals.MAL += counts.MAL
		totals.ABS += counts.ABS
		totals.MAT += counts.MAT
		totals.CN += counts.CN
		totals.PaidDays += counts.PaidDays
		totals.PaidHalves += counts.PaidHalves
		totals.Total += counts.Total
	}
	totalRecord := line("TOTAL")
	copy(totalRecord[2+lastDay:], countCells(totals, ""))
	records = append(records, totalRecord)
	if err := writer.WriteAll(records); err != nil {
		return "", err
	}
	return buffer.String(), nil
}

// safeNavetteCell neutralises spreadsheet formulas in free-text cells (names, site
// title): the navette is meant to be opened in Excel.
func safeNavetteCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}

func countCells(counts NavetteCounts, employeeID string) []string {
	values := []float64{counts.Present, counts.Present, counts.RCP, counts.CGE, counts.JF, counts.Repos,
		counts.CGS, counts.MAL, counts.ABS, counts.MAT, counts.CN, counts.PaidDays, float64(counts.Total)}
	out := make([]string, 0, len(values)+1)
	for _, value := range values {
		// Half days print with a French decimal comma (25,5).
		out = append(out, strings.Replace(strconv.FormatFloat(value, 'f', -1, 64), ".", ",", 1))
	}
	return append(out, employeeID)
}

// NavetteCSVRow is one employee line parsed from a navette CSV. Days holds
// every day column, with "" for blank cells.
type NavetteCSVRow struct {
	Name      string
	Matricule string
	Days      map[int]string
	Line      int // file line, for the messages
}

// MaxNavetteCSVBytes caps a navette CSV (a 1 000-employee month is ~150 KB).
const MaxNavetteCSVBytes = 10 << 20

// ParseNavetteCSV reads the spreadsheet layout. The header row is the first
// row whose first cell starts with "NOM"; day columns are the integer headers
// 1..lastDay; synthesis columns are ignored. Codes are normalized.
func ParseNavetteCSV(content string, lastDay int) ([]NavetteCSVRow, error) {
	if strings.TrimSpace(strings.TrimPrefix(content, "\uFEFF")) == "" {
		return nil, errors.New("fichier CSV vide")
	}
	if len(content) > MaxNavetteCSVBytes {
		return nil, fmt.Errorf("fichier CSV trop volumineux (%d Mo maximum)", MaxNavetteCSVBytes>>20)
	}
	content, err := csvUTF8Text(content)
	if err != nil {
		return nil, err
	}
	content = strings.TrimPrefix(content, "\uFEFF")
	reader := csv.NewReader(strings.NewReader(content))
	reader.Comma = detectNavetteDelimiter(content)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	records := [][]string{}
	lines := []int{}
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("lecture CSV navette : %s", csvReadError(err))
		}
		line, _ := reader.FieldPos(0)
		records = append(records, record)
		lines = append(lines, line)
	}
	headerIndex := -1
	for i, record := range records {
		// The header starts with "NOM…" and also carries the day columns: a site
		// title such as "NOMAD RIAD OCTOBRE 2026" must not be taken for it.
		if len(record) > 0 && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(record[0])), "NOM") &&
			hasDayColumn(record[1:]) {
			headerIndex = i
			break
		}
	}
	if headerIndex < 0 {
		return nil, errors.New("en-tête « NOM & PRENOM » introuvable dans le CSV")
	}
	dayColumns := map[int]int{}
	matriculeColumn := -1
	for col, cell := range records[headerIndex] {
		cell = strings.TrimSpace(cell)
		if day, err := strconv.Atoi(cell); err == nil && day >= 1 && day <= lastDay {
			if _, seen := dayColumns[day]; !seen {
				dayColumns[day] = col
			}
		}
		if strings.EqualFold(cell, "MATRICULE") {
			matriculeColumn = col
		}
	}
	if len(dayColumns) == 0 {
		return nil, errors.New("aucune colonne de jour (1..31) dans l'en-tête")
	}
	rows := []NavetteCSVRow{}
	for i, record := range records[headerIndex+1:] {
		line := lines[headerIndex+1+i]
		name := ""
		if len(record) > 0 {
			name = strings.TrimSpace(record[0])
		}
		if name == "" || strings.EqualFold(name, "TOTAL") {
			continue
		}
		row := NavetteCSVRow{Name: name, Days: map[int]string{}, Line: line}
		if matriculeColumn >= 0 && matriculeColumn < len(record) {
			row.Matricule = strings.TrimSpace(record[matriculeColumn])
		}
		for day, col := range dayColumns {
			value := ""
			if col < len(record) {
				value = record[col]
			}
			code, ok := NormalizeNavetteCode(value)
			if !ok {
				return nil, fmt.Errorf("ligne %d (%s), jour %d: code inconnu %q", line, name, day, strings.TrimSpace(value))
			}
			row.Days[day] = code
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func detectNavetteDelimiter(content string) rune {
	sample := content
	if len(sample) > 4096 {
		sample = sample[:4096]
	}
	best, bestCount := ';', strings.Count(sample, ";")
	for _, candidate := range []rune{'\t', ','} {
		if count := strings.Count(sample, string(candidate)); count > bestCount {
			best, bestCount = candidate, count
		}
	}
	return best
}

func normalizeNavetteName(value string) string {
	value = strings.ToUpper(value)
	value = strings.NewReplacer("É", "E", "È", "E", "Ê", "E", "Ë", "E", "À", "A", "Â", "A",
		"Î", "I", "Ï", "I", "Ô", "O", "Û", "U", "Ù", "U", "Ç", "C", "-", " ", "'", " ", ".", " ").Replace(value)
	return strings.Join(strings.Fields(value), " ")
}

// ExportNavetteCSV renders the navette of a site (or all sites) as CSV text.
func (store *Store) ExportNavetteCSV(ctx context.Context, siteID, month string) (string, error) {
	rows, err := store.ListNavette(ctx, siteID, month)
	if err != nil {
		return "", err
	}
	siteName := "TOUS SITES"
	if !isAllSites(siteID) {
		siteName = strings.TrimSpace(siteID)
		var name string
		if err := store.q().QueryRowContext(ctx, `SELECT name FROM sites WHERE id = ?`, siteName).Scan(&name); err == nil && strings.TrimSpace(name) != "" {
			siteName = name
		}
	}
	return BuildNavetteCSV(siteName, month, rows)
}

// ImportNavetteCSV writes a navette CSV into the month. Rows are matched by
// MATRICULE when present, otherwise by "NOM PRENOM" or "PRENOM NOM"
// (accents and case ignored); ambiguous or unknown names are reported in
// Unmatched. Blank day cells clear the stored code so the grid mirrors the file.
func (store *Store) ImportNavetteCSV(ctx context.Context, siteID, month, content string) (NavetteImportResult, error) {
	month, lastDay, err := navetteMonth(month)
	if err != nil {
		return NavetteImportResult{}, err
	}
	parsed, err := ParseNavetteCSV(content, lastDay)
	if err != nil {
		return NavetteImportResult{}, err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return NavetteImportResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	employees, err := listNavette(ctx, tx, siteID, month)
	if err != nil {
		return NavetteImportResult{}, err
	}
	byID := map[string]string{}
	byName := map[string][]string{}
	for _, employee := range employees {
		byID[strings.ToUpper(employee.EmployeeID)] = employee.EmployeeID
		names, err := employeeNameKeys(ctx, tx, employee.EmployeeID)
		if err != nil {
			return NavetteImportResult{}, err
		}
		for _, key := range names {
			if !containsString(byName[key], employee.EmployeeID) {
				byName[key] = append(byName[key], employee.EmployeeID)
			}
		}
	}
	result := NavetteImportResult{Unmatched: []string{}}
	entries := []NavetteEntry{}
	firstLine := map[string]NavetteCSVRow{} // employee → its first row
	for _, row := range parsed {
		employeeID := byID[strings.ToUpper(row.Matricule)]
		if employeeID == "" {
			if candidates := byName[normalizeNavetteName(row.Name)]; len(candidates) == 1 {
				employeeID = candidates[0]
			}
		}
		if employeeID == "" {
			result.Unmatched = append(result.Unmatched, row.Name)
			continue
		}
		// Two rows for one employee would silently overwrite each other's
		// days: refuse the file (nothing is written) and name both lines.
		if first, twice := firstLine[employeeID]; twice {
			return NavetteImportResult{}, fmt.Errorf("ligne %d (%s) : salarié %s déjà présent ligne %d (%s) ; supprimez le doublon puis réimportez",
				row.Line, row.Name, employeeID, first.Line, first.Name)
		}
		firstLine[employeeID] = row
		result.Rows++
		for day := 1; day <= lastDay; day++ {
			code, ok := row.Days[day]
			if !ok {
				continue
			}
			entries = append(entries, NavetteEntry{EmployeeID: employeeID, Month: month, Day: day, Code: code})
		}
	}
	if result.Cells, err = saveNavetteEntries(ctx, tx, month, lastDay, entries); err != nil {
		return NavetteImportResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return NavetteImportResult{}, err
	}
	return result, nil
}

func employeeNameKeys(ctx context.Context, tx *Tx, employeeID string) ([]string, error) {
	var first, last string
	if err := tx.QueryRowContext(ctx, `SELECT first_name, last_name FROM employees WHERE id = ?`, employeeID).Scan(&first, &last); err != nil {
		return nil, err
	}
	return []string{
		normalizeNavetteName(last + " " + first),
		normalizeNavetteName(first + " " + last),
	}, nil
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func hasDayColumn(cells []string) bool {
	for _, cell := range cells {
		if day, err := strconv.Atoi(strings.TrimSpace(cell)); err == nil && day >= 1 && day <= 31 {
			return true
		}
	}
	return false
}
