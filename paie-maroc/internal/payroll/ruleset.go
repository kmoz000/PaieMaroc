package payroll

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

// Versioned legal rules. Each file rules/ma/<effective-date>.json holds every
// legal value in force from that date; RulesFor picks the latest file whose
// date is on or before the payroll period. The files are embedded: they ship
// with the binary and nothing at run time can change them.
//
// Adding a year: add rules/ma/<AAAA-01-01>.json from the official text (cite
// it in "source"), add testdata/vectors/MA-<AAAA-01-01>.json with hand-checked
// cases, regenerate the TS copy (RULESREF_UPDATE=1 go test ./internal/rulesref).

//go:embed rules/ma/*.json
var rulesFS embed.FS

// MinimumWage holds the reference minimum wages and the dates they apply from.
// They are shown in the UI and used for warnings only, never in the calculation.
type MinimumWage struct {
	SMIGHourlyCentimes int64  `json:"smigHourlyCentimes"`
	SMIGFrom           string `json:"smigFrom"`
	SMAGDailyCentimes  int64  `json:"smagDailyCentimes"`
	SMAGFrom           string `json:"smagFrom"`
	// The décret (and Bulletin officiel) of each value.
	SMIGSource string `json:"smigSource"`
	SMAGSource string `json:"smagSource"`
}

// SMIGMonthlyCentimes is the monthly SMIG on the legal 191-hour base.
func (wage MinimumWage) SMIGMonthlyCentimes() int64 {
	return wage.SMIGHourlyCentimes * StandardMonthlyHours
}

// Citations: the finance law behind each year-dependent rule of a file.
type Citations struct {
	IncomeTax           string `json:"incomeTax"`
	ProfessionalExpense string `json:"professionalExpense"`
	FamilyRelief        string `json:"familyRelief"`
}

// FamilyReliefRule is the IR reduction for dependants (CGI art. 74-I).
type FamilyReliefRule struct {
	PerDependantAnnualCentimes int64 `json:"perDependantAnnualCentimes"`
	MaxDependants              int   `json:"maxDependants"`
}

// RuleSet is one rules file. Rates are basis points (1 % = 100), amounts centimes.
type RuleSet struct {
	ID        string `json:"id"`
	Effective string `json:"effective"`
	// Definitive marks a permanent regime (not a transitional or yearly
	// barème): later years without their own file apply it without warning.
	Definitive bool `json:"definitive"`
	// Citations are the short legal references shown in the UI tooltips, per
	// rule (the law each value comes from); Source is the full reference.
	Citations           Citations               `json:"citations"`
	Source              string                  `json:"source"`
	IncomeTaxBrackets   []TaxBracket            `json:"incomeTaxBrackets"`
	ProfessionalExpense ProfessionalExpenseRule `json:"professionalExpense"`
	FamilyRelief        FamilyReliefRule        `json:"familyRelief"`
	CNSS                struct {
		EmployeeRateBP         int64 `json:"employeeRateBp"`
		EmployerRateBP         int64 `json:"employerRateBp"`
		MonthlyCeilingCentimes int64 `json:"monthlyCeilingCentimes"`
	} `json:"cnss"`
	// AMO has no ceiling. The employer pays the employee rate plus a participation.
	AMO struct {
		EmployeeRateBP              int64 `json:"employeeRateBp"`
		EmployerParticipationRateBP int64 `json:"employerParticipationRateBp"`
	} `json:"amo"`
	// Employer-only contributions, without ceiling.
	FamilyAllowanceRateBP int64 `json:"familyAllowanceRateBp"`
	TrainingTaxRateBP     int64 `json:"trainingTaxRateBp"`
	// CIMR: the employer share is EmployerFactorTenths/10 × the employee rate.
	CIMR struct {
		EmployerFactorTenths int64 `json:"employerFactorTenths"`
		MaxEmployeeRateBP    int   `json:"maxEmployeeRateBp"`
	} `json:"cimr"`
	// Overtime majorations (Code du travail art. 201) over the hourly rate.
	Overtime struct {
		Majoration25BP  int64 `json:"majoration25Bp"`
		Majoration50BP  int64 `json:"majoration50Bp"`
		Majoration100BP int64 `json:"majoration100Bp"`
	} `json:"overtime"`
	// Seniority bonus steps (Code du travail art. 350), ascending.
	Seniority []SeniorityTier `json:"seniority"`
	// MinimumWage is nil for a year whose SMIG/SMAG are not verified in the
	// Bulletin officiel: the SMIG warning is then skipped (never a wrong one).
	MinimumWage *MinimumWage `json:"minimumWage,omitempty"`

	effective time.Time
}

// EmployerAMORateBP is the employer AMO rate: the employee share plus the participation.
func (set RuleSet) EmployerAMORateBP() int64 {
	return set.AMO.EmployeeRateBP + set.AMO.EmployerParticipationRateBP
}

// SeniorityRateBP returns the seniority bonus rate for completed years of service.
func (set RuleSet) SeniorityRateBP(years int) int {
	rate := 0
	for _, tier := range set.Seniority {
		if years >= tier.MinYears {
			rate = tier.RateBP
		}
	}
	return rate
}

// SMIGMonthlyOn returns the monthly SMIG of the file in force on day, and
// false when the file has no verified value or day is before its date.
func (set RuleSet) SMIGMonthlyOn(day time.Time) (int64, bool) {
	wage := set.MinimumWage
	if wage == nil {
		return 0, false
	}
	if from, err := time.Parse("2006-01-02", wage.SMIGFrom); err != nil || day.Before(from) {
		return 0, false
	}
	return wage.SMIGMonthlyCentimes(), true
}

// SMIGHourlyOn is SMIGMonthlyOn for the hourly SMIG (hourly employees).
func (set RuleSet) SMIGHourlyOn(day time.Time) (int64, bool) {
	monthly, ok := set.SMIGMonthlyOn(day)
	if !ok {
		return 0, false
	}
	return monthly / StandardMonthlyHours, true
}

// SMIGDailyOn is the daily equivalent of the monthly SMIG for employees paid
// by the day: SMIG monthly (191 h) / 26 days (warnings only; the SMAG is
// the agricultural minimum, not this one).
func (set RuleSet) SMIGDailyOn(day time.Time) (int64, bool) {
	monthly, ok := set.SMIGMonthlyOn(day)
	if !ok {
		return 0, false
	}
	return monthly / StandardMonthlyDays, true
}

func (set RuleSet) clone() RuleSet {
	set.IncomeTaxBrackets = append([]TaxBracket(nil), set.IncomeTaxBrackets...)
	set.Seniority = append([]SeniorityTier(nil), set.Seniority...)
	if set.MinimumWage != nil {
		wage := *set.MinimumWage
		set.MinimumWage = &wage
	}
	return set
}

// ruleSets is sorted by effective date; loaded once from the embedded files.
var ruleSets, rulesFingerprint = loadRuleSets()

func loadRuleSets() ([]*RuleSet, string) {
	entries, err := rulesFS.ReadDir("rules/ma")
	if err != nil {
		panic(fmt.Sprintf("payroll rules: %v", err))
	}
	sets := []*RuleSet{}
	hash := sha256.New()
	for _, entry := range entries {
		raw, err := rulesFS.ReadFile(path.Join("rules/ma", entry.Name()))
		if err != nil {
			panic(fmt.Sprintf("payroll rules %s: %v", entry.Name(), err))
		}
		hash.Write([]byte(entry.Name()))
		hash.Write(raw)
		var set RuleSet
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&set); err != nil {
			panic(fmt.Sprintf("payroll rules %s: %v", entry.Name(), err))
		}
		set.effective, err = time.Parse("2006-01-02", set.Effective)
		if err != nil || entry.Name() != set.Effective+".json" || set.ID != "MA-"+set.Effective {
			panic(fmt.Sprintf("payroll rules %s: file name, id and effective date disagree", entry.Name()))
		}
		sets = append(sets, &set)
	}
	if len(sets) == 0 {
		panic("payroll rules: no rules file")
	}
	sort.Slice(sets, func(i, j int) bool { return sets[i].effective.Before(sets[j].effective) })
	return sets, hex.EncodeToString(hash.Sum(nil))[:16]
}

// RulesFingerprint identifies the embedded rules files (cache keys).
func RulesFingerprint() string { return rulesFingerprint }

// AllRuleSets returns a copy of every rules file, oldest first.
func AllRuleSets() []RuleSet {
	out := make([]RuleSet, 0, len(ruleSets))
	for _, set := range ruleSets {
		out = append(out, set.clone())
	}
	return out
}

func ruleSetByID(id string) (*RuleSet, bool) {
	for _, set := range ruleSets {
		if set.ID == id {
			return set, true
		}
	}
	return nil, false
}

// rulesAt returns the rules file in force on day (the latest whose date is on
// or before it; the oldest file before the first one) and, when the rules of
// that year are not confirmed, the warning to show. Fail closed: a year with
// no file of its own gets the warning, unless the file it falls back to is a
// definitive regime (CGI art. 73-I from 2031) still in force after its date.
func rulesAt(day time.Time) (*RuleSet, string) {
	chosen := ruleSets[0]
	for _, set := range ruleSets {
		if set.effective.After(day) {
			break
		}
		chosen = set
	}
	year := day.Year()
	if chosen.effective.Year() == year || (chosen.Definitive && !day.Before(chosen.effective)) {
		return chosen, ""
	}
	return chosen, RulesWarning(year, chosen.ID)
}

// RulesWarning is the warning shown when a payroll year has no confirmed rules.
func RulesWarning(year int, appliedID string) string {
	return fmt.Sprintf("Barème %d non confirmé : règles de %s appliquées", year, appliedID)
}

func rulesForYear(year int) *RuleSet {
	set, _ := rulesAt(time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC))
	return set
}

// RulesFor returns (a copy of) the rules applied to a payroll period
// (AAAA-MM; empty or invalid = the current month) and the warning to show when
// its year is not confirmed ("" otherwise).
func RulesFor(period string) (RuleSet, string) {
	set, warning := rulesAt(periodStart(period))
	return set.clone(), warning
}

// periodStart is the first day of the payroll period, or of the current month.
func periodStart(period string) time.Time {
	if t, err := time.Parse("2006-01", strings.TrimSpace(period)); err == nil {
		return t
	}
	now := time.Now()
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// CurrentRules returns the rules in force this month (UI reference values).
func CurrentRules() RuleSet {
	set, _ := RulesFor("")
	return set
}
