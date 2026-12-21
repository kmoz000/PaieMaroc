// Package rulesref collects the rule values applied by the engine (payroll,
// attendance, hrdocs, exporter, mavalid) into one snapshot. The UI never
// types these figures: the legal tooltips read
// frontend/src/rules/engine-values.generated.ts, written from Snapshot().
//
// Regenerate after changing a rule:
//
//	RULESREF_UPDATE=1 go test ./internal/rulesref
package rulesref

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// FirstYear and LastYear bound the year-dependent snapshots: every year
// before FirstYear uses FirstYear's rules, every year after LastYear uses
// LastYear's (checked by TestYearRegimesCovered). They follow the versioned
// rules files of internal/payroll (rules/ma/*.json).
const (
	FirstYear = 2020
	LastYear  = 2031
)

// GeneratedPath is the TS file, relative to the module root.
const GeneratedPath = "frontend/src/rules/engine-values.generated.ts"

type YearRules struct {
	// RulesID is the rules file applied to the year (MA-<effective date>).
	RulesID string `json:"rulesId"`
	// Citations: the law of each year-dependent rule (tooltip sources).
	Citations payroll.Citations `json:"citations"`
	// SMIGMonthlyCentimes: the verified monthly SMIG of the year (0: none
	// verified, the UI then skips its SMIG warning like the engine).
	SMIGMonthlyCentimes                    int64                           `json:"smigMonthlyCentimes"`
	IncomeTaxBrackets                      []payroll.TaxBracket            `json:"incomeTaxBrackets"`
	ProfessionalExpense                    payroll.ProfessionalExpenseRule `json:"professionalExpense"`
	FamilyReliefPerDependantAnnualCentimes int64                           `json:"familyReliefPerDependantAnnualCentimes"`
}

type Snapshot struct {
	RulesVersion           string `json:"rulesVersion"`
	AttendanceRulesVersion string `json:"attendanceRulesVersion"`
	CNSS                   struct {
		EmployeeRateBP         int64 `json:"employeeRateBp"`
		EmployerRateBP         int64 `json:"employerRateBp"`
		MonthlyCeilingCentimes int64 `json:"monthlyCeilingCentimes"`
	} `json:"cnss"`
	AMO struct {
		EmployeeRateBP              int64 `json:"employeeRateBp"`
		EmployerRateBP              int64 `json:"employerRateBp"`
		EmployerParticipationRateBP int64 `json:"employerParticipationRateBp"`
	} `json:"amo"`
	EmployerOnly struct {
		FamilyAllowanceRateBP int64 `json:"familyAllowanceRateBp"`
		TrainingTaxRateBP     int64 `json:"trainingTaxRateBp"`
	} `json:"employerOnly"`
	CIMR struct {
		EmployerFactorTenths int64 `json:"employerFactorTenths"`
		MaxEmployeeRateBP    int   `json:"maxEmployeeRateBp"`
	} `json:"cimr"`
	Overtime struct {
		Majoration25BP  int64 `json:"majoration25Bp"`
		Majoration50BP  int64 `json:"majoration50Bp"`
		Majoration100BP int64 `json:"majoration100Bp"`
		MaxHours        int   `json:"maxHours"`
	} `json:"overtime"`
	WorkTime struct {
		StandardMonthlyHours       int `json:"standardMonthlyHours"`
		StandardMonthlyDays        int `json:"standardMonthlyDays"`
		MaxDaysWorked              int `json:"maxDaysWorked"`
		LegalWeeklyHours           int `json:"legalWeeklyHours"`
		AnnualHoursNonAgricultural int `json:"annualHoursNonAgricultural"`
		AnnualHoursAgricultural    int `json:"annualHoursAgricultural"`
		MinWorkingAge              int `json:"minWorkingAge"`
	} `json:"workTime"`
	AttendancePremiums struct {
		DayBP       int `json:"dayBp"`
		NightBP     int `json:"nightBp"`
		RestDayBP   int `json:"restDayBp"`
		RestNightBP int `json:"restNightBp"`
	} `json:"attendancePremiums"`
	Family struct {
		MaxReliefDependants int `json:"maxReliefDependants"`
		MaxDependants       int `json:"maxDependants"`
	} `json:"family"`
	Seniority []payroll.SeniorityTier `json:"seniority"`
	// SeniorityExcludedCodes: taxable item codes outside the seniority base by
	// default (payroll.DefaultSeniorityBase); the pay-items editor uses them.
	SeniorityExcludedCodes []string `json:"seniorityExcludedCodes"`
	Leave                  struct {
		BaseDaysPerYear     float64 `json:"baseDaysPerYear"`
		DaysPerMonth        float64 `json:"daysPerMonth"`
		SeniorityBonusDays  float64 `json:"seniorityBonusDays"`
		SeniorityBonusYears int     `json:"seniorityBonusYears"`
		MaxDaysPerYear      float64 `json:"maxDaysPerYear"`
	} `json:"leave"`
	MinimumWage struct {
		SMIGHourlyCentimes  int64 `json:"smigHourlyCentimes"`
		SMIGMonthlyCentimes int64 `json:"smigMonthlyCentimes"`
		SMAGDailyCentimes   int64 `json:"smagDailyCentimes"`
	} `json:"minimumWage"`
	Severance struct {
		Tiers     []hrdocs.SeveranceTier `json:"tiers"`
		MinMonths int                    `json:"minMonths"`
	} `json:"severance"`
	Exports struct {
		SIMTMaxRows int `json:"simtMaxRows"`
	} `json:"exports"`
	IDs struct {
		ICELength           int `json:"iceLength"`
		IFMaxLength         int `json:"ifMaxLength"`
		TaxeProMaxLength    int `json:"taxeProMaxLength"`
		RCMaxLength         int `json:"rcMaxLength"`
		CNSSAffiliateLength int `json:"cnssAffiliateLength"`
		CNSSNumberLength    int `json:"cnssNumberLength"`
		RIBLength           int `json:"ribLength"`
		CIMRMaxLength       int `json:"cimrMaxLength"`
		MutuelleMaxLength   int `json:"mutuelleMaxLength"`
		NameMaxLength       int `json:"nameMaxLength"`
	} `json:"ids"`
	// RulesFiles lists the embedded rules files (MA-<effective date>), oldest first.
	RulesFiles []string             `json:"rulesFiles"`
	FirstYear  int                  `json:"firstYear"`
	LastYear   int                  `json:"lastYear"`
	ByYear     map[string]YearRules `json:"byYear"`
}

// ForYear returns the year-dependent rules the engine applies to a payroll year.
func ForYear(year int) YearRules {
	set, _ := payroll.RulesFor(strconv.Itoa(year) + "-01")
	return YearRules{
		RulesID:                                set.ID,
		Citations:                              set.Citations,
		SMIGMonthlyCentimes:                    smigOf(set, year),
		IncomeTaxBrackets:                      set.IncomeTaxBrackets,
		ProfessionalExpense:                    set.ProfessionalExpense,
		FamilyReliefPerDependantAnnualCentimes: set.FamilyRelief.PerDependantAnnualCentimes,
	}
}

// Build reads every value from the engine packages. The year-independent
// legal values are those of the latest rules file (identical in every file
// so far; TestYearIndependentValuesAgree).
func smigOf(set payroll.RuleSet, year int) int64 {
	smig, _ := set.SMIGMonthlyOn(time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC))
	return smig
}

func Build() Snapshot {
	var s Snapshot
	policy := attendance.DefaultWorkPolicy()
	sets := payroll.AllRuleSets()
	rules := sets[len(sets)-1]
	for _, set := range sets {
		s.RulesFiles = append(s.RulesFiles, set.ID)
	}
	s.RulesVersion = payroll.RulesVersion
	s.AttendanceRulesVersion = policy.RulesVersion
	s.CNSS.EmployeeRateBP = rules.CNSS.EmployeeRateBP
	s.CNSS.EmployerRateBP = rules.CNSS.EmployerRateBP
	s.CNSS.MonthlyCeilingCentimes = rules.CNSS.MonthlyCeilingCentimes
	s.AMO.EmployeeRateBP = rules.AMO.EmployeeRateBP
	s.AMO.EmployerRateBP = rules.EmployerAMORateBP()
	s.AMO.EmployerParticipationRateBP = rules.AMO.EmployerParticipationRateBP
	s.EmployerOnly.FamilyAllowanceRateBP = rules.FamilyAllowanceRateBP
	s.EmployerOnly.TrainingTaxRateBP = rules.TrainingTaxRateBP
	s.CIMR.EmployerFactorTenths = rules.CIMR.EmployerFactorTenths
	s.CIMR.MaxEmployeeRateBP = rules.CIMR.MaxEmployeeRateBP
	s.Overtime.Majoration25BP = rules.Overtime.Majoration25BP
	s.Overtime.Majoration50BP = rules.Overtime.Majoration50BP
	s.Overtime.Majoration100BP = rules.Overtime.Majoration100BP
	s.Overtime.MaxHours = payroll.MaxOvertimeHours
	s.WorkTime.StandardMonthlyHours = payroll.StandardMonthlyHours
	s.WorkTime.StandardMonthlyDays = payroll.StandardMonthlyDays
	s.WorkTime.MaxDaysWorked = payroll.MaxDaysWorked
	s.WorkTime.LegalWeeklyHours = policy.WeeklyMinutes / 60
	s.WorkTime.AnnualHoursNonAgricultural = payroll.LegalAnnualHoursNonAgricultural
	s.WorkTime.AnnualHoursAgricultural = payroll.LegalAnnualHoursAgricultural
	s.WorkTime.MinWorkingAge = mavalid.MinWorkingAge
	s.AttendancePremiums.DayBP = policy.DayPremiumBasisPoints
	s.AttendancePremiums.NightBP = policy.NightPremiumBasisPoints
	s.AttendancePremiums.RestDayBP = policy.RestDayPremiumBasisPoints
	s.AttendancePremiums.RestNightBP = policy.RestNightPremiumBasisPoints
	s.Family.MaxReliefDependants = rules.FamilyRelief.MaxDependants
	s.Family.MaxDependants = payroll.MaxDependants
	s.Seniority = rules.Seniority
	s.SeniorityExcludedCodes = payroll.SeniorityExcludedCodes()
	s.Leave.BaseDaysPerYear = payroll.LeaveBaseDaysPerYear
	s.Leave.DaysPerMonth = payroll.LeaveDaysPerMonth
	s.Leave.SeniorityBonusDays = payroll.LeaveSeniorityBonusDays
	s.Leave.SeniorityBonusYears = payroll.LeaveSeniorityBonusYears
	s.Leave.MaxDaysPerYear = payroll.LeaveMaxDaysPerYear
	s.MinimumWage.SMIGHourlyCentimes = rules.MinimumWage.SMIGHourlyCentimes
	s.MinimumWage.SMIGMonthlyCentimes = rules.MinimumWage.SMIGMonthlyCentimes()
	s.MinimumWage.SMAGDailyCentimes = rules.MinimumWage.SMAGDailyCentimes
	s.Severance.Tiers = hrdocs.SeveranceTiers
	s.Severance.MinMonths = hrdocs.SeveranceMinMonths
	s.Exports.SIMTMaxRows = exporter.SIMTMaxRows
	s.IDs.ICELength = mavalid.ICELength
	s.IDs.IFMaxLength = mavalid.IFMaxLength
	s.IDs.TaxeProMaxLength = mavalid.TaxeProMaxLength
	s.IDs.RCMaxLength = mavalid.RCMaxLength
	s.IDs.CNSSAffiliateLength = mavalid.CNSSAffiliateLength
	s.IDs.CNSSNumberLength = mavalid.CNSSNumberLength
	s.IDs.RIBLength = mavalid.RIBLength
	s.IDs.CIMRMaxLength = mavalid.CIMRMaxLength
	s.IDs.MutuelleMaxLength = mavalid.MutuelleMaxLength
	s.IDs.NameMaxLength = mavalid.NameMaxLength
	s.FirstYear, s.LastYear = FirstYear, LastYear
	s.ByYear = map[string]YearRules{}
	for year := FirstYear; year <= LastYear; year++ {
		s.ByYear[strconv.Itoa(year)] = ForYear(year)
	}
	return s
}

// RenderTS returns the content of GeneratedPath.
func RenderTS() ([]byte, error) {
	body, err := json.MarshalIndent(Build(), "", "  ")
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	out.WriteString("// Code generated by internal/rulesref; DO NOT EDIT.\n")
	out.WriteString("// Values applied by the Go engine. Regenerate: RULESREF_UPDATE=1 go test ./internal/rulesref\n")
	out.WriteString("export const ENGINE_RULES = ")
	out.Write(body)
	out.WriteString(" as const;\n\nexport type EngineRules = typeof ENGINE_RULES;\n")
	return out.Bytes(), nil
}
