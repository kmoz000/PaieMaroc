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
}

func payTerms(e payroll.Employee) *periodPay {
	return &periodPay{
		BaseSalaryCentimes:       e.BaseSalaryCentimes,
		MutuelleEmployeeCentimes: e.MutuelleEmployeeCentimes,
		MutuelleEmployerCentimes: e.MutuelleEmployerCentimes,
		TargetNetCentimes:        e.TargetNetCentimes,
		CIMRRateBP:               e.CIMRRateBP,
	}
}

func encodeVariablesJSON(e payroll.Employee) string {
	raw, err := json.Marshal(periodVariables{
		OvertimeHours25:  e.OvertimeHours25,
		OvertimeHours50:  e.OvertimeHours50,
		OvertimeHours100: e.OvertimeHours100,
		Items:            e.Items,
		Pay:              payTerms(e),
	})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func applyVariablesJSON(e *payroll.Employee, raw string) {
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
	e.Items = v.Items
	if v.Pay != nil {
		e.BaseSalaryCentimes = v.Pay.BaseSalaryCentimes
		e.MutuelleEmployeeCentimes = v.Pay.MutuelleEmployeeCentimes
		e.MutuelleEmployerCentimes = v.Pay.MutuelleEmployerCentimes
		e.TargetNetCentimes = v.Pay.TargetNetCentimes
		e.CIMRRateBP = v.Pay.CIMRRateBP
	}
}

// decodePeriodEmployee finalizes a row read from payroll_entries joined with employees.
// Closed periods return the frozen snapshot taken at closing time so later edits of
// the employee master record never alter an issued payslip.
func decodePeriodEmployee(e *payroll.Employee, period, profileJSON, variablesJSON, snapshotJSON string) {
	if strings.TrimSpace(snapshotJSON) != "" {
		var frozen payroll.Employee
		if err := json.Unmarshal([]byte(snapshotJSON), &frozen); err == nil && frozen.ID == e.ID {
			*e = frozen
			e.Period = period
			return
		}
	}
	applyProfileJSON(e, profileJSON)
	applyVariablesJSON(e, variablesJSON)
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
