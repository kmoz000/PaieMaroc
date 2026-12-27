package attendance

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	DirectionEntry   = "entry"
	DirectionExit    = "exit"
	DirectionUnknown = "unknown"

	VerificationFace        = "face"
	VerificationFingerprint = "fingerprint"
	VerificationCard        = "card"
	VerificationPassword    = "password"
	VerificationManual      = "manual"
	VerificationOther       = "other"
)

// Punch is the corrected journal view. Device payload identity and the audit
// trail remain stored separately so a correction never destroys evidence.
type Punch struct {
	ID           int64  `json:"id"`
	EmployeeID   string `json:"employeeId"`
	EmployeeName string `json:"employeeName"`
	DeviceID     int64  `json:"deviceId"`
	DeviceName   string `json:"deviceName"`
	DeviceUserID string `json:"deviceUserId"`
	OccurredAt   string `json:"occurredAt"`
	Direction    string `json:"direction"`
	Verification string `json:"verification"`
	Source       string `json:"source"`
	Note         string `json:"note"`
	Edited       bool   `json:"edited"`
	UpdatedAt    string `json:"updatedAt"`
	Unlinked     bool   `json:"unlinked"`
	// Deleted: removed from the journal (listed only with ShowDeleted), with
	// who deleted it, when and why (its « delete » history row).
	Deleted      bool   `json:"deleted,omitempty"`
	DeletedAt    string `json:"deletedAt,omitempty"`
	DeletedBy    string `json:"deletedBy,omitempty"`
	DeleteReason string `json:"deleteReason,omitempty"`
}

type PunchInput struct {
	ID           int64  `json:"id"`
	EmployeeID   string `json:"employeeId"`
	DeviceID     int64  `json:"deviceId"`
	OccurredAt   string `json:"occurredAt"`
	Direction    string `json:"direction"`
	Verification string `json:"verification"`
	Note         string `json:"note"`
	Reason       string `json:"reason"`
}

type PunchFilter struct {
	From       string `json:"from"`
	To         string `json:"to"`
	EmployeeID string `json:"employeeId"`
	DeviceID   int64  `json:"deviceId"`
	Query      string `json:"query"`
	Cursor     int64  `json:"cursor"`
	Limit      int    `json:"limit"`
	// ShowDeleted lists the deleted punches too (journal only: exports and
	// summaries never count them).
	ShowDeleted bool `json:"showDeleted,omitempty"`
}

type PunchPage struct {
	Items      []Punch `json:"items"`
	NextCursor int64   `json:"nextCursor"`
	Total      int64   `json:"total"`
	Unlinked   int64   `json:"unlinked"`
}

type PunchChange struct {
	ID         int64  `json:"id"`
	PunchID    int64  `json:"punchId"`
	Action     string `json:"action"`
	Reason     string `json:"reason"`
	ChangedBy  string `json:"changedBy"`
	BeforeJSON string `json:"beforeJson"`
	AfterJSON  string `json:"afterJson"`
	ChangedAt  string `json:"changedAt"`
}

type RawPunch struct {
	ExternalID   string
	DeviceUserID string
	OccurredAt   time.Time
	Direction    string
	Verification string
}

type SyncResult struct {
	DeviceID int64  `json:"deviceId"`
	Read     int64  `json:"read"`
	Skipped  int64  `json:"skipped"`
	Imported int64  `json:"imported"`
	Ignored  int64  `json:"ignored"`
	Unlinked int64  `json:"unlinked"`
	Message  string `json:"message"`
}

type Holiday struct {
	Date               string `json:"date"`
	Name               string `json:"name"`
	Kind               string `json:"kind"`
	Paid               bool   `json:"paid"`
	PremiumBasisPoints int    `json:"premiumBasisPoints"`
	Status             string `json:"status"`
	Source             string `json:"source"`
}

type WorkPolicy struct {
	Sector                      string `json:"sector"`
	WeeklyMinutes               int    `json:"weeklyMinutes"`
	DayStart                    string `json:"dayStart"`
	DayEnd                      string `json:"dayEnd"`
	BreakMinutes                int    `json:"breakMinutes"`
	GraceMinutes                int    `json:"graceMinutes"`
	DayPremiumBasisPoints       int    `json:"dayPremiumBasisPoints"`
	NightPremiumBasisPoints     int    `json:"nightPremiumBasisPoints"`
	RestDayPremiumBasisPoints   int    `json:"restDayPremiumBasisPoints"`
	RestNightPremiumBasisPoints int    `json:"restNightPremiumBasisPoints"`
	RulesVersion                string `json:"rulesVersion"`
}

type DailySummary struct {
	EmployeeID      string   `json:"employeeId"`
	EmployeeName    string   `json:"employeeName"`
	Date            string   `json:"date"`
	FirstEntry      string   `json:"firstEntry"`
	LastExit        string   `json:"lastExit"`
	WorkedMinutes   int      `json:"workedMinutes"`
	LateMinutes     int      `json:"lateMinutes"`
	OvertimeMinutes int      `json:"overtimeMinutes"`
	HolidayMinutes  int      `json:"holidayMinutes"`
	Anomalies       []string `json:"anomalies"`
}

func DefaultWorkPolicy() WorkPolicy {
	return WorkPolicy{
		Sector: "non_agricultural", WeeklyMinutes: 44 * 60,
		DayStart: "06:00", DayEnd: "21:00", BreakMinutes: 60, GraceMinutes: 5,
		DayPremiumBasisPoints: 2500, NightPremiumBasisPoints: 5000,
		RestDayPremiumBasisPoints: 5000, RestNightPremiumBasisPoints: 10000,
		RulesVersion: "MA-CODE-TRAVAIL-184-201",
	}
}

func ValidatePunch(input PunchInput) (PunchInput, error) {
	input.EmployeeID = strings.TrimSpace(input.EmployeeID)
	input.Note = strings.TrimSpace(input.Note)
	input.Reason = strings.TrimSpace(input.Reason)
	if input.EmployeeID == "" {
		return PunchInput{}, errors.New("employeeId: choisissez un salarié")
	}
	if _, err := time.Parse(time.RFC3339, input.OccurredAt); err != nil {
		return PunchInput{}, errors.New("occurredAt: date et heure invalides")
	}
	if input.Direction != DirectionEntry && input.Direction != DirectionExit && input.Direction != DirectionUnknown {
		return PunchInput{}, errors.New("direction: sens de pointage invalide")
	}
	validVerification := map[string]bool{
		VerificationFace: true, VerificationFingerprint: true, VerificationCard: true,
		VerificationPassword: true, VerificationManual: true, VerificationOther: true,
	}
	if !validVerification[input.Verification] {
		return PunchInput{}, errors.New("verification: méthode de vérification invalide")
	}
	if input.ID > 0 && len([]rune(input.Reason)) < 5 {
		return PunchInput{}, errors.New("reason: expliquez la correction en au moins 5 caractères")
	}
	if len([]rune(input.Note)) > 500 || len([]rune(input.Reason)) > 500 {
		return PunchInput{}, errors.New("note: 500 caractères maximum")
	}
	return input, nil
}

// ValidateDeleteReason checks the reason of a punch deletion: the same rule
// as a correction (at least 5 characters, 500 at most), kept in the history.
func ValidateDeleteReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) < 5 {
		return "", errors.New("reason: expliquez la suppression en au moins 5 caractères")
	}
	if len([]rune(reason)) > 500 {
		return "", errors.New("reason: 500 caractères maximum")
	}
	return reason, nil
}

// SummarizeDay pairs entry/exit events without changing the raw journal. It
// flags incomplete sequences for human review instead of inventing work time.
func SummarizeDay(punches []Punch, policy WorkPolicy, holiday bool) DailySummary {
	result := DailySummary{Anomalies: []string{}}
	if len(punches) == 0 {
		return result
	}
	sort.Slice(punches, func(i, j int) bool { return punches[i].OccurredAt < punches[j].OccurredAt })
	result.EmployeeID, result.EmployeeName = punches[0].EmployeeID, punches[0].EmployeeName
	result.Date = punches[0].OccurredAt[:10]
	var entry time.Time
	pairs := 0
	for _, punch := range punches {
		at, err := time.Parse(time.RFC3339, punch.OccurredAt)
		if err != nil {
			result.Anomalies = append(result.Anomalies, "Horodatage invalide")
			continue
		}
		direction := punch.Direction
		if direction == DirectionUnknown {
			if entry.IsZero() {
				direction = DirectionEntry
			} else {
				direction = DirectionExit
			}
		}
		if direction == DirectionEntry {
			if !entry.IsZero() {
				result.Anomalies = append(result.Anomalies, "Deux entrées sans sortie")
			}
			entry = at
			if result.FirstEntry == "" {
				result.FirstEntry = punch.OccurredAt
			}
			continue
		}
		if entry.IsZero() {
			result.Anomalies = append(result.Anomalies, "Sortie sans entrée")
			continue
		}
		if !at.After(entry) {
			result.Anomalies = append(result.Anomalies, "Sortie antérieure à l’entrée")
			entry = time.Time{}
			continue
		}
		result.WorkedMinutes += int(at.Sub(entry) / time.Minute)
		result.LastExit = punch.OccurredAt
		entry = time.Time{}
		pairs++
	}
	if !entry.IsZero() {
		result.Anomalies = append(result.Anomalies, "Entrée sans sortie")
	}
	// A night shift starts after the day window (DayEnd): no lateness against
	// DayStart and no day-time break deduction.
	nightShift := false
	if result.FirstEntry != "" {
		first, _ := time.Parse(time.RFC3339, result.FirstEntry)
		if dayEnd, err := time.ParseInLocation("2006-01-02 15:04", result.Date+" "+policy.DayEnd, first.Location()); err == nil {
			nightShift = !first.Before(dayEnd)
		}
	}
	// A single entry/exit day pair over 6 h means the break was not punched:
	// deduct the policy's break (a punched break already shows as a gap).
	if pairs == 1 && !nightShift && policy.BreakMinutes > 0 && result.WorkedMinutes > 360 {
		result.WorkedMinutes = max(0, result.WorkedMinutes-policy.BreakMinutes)
	}
	if holiday {
		result.HolidayMinutes = result.WorkedMinutes
	}
	if result.WorkedMinutes > policy.WeeklyMinutes/6 {
		result.OvertimeMinutes = result.WorkedMinutes - policy.WeeklyMinutes/6
	}
	if result.FirstEntry != "" {
		first, _ := time.Parse(time.RFC3339, result.FirstEntry)
		scheduled, err := time.ParseInLocation("2006-01-02 15:04", result.Date+" "+policy.DayStart, first.Location())
		if err == nil && !nightShift && first.After(scheduled.Add(time.Duration(policy.GraceMinutes)*time.Minute)) {
			result.LateMinutes = int(first.Sub(scheduled) / time.Minute)
		}
	}
	return result
}

// PeriodSummaryRow aggregates attendance metrics for one employee over a date range.
type PeriodSummaryRow struct {
	EmployeeID         string `json:"employeeId"`
	EmployeeName       string `json:"employeeName"`
	DaysWorked         int    `json:"daysWorked"`
	WorkedMinutes      int    `json:"workedMinutes"`
	LateMinutes        int    `json:"lateMinutes"`
	OvertimeMinutes    int    `json:"overtimeMinutes"`
	HolidayMinutes     int    `json:"holidayMinutes"`
	AnomalyCount       int    `json:"anomalyCount"`
	SuggestedDaysCount int    `json:"suggestedDaysCount"`
}

// SummarizePeriod groups punches by employee and day, runs SummarizeDay, and aggregates totals.
func SummarizePeriod(punches []Punch, holidays map[string]Holiday, policy WorkPolicy) []PeriodSummaryRow {
	type empDayKey struct {
		empID string
		date  string
	}
	byEmpDay := map[empDayKey][]Punch{}
	empNames := map[string]string{}
	sorted := make([]Punch, 0, len(punches))
	for _, p := range punches {
		if p.EmployeeID == "" || len(p.OccurredAt) < 10 {
			continue
		}
		sorted = append(sorted, p)
		if empNames[p.EmployeeID] == "" && p.EmployeeName != "" {
			empNames[p.EmployeeID] = p.EmployeeName
		}
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].EmployeeID != sorted[j].EmployeeID {
			return sorted[i].EmployeeID < sorted[j].EmployeeID
		}
		return sorted[i].OccurredAt < sorted[j].OccurredAt
	})
	// A shift belongs to the day of its entry: an exit after midnight (night
	// staff) closes the entry of the previous day when it is less than 16 h later.
	type openShift struct {
		day string
		at  time.Time
	}
	open := map[string]openShift{}
	for _, p := range sorted {
		day := p.OccurredAt[:10]
		at, err := time.Parse(time.RFC3339, p.OccurredAt)
		shift, isOpen := open[p.EmployeeID]
		isEntry := p.Direction == DirectionEntry || (p.Direction == DirectionUnknown && !isOpen)
		switch {
		case isEntry:
			if err == nil {
				open[p.EmployeeID] = openShift{day: day, at: at}
			}
		case isOpen:
			if err == nil && at.After(shift.at) && at.Sub(shift.at) <= 16*time.Hour {
				day = shift.day
			}
			delete(open, p.EmployeeID)
		}
		k := empDayKey{empID: p.EmployeeID, date: day}
		byEmpDay[k] = append(byEmpDay[k], p)
	}

	agg := map[string]*PeriodSummaryRow{}
	for k, dayPunches := range byEmpDay {
		h, isHol := holidays[k.date]
		isPaidHoliday := isHol && h.Paid
		summary := SummarizeDay(dayPunches, policy, isPaidHoliday)
		row, ok := agg[k.empID]
		if !ok {
			row = &PeriodSummaryRow{
				EmployeeID:   k.empID,
				EmployeeName: empNames[k.empID],
			}
			agg[k.empID] = row
		}
		if summary.WorkedMinutes > 0 {
			row.DaysWorked++
		}
		row.WorkedMinutes += summary.WorkedMinutes
		row.LateMinutes += summary.LateMinutes
		row.OvertimeMinutes += summary.OvertimeMinutes
		row.HolidayMinutes += summary.HolidayMinutes
		row.AnomalyCount += len(summary.Anomalies)
	}

	out := make([]PeriodSummaryRow, 0, len(agg))
	for _, row := range agg {
		row.SuggestedDaysCount = min(26, row.DaysWorked)
		out = append(out, *row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].EmployeeID < out[j].EmployeeID })
	return out
}

func ValidateExportColumns(columns []string) ([]string, error) {
	allowed := map[string]bool{
		"employeeId": true, "employeeName": true, "occurredAt": true, "direction": true,
		"deviceName": true, "deviceUserId": true, "verification": true, "source": true,
		"note": true, "edited": true,
	}
	if len(columns) == 0 {
		return nil, errors.New("sélectionnez au moins une colonne")
	}
	seen := make(map[string]bool, len(columns))
	result := make([]string, 0, len(columns))
	for _, column := range columns {
		if !allowed[column] {
			return nil, fmt.Errorf("colonne d’export inconnue: %s", column)
		}
		if !seen[column] {
			seen[column] = true
			result = append(result, column)
		}
	}
	return result, nil
}
