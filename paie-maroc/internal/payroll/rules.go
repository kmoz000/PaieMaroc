package payroll

// Rule values applied by the calculation core. They are the single source of
// the figures shown in the UI: internal/rulesref turns them into
// frontend/src/rules/engine-values.generated.ts (stale-file test in rulesref).
// Rates are basis points (1 % = 100), amounts centimes.

const (
	// CNSSMonthlyCeilingCentimes caps the CNSS (prestations sociales) base: 6 000 MAD a month.
	CNSSMonthlyCeilingCentimes = int64(600_000)
	EmployeeCNSSRateBP         = int64(448)
	EmployerCNSSRateBP         = int64(898)
	// AMO has no ceiling. The employer pays the 2.26 % share plus a 1.85 % participation.
	EmployeeAMORateBP              = int64(226)
	EmployerAMOParticipationRateBP = int64(185)
	EmployerAMORateBP              = EmployeeAMORateBP + EmployerAMOParticipationRateBP
	// Employer-only contributions, without ceiling.
	FamilyAllowanceRateBP = int64(640)
	TrainingTaxRateBP     = int64(160)
	// CIMR: the employer share is 1.3 × the employee rate (tenths), employee rate 0–12 %.
	CIMREmployerFactorTenths = int64(13)
	MaxCIMRRateBP            = 1200

	// Overtime majorations (Code du travail art. 201), basis points over the hourly rate.
	OvertimeMajoration25BP  = int64(2500)
	OvertimeMajoration50BP  = int64(5000)
	OvertimeMajoration100BP = int64(10000)
	MaxOvertimeHours        = 200

	// IR family reduction (CGI art. 74) is capped at this many dependants.
	MaxFamilyReliefDependants = 6
	MaxDependants             = 20
	MaxDaysWorked             = 30

	// Annual paid leave (Code du travail art. 231-232): 1.5 working days per
	// month of service (18 a year), + 1.5 days per full 5 years of seniority, capped at 30.
	LeaveBaseDaysPerYear     = 18.0
	LeaveDaysPerMonth        = 1.5
	LeaveSeniorityBonusDays  = 1.5
	LeaveSeniorityBonusYears = 5
	LeaveMaxDaysPerYear      = 30.0
)

// Reference-only figures: shown in the UI, never applied or enforced by the calculation.
const (
	// SMIGHourlyCentimes is the non-agricultural minimum wage from 1 January 2026 (décret 2.25.983, à confirmer).
	SMIGHourlyCentimes = int64(1792)
	// SMAGDailyCentimes is the agricultural minimum wage (start date à confirmer).
	SMAGDailyCentimes = int64(9744)
	// Legal annual working time (Code du travail art. 184).
	LegalAnnualHoursNonAgricultural = 2288
	LegalAnnualHoursAgricultural    = 2496
)

// SeniorityTier is one step of the seniority bonus (Code du travail art. 350).
type SeniorityTier struct {
	MinYears int `json:"minYears"`
	RateBP   int `json:"rateBp"`
}

// SeniorityTiers lists the seniority bonus steps in ascending order.
var SeniorityTiers = []SeniorityTier{
	{MinYears: 2, RateBP: 500},
	{MinYears: 5, RateBP: 1000},
	{MinYears: 12, RateBP: 1500},
	{MinYears: 20, RateBP: 2000},
	{MinYears: 25, RateBP: 2500},
}

// TaxBracket is one line of the annual IR barème: rate and "somme à déduire".
// UpToAnnualCentimes == 0 marks the last (open) bracket.
type TaxBracket struct {
	UpToAnnualCentimes      int64 `json:"upToAnnualCentimes"`
	RateBP                  int64 `json:"rateBp"`
	DeductionAnnualCentimes int64 `json:"deductionAnnualCentimes"`
}

var (
	// Barème in force from 2010 to 2024 (before LF 2025).
	incomeTaxBrackets2010 = []TaxBracket{
		{3_000_000, 0, 0},
		{5_000_000, 1_000, 300_000},
		{6_000_000, 2_000, 800_000},
		{8_000_000, 3_000, 1_400_000},
		{18_000_000, 3_400, 1_720_000},
		{0, 3_800, 2_440_000},
	}
	// Barème from LF 2025.
	incomeTaxBrackets2025 = []TaxBracket{
		{4_000_000, 0, 0},
		{6_000_000, 1_000, 400_000},
		{8_000_000, 2_000, 1_000_000},
		{10_000_000, 3_000, 1_800_000},
		{18_000_000, 3_400, 2_200_000},
		{0, 3_700, 2_740_000},
	}
)

// IncomeTaxBrackets returns the annual IR barème applied to a payroll year.
func IncomeTaxBrackets(year int) []TaxBracket {
	if year <= 2024 {
		return incomeTaxBrackets2010
	}
	return incomeTaxBrackets2025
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

// ProfessionalExpense returns the frais professionnels rule of a payroll year.
func ProfessionalExpense(year int) ProfessionalExpenseRule {
	if year <= 2022 {
		// Before LF 2023: 20 % capped at 30 000 MAD a year.
		return ProfessionalExpenseRule{RateBP: 2_000, HighIncomeRateBP: 2_000, CapAnnualCentimes: 3_000_000}
	}
	return ProfessionalExpenseRule{
		RateBP: 3_500, HighIncomeRateBP: 2_500, HighIncomeThresholdAnnual: 7_800_000,
		CapAnnualCentimes: 3_500_000, HasHighIncomeThreshold: true,
	}
}

// FamilyReliefPerDependantAnnual returns the annual IR reduction per dependant (CGI art. 74).
func FamilyReliefPerDependantAnnual(year int) int64 {
	return familyReliefPerDependantAnnual(year)
}

// overtimeMultiplierPercent turns a majoration into the paid percentage (25 % → 125).
func overtimeMultiplierPercent(majorationBP int64) int64 {
	return (10_000 + majorationBP) / 100
}
