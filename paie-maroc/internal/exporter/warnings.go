package exporter

import (
	"fmt"
	"slices"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Warning is a data problem an export worked around instead of refusing the
// whole file ("warn, never block"): the employee, the field, what is wrong and
// what was done (row left out, cell left blank, default used…). A line that
// would make the file invalid is left out, never written broken.
type Warning struct {
	EmployeeID string `json:"employeeId,omitempty"`
	Employee   string `json:"employee,omitempty"`
	Field      string `json:"field"`
	Message    string `json:"message"`
	Action     string `json:"action"`
}

// Actions shown to the user.
const (
	ActionExcluded = "salarié exclu du fichier"
	ActionBlank    = "cellule laissée vide"
	ActionDefault  = "valeur par défaut utilisée"
	ActionKept     = "ligne conservée, à vérifier"
	// ActionRules: the period's year has no confirmed rules file; the rows
	// were computed with the latest rules (payroll.RulesWarning).
	ActionRules = "calculé avec ces règles, à vérifier"
)

// RulesWarnings turns the unconfirmed-year warnings of a batch (or of a
// period: RulesWarningsFor) into export warnings, without employee.
func RulesWarnings(messages []string) []Warning {
	out := []Warning{}
	for _, message := range messages {
		out = append(out, Warning{Message: message, Action: ActionRules})
	}
	return out
}

// RulesWarningsFor is RulesWarnings for one pay period (AAAA-MM).
func RulesWarningsFor(period string) []Warning {
	if _, message := payroll.RulesFor(period); message != "" && strings.TrimSpace(period) != "" {
		return RulesWarnings([]string{message})
	}
	return []Warning{}
}

// maxWarnings bounds the list returned to the interface (a 100 000-row bulk
// export with one problem per row must not ship 100 000 warnings).
const maxWarnings = 500

func employeeName(employee payroll.Employee) string {
	return strings.TrimSpace(employee.LastName + " " + employee.FirstName)
}

func employeeWarning(employee payroll.Employee, field, message, action string) Warning {
	return Warning{
		EmployeeID: strings.TrimSpace(employee.ID),
		Employee:   employeeName(employee),
		Field:      field,
		Message:    message,
		Action:     action,
	}
}

// AppendWarnings appends extra to list, capped at maxWarnings with a final
// summary line counting what was left out.
func AppendWarnings(list []Warning, extra ...Warning) []Warning {
	for _, warning := range extra {
		switch {
		case len(list) < maxWarnings:
			list = append(list, warning)
		case len(list) == maxWarnings:
			list = append(list, Warning{Field: "avertissements", Message: "d'autres avertissements ont été omis", Action: "liste tronquée"})
		}
	}
	return list
}

// AppendNewWarnings is AppendWarnings without repeating a warning already in
// list (the same rules warning from several sites of one period).
func AppendNewWarnings(list []Warning, extra ...Warning) []Warning {
	for _, warning := range extra {
		if !slices.Contains(list, warning) {
			list = AppendWarnings(list, warning)
		}
	}
	return list
}

// summarize names the first warnings in an error message, for the case where
// every row was left out and there is no file to write.
func summarize(warnings []Warning) string {
	parts := []string{}
	for i, warning := range warnings {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("et %d autre(s)", len(warnings)-3))
			break
		}
		who := warning.EmployeeID
		if warning.Employee != "" {
			who = warning.Employee + " (" + warning.EmployeeID + ")"
		}
		parts = append(parts, strings.TrimSpace(who+" : "+warning.Message))
	}
	return strings.Join(parts, " ; ")
}

// BuildBatch calculates the payroll of an export without letting one bad
// record block the others (payroll.CalculateBatch returns no row at all as
// soon as one employee has an issue). An employee that cannot be calculated
// (missing name, invalid matricule, brut à zéro…) or repeats a matricule
// already in the batch is left out with a warning; a RIB shared by two
// employees is only reported.
func BuildBatch(employees []payroll.Employee) (payroll.BatchResult, []Warning) {
	result := payroll.BatchResult{Rows: []payroll.Result{}, RulesVersion: payroll.RulesVersion, RulesIDs: []string{}, RulesWarnings: []string{}}
	warnings := []Warning{}
	seenIDs := map[string]bool{}
	seenRIBs := map[string]string{}
	for _, employee := range employees {
		if issues := payroll.Validate(employee); len(issues) > 0 {
			for _, issue := range issues {
				warnings = AppendWarnings(warnings, employeeWarning(employee, issue.Field, issue.Message, ActionExcluded))
			}
			continue
		}
		id := strings.TrimSpace(employee.ID)
		if seenIDs[id] {
			warnings = AppendWarnings(warnings, employeeWarning(employee, "id", "ce matricule figure plusieurs fois dans la sélection", ActionExcluded))
			continue
		}
		row, err := payroll.Calculate(employee)
		if err != nil {
			warnings = AppendWarnings(warnings, employeeWarning(employee, "grossCentimes", err.Error(), ActionExcluded))
			continue
		}
		seenIDs[id] = true
		if rib := compactDigits(employee.RIB); rib != "" {
			if owner, exists := seenRIBs[rib]; exists {
				warnings = AppendWarnings(warnings, employeeWarning(employee, "rib", "ce RIB est aussi celui de "+owner, ActionKept))
			} else {
				seenRIBs[rib] = id
			}
		}
		result.Rows = append(result.Rows, row)
		result.RulesIDs = appendDistinct(result.RulesIDs, row.RulesID)
		result.RulesWarnings = appendDistinct(result.RulesWarnings, row.RulesWarning)
		result.GrossTotalCentimes += row.Employee.GrossCentimes
		result.NetTotalCentimes += row.NetPay
		result.EmployeeSocialTotal += row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
		result.IncomeTaxTotal += row.IncomeTax
		result.EmployerChargesTotal += row.EmployerCost - row.Employee.GrossCentimes
		result.EmployerCostCentimes += row.EmployerCost
	}
	// The unconfirmed-year warning comes first: it concerns every row.
	return result, AppendWarnings(RulesWarnings(result.RulesWarnings), warnings...)
}

func appendDistinct(list []string, value string) []string {
	if value == "" {
		return list
	}
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

// withRows replaces the rows of a batch and recomputes its totals.
func withRows(batch payroll.BatchResult, rows []payroll.Result) payroll.BatchResult {
	batch.Rows = rows
	batch.GrossTotalCentimes, batch.NetTotalCentimes = 0, 0
	batch.EmployeeSocialTotal, batch.IncomeTaxTotal = 0, 0
	batch.EmployerChargesTotal, batch.EmployerCostCentimes = 0, 0
	for _, row := range rows {
		batch.GrossTotalCentimes += row.Employee.GrossCentimes
		batch.NetTotalCentimes += row.NetPay
		batch.EmployeeSocialTotal += row.EmployeeCNSS + row.EmployeeAMO + row.EmployeeCIMR + row.MutuelleEmployee
		batch.IncomeTaxTotal += row.IncomeTax
		batch.EmployerChargesTotal += row.EmployerCost - row.Employee.GrossCentimes
		batch.EmployerCostCentimes += row.EmployerCost
	}
	return batch
}
