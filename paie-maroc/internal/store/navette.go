package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// NavetteEntry stores one employee's daily navette code for a given site and
// month, matching the ETAT NAVETTE POINTAGE spreadsheet. Valid codes are listed
// in NavetteCodes.
type NavetteEntry struct {
	SiteID     string `json:"siteId"`
	Month      string `json:"month"`
	EmployeeID string `json:"employeeId"`
	Day        int    `json:"day"`
	Code       string `json:"code"`
}

type NavetteRow struct {
	EmployeeID   string `json:"employeeId"`
	EmployeeName string `json:"employeeName"`
	SiteID       string `json:"siteId"`
	RestDay      string `json:"restDay"`
	// DailyPaid: the fiche pays by the day, so PaidDays is not capped at 26
	// (every paid day of the month is paid).
	DailyPaid bool           `json:"dailyPaid,omitempty"`
	Days      map[int]string `json:"days"`
	NavetteCounts
}

// NavetteCounts is the "ETAT SYNTHESE" block of the navette sheet. Counts
// are days to the half day (a half-day code counts 0,5 in each of its two
// columns); they are summed in integer half-days and only exposed as
// decimals. PaidHalves is the exact paid-day count in half-days.
type NavetteCounts struct {
	Present    float64 `json:"present"`
	RCP        float64 `json:"rcp"`
	CGE        float64 `json:"cge"`
	JF         float64 `json:"jf"`
	Repos      float64 `json:"repos"`
	CGS        float64 `json:"cgs"`
	MAL        float64 `json:"mal"`
	ABS        float64 `json:"abs"`
	MAT        float64 `json:"mat"`
	CN         float64 `json:"cn"`
	PaidDays   float64 `json:"paidDays"`
	PaidHalves int     `json:"paidHalves"`
	Total      int     `json:"total"`
}

// NavetteCodes lists the accepted daily codes in display order.
var NavetteCodes = []string{"P", "REPO", "RCP", "CGE", "JF", "CGS", "MAL", "ABS", "MAT", "CN",
	"P/ABS", "P/CGE", "P/CGS", "P/MAL"}

// NavetteHalfDayCodes maps each half-day code to its two halves: half a day
// present (P) and half a day of absence, paid leave, unpaid leave or sickness.
var NavetteHalfDayCodes = map[string][2]string{
	"P/ABS": {"P", "ABS"},
	"P/CGE": {"P", "CGE"},
	"P/CGS": {"P", "CGS"},
	"P/MAL": {"P", "MAL"},
}

var validNavetteCodes = map[string]bool{
	"": true, "P": true, "REPO": true, "RCP": true, "CGE": true, "JF": true,
	"CGS": true, "MAL": true, "ABS": true, "MAT": true, "CN": true,
	"P/ABS": true, "P/CGE": true, "P/CGS": true, "P/MAL": true,
}

// IsHalfDayNavetteCode reports a half-day code (P/ABS, P/CGE, P/CGS, P/MAL).
func IsHalfDayNavetteCode(code string) bool {
	_, ok := NavetteHalfDayCodes[code]
	return ok
}

// MaxNavettePaidDays caps paid days at the standard Moroccan monthly basis.
const MaxNavettePaidDays = 26

// SummarizeNavetteDays counts the codes of one employee's month.
//
// Paid-day rule (days paid by the employer, fed into payroll days_worked):
//
//		PaidDays = P + CGE + JF + RCP + CN, capped at 26.
//
//	  - P (présent), CGE (congé payé), JF (jour férié chômé payé) and RCP
//	    (récupération) are paid by the employer.
//	  - CN (congé de naissance, 3 days, Code du travail art. 269) is paid by the employer.
//	  - REPO (weekly rest) is not a worked day; the 26-day basis already excludes it.
//	  - MAT (maternité) and MAL (maladie, beyond the 3-day carence) are indemnified
//	    by the CNSS, not the employer; CGS (congé sans solde) and ABS are unpaid.
//	  - A half-day code (P/ABS, P/CGE, P/CGS, P/MAL) counts half a day in
//	    each of its two codes: P/ABS pays 0,5 day, P/CGE pays 1 day.
func SummarizeNavetteDays(days map[int]string) NavetteCounts {
	return SummarizeNavetteDaysFor(days, false)
}

// SummarizeNavetteDaysFor is SummarizeNavetteDays for an employee paid by
// the day (dailyPaid): every paid day is paid, so PaidDays is capped at
// the days of the month instead of 26. The CNSS declared days keep their
// own 26-day cap (payroll.CNSSDeclaredDays).
func SummarizeNavetteDaysFor(days map[int]string, dailyPaid bool) NavetteCounts {
	halves := map[string]int{}
	total := 0
	for _, code := range days {
		if pair, ok := NavetteHalfDayCodes[code]; ok {
			halves[pair[0]]++
			halves[pair[1]]++
		} else if code != "" && validNavetteCodes[code] {
			halves[code] += 2
		} else {
			continue
		}
		total++
	}
	maxDays := MaxNavettePaidDays
	if dailyPaid {
		maxDays = 31 // every day of the month (codes exist only for its days)
	}
	paid := min(halves["P"]+halves["CGE"]+halves["JF"]+halves["RCP"]+halves["CN"], 2*maxDays)
	day := func(code string) float64 { return float64(halves[code]) / 2 }
	return NavetteCounts{
		Present: day("P"), RCP: day("RCP"), CGE: day("CGE"), JF: day("JF"), Repos: day("REPO"),
		CGS: day("CGS"), MAL: day("MAL"), ABS: day("ABS"), MAT: day("MAT"), CN: day("CN"),
		PaidDays: float64(paid) / 2, PaidHalves: paid, Total: total,
	}
}

// NavetteCNSSDays counts the calendar days with a paid presence or paid
// leave (P, CGE, JF, RCP, CN), a half-day code counting a whole day (each
// holds half a day present): the days declared to the CNSS
// (payroll.CNSSWorkedDays). 24 full days and 2 half days give 26.
func NavetteCNSSDays(days map[int]string) int {
	count := 0
	for _, code := range days {
		if pair, ok := NavetteHalfDayCodes[code]; ok {
			code = pair[0]
		}
		switch code {
		case "P", "CGE", "JF", "RCP", "CN":
			count++
		}
	}
	return count
}

// NormalizeNavetteCode maps spreadsheet spellings (case-insensitive, accents
// ignored) to canonical codes. It returns false for unknown values.
func NormalizeNavetteCode(value string) (string, bool) {
	cleaned := strings.ToUpper(strings.TrimSpace(value))
	cleaned = strings.NewReplacer("É", "E", "È", "E", "Ê", "E", "À", "A", "Ç", "C", ".", "", "_", " ", "-", " ").Replace(cleaned)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	switch cleaned {
	case "":
		return "", true
	case "P", "PRESENT":
		return "P", true
	case "REPO", "REPOS", "R":
		return "REPO", true
	case "RCP", "RECP", "RECUP", "RECUPERATION":
		return "RCP", true
	case "CGE", "CONGE", "CP":
		return "CGE", true
	case "JF", "FERIE", "JOUR FERIE":
		return "JF", true
	case "CGS", "CONGE SANS SOLDE", "SANS SOLDE":
		return "CGS", true
	case "MAL", "MALADIE":
		return "MAL", true
	case "ABS", "ABSENCE", "ABSENT":
		return "ABS", true
	case "MAT", "MATERNITE", "CONGE MATERNITE":
		return "MAT", true
	case "CN", "CONGE NAISSANCE", "CONGE DE NAISSANCE", "NAISSANCE":
		return "CN", true
	case "P/ABS", "P/A", "1/2 ABS", "½ABS", "½ ABS":
		return "P/ABS", true
	case "P/CGE", "P/C", "P/CP", "1/2 CGE", "½CGE", "½ CGE":
		return "P/CGE", true
	case "P/CGS", "P/S", "1/2 CGS", "½CGS", "½ CGS":
		return "P/CGS", true
	case "P/MAL", "P/M", "1/2 MAL", "½MAL", "½ MAL":
		return "P/MAL", true
	}
	return "", false
}

var navetteWeekdays = [...]string{"DIM", "LUN", "MAR", "MER", "JEU", "VEN", "SAM"}

// navetteMonth validates AAAA-MM and returns its number of days.
func navetteMonth(month string) (string, int, error) {
	month = strings.TrimSpace(month)
	parsed, err := time.Parse("2006-01", month)
	if err != nil {
		return "", 0, errors.New("mois invalide (AAAA-MM)")
	}
	return month, time.Date(parsed.Year(), parsed.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day(), nil
}

func navetteWeekday(month string, day int) string {
	parsed, _ := time.Parse("2006-01", month)
	return navetteWeekdays[time.Date(parsed.Year(), parsed.Month(), day, 0, 0, 0, 0, time.UTC).Weekday()]
}

// RestDayNone (« Aucun »): no weekly rest day, nothing is pre-filled as
// REPO; rest days are set in the navette, the Journal tab or from punches.
// Three letters like the weekdays: a poste of 0.5.34 or older reads it as
// DIM in its own navette but keeps it on the fiche (stored as-is, never
// normalised on save), so it is not written back as Sunday.
const RestDayNone = "AUC"

func normalizeRestDay(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if len(value) > 3 {
		value = value[:3]
	}
	if value == RestDayNone {
		return RestDayNone
	}
	for _, day := range navetteWeekdays {
		if day == value {
			return value
		}
	}
	return "DIM"
}

func isAllSites(siteID string) bool {
	siteID = strings.TrimSpace(siteID)
	return siteID == "" || siteID == "ALL"
}

func (store *Store) ListNavette(ctx context.Context, siteID, month string) ([]NavetteRow, error) {
	month, _, err := navetteMonth(month)
	if err != nil {
		return nil, err
	}
	return listNavette(ctx, store.q(), siteID, month)
}

// navetteQuerier is satisfied by *sql.DB and *Tx.
type navetteQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func listNavette(ctx context.Context, query navetteQuerier, siteID, month string) ([]NavetteRow, error) {
	siteID = strings.TrimSpace(siteID)
	empQuery := `SELECT id, TRIM(first_name || ' ' || last_name), site_id, profile_json FROM employees`
	empArgs := []any{}
	if !isAllSites(siteID) {
		empQuery += ` WHERE site_id = ?`
		empArgs = append(empArgs, siteID)
	}
	// No row cap: the grid virtualises every employee of the site, and Fill /
	// Apply must reach all of them (a LIMIT here left payroll entries unapplied).
	empQuery += ` ORDER BY last_name, first_name, id`

	empRows, err := query.QueryContext(ctx, empQuery, empArgs...)
	if err != nil {
		return nil, fmt.Errorf("lecture salariés navette: %w", err)
	}
	rows := []NavetteRow{}
	byEmp := map[string]int{}
	for empRows.Next() {
		var empID, empName, empSite, profileJSON string
		if err := empRows.Scan(&empID, &empName, &empSite, &profileJSON); err != nil {
			_ = empRows.Close()
			return nil, err
		}
		var tmp struct {
			RestDay   string `json:"restDay"`
			DailyPaid bool   `json:"dailyPaid"`
		}
		_ = decodeJSONString(profileJSON, &tmp)
		byEmp[empID] = len(rows)
		rows = append(rows, NavetteRow{
			EmployeeID:   empID,
			EmployeeName: empName,
			SiteID:       empSite,
			RestDay:      normalizeRestDay(tmp.RestDay),
			DailyPaid:    tmp.DailyPaid,
			Days:         map[int]string{},
		})
	}
	if err := empRows.Close(); err != nil {
		return nil, err
	}
	if err := empRows.Err(); err != nil {
		return nil, err
	}

	entryQuery := `SELECT employee_id, day, code FROM navette_entries WHERE month = ?`
	entryArgs := []any{month}
	if !isAllSites(siteID) {
		entryQuery += ` AND site_id = ?`
		entryArgs = append(entryArgs, siteID)
	}
	entryRows, err := query.QueryContext(ctx, entryQuery, entryArgs...)
	if err != nil {
		return nil, fmt.Errorf("lecture codes navette: %w", err)
	}
	defer entryRows.Close()
	for entryRows.Next() {
		var empID, code string
		var day int
		if err := entryRows.Scan(&empID, &day, &code); err != nil {
			return nil, err
		}
		if idx, ok := byEmp[empID]; ok && code != "" {
			rows[idx].Days[day] = code
		}
	}
	if err := entryRows.Err(); err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].NavetteCounts = SummarizeNavetteDaysFor(rows[i].Days, rows[i].DailyPaid)
	}
	return rows, nil
}

func (store *Store) SaveNavetteEntry(ctx context.Context, entry NavetteEntry) error {
	_, err := store.SaveNavetteBulk(ctx, entry.SiteID, entry.Month, []NavetteEntry{entry})
	return err
}

// SaveNavetteBulk upserts (or clears, for an empty code) many cells of one
// month in a single transaction. The stored site is always the employee's own
// site so the cell stays visible in that site's navette.
func (store *Store) SaveNavetteBulk(ctx context.Context, siteID, month string, entries []NavetteEntry) (int, error) {
	month, lastDay, err := navetteMonth(month)
	if err != nil {
		return 0, err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	saved, err := saveNavetteEntries(ctx, tx, month, lastDay, entries)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return saved, nil
}

// navetteBatchRows is the number of rows per multi-row statement (5 params
// per row stays far below PostgreSQL's 65535 bind parameters).
const navetteBatchRows = 1000

func saveNavetteEntries(ctx context.Context, tx *Tx, month string, lastDay int, entries []NavetteEntry) (int, error) {
	ids := []string{}
	seen := map[string]bool{}
	for _, entry := range entries {
		employeeID := strings.TrimSpace(entry.EmployeeID)
		if employeeID == "" {
			return 0, errors.New("employeeId: salarié requis")
		}
		if !seen[employeeID] {
			seen[employeeID] = true
			ids = append(ids, employeeID)
		}
	}
	sites, err := employeeSites(ctx, tx, ids)
	if err != nil {
		return 0, err
	}
	type cellKey struct {
		employeeID string
		day        int
	}
	// The last value of a cell wins, as with one statement per entry.
	cells := map[cellKey]string{}
	order := []cellKey{}
	saved := 0
	for _, entry := range entries {
		employeeID := strings.TrimSpace(entry.EmployeeID)
		if entry.Month != "" && strings.TrimSpace(entry.Month) != month {
			return 0, fmt.Errorf("month: %q différent de %s", entry.Month, month)
		}
		if entry.Day < 1 || entry.Day > lastDay {
			return 0, fmt.Errorf("day: jour entre 1 et %d requis", lastDay)
		}
		code, ok := NormalizeNavetteCode(entry.Code)
		if !ok || !validNavetteCodes[code] {
			return 0, fmt.Errorf("code navette invalide: %q", entry.Code)
		}
		key := cellKey{employeeID, entry.Day}
		if _, ok := cells[key]; !ok {
			order = append(order, key)
		}
		cells[key] = code
		saved++
	}
	if message := halfDayRefusal(ctx); message != "" {
		var halves []cellKey
		for _, key := range order {
			if IsHalfDayNavetteCode(cells[key]) {
				halves = append(halves, key)
			}
		}
		if len(halves) > 0 {
			stored := map[cellKey]string{}
			rows, err := tx.QueryContext(ctx, `SELECT employee_id, day, code FROM navette_entries
				WHERE month = ? AND code IN ('P/ABS', 'P/CGE', 'P/CGS', 'P/MAL')`, month)
			if err != nil {
				return 0, fmt.Errorf("enregistrement navette: %w", err)
			}
			for rows.Next() {
				var key cellKey
				var code string
				if err := rows.Scan(&key.employeeID, &key.day, &code); err != nil {
					_ = rows.Close()
					return 0, fmt.Errorf("enregistrement navette: %w", err)
				}
				stored[key] = code
			}
			if err := rows.Close(); err != nil {
				return 0, fmt.Errorf("enregistrement navette: %w", err)
			}
			var refused []string
			for _, key := range halves {
				if stored[key] != cells[key] {
					refused = append(refused, fmt.Sprintf("%s jour %d", key.employeeID, key.day))
				}
			}
			if len(refused) > 0 {
				if len(refused) > 5 {
					refused = append(refused[:5], fmt.Sprintf("et %d autres", len(refused)-5))
				}
				return 0, fmt.Errorf("%s (%s)", message, strings.Join(refused, ", "))
			}
		}
	}
	var upserts, deletes [][]any
	for _, key := range order {
		if code := cells[key]; code == "" {
			deletes = append(deletes, []any{key.employeeID, key.day})
		} else {
			upserts = append(upserts, []any{sites[key.employeeID], month, key.employeeID, key.day, code})
		}
	}
	for chunk := range slices.Chunk(deletes, navetteBatchRows) {
		args := []any{month}
		var tuples strings.Builder
		for i, row := range chunk {
			if i > 0 {
				tuples.WriteString(", ")
			}
			tuples.WriteString("(?, ?::integer)")
			args = append(args, row...)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM navette_entries WHERE month = ? AND (employee_id, day) IN (`+tuples.String()+`)`, args...); err != nil {
			return 0, fmt.Errorf("enregistrement navette: %w", err)
		}
	}
	if err := insertNavetteRows(ctx, tx, upserts, `ON CONFLICT(month, employee_id, day) DO UPDATE SET
		site_id=excluded.site_id, code=excluded.code, updated_at=paie_now()`); err != nil {
		return 0, err
	}
	return saved, nil
}

// employeeSites maps each employee id to its site ("SITE-01" when blank),
// failing in French on an unknown id.
func employeeSites(ctx context.Context, tx *Tx, ids []string) (map[string]string, error) {
	sites := make(map[string]string, len(ids))
	for chunk := range slices.Chunk(ids, navetteBatchRows) {
		args := make([]any, len(chunk))
		marks := make([]string, len(chunk))
		for i, id := range chunk {
			args[i], marks[i] = id, "?"
		}
		rows, err := tx.QueryContext(ctx, `SELECT id, site_id FROM employees WHERE id IN (`+strings.Join(marks, ", ")+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, site string
			if err := rows.Scan(&id, &site); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if strings.TrimSpace(site) == "" {
				site = "SITE-01"
			}
			sites[id] = site
		}
		if err := rows.Close(); err != nil {
			return nil, err
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	for _, id := range ids {
		if _, ok := sites[id]; !ok {
			return nil, fmt.Errorf("salarié introuvable: %s", id)
		}
	}
	return sites, nil
}

// insertNavetteRows inserts (site_id, month, employee_id, day, code) rows in
// multi-row statements ending with onConflict.
func insertNavetteRows(ctx context.Context, tx *Tx, rows [][]any, onConflict string) error {
	for chunk := range slices.Chunk(rows, navetteBatchRows) {
		args := make([]any, 0, len(chunk)*5)
		var tuples strings.Builder
		for i, row := range chunk {
			if i > 0 {
				tuples.WriteString(", ")
			}
			tuples.WriteString("(?, ?, ?, ?::integer, ?)")
			args = append(args, row...)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO navette_entries (site_id, month, employee_id, day, code) VALUES `+
			tuples.String()+` `+onConflict, args...); err != nil {
			return fmt.Errorf("enregistrement navette: %w", err)
		}
	}
	return nil
}

// FillNavetteDefaults fills every empty day of the month with REPO on the
// employee's weekly rest day and P otherwise. Existing codes are never
// overwritten. employeeID "" fills every employee of the site.
func (store *Store) FillNavetteDefaults(ctx context.Context, siteID, month, employeeID string) (int, error) {
	month, lastDay, err := navetteMonth(month)
	if err != nil {
		return 0, err
	}
	employeeID = strings.TrimSpace(employeeID)
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := listNavette(ctx, tx, siteID, month)
	if err != nil {
		return 0, err
	}
	inserts := [][]any{}
	for _, row := range rows {
		if employeeID != "" && row.EmployeeID != employeeID {
			continue
		}
		site := row.SiteID
		if strings.TrimSpace(site) == "" {
			site = "SITE-01"
		}
		for day := 1; day <= lastDay; day++ {
			if row.Days[day] != "" {
				continue
			}
			code := "P"
			// RestDayNone matches no weekday: every empty day is P.
			if navetteWeekday(month, day) == row.RestDay {
				code = "REPO"
			}
			inserts = append(inserts, []any{site, month, row.EmployeeID, day, code})
		}
	}
	// Existing codes are never overwritten, even one written concurrently.
	if err := insertNavetteRows(ctx, tx, inserts, `ON CONFLICT(month, employee_id, day) DO NOTHING`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(inserts), nil
}

// dailyNavetteSQL: the payroll line is paid by the day, as the month
// computes it (applyVariablesJSON): the line's frozen pay terms when it has
// them, else the fiche.
const dailyNavetteSQL = `(CASE WHEN paie_profile(pe.variables_json)->'pay' IS NOT NULL
	THEN COALESCE((paie_profile(pe.variables_json)->'pay'->>'dailyPaid')::boolean, false)
	ELSE COALESCE((paie_profile(e.profile_json)->>'dailyPaid')::boolean, false) END)`

// ApplyNavetteToPeriod copies each employee's navette PaidDays into
// payroll_entries.days_worked of the draft period equal to month. Employees
// without any navette code that month are left untouched. It returns the
// number of payroll entries updated.
func (store *Store) ApplyNavetteToPeriod(ctx context.Context, siteID, month string) (int, error) {
	month, _, err := navetteMonth(month)
	if err != nil {
		return 0, err
	}
	tx, err := store.q().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireDraftPeriod(ctx, tx, month); err != nil {
		return 0, err
	}
	rows, err := listNavette(ctx, tx, siteID, month)
	if err != nil {
		return 0, err
	}
	updates := [][]any{}
	for _, row := range rows {
		if row.Total != 0 {
			// Both counts: capped at 26, and the daily-pay count (every paid
			// day); the month's own pay terms choose (dailyNavetteSQL).
			daily := SummarizeNavetteDaysFor(row.Days, true).PaidHalves
			monthly := SummarizeNavetteDaysFor(row.Days, false).PaidHalves
			updates = append(updates, []any{row.EmployeeID, monthly / 2, monthly%2 == 1, daily / 2, daily%2 == 1, NavetteCNSSDays(row.Days)})
		}
	}
	updated := 0
	for chunk := range slices.Chunk(updates, navetteBatchRows) {
		args := make([]any, 0, len(chunk)*6+1)
		var tuples strings.Builder
		for i, row := range chunk {
			if i > 0 {
				tuples.WriteString(", ")
			}
			tuples.WriteString("(?, ?::bigint, ?::boolean, ?::bigint, ?::boolean, ?::bigint)")
			args = append(args, row...)
		}
		// The half day goes to variables_json.halfDay (days_worked stays the
		// whole days); a row without one is left as written. A daily-paid
		// line takes every paid day (not capped at 26). cnssDays: the days
		// declared to the CNSS (NavetteCNSSDays).
		result, err := tx.ExecContext(ctx, `UPDATE payroll_entries AS pe SET
			days_worked = CASE WHEN `+dailyNavetteSQL+` THEN v.ddays ELSE v.days END,
			variables_json = CASE
				WHEN NOT (CASE WHEN `+dailyNavetteSQL+` THEN v.dhalf ELSE v.half END) AND v.cnss = 0
					AND pe.variables_json NOT LIKE '%"halfDay"%' AND pe.variables_json NOT LIKE '%"cnssDays"%'
					THEN pe.variables_json
				ELSE ((COALESCE(NULLIF(pe.variables_json, ''), '{}')::jsonb - 'halfDay' - 'cnssDays')
					|| CASE WHEN (CASE WHEN `+dailyNavetteSQL+` THEN v.dhalf ELSE v.half END) THEN '{"halfDay": true}'::jsonb ELSE '{}'::jsonb END
					|| CASE WHEN v.cnss > 0 THEN jsonb_build_object('cnssDays', v.cnss) ELSE '{}'::jsonb END)::text END,
			snapshot_json = '', updated_at = paie_now()
			FROM (VALUES `+tuples.String()+`) AS v(employee_id, days, half, ddays, dhalf, cnss), employees AS e
			WHERE pe.period = ? AND pe.employee_id = v.employee_id AND e.id = pe.employee_id`, append(args, month)...)
		if err != nil {
			return 0, fmt.Errorf("mise à jour des jours travaillés: %w", err)
		}
		changed, _ := result.RowsAffected()
		updated += int(changed)
	}
	// Days drive the prorated base of itemized employees: keep the stored gross in step.
	if updated > 0 {
		if err := refreshPeriodEntries(ctx, tx, month, false, false); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return updated, nil
}

// ValidateNavetteEntries checks navette cells (SaveNavetteBulk's rules on
// month, day and code) without writing anything.
func ValidateNavetteEntries(month string, entries []NavetteEntry) error {
	month, lastDay, err := navetteMonth(month)
	if err != nil {
		return fmt.Errorf("month: %w", err)
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry.EmployeeID) == "" {
			return errors.New("employeeId: salarié requis")
		}
		if entry.Month != "" && strings.TrimSpace(entry.Month) != month {
			return fmt.Errorf("month: %q différent de %s", entry.Month, month)
		}
		if entry.Day < 1 || entry.Day > lastDay {
			return fmt.Errorf("day: jour entre 1 et %d requis", lastDay)
		}
		if code, ok := NormalizeNavetteCode(entry.Code); !ok || !validNavetteCodes[code] {
			return fmt.Errorf("code: code navette invalide: %q", entry.Code)
		}
	}
	return nil
}
