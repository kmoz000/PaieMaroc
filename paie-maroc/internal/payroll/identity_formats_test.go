package payroll

import (
	"strings"
	"testing"
)

func TestValidateForSaveMoroccanFormats(t *testing.T) {
	base := Employee{ID: "EMP-1", FirstName: "Amine", LastName: "Alaoui", CIN: "AB123456", CNSS: "168764720",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 500_000}
	if issues := ValidateForSave(base); len(issues) > 0 {
		t.Fatalf("valid employee refused: %+v", issues)
	}
	optional := base
	optional.Phone, optional.Email, optional.CIMRNumber, optional.MutuelleNumber = "+212 6 12 34 56 78", "rh@atlas.ma", "0123456", "MUT-000123"
	if issues := ValidateForSave(optional); len(issues) > 0 {
		t.Fatalf("well-formed optional fields refused: %+v", issues)
	}
	for field, mutate := range map[string]func(*Employee){
		"rib":            func(e *Employee) { e.RIB = "011780000012345678901297" },
		"phone":          func(e *Employee) { e.Phone = "0412345678" },
		"email":          func(e *Employee) { e.Email = "rh@atlas" },
		"cimrNumber":     func(e *Employee) { e.CIMRNumber = "12/34" },
		"mutuelleNumber": func(e *Employee) { e.MutuelleNumber = "-1" },
		"address":        func(e *Employee) { e.Address = strings.Repeat("a", 201) },
		"childrenCount":  func(e *Employee) { e.ChildrenCount = 21 },
	} {
		employee := base
		mutate(&employee)
		issues := ValidateForSave(employee)
		if len(issues) != 1 || issues[0].Field != field {
			t.Errorf("%s: issues = %+v", field, issues)
		}
	}
	// Calculation-time Validate stays lenient: a stored RIB with a wrong key
	// or a malformed phone must not stop an existing payroll from computing.
	legacy := base
	legacy.RIB, legacy.Phone = "011780000012345678901297", "n/a"
	if issues := Validate(legacy); len(issues) > 0 {
		t.Fatalf("Validate must stay lenient: %+v", issues)
	}
}
