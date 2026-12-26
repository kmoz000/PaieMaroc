package store

import (
	"encoding/json"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// periodVariables holds the monthly variable elements of one payroll entry.
type periodVariables struct {
	OvertimeHours25  float64           `json:"overtimeHours25,omitempty"`
	OvertimeHours50  float64           `json:"overtimeHours50,omitempty"`
	OvertimeHours100 float64           `json:"overtimeHours100,omitempty"`
	Items            []payroll.PayItem `json:"items,omitempty"`
	// HalfDay: half a day on top of days_worked (whole days, kept an integer).
	HalfDay bool `json:"halfDay,omitempty"`
	// HoursWorked: normal hours of the month of an hourly employee (0 = from the days).
	HoursWorked float64 `json:"hoursWorked,omitempty"`
	// CNSSDays: the navette's days with a paid presence (a half day counts
	// 1), the days declared to the CNSS (payroll.Employee.CNSSDays).
	CNSSDays int `json:"cnssDays,omitempty"`
	// Pay freezes the contractual terms used by this month, so editing another
	// month (which also updates the master record) never changes it. Absent in
	// rows written before it existed: the master profile applies.
	Pay *periodPay `json:"pay,omitempty"`
}

type periodPay struct {
	BaseSalaryCentimes       int64 `json:"baseSalaryCentimes"`
	MutuelleEmployeeCentimes int64 `json:"mutuelleEmployeeCentimes"`
	MutuelleEmployerCentimes int64 `json:"mutuelleEmployerCentimes"`
	TargetNetCentimes        int64 `json:"targetNetCentimes"`
	CIMRRateBP               int   `json:"cimrRateBp"`
	HourlyPaid               bool  `json:"hourlyPaid,omitempty"`
	HourlyRateCentimes       int64 `json:"hourlyRateCentimes,omitempty"`
	DailyPaid                bool  `json:"dailyPaid,omitempty"`
	DailyRateCentimes        int64 `json:"dailyRateCentimes,omitempty"`
}

func payTerms(e payroll.Employee) *periodPay {
	return &periodPay{
		BaseSalaryCentimes:       e.BaseSalaryCentimes,
		MutuelleEmployeeCentimes: e.MutuelleEmployeeCentimes,
		MutuelleEmployerCentimes: e.MutuelleEmployerCentimes,
		TargetNetCentimes:        e.TargetNetCentimes,
		CIMRRateBP:               e.CIMRRateBP,
		HourlyPaid:               e.HourlyPaid,
		HourlyRateCentimes:       e.HourlyRateCentimes,
		DailyPaid:                e.DailyPaid,
		DailyRateCentimes:        e.DailyRateCentimes,
	}
}

func encodeVariablesJSON(e payroll.Employee) string {
	raw, err := json.Marshal(periodVariables{
		OvertimeHours25:  e.OvertimeHours25,
		OvertimeHours50:  e.OvertimeHours50,
		OvertimeHours100: e.OvertimeHours100,
		Items:            e.Items,
		HalfDay:          e.HalfDay,
		HoursWorked:      e.HoursWorked,
		CNSSDays:         e.CNSSDays,
		Pay:              payTerms(e),
	})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

// applyVariablesJSON reads the month's variables. « Soumis ancienneté »: an
// item without the flag (saved before it existed, or sent by an older client,
// an import or MCP) stays out of the seniority base, as v0.5.29 computed it,
// so an upgrade never changes an open month and every poste of a group (and
// a restored backup) computes the same pay from the same data. derive: write
// the item-type default instead (a month being created: CreatePeriod).
func applyVariablesJSON(e *payroll.Employee, raw string, derive bool) {
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return
	}
	var v periodVariables
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return
	}
	e.OvertimeHours25 = v.OvertimeHours25
	e.OvertimeHours50 = v.OvertimeHours50
	e.OvertimeHours100 = v.OvertimeHours100
	e.Items = payroll.WithSeniorityFlags(v.Items, derive)
	e.HalfDay, e.HoursWorked, e.CNSSDays = v.HalfDay, v.HoursWorked, v.CNSSDays
	if v.Pay != nil {
		e.BaseSalaryCentimes = v.Pay.BaseSalaryCentimes
		e.MutuelleEmployeeCentimes = v.Pay.MutuelleEmployeeCentimes
		e.MutuelleEmployerCentimes = v.Pay.MutuelleEmployerCentimes
		e.TargetNetCentimes = v.Pay.TargetNetCentimes
		e.CIMRRateBP = v.Pay.CIMRRateBP
		e.HourlyPaid, e.HourlyRateCentimes = v.Pay.HourlyPaid, v.Pay.HourlyRateCentimes
		e.DailyPaid, e.DailyRateCentimes = v.Pay.DailyPaid, v.Pay.DailyRateCentimes
	}
}

// decodePeriodEmployee finalizes a row read from payroll_entries joined with employees.
// Closed periods return the frozen snapshot taken at closing time so later edits of
// the employee master record never alter an issued payslip.
// keepUnsetSeniority returns items with the « soumis ancienneté » flag cleared
// where the stored variables (raw) had none, item by item.
func keepUnsetSeniority(items []payroll.PayItem, raw string) []payroll.PayItem {
	var stored struct {
		Items []struct {
			Seniority *bool `json:"seniority"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil || len(stored.Items) != len(items) {
		return items
	}
	out := append([]payroll.PayItem(nil), items...)
	for i := range out {
		if stored.Items[i].Seniority == nil {
			out[i].Seniority = nil
		}
	}
	return out
}

// keepLegacySeniority keeps unset the « soumis ancienneté » flag of the items
// stored without it (saved before it existed): an open month reads them as
// false (decodePeriodEmployee) and a form sends that false back unchanged.
// Stored unset, the month computes the same pay and the next month created
// from it still writes the item-type default. An item is matched by code,
// kind and label; an explicit true (ticked in the form) is kept.
func keepLegacySeniority(items []payroll.PayItem, raw string) []payroll.PayItem {
	var stored struct {
		Items []struct {
			Code      string `json:"code"`
			Label     string `json:"label"`
			Kind      string `json:"kind"`
			Seniority *bool  `json:"seniority"`
		} `json:"items"`
	}
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &stored) != nil || len(stored.Items) == 0 {
		return items
	}
	unset := map[string]int{}
	for _, item := range stored.Items {
		if item.Seniority == nil {
			unset[item.Code+"\x00"+item.Kind+"\x00"+item.Label]++
		}
	}
	if len(unset) == 0 {
		return items
	}
	out := append([]payroll.PayItem(nil), items...)
	for i := range out {
		key := out[i].Code + "\x00" + out[i].Kind + "\x00" + out[i].Label
		if out[i].Seniority != nil && !*out[i].Seniority && unset[key] > 0 {
			unset[key]--
			out[i].Seniority = nil
		}
	}
	return out
}

func decodePeriodEmployee(e *payroll.Employee, period, profileJSON, variablesJSON, snapshotJSON string) {
	if strings.TrimSpace(snapshotJSON) != "" {
		var frozen payroll.Employee
		if err := json.Unmarshal([]byte(snapshotJSON), &frozen); err == nil && frozen.ID == e.ID {
			// Payslips frozen before « soumis ancienneté » computed the seniority
			// bonus on base salary and overtime only: their items stay out of the
			// base so an issued payslip never changes.
			frozen.Items = payroll.WithSeniorityFlags(frozen.Items, false)
			// Frozen before the per-day CNSS count (no cnssDays): the days
			// are declared as they were then.
			frozen.CNSSLegacy = !strings.Contains(snapshotJSON, `"cnssDays"`)
			*e = frozen
			e.Period = period
			return
		}
	}
	applyProfileJSON(e, profileJSON)
	e.HoursWorked = 0 // the month's hours come from its variables only
	applyVariablesJSON(e, variablesJSON, false)
	e.Period = period
}

func snapshotEmployeeJSON(e payroll.Employee) (string, error) {
	raw, err := json.Marshal(e)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// withComputedGross stores the calculated gross for itemized employees so period
// totals (masse brute) and legacy readers see the real amount. ExemptCentimes is
// an input (extra exempt amount) to which the calculation adds the non-taxable
// items: it must not be replaced by the computed total, or the items would be
// counted again on the next read (and compound on every save).
func withComputedGross(e payroll.Employee) payroll.Employee {
	if !e.Itemized() {
		return e
	}
	if result, err := payroll.Calculate(e); err == nil {
		e.GrossCentimes = result.Employee.GrossCentimes
		if e.TargetNetCentimes == 0 {
			e.BaseSalaryCentimes = result.Employee.BaseSalaryCentimes
		}
	}
	return e
}
