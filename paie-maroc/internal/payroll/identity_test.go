package payroll

import "testing"

func TestSamePerson(t *testing.T) {
	base := Employee{ID: "EMP-1", CIN: "AB123456", PersonUID: "uid-a"}
	cases := []struct {
		name     string
		incoming Employee
		want     bool
	}{
		{"same UID, CIN corrected", Employee{CIN: "AB123457", PersonUID: "uid-a"}, true},
		{"same CIN, UIDs minted apart", Employee{CIN: "ab 123456", PersonUID: "uid-b"}, true},
		{"other UID and other CIN", Employee{CIN: "CD999999", PersonUID: "uid-b"}, false},
		{"older client: other CIN", Employee{CIN: "CD999999"}, false},
		{"older client: same CIN", Employee{CIN: "AB123456"}, true},
		{"nothing to compare", Employee{}, true},
		{"foreign document differs", Employee{IDDocType: IDDocPassport, IDDocNumber: "P1234567"}, false},
	}
	for _, c := range cases {
		local := base
		if c.name == "older client: other CIN" || c.name == "older client: same CIN" {
			local.PersonUID = ""
		}
		if got := SamePerson(local, c.incoming); got != c.want {
			t.Errorf("%s: SamePerson = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestNationalityAndDocuments(t *testing.T) {
	for _, value := range []string{"", "Marocaine", "marocain", "MA", "مغربية"} {
		if !(Employee{Nationality: value}).IsMoroccan() {
			t.Errorf("%q not read as Moroccan", value)
		}
	}
	if (Employee{Nationality: "Française"}).IsMoroccan() {
		t.Error("Française read as Moroccan")
	}
	for input, want := range map[string]string{"Passeport": IDDocPassport, "carte de séjour": IDDocResidence, "CIN": IDDocCIN, "": ""} {
		if got, ok := ParseIDDocType(input); !ok || got != want {
			t.Errorf("ParseIDDocType(%q) = %q, %v", input, got, ok)
		}
	}
	if _, ok := ParseIDDocType("permis"); ok {
		t.Error("unknown document type accepted")
	}
	foreign := Employee{Nationality: "Sénégalaise", IDDocType: IDDocResidence, IDDocNumber: "E123456"}
	if got := foreign.IdentityDocument(); got != "Carte de séjour E123456" {
		t.Errorf("IdentityDocument = %q", got)
	}
}

func TestExitValidation(t *testing.T) {
	employee := Employee{HireDate: "2024-05-01", ExitDate: "2024-04-30", ExitReason: "demission"}
	issues := ValidateIdentityFields(employee)
	if len(issues) != 1 || issues[0].Field != "exitDate" {
		t.Fatalf("exit before hire: %+v", issues)
	}
	employee.ExitDate = "2024-05-01"
	if issues := ValidateIdentityFields(employee); len(issues) != 0 {
		t.Fatalf("exit on hire day refused: %+v", issues)
	}
	employee.ExitReason = ""
	if issues := ValidateIdentityFields(employee); len(issues) != 1 || issues[0].Field != "exitReason" {
		t.Fatalf("exit without reason: %+v", issues)
	}
	if month := (Employee{ExitDate: "2026-03-15"}).ExitMonth(); month != "2026-03" {
		t.Fatalf("ExitMonth = %q", month)
	}
}
