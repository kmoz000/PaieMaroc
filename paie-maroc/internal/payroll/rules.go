package payroll

// Rule values applied by the calculation core. They are the single source of
// the figures shown in the UI: internal/rulesref turns them into
// frontend/src/rules/engine-values.generated.ts (stale-file test in rulesref).
// Rates are basis points (1 % = 100), amounts centimes.

// Every legal value (IR barème, frais professionnels, family relief, CNSS,
// AMO, allocations familiales, TFP, CIMR, overtime majorations, seniority
// steps, SMIG and SMAG) lives in the versioned data files rules/ma/*.json,
// embedded in the binary (ruleset.go). They are read-only: no setting, MCP
// method, import or relay message can change them. Only validation bounds
// and the compatibility mirrors below are Go constants.

const (
	MaxOvertimeHours = 200
	MaxDependants    = 20
	MaxDaysWorked    = 30
	// MaxHoursWorked bounds the normal hours of an hourly employee's month.
	MaxHoursWorked = 300
	// MaxCNSSDays: the e-BDS declares at most 26 days a month.
	MaxCNSSDays = 26

	// Annual paid leave (Code du travail art. 231-232): 1.5 working days per
	// month of service (18 a year), + 1.5 days per full 5 years of seniority, capped at 30.
	LeaveBaseDaysPerYear     = 18.0
	LeaveDaysPerMonth        = 1.5
	LeaveSeniorityBonusDays  = 1.5
	LeaveSeniorityBonusYears = 5
	LeaveMaxDaysPerYear      = 30.0
)

// Compatibility mirrors of the current rules file, kept as constants because
// other packages use them in constant expressions. The engine never reads
// them; TestCompatConstantsMatchCurrentRules ties them to the latest file.
const (
	// SMIGHourlyCentimes: rules file minimumWage.smigHourlyCentimes.
	SMIGHourlyCentimes = int64(1792)
	// EmployeeAMORateBP: rules file amo.employeeRateBp.
	EmployeeAMORateBP = int64(226)
)

// Reference-only figures: shown in the UI, never applied or enforced by the calculation.
const (
	// Legal annual working time (Code du travail art. 184).
	LegalAnnualHoursNonAgricultural = 2288
	LegalAnnualHoursAgricultural    = 2496
)

// SeniorityTier is one step of the seniority bonus (Code du travail art. 350).
type SeniorityTier struct {
	MinYears int `json:"minYears"`
	RateBP   int `json:"rateBp"`
}

// TaxBracket is one line of the annual IR barème: rate and "somme à déduire".
// UpToAnnualCentimes == 0 marks the last (open) bracket.
type TaxBracket struct {
	UpToAnnualCentimes      int64 `json:"upToAnnualCentimes"`
	RateBP                  int64 `json:"rateBp"`
	DeductionAnnualCentimes int64 `json:"deductionAnnualCentimes"`
}

// ProfessionalExpenseRule is the "frais professionnels" deduction of a year:
// RateBP of the annual gross (HighIncomeRateBP above the threshold, when set),
// capped at CapAnnualCentimes.
type ProfessionalExpenseRule struct {
	RateBP                    int64 `json:"rateBp"`
	HighIncomeRateBP          int64 `json:"highIncomeRateBp"`
	HighIncomeThresholdAnnual int64 `json:"highIncomeThresholdAnnualCentimes"`
	CapAnnualCentimes         int64 `json:"capAnnualCentimes"`
	HasHighIncomeThreshold    bool  `json:"hasHighIncomeThreshold"`
}

// IncomeTaxBrackets returns the annual IR barème applied to a payroll year
// (the rules in force on 1 January of that year).
func IncomeTaxBrackets(year int) []TaxBracket {
	return append([]TaxBracket(nil), rulesForYear(year).IncomeTaxBrackets...)
}

// ProfessionalExpense returns the frais professionnels rule of a payroll year.
func ProfessionalExpense(year int) ProfessionalExpenseRule {
	return rulesForYear(year).ProfessionalExpense
}

// FamilyReliefPerDependantAnnual returns the annual IR reduction per dependant (CGI art. 74).
func FamilyReliefPerDependantAnnual(year int) int64 {
	return rulesForYear(year).FamilyRelief.PerDependantAnnualCentimes
}

// overtimeMultiplierPercent turns a majoration into the paid percentage (25 % → 125).
func overtimeMultiplierPercent(majorationBP int64) int64 {
	return (10_000 + majorationBP) / 100
}
