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
}

func encodeVariablesJSON(e payroll.Employee) string {
	raw, err := json.Marshal(periodVariables{
		OvertimeHours25:  e.OvertimeHours25,
		OvertimeHours50:  e.OvertimeHours50,
		OvertimeHours100: e.OvertimeHours100,
		Items:            e.Items,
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
// totals (masse brute) and legacy readers see the real amount.
func withComputedGross(e payroll.Employee) payroll.Employee {
	if !e.Itemized() {
		return e
	}
	if result, err := payroll.Calculate(e); err == nil {
		e.GrossCentimes = result.Employee.GrossCentimes
		e.ExemptCentimes = result.Employee.ExemptCentimes
		if e.TargetNetCentimes == 0 {
			e.BaseSalaryCentimes = result.Employee.BaseSalaryCentimes
		}
	}
	return e
}
