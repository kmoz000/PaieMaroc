package store

import (
	"strings"
	"testing"
)

// The CSV import follows the "warn, never block" model: a wrong RIB key and a
// control character in a name are surfaced as warnings and the row is kept
// (sanitized), where both were a hard rejection before.
func TestEmployeeFromRecordWarnsNeverBlocks(t *testing.T) {
	t.Parallel()
	columns := map[string]int{
		"matricule": 0, "prenom": 1, "nom": 2, "cin": 3, "cnss": 4, "rib": 5,
		"jours": 6, "personnes_a_charge": 7, "salaire_brut_mad": 8, "exonere_mad": 9, "avance_mad": 10,
	}
	record := []string{
		"EMP-001", "Amine", "Ala\x07oui", "AB123456", "", "011780000012345678901297",
		"26", "0", "8000", "", "",
	}
	employee, warnings, err := employeeFromRecord(record, columns)
	if err != nil {
		t.Fatalf("row with a bad RIB key / control char must not be rejected: %v", err)
	}
	if employee.LastName != "Alaoui" {
		t.Errorf("control character not stripped: %q", employee.LastName)
	}
	joined := strings.Join(warnings, " | ")
	if !strings.Contains(joined, "lastName") || !strings.Contains(joined, "clé du RIB") {
		t.Errorf("expected lastName and RIB-key warnings, got %q", joined)
	}

	// A calculation-blocking value (bad CIN) is still rejected.
	bad := append([]string(nil), record...)
	bad[3] = "BAD"
	if _, _, err := employeeFromRecord(bad, columns); err == nil {
		t.Errorf("a malformed CIN must still be rejected")
	}
}
