package payroll_test

import (
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

func TestCalculate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		employee         payroll.Employee
		wantCNSS         int64
		wantAMO          int64
		wantIncomeTax    int64
		wantNetPay       int64
		wantEmployerCost int64
	}{
		{
			name:             "salary below CNSS cap",
			employee:         validEmployee(500_000),
			wantCNSS:         22_400,
			wantAMO:          11_300,
			wantIncomeTax:    0,
			wantNetPay:       466_300,
			wantEmployerCost: 605_450,
		},
		{
			name:             "CNSS contribution is capped",
			employee:         validEmployee(1_000_000),
			wantCNSS:         26_880,
			wantAMO:          22_600,
			wantIncomeTax:    60_156,
			wantNetPay:       890_364,
			wantEmployerCost: 1_174_980,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := payroll.Calculate(tt.employee)
			if err != nil {
				t.Fatalf("Calculate() error = %v", err)
			}
			if got.EmployeeCNSS != tt.wantCNSS {
				t.Errorf("EmployeeCNSS = %d, want %d", got.EmployeeCNSS, tt.wantCNSS)
			}
			if got.EmployeeAMO != tt.wantAMO {
				t.Errorf("EmployeeAMO = %d, want %d", got.EmployeeAMO, tt.wantAMO)
			}
			if got.IncomeTax != tt.wantIncomeTax {
				t.Errorf("IncomeTax = %d, want %d", got.IncomeTax, tt.wantIncomeTax)
			}
			if got.NetPay != tt.wantNetPay {
				t.Errorf("NetPay = %d, want %d", got.NetPay, tt.wantNetPay)
			}
			if got.EmployerCost != tt.wantEmployerCost {
				t.Errorf("EmployerCost = %d, want %d", got.EmployerCost, tt.wantEmployerCost)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		mutate    func(*payroll.Employee)
		wantField string
	}{
		{
			name:      "invalid employee id",
			mutate:    func(employee *payroll.Employee) { employee.ID = "EMP 001!" },
			wantField: "id",
		},
		{
			name:      "missing first name",
			mutate:    func(employee *payroll.Employee) { employee.FirstName = " " },
			wantField: "firstName",
		},
		{
			name:      "invalid CIN",
			mutate:    func(employee *payroll.Employee) { employee.CIN = "123" },
			wantField: "cin",
		},
		{
			name:      "invalid CNSS length",
			mutate:    func(employee *payroll.Employee) { employee.CNSS = "123" },
			wantField: "cnss",
		},
		{
			name:      "invalid RIB length",
			mutate:    func(employee *payroll.Employee) { employee.RIB = "123" },
			wantField: "rib",
		},
		{
			name:      "invalid days",
			mutate:    func(employee *payroll.Employee) { employee.DaysWorked = 31 },
			wantField: "daysWorked",
		},
		{
			name:      "too many dependants",
			mutate:    func(employee *payroll.Employee) { employee.Dependants = 21 },
			wantField: "dependants",
		},
		{
			name:      "zero gross amount",
			mutate:    func(employee *payroll.Employee) { employee.GrossCentimes = 0 },
			wantField: "grossCentimes",
		},
		{
			name:      "negative exempt amount",
			mutate:    func(employee *payroll.Employee) { employee.ExemptCentimes = -1 },
			wantField: "exemptCentimes",
		},
		{
			name:      "negative advance amount",
			mutate:    func(employee *payroll.Employee) { employee.AdvanceCentimes = -1 },
			wantField: "advanceCentimes",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			employee := validEmployee(500_000)
			tt.mutate(&employee)
			issues := payroll.Validate(employee)
			if len(issues) == 0 {
				t.Fatal("Validate() returned no issue")
			}
			if issues[0].Field != tt.wantField {
				t.Errorf("first field = %q, want %q", issues[0].Field, tt.wantField)
			}
		})
	}
}

func TestValidateAllowsPendingCNSSForNewEntrant(t *testing.T) {
	t.Parallel()
	employee := validEmployee(500_000)
	employee.CNSS = ""
	if issues := payroll.Validate(employee); len(issues) != 0 {
		t.Fatalf("Validate() = %+v, want no issue", issues)
	}
}

func TestCalculateBatchRejectsDuplicates(t *testing.T) {
	t.Parallel()

	first := validEmployee(500_000)
	second := validEmployee(600_000)
	second.FirstName = "Sara"
	second.CIN = "BE654321"
	second.CNSS = "213456785"

	_, issues := payroll.CalculateBatch([]payroll.Employee{first, second})
	if len(issues) != 2 {
		t.Fatalf("issues count = %d, want 2", len(issues))
	}
}

func TestCalculateFamilyRelief2026AndSeniority(t *testing.T) {
	t.Parallel()

	withoutDependants := validEmployee(1_000_000)
	res0, err := payroll.Calculate(withoutDependants)
	if err != nil {
		t.Fatalf("Calculate(0 dependants) error = %v", err)
	}

	withTwoDependants := validEmployee(1_000_000)
	withTwoDependants.Dependants = 2
	withTwoDependants.HireDate = "2020-01-01"
	res2, err := payroll.Calculate(withTwoDependants)
	if err != nil {
		t.Fatalf("Calculate(2 dependants) error = %v", err)
	}
	// CGI 2026 art. 74: 600 MAD/year per dependant = 50 MAD/month (5,000 centimes) per dependant.
	if diff := res0.IncomeTax - res2.IncomeTax; diff != 10_000 {
		t.Fatalf("family relief diff = %d, want 10000 centimes", diff)
	}
	if res2.SeniorityRateBP != 1000 {
		t.Fatalf("SeniorityRateBP = %d, want 1000 (10%% for >=5 years)", res2.SeniorityRateBP)
	}
	if got := payroll.AnnualLeaveEntitlementDays(10); got != 21.0 {
		t.Fatalf("AnnualLeaveEntitlementDays(10) = %v, want 21.0", got)
	}
	if got := payroll.AnnualLeaveEntitlementDays(45); got != 30.0 {
		t.Fatalf("AnnualLeaveEntitlementDays(45) = %v, want 30.0 (capped)", got)
	}
}

func validEmployee(gross int64) payroll.Employee {
	return payroll.Employee{
		ID:             "EMP-001",
		FirstName:      "Amine",
		LastName:       "Alaoui",
		CIN:            "AB123456",
		CNSS:           "168764720",
		RIB:            "011780000012345678901296",
		DaysWorked:     26,
		Dependants:     0,
		GrossCentimes:  gross,
		ExemptCentimes: 0,
	}
}

func TestValidateForSaveAcceptsAnyNineDigitCNSS(t *testing.T) {
	employee := validEmployee(800_000)
	// No check digit is enforced: real CNSS numbers fail every known key.
	for _, ok := range []string{"123456789", "123456784", "123 456 784", "", "999999999"} {
		employee.CNSS = ok
		// An empty CNSS now carries a non-blocking advisory; it must not block.
		if blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee)); len(blocking) != 0 {
			t.Fatalf("CNSS %q blocked: %+v", ok, blocking)
		}
	}
	employee.CNSS = "12345678"
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee)); len(blocking) != 1 || blocking[0].Field != "cnss" {
		t.Fatalf("8-digit CNSS not blocked: %+v", blocking)
	}
}

// Cash and cheque employees have no RIB; a transfer employee may still lack one.
func TestRIBOptionalAndPaymentMethod(t *testing.T) {
	employee := validEmployee(800_000)
	employee.RIB = ""
	// An empty RIB (cash/cheque) now carries a non-blocking advisory; not blocked.
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee)); len(blocking) != 0 {
		t.Fatalf("empty RIB blocked: %+v", blocking)
	}
	employee.RIB = "1234"
	if blocking := payroll.BlockingIssues(payroll.ValidateForSave(employee)); len(blocking) != 1 || blocking[0].Field != "rib" {
		t.Fatalf("short RIB not blocked: %+v", blocking)
	}
	for method, transfer := range map[string]bool{"": true, "Virement": true, "virement": true, "Espèces": false, "Chèque": false} {
		employee.PaymentMethod = method
		if employee.PaidByTransfer() != transfer {
			t.Errorf("PaidByTransfer(%q) = %v", method, !transfer)
		}
	}
}
