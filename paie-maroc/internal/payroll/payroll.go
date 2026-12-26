// Package payroll contains the deterministic Moroccan payroll calculation core.
package payroll

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
)

// RulesVersion names the calculation engine (formulas and roundings). The
// legal values come from the versioned rules files: every Result also carries
// RulesID, the file applied (ruleset.go).
const RulesVersion = "MA-2026.2"

var (
	digitsOnly      = regexp.MustCompile(`^[0-9]+$`)
	validEmployeeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,31}$`)
	validCIN        = regexp.MustCompile(`^[A-Z]{1,2}[0-9]{3,8}$`)
)

// Employee is the validated monthly payroll input. Monetary values are centimes.
type Employee struct {
	ID              string `json:"id"`
	FirstName       string `json:"firstName"`
	LastName        string `json:"lastName"`
	CIN             string `json:"cin"`
	CNSS            string `json:"cnss"`
	RIB             string `json:"rib"`
	DaysWorked      int    `json:"daysWorked"`
	Dependants      int    `json:"dependants"`
	GrossCentimes   int64  `json:"grossCentimes"`
	ExemptCentimes  int64  `json:"exemptCentimes"`
	AdvanceCentimes int64  `json:"advanceCentimes"`
	HireDate        string `json:"hireDate,omitempty"`
	JobTitle        string `json:"jobTitle,omitempty"`
	SiteID          string `json:"siteId,omitempty"`
	Department      string `json:"department,omitempty"`
	ContractType    string `json:"contractType,omitempty"`
	BirthDate       string `json:"birthDate,omitempty"`
	Gender          string `json:"gender,omitempty"`
	MaritalStatus   string `json:"maritalStatus,omitempty"`
	ChildrenCount   int    `json:"childrenCount,omitempty"`
	Address         string `json:"address,omitempty"`
	Phone           string `json:"phone,omitempty"`
	Email           string `json:"email,omitempty"`
	PaymentMethod   string `json:"paymentMethod,omitempty"`
	BankName        string `json:"bankName,omitempty"`
	MutuelleNumber  string `json:"mutuelleNumber,omitempty"`
	CIMRNumber      string `json:"cimrNumber,omitempty"`
	CIMRRateBP      int    `json:"cimrRateBp,omitempty"`
	RestDay         string `json:"restDay,omitempty"`

	// City (ville), Category (catégorie/qualification) and CostCenter
	// (centre de coût / agence) are free text with suggestions.
	City       string `json:"city,omitempty"`
	Category   string `json:"category,omitempty"`
	CostCenter string `json:"costCenter,omitempty"`
	// Nationality is free text; empty means Moroccan (records saved before
	// the field existed). IDDocType is "" or "cin" for the CIN, "passport" or
	// "residence" (carte de séjour) for a foreign worker, with IDDocNumber
	// and IDDocExpiry (AAAA-MM-JJ). The CIN is required for Moroccans only.
	Nationality string `json:"nationality,omitempty"`
	IDDocType   string `json:"idDocType,omitempty"`
	IDDocNumber string `json:"idDocNumber,omitempty"`
	IDDocExpiry string `json:"idDocExpiry,omitempty"`
	// ExitDate (AAAA-MM-JJ) and ExitReason (one of ExitReasons): the
	// employee is paid in the exit month and left out of later months.
	ExitDate   string `json:"exitDate,omitempty"`
	ExitReason string `json:"exitReason,omitempty"`
	// LastMedicalVisit (AAAA-MM-JJ, optional) is the last visite médicale
	// (médecine du travail): the yearly reminder is due 12 months later.
	LastMedicalVisit string `json:"lastMedicalVisit,omitempty"`
	// PersonUID is a stable identity of the person (random, set by the
	// server at creation, never edited): the relay refuses an incoming record
	// whose matricule belongs to a different person here.
	PersonUID string `json:"personUid,omitempty"`

	// Period (AAAA-MM) anchors seniority and year-dependent tax rules.
	Period string `json:"period,omitempty"`
	// BaseSalaryCentimes switches the employee to itemized pay: gross is built from
	// the prorated base, overtime, seniority bonus and pay items.
	BaseSalaryCentimes       int64     `json:"baseSalaryCentimes,omitempty"`
	OvertimeHours25          float64   `json:"overtimeHours25,omitempty"`
	OvertimeHours50          float64   `json:"overtimeHours50,omitempty"`
	OvertimeHours100         float64   `json:"overtimeHours100,omitempty"`
	Items                    []PayItem `json:"items,omitempty"`
	MutuelleEmployeeCentimes int64     `json:"mutuelleEmployeeCentimes,omitempty"`
	MutuelleEmployerCentimes int64     `json:"mutuelleEmployerCentimes,omitempty"`
	// TargetNetCentimes (net → brut): when set, the base salary is solved so that net pay
	// before advances and other deductions equals this contractual net amount.
	TargetNetCentimes int64 `json:"targetNetCentimes,omitempty"`

	// HalfDay adds half a day to DaysWorked: 25,5 days is DaysWorked 25 and
	// HalfDay true (navette half-day codes). DaysWorked stays the whole days
	// so every reader of an int keeps working (and rounds down).
	HalfDay bool `json:"halfDay,omitempty"`
	// HourlyPaid (« payé à l'heure »): the base pay is HoursWorked ×
	// HourlyRateCentimes instead of a monthly base salary, and overtime is
	// paid on the hourly rate. Exclusive with the net → brut mode.
	HourlyPaid         bool  `json:"hourlyPaid,omitempty"`
	HourlyRateCentimes int64 `json:"hourlyRateCentimes,omitempty"`
	// HoursWorked: normal hours of the month for an hourly employee; 0 means
	// derived from the days worked (191 h for 26 days).
	HoursWorked float64 `json:"hoursWorked,omitempty"`
	// DailyPaid (« payé à la journée »): the base pay is the paid days of
	// the navette × DailyRateCentimes (a half day pays half), overtime on the
	// daily rate × 26 / 191 h. Exclusive with hourly pay and net → brut.
	DailyPaid         bool  `json:"dailyPaid,omitempty"`
	DailyRateCentimes int64 `json:"dailyRateCentimes,omitempty"`
	// CNSSDays: calendar days of the month with a paid presence or paid
	// leave in the navette, a half day counting 1 (P/A, P/C, P/S, P/M): the
	// days declared to the CNSS (CNSSWorkedDays). 0 = no navette count (the
	// days typed are rounded up). Frozen in a closed month's snapshot.
	CNSSDays int `json:"cnssDays,omitempty"`
	// CNSSLegacy: a closed month frozen before CNSSDays existed declares its
	// days as it did then (days worked, a half day rounded down). Read from
	// the snapshot, never stored.
	CNSSLegacy bool `json:"-"`
	// SeniorityMode: the fiche's choice for the prime d'ancienneté (art.
	// 350): "" follows the company setting, SeniorityOn or SeniorityOff.
	SeniorityMode string `json:"seniorityMode,omitempty"`
	// SeniorityOff: the bonus is effectively not applied (the fiche's choice
	// resolved with the company setting by the store; frozen in closed months).
	SeniorityOff bool `json:"seniorityOff,omitempty"`
}

// Seniority modes of the fiche (Employee.SeniorityMode; "" = company setting).
const (
	SeniorityOn  = "on"
	SeniorityOff = "off"
)

// SeniorityWaived reports the prime d'ancienneté set aside for this employee.
// The fiche's choice wins: « on » applies it even beside a stale resolved
// SeniorityOff (company default off), « off » sets it aside; only a fiche
// following the company setting ("") reads the resolved SeniorityOff.
func (employee Employee) SeniorityWaived() bool {
	switch NormalizeSeniorityMode(employee.SeniorityMode) {
	case SeniorityOff:
		return true
	case SeniorityOn:
		return false
	}
	return employee.SeniorityOff
}

// SeniorityWaivedRateBP is the legal art. 350 rate NOT applied to this
// employee at ref: set aside, in a pay mode where the engine computes the
// bonus (Itemized: base, net → brut, hourly, daily; a typed gross includes
// it), and a service giving a rate > 0. 0 means nothing to warn about.
func (employee Employee) SeniorityWaivedRateBP(rules *RuleSet, ref time.Time) int {
	if !employee.SeniorityWaived() || !employee.Itemized() {
		return 0
	}
	return rules.SeniorityRateBP(SeniorityYears(employee.HireDate, ref.Format("2006-01-02")))
}

// SeniorityWaivedWarns reports the seniority-waived warning at ref (the
// rules in force that day): SeniorityWaivedRateBP > 0.
func SeniorityWaivedWarns(employee Employee, ref time.Time) bool {
	rules, _ := rulesAt(ref)
	return employee.SeniorityWaivedRateBP(rules, ref) > 0
}

// seniorityRate is the art. 350 rate applied to the employee (0 when set aside).
func (employee Employee) seniorityRate(rules *RuleSet, years int) int {
	if employee.SeniorityWaived() {
		return 0
	}
	return rules.SeniorityRateBP(years)
}

// Result exposes every intermediate amount used to obtain net pay.
type Result struct {
	Employee            Employee `json:"employee"`
	TaxableGross        int64    `json:"taxableGross"`
	EmployeeCNSS        int64    `json:"employeeCnss"`
	EmployeeAMO         int64    `json:"employeeAmo"`
	EmployeeCIMR        int64    `json:"employeeCimr"`
	ProfessionalExpense int64    `json:"professionalExpense"`
	IncomeTax           int64    `json:"incomeTax"`
	NetPay              int64    `json:"netPay"`
	EmployerCNSS        int64    `json:"employerCnss"`
	EmployerAMO         int64    `json:"employerAmo"`
	EmployerCIMR        int64    `json:"employerCimr"`
	FamilyAllowance     int64    `json:"familyAllowance"`
	TrainingTax         int64    `json:"trainingTax"`
	EmployerCost        int64    `json:"employerCost"`
	SeniorityYears      int      `json:"seniorityYears"`
	SeniorityRateBP     int      `json:"seniorityRateBp"`
	// SeniorityWaivedBP: the legal seniority rate NOT applied because the
	// bonus is set aside (fiche or company setting); 0 otherwise.
	SeniorityWaivedBP int    `json:"seniorityWaivedBp,omitempty"`
	RulesVersion      string `json:"rulesVersion"`
	// RulesID is the rules file applied (MA-<effective date>); RulesWarning is
	// set when the period's year has no confirmed rules (warn, never block).
	RulesID      string `json:"rulesId,omitempty"`
	RulesWarning string `json:"rulesWarning,omitempty"`

	BaseProrated   int64 `json:"baseProrated"`
	OvertimePay    int64 `json:"overtimePay"`
	SeniorityBonus int64 `json:"seniorityBonus"`
	// SeniorityBase: base salary, overtime and the items « soumis ancienneté »
	// (set when a seniority bonus is computed).
	SeniorityBase int64 `json:"seniorityBase,omitempty"`
	// HoursHundredths: hours paid × 100 for an hourly employee (typed or
	// derived from the days worked).
	HoursHundredths  int64 `json:"hoursHundredths,omitempty"`
	TaxableGains     int64 `json:"taxableGains"`
	ExemptGains      int64 `json:"exemptGains"`
	OtherDeductions  int64 `json:"otherDeductions"`
	MutuelleEmployee int64 `json:"mutuelleEmployee"`
	MutuelleEmployer int64 `json:"mutuelleEmployer"`
	NetTaxable       int64 `json:"netTaxable"`
	FamilyRelief     int64 `json:"familyRelief"`
}

// BatchResult contains calculations and control totals.
type BatchResult struct {
	Rows                 []Result `json:"rows"`
	GrossTotalCentimes   int64    `json:"grossTotalCentimes"`
	NetTotalCentimes     int64    `json:"netTotalCentimes"`
	EmployeeSocialTotal  int64    `json:"employeeSocialTotal"`
	IncomeTaxTotal       int64    `json:"incomeTaxTotal"`
	EmployerChargesTotal int64    `json:"employerChargesTotal"`
	EmployerCostCentimes int64    `json:"employerCostCentimes"`
	RulesVersion         string   `json:"rulesVersion"`
	// RulesIDs lists the rules files applied (one per year in the batch) and
	// RulesWarnings the distinct unconfirmed-year warnings.
	RulesIDs      []string `json:"rulesIds,omitempty"`
	RulesWarnings []string `json:"rulesWarnings,omitempty"`
}

// Severity classifies a ValidationIssue for the "warn, never block" save model.
// Warning is the default: odd-but-reasonable data (missing CNSS/RIB, a below-SMIG
// salary, more than 26 days, an odd phone…) is saved and merely surfaced. Error
// is reserved for data that cannot be stored or calculated (the calculation-time
// checks of Validate, kept blocking so a record that cannot be computed is never
// created).
const (
	SeverityWarning = "warning"
	SeverityError   = "error"
)

// ValidationIssue points to a field to check. Severity decides whether a save is
// blocked (Error) or allowed with a surfaced notice (Warning).
type ValidationIssue struct {
	EmployeeID string `json:"employeeId"`
	Field      string `json:"field"`
	Message    string `json:"message"`
	Severity   string `json:"severity"`
}

// BlockingIssues returns the subset of issues that must stop a save (Error).
func BlockingIssues(issues []ValidationIssue) []ValidationIssue {
	blocking := []ValidationIssue{}
	for _, issue := range issues {
		if issue.Severity == SeverityError {
			blocking = append(blocking, issue)
		}
	}
	return blocking
}

// sanitizeField removes control characters and truncates value to max runes.
// It never trims surrounding spaces (the stored value keeps the user's layout);
// stripping control characters and capping the length is enough to make
// mavalid.Text accept it, so the save proceeds with a Warning instead of an
// Error.
func sanitizeField(value string, max int) (clean string, removedControl, truncated bool) {
	cleaned := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
	removedControl = cleaned != value
	if utf8.RuneCountInString(cleaned) > max {
		cleaned = string([]rune(cleaned)[:max])
		truncated = true
	}
	return cleaned, removedControl, truncated
}

// Sanitize cleans the free-text fields that otherwise feed a hard error
// (control characters, over-length) and returns the cleaned employee together
// with a Warning for every field it had to repair. The cleaned record is what
// callers must persist.
func Sanitize(employee Employee) (Employee, []ValidationIssue) {
	warnings := []ValidationIssue{}
	fields := []struct {
		name string
		ptr  *string
		max  int
	}{
		{"firstName", &employee.FirstName, mavalid.NameMaxLength},
		{"lastName", &employee.LastName, mavalid.NameMaxLength},
		{"jobTitle", &employee.JobTitle, mavalid.NameMaxLength},
		{"address", &employee.Address, mavalid.AddressMaxLength},
		{"department", &employee.Department, mavalid.NameMaxLength},
		{"bankName", &employee.BankName, mavalid.NameMaxLength},
		{"city", &employee.City, mavalid.NameMaxLength},
		{"category", &employee.Category, mavalid.NameMaxLength},
		{"costCenter", &employee.CostCenter, mavalid.NameMaxLength},
		{"nationality", &employee.Nationality, mavalid.NameMaxLength},
		// Identifier fields are no longer rejected on a bad format (warn, never
		// block), so control characters must still be stripped here or a NUL
		// would corrupt the database row on insert.
		{"phone", &employee.Phone, mavalid.AddressMaxLength},
		{"email", &employee.Email, mavalid.AddressMaxLength},
		{"cimrNumber", &employee.CIMRNumber, mavalid.AddressMaxLength},
		{"mutuelleNumber", &employee.MutuelleNumber, mavalid.AddressMaxLength},
		{"idDocNumber", &employee.IDDocNumber, mavalid.AddressMaxLength},
	}
	for _, field := range fields {
		clean, removed, truncated := sanitizeField(*field.ptr, field.max)
		*field.ptr = clean
		if removed {
			warnings = append(warnings, ValidationIssue{EmployeeID: employee.ID, Field: field.name, Message: "Caractères de contrôle retirés.", Severity: SeverityWarning})
		}
		if truncated {
			warnings = append(warnings, ValidationIssue{EmployeeID: employee.ID, Field: field.name, Message: fmt.Sprintf("Texte tronqué à %d caractères.", field.max), Severity: SeverityWarning})
		}
	}
	employee.SeniorityMode = NormalizeSeniorityMode(employee.SeniorityMode)
	return employee, warnings
}

// NormalizeSeniorityMode returns "", SeniorityOn or SeniorityOff (any other
// value follows the company setting).
func NormalizeSeniorityMode(mode string) string {
	switch mode = strings.ToLower(strings.TrimSpace(mode)); mode {
	case SeniorityOn, SeniorityOff:
		return mode
	}
	return ""
}

// Validate checks boundary data before it enters payroll or export logic.
func Validate(employee Employee) []ValidationIssue {
	issues := []ValidationIssue{}
	add := func(field, message string) {
		issues = append(issues, ValidationIssue{
			EmployeeID: employee.ID,
			Field:      field,
			Message:    message,
		})
	}

	if !validEmployeeID.MatchString(strings.TrimSpace(employee.ID)) {
		add("id", "Utilisez 1 à 32 caractères : lettres, chiffres, point, tiret, barre ou soulignement.")
	}
	if strings.TrimSpace(employee.FirstName) == "" {
		add("firstName", "Le prénom est obligatoire.")
	}
	if strings.TrimSpace(employee.LastName) == "" {
		add("lastName", "Le nom est obligatoire.")
	}

	cin := strings.ToUpper(strings.ReplaceAll(employee.CIN, " ", ""))
	// A missing CIN never blocks (warn, never block): cash-paid / seasonal /
	// unregistered staff may have none, and Calculate must still compute. A
	// Moroccan with no CIN gets a save-time advisory only (ValidateForSave).
	// Only a non-empty, malformed CIN is an error here.
	if cin != "" && !validCIN.MatchString(cin) {
		add("cin", "Le CIN doit contenir 1 à 2 lettres puis 3 à 8 chiffres.")
	}
	if exit := strings.TrimSpace(employee.ExitDate); exit != "" {
		if _, err := time.Parse("2006-01-02", exit); err != nil {
			add("exitDate", "La date de sortie doit être au format AAAA-MM-JJ.")
		}
	}

	cnss := compactDigits(employee.CNSS)
	if cnss != "" && (len(cnss) != 9 || !digitsOnly.MatchString(cnss)) {
		add("cnss", "Le numéro CNSS doit contenir exactement 9 chiffres, ou rester vide pour un nouvel entrant.")
	}

	// The RIB is optional: employees paid in cash or by cheque have none, and
	// a transfer employee's RIB may still be collected. A bank-transfer export
	// requires it (exporter.Generate); when given, it must be 24 digits.
	rib := compactDigits(employee.RIB)
	if rib != "" && (len(rib) != 24 || !digitsOnly.MatchString(rib)) {
		add("rib", "Le RIB marocain doit contenir exactement 24 chiffres.")
	}
	if maxDays := employee.MaxDaysWorkedFor(); employee.DaysWorked < 0 || employee.DaysWorked > maxDays || (employee.HalfDay && employee.DaysWorked >= maxDays) {
		if employee.DailyPaid {
			add("daysWorked", DailyDaysRangeMessage)
		} else {
			add("daysWorked", "Le nombre de jours doit être compris entre 0 et 30.")
		}
	}
	if employee.HourlyPaid {
		if employee.HourlyRateCentimes <= 0 {
			add("hourlyRateCentimes", "Le taux horaire doit être supérieur à zéro.")
		}
		if employee.TargetNetCentimes > 0 {
			add("hourlyRateCentimes", "Le paiement à l'heure ne se combine pas avec un net cible.")
		}
	}
	if employee.HourlyRateCentimes < 0 {
		add("hourlyRateCentimes", "Le taux horaire ne peut pas être négatif.")
	}
	if employee.DailyPaid {
		if employee.DailyRateCentimes <= 0 {
			add("dailyRateCentimes", "Le taux journalier doit être supérieur à zéro.")
		}
		if employee.HourlyPaid {
			add("dailyRateCentimes", "Le paiement à la journée ne se combine pas avec le paiement à l'heure.")
		}
		if employee.TargetNetCentimes > 0 {
			add("dailyRateCentimes", "Le paiement à la journée ne se combine pas avec un net cible.")
		}
	}
	if employee.DailyRateCentimes < 0 {
		add("dailyRateCentimes", "Le taux journalier ne peut pas être négatif.")
	}
	if employee.HoursWorked < 0 || employee.HoursWorked > MaxHoursWorked {
		add("hoursWorked", fmt.Sprintf("Les heures du mois doivent être comprises entre 0 et %d.", MaxHoursWorked))
	}
	// The IR relief is capped at 6 dependants (CGI art. 74) but a household may have more.
	if employee.Dependants < 0 || employee.Dependants > MaxDependants {
		add("dependants", "Le nombre de personnes à charge doit être compris entre 0 et 20 (réduction d'IR plafonnée à 6).")
	}
	if employee.Itemized() {
		if employee.ExemptCentimes < 0 {
			add("exemptCentimes", "Les éléments exonérés ne peuvent pas être négatifs.")
		}
	} else {
		if employee.GrossCentimes <= 0 {
			add("grossCentimes", "Le salaire brut doit être supérieur à zéro.")
		}
		if employee.ExemptCentimes < 0 || employee.ExemptCentimes > employee.GrossCentimes {
			add("exemptCentimes", "Les éléments exonérés doivent être compris entre zéro et le brut.")
		}
	}
	validateItems(employee, add)
	if employee.AdvanceCentimes < 0 {
		add("advanceCentimes", "L'avance ne peut pas être négative.")
	}
	if hire := strings.TrimSpace(employee.HireDate); hire != "" {
		if _, err := time.Parse("2006-01-02", hire); err != nil {
			add("hireDate", "La date d'embauche doit être au format AAAA-MM-JJ.")
		}
	}
	if birth := strings.TrimSpace(employee.BirthDate); birth != "" {
		if _, err := time.Parse("2006-01-02", birth); err != nil {
			add("birthDate", "La date de naissance doit être au format AAAA-MM-JJ.")
		}
	}
	if maxCIMR := periodRules(employee).CIMR.MaxEmployeeRateBP; employee.CIMRRateBP < 0 || employee.CIMRRateBP > maxCIMR {
		add("cimrRateBp", fmt.Sprintf("Le taux CIMR doit être compris entre 0%% et %d%%.", maxCIMR/100))
	}

	return issues
}

// ValidateForSave adds data-entry plausibility checks to Validate. They are only
// applied when an employee is saved, never when an existing payroll is
// calculated: control characters or oversized names, a worker hired under 15
// (Code du travail art. 143), and a hire date after the paid month (when Period
// is set).
func ValidateForSave(employee Employee) []ValidationIssue {
	issues := Validate(employee)
	// The calculation-time checks of Validate stay blocking: a record that fails
	// them cannot be computed (Calculate rejects the same issues), so saving one
	// would only move the block to payroll time.
	for i := range issues {
		issues[i].Severity = SeverityError
	}
	// Every plausibility check below is advisory: it is surfaced but never blocks
	// a save (the "warn, never block" model for the tourism businesses whose data
	// does not fit the salaried-CDI assumptions).
	add := func(field, message string) {
		issues = append(issues, ValidationIssue{EmployeeID: employee.ID, Field: field, Message: message, Severity: SeverityWarning})
	}
	// Missing registration identifiers never block (cash-paid / seasonal /
	// unregistered staff): they save and compute, with a quiet advisory so the
	// gap is visible and can be completed. The compliant CNSS/Sage/AMO exports
	// are responsible for only emitting records that respect their own rules.
	if employee.IsMoroccan() && strings.TrimSpace(employee.CIN) == "" {
		add("cin", "CIN manquant pour un salarié marocain : à compléter.")
	}
	if compactDigits(employee.CNSS) == "" {
		add("cnss", "Numéro CNSS manquant : à compléter (sinon déclaré nouvel entrant).")
	}
	if compactDigits(employee.RIB) == "" {
		add("rib", "RIB manquant : paiement en espèces ou par chèque (pas d'export virement).")
	}
	smigWarnings(employee, add)
	// Fail closed: the payroll year has no confirmed rules file (warn, never block).
	if strings.TrimSpace(employee.Period) != "" {
		if _, warning := rulesAt(periodStart(employee.Period)); warning != "" {
			add("period", warning+".")
		}
	}
	// The CNSS e-BDS counts 26 days for a full month; more is plausible (extra
	// days, a correction) but worth confirming.
	if employee.DaysWorkedHalves() > 2*StandardMonthlyDays && employee.DaysWorked <= employee.MaxDaysWorkedFor() {
		add("daysWorked", "Plus de 26 jours travaillés : à vérifier.")
	}
	// Daily pay: more paid days than the month minus 4 weekly rest days means
	// the weekly rest (art. 205) was not taken. Warn, never block.
	if employee.DailyPaid && employee.DaysWorkedHalves() > 2*(MonthDays(employee.Period)-WeeklyRestDaysPerMonth) &&
		employee.DaysWorked <= employee.MaxDaysWorkedFor() {
		add("daysWorked", WeeklyRestMessage)
	}
	if visit := strings.TrimSpace(employee.LastMedicalVisit); visit != "" {
		if day, err := time.Parse("2006-01-02", visit); err != nil {
			add("lastMedicalVisit", "La date de la dernière visite médicale doit être au format AAAA-MM-JJ.")
		} else if day.After(time.Now()) {
			add("lastMedicalVisit", "La dernière visite médicale est dans le futur : à vérifier.")
		}
	}
	for field, value := range map[string]string{
		"firstName": employee.FirstName, "lastName": employee.LastName, "jobTitle": employee.JobTitle,
	} {
		if utf8.RuneCountInString(value) > 80 {
			add(field, "80 caractères maximum.")
		}
		if strings.IndexFunc(value, unicode.IsControl) >= 0 {
			add(field, "Caractères de contrôle interdits.")
		}
	}
	hire, hireErr := time.Parse("2006-01-02", strings.TrimSpace(employee.HireDate))
	birth, birthErr := time.Parse("2006-01-02", strings.TrimSpace(employee.BirthDate))
	if birthErr == nil && birth.Year() < 1900 {
		add("birthDate", "Date de naissance invraisemblable.")
	}
	if hireErr == nil && birthErr == nil && hire.Before(birth.AddDate(mavalid.MinWorkingAge, 0, 0)) {
		add("birthDate", "Le salarié doit avoir au moins 15 ans à l'embauche (Code du travail, art. 143).")
	}
	if hireErr == nil && len(employee.Period) == 7 {
		if month, err := time.Parse("2006-01", employee.Period); err == nil && !hire.Before(month.AddDate(0, 1, 0)) {
			add("hireDate", "La date d'embauche est postérieure au mois de paie.")
		}
	}
	if HasInvalidRIBKey(employee.RIB) {
		add("rib", mavalid.MsgRIBKey)
	}
	// Optional identity fields: empty passes, otherwise the Moroccan formats
	// of the moroccan-data-formats skill (internal/mavalid).
	for _, check := range []struct {
		field    string
		value    string
		validate func(string) (string, error)
	}{
		{"phone", employee.Phone, mavalid.Phone},
		{"email", employee.Email, mavalid.Email},
		{"cimrNumber", employee.CIMRNumber, mavalid.CIMRNumber},
		{"mutuelleNumber", employee.MutuelleNumber, mavalid.MutuelleNumber},
	} {
		if _, err := check.validate(check.value); err != nil {
			add(check.field, err.Error())
		}
	}
	for _, check := range []struct {
		field string
		value string
		max   int
	}{
		{"address", employee.Address, mavalid.AddressMaxLength},
		{"department", employee.Department, mavalid.NameMaxLength},
		{"bankName", employee.BankName, mavalid.NameMaxLength},
	} {
		if _, err := mavalid.Text(check.value, check.max); err != nil {
			add(check.field, err.Error())
		}
	}
	if employee.ChildrenCount < 0 || employee.ChildrenCount > 20 {
		add("childrenCount", "Le nombre d'enfants doit être compris entre 0 et 20.")
	}
	validateIdentityForSave(employee, add)
	return issues
}

// smigWarnings adds the advisory checks tied to the pay mode: a monthly salary
// under the SMIG of the period's rules (typed gross for a roughly full month,
// the contractual base salary, or the base solved from the target net), and
// in typed-gross mode the seniority bonus the engine does not compute.
// Pay under the SMIG is legitimate (apprenticeship, partial start): it saves.
func smigWarnings(employee Employee, add func(field, message string)) {
	rules := periodRules(employee)
	// No verified SMIG for the period (older years): no SMIG warning.
	smig, smigKnown := rules.SMIGMonthlyOn(periodStart(employee.Period))
	const underSMIG = "Salaire mensuel inférieur au SMIG : à vérifier."
	switch {
	case employee.HourlyPaid:
		if hourly, known := rules.SMIGHourlyOn(periodStart(employee.Period)); known && employee.HourlyRateCentimes > 0 && employee.HourlyRateCentimes < hourly {
			add("hourlyRateCentimes", "Taux horaire inférieur au SMIG horaire : à vérifier.")
		}
	case employee.DailyPaid:
		if daily, known := rules.SMIGDailyOn(periodStart(employee.Period)); known && employee.DailyRateCentimes > 0 && employee.DailyRateCentimes < daily {
			add("dailyRateCentimes", "Taux journalier inférieur au SMIG journalier (SMIG mensuel / 26 jours) : à vérifier.")
		}
	case employee.TargetNetCentimes > 0:
		if smigKnown && len(Validate(employee)) == 0 {
			if result, err := Calculate(employee); err == nil && result.Employee.BaseSalaryCentimes < smig {
				add("targetNetCentimes", "Salaire de base obtenu pour ce net cible inférieur au SMIG : à vérifier.")
			}
		}
	case employee.BaseSalaryCentimes > 0:
		if smigKnown && employee.BaseSalaryCentimes < smig {
			add("baseSalaryCentimes", "Salaire de base mensuel inférieur au SMIG : à vérifier.")
		}
	default:
		if smigKnown && employee.GrossCentimes > 0 && employee.DaysWorked >= StandardMonthlyDays && employee.GrossCentimes < smig {
			add("grossCentimes", underSMIG)
		}
		refDate := employee.PeriodReferenceDate().Format("2006-01-02")
		years := SeniorityYears(employee.HireDate, refDate)
		if rate := employee.seniorityRate(rules, years); rate > 0 && employee.GrossCentimes > 0 {
			add("grossCentimes", fmt.Sprintf("Brut saisi : la prime d'ancienneté (%d %%, %d ans de service) n'est pas calculée. Incluez-la dans le brut.", rate/100, years))
		}
	}
	if employee.SeniorityWaivedRateBP(rules, employee.PeriodReferenceDate()) > 0 {
		add("seniorityMode", SeniorityWaivedMessage)
	}
}

// DailyDaysRangeMessage: the days of a daily-paid employee are 0 up to the
// days of the month (every paid day is paid).
const DailyDaysRangeMessage = "Le nombre de jours doit être compris entre 0 et le nombre de jours du mois."

// WeeklyRestMessage warns a daily-paid employee paid on more days than the
// month minus 4 weekly rest days (Code du travail art. 205).
const WeeklyRestMessage = "Plus de jours payés que le mois moins 4 jours de repos : repos hebdomadaire non pris (Code du travail art. 205), à vérifier."

// WeeklyRestDaysPerMonth: the weekly rest days of a month (one a week).
const WeeklyRestDaysPerMonth = 4

// MonthDays is the number of days of period (AAAA-MM), 31 when unknown.
func MonthDays(period string) int {
	t, err := time.Parse("2006-01", strings.TrimSpace(period))
	if err != nil {
		return 31
	}
	return t.AddDate(0, 1, -1).Day()
}

// MaxDaysWorkedFor is the most days the month may count: MaxDaysWorked (30),
// or for a daily-paid employee every day of the month (31 in a 31-day
// month). The CNSS still declares 26 at most (CNSSDeclaredDays).
func (employee Employee) MaxDaysWorkedFor() int {
	if employee.DailyPaid {
		return MonthDays(employee.Period)
	}
	return MaxDaysWorked
}

// SeniorityWaivedMessage is the warning of a prime d'ancienneté set aside
// while the employee's service gives a legal rate (warn, never block).
const SeniorityWaivedMessage = "Prime d'ancienneté légale non appliquée (art. 350)."

// HasInvalidRIBKey reports whether value is a well-formed 24-digit RIB whose
// key (2 last digits) is wrong. Malformed values are left to Validate.
func HasInvalidRIBKey(value string) bool {
	rib := compactDigits(value)
	if len(rib) != 24 || !digitsOnly.MatchString(rib) {
		return false
	}
	_, err := mavalid.RIB(rib)
	return err != nil
}

// ValidCNSSNumber reports whether a 9-digit CNSS immatriculation number carries
// a valid key. 999999999 (main-d'œuvre occasionnelle in the e-BDS) is accepted
// as is.
func ValidCNSSNumber(value string) bool {
	return len(value) == 9 && (value == "999999999" || ValidCheckNumber(value))
}

// ValidCheckNumber checks the CNSS key (last digit) of an immatriculation or
// affiliate number: weights 1, 2, 1, 2… on the preceding digits, key =
// (10 - sum mod 10) mod 10.
func ValidCheckNumber(value string) bool {
	return mavalid.CheckDigit(value)
}

// Calculate returns the monthly payroll result with the rules file of the employee's period.
func Calculate(employee Employee) (Result, error) {
	if issues := Validate(employee); len(issues) > 0 {
		return Result{}, fmt.Errorf("invalid employee %q: %s", employee.ID, issues[0].Message)
	}
	if employee.TargetNetCentimes > 0 {
		return solveTargetNet(employee)
	}
	return calculate(employee)
}

func calculate(employee Employee) (Result, error) {
	rules, rulesWarning := rulesAt(periodStart(employee.Period))
	refDate := employee.PeriodReferenceDate()
	seniorityYears := SeniorityYears(employee.HireDate, refDate.Format("2006-01-02"))
	seniorityRateBP := employee.seniorityRate(rules, seniorityYears)
	waivedBP := employee.SeniorityWaivedRateBP(rules, refDate)
	comp := compose(employee, rules, seniorityRateBP)
	gross := comp.Gross
	if gross <= 0 {
		return Result{}, errors.New("le salaire brut calculé doit être supérieur à zéro")
	}
	taxableGross := gross - comp.Exempt
	cnssBase := min(taxableGross, rules.CNSS.MonthlyCeilingCentimes)
	employeeCNSS := percentage(cnssBase, rules.CNSS.EmployeeRateBP)
	employeeAMO := percentage(taxableGross, rules.AMO.EmployeeRateBP)
	employeeCIMR := int64(0)
	employerCIMR := int64(0)
	if employee.CIMRRateBP > 0 {
		employeeCIMR = percentage(taxableGross, int64(employee.CIMRRateBP))
		// Standard Moroccan CIMR employer share is 1.3x employee share (e.g., 3% / 3.9% or 6% / 7.8%).
		// Employer share = 1.3 × employee rate, without truncating the rate (3.75% → 4.875%).
		employerCIMR = roundDiv(taxableGross*int64(employee.CIMRRateBP)*rules.CIMR.EmployerFactorTenths, 100_000)
	}
	mutuelleEmployee := employee.MutuelleEmployeeCentimes
	mutuelleEmployer := employee.MutuelleEmployerCentimes
	professionalExpense := monthlyProfessionalExpense(taxableGross, rules.ProfessionalExpense)
	netTaxable := max(int64(0), taxableGross-employeeCNSS-employeeAMO-employeeCIMR-mutuelleEmployee-professionalExpense)
	incomeTaxAnnual := annualIncomeTax(netTaxable*12, rules.IncomeTaxBrackets)
	// CGI art. 74: per-dependant reduction, capped at the rules' number of dependants.
	familyReliefAnnual := int64(min(employee.Dependants, rules.FamilyRelief.MaxDependants)) * rules.FamilyRelief.PerDependantAnnualCentimes
	incomeTax := max(int64(0), roundDiv(incomeTaxAnnual-familyReliefAnnual, 12))
	familyRelief := roundDiv(incomeTaxAnnual, 12) - incomeTax

	employerCNSS := percentage(cnssBase, rules.CNSS.EmployerRateBP)
	// Employer AMO combines the employee-rate share and the employer-only participation.
	employerAMO := percentage(taxableGross, rules.EmployerAMORateBP())
	familyAllowance := percentage(taxableGross, rules.FamilyAllowanceRateBP)
	trainingTax := percentage(taxableGross, rules.TrainingTaxRateBP)
	employerCharges := employerCNSS + employerAMO + employerCIMR + mutuelleEmployer + familyAllowance + trainingTax
	netPay := gross - employeeCNSS - employeeAMO - employeeCIMR - mutuelleEmployee - incomeTax -
		employee.AdvanceCentimes - comp.OtherDeductions
	if netPay < 0 {
		return Result{}, errors.New("les retenues dépassent le salaire brut")
	}

	normalized := normalizedEmployee(employee)
	normalized.GrossCentimes = gross
	normalized.ExemptCentimes = comp.Exempt

	return Result{
		Employee:            normalized,
		TaxableGross:        taxableGross,
		EmployeeCNSS:        employeeCNSS,
		EmployeeAMO:         employeeAMO,
		EmployeeCIMR:        employeeCIMR,
		ProfessionalExpense: professionalExpense,
		IncomeTax:           incomeTax,
		NetPay:              netPay,
		EmployerCNSS:        employerCNSS,
		EmployerAMO:         employerAMO,
		EmployerCIMR:        employerCIMR,
		FamilyAllowance:     familyAllowance,
		TrainingTax:         trainingTax,
		EmployerCost:        gross + employerCharges,
		SeniorityYears:      seniorityYears,
		SeniorityRateBP:     seniorityRateBP,
		SeniorityWaivedBP:   waivedBP,
		RulesVersion:        RulesVersion,
		RulesID:             rules.ID,
		RulesWarning:        rulesWarning,
		BaseProrated:        comp.BaseProrated,
		OvertimePay:         comp.OvertimePay,
		SeniorityBonus:      comp.SeniorityBonus,
		SeniorityBase:       seniorityBaseOf(comp),
		HoursHundredths:     comp.HoursHundredths,
		TaxableGains:        comp.TaxableGains,
		ExemptGains:         comp.ExemptGains,
		OtherDeductions:     comp.OtherDeductions,
		MutuelleEmployee:    mutuelleEmployee,
		MutuelleEmployer:    mutuelleEmployer,
		NetTaxable:          netTaxable,
		FamilyRelief:        familyRelief,
	}, nil
}

// CalculateBatch validates the complete set and rejects duplicate identifiers.
func CalculateBatch(employees []Employee) (BatchResult, []ValidationIssue) {
	result := BatchResult{
		Rows:          []Result{},
		RulesVersion:  RulesVersion,
		RulesIDs:      []string{},
		RulesWarnings: []string{},
	}
	issues := []ValidationIssue{}
	seenIDs := map[string]struct{}{}
	seenRIBs := map[string]string{}

	for _, employee := range employees {
		issues = append(issues, Validate(employee)...)

		id := strings.TrimSpace(employee.ID)
		if _, exists := seenIDs[id]; exists && id != "" {
			issues = append(issues, ValidationIssue{
				EmployeeID: id,
				Field:      "id",
				Message:    "Ce matricule est utilisé plusieurs fois.",
			})
		}
		seenIDs[id] = struct{}{}

		rib := compactDigits(employee.RIB)
		if owner, exists := seenRIBs[rib]; exists && rib != "" {
			issues = append(issues, ValidationIssue{
				EmployeeID: id,
				Field:      "rib",
				Message:    fmt.Sprintf("Ce RIB est aussi utilisé par %s.", owner),
			})
		}
		seenRIBs[rib] = id
	}
	if len(issues) > 0 {
		return result, issues
	}

	for _, employee := range employees {
		row, err := Calculate(employee)
		if err != nil {
			issues = append(issues, ValidationIssue{
				EmployeeID: employee.ID,
				Field:      "grossCentimes",
				Message:    err.Error(),
			})
			continue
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

	return result, issues
}

func seniorityBaseOf(comp Composition) int64 {
	if comp.SeniorityBonus == 0 {
		return 0
	}
	return comp.SeniorityBase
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

// periodRules returns the rules file applied to the employee's period.
func periodRules(employee Employee) *RuleSet {
	rules, _ := rulesAt(periodStart(employee.Period))
	return rules
}

func annualIncomeTax(taxableAnnual int64, brackets []TaxBracket) int64 {
	for _, bracket := range brackets {
		if bracket.UpToAnnualCentimes == 0 || taxableAnnual <= bracket.UpToAnnualCentimes {
			return percentage(taxableAnnual, bracket.RateBP) - bracket.DeductionAnnualCentimes
		}
	}
	last := brackets[len(brackets)-1]
	return percentage(taxableAnnual, last.RateBP) - last.DeductionAnnualCentimes
}

func monthlyProfessionalExpense(taxableGross int64, rule ProfessionalExpenseRule) int64 {
	annualGross := taxableGross * 12
	rateBasisPoints := rule.RateBP
	if rule.HasHighIncomeThreshold && annualGross > rule.HighIncomeThresholdAnnual {
		rateBasisPoints = rule.HighIncomeRateBP
	}
	annualExpense := min(percentage(annualGross, rateBasisPoints), rule.CapAnnualCentimes)
	return roundDiv(annualExpense, 12)
}

func percentage(value, basisPoints int64) int64 {
	whole := value / 10_000
	remainder := value % 10_000
	return whole*basisPoints + roundDiv(remainder*basisPoints, 10_000)
}

func roundDiv(value, divisor int64) int64 {
	if value < 0 {
		return -roundDiv(-value, divisor)
	}
	return (value + divisor/2) / divisor
}

func normalizedEmployee(employee Employee) Employee {
	employee.ID = strings.TrimSpace(employee.ID)
	employee.FirstName = strings.TrimSpace(employee.FirstName)
	employee.LastName = strings.TrimSpace(employee.LastName)
	employee.CIN = strings.ToUpper(strings.ReplaceAll(employee.CIN, " ", ""))
	employee.CNSS = compactDigits(employee.CNSS)
	employee.RIB = compactDigits(employee.RIB)
	employee.HireDate = strings.TrimSpace(employee.HireDate)
	employee.JobTitle = strings.TrimSpace(employee.JobTitle)
	employee.LastMedicalVisit = strings.TrimSpace(employee.LastMedicalVisit)
	return employee
}

// SeniorityYears returns completed years of service between hireDate and refDate (YYYY-MM-DD).
func SeniorityYears(hireDate, refDate string) int {
	hire, err := time.Parse("2006-01-02", strings.TrimSpace(hireDate))
	if err != nil {
		return 0
	}
	ref, err := time.Parse("2006-01-02", strings.TrimSpace(refDate))
	if err != nil {
		ref = time.Now()
	}
	if ref.Before(hire) {
		return 0
	}
	years := ref.Year() - hire.Year()
	hireDay := hire.Day()
	if hire.Month() == time.February && hireDay == 29 && !isLeapYear(ref.Year()) {
		hireDay = 28 // a 29 February hire completes its year on 28 February in common years
	}
	if ref.Month() < hire.Month() || (ref.Month() == hire.Month() && ref.Day() < hireDay) {
		years--
	}
	return max(0, years)
}

func isLeapYear(year int) bool {
	return year%4 == 0 && (year%100 != 0 || year%400 == 0)
}

// SeniorityRateBasisPoints returns the Code du travail art. 350 seniority
// bonus rate (basis points) of the rules in force this month.
func SeniorityRateBasisPoints(years int) int {
	rules, _ := rulesAt(periodStart(""))
	return rules.SeniorityRateBP(years)
}

// SeniorityRateBasisPointsOn is SeniorityRateBasisPoints with the rules in
// force on day (a reminder's due date, not today).
func SeniorityRateBasisPointsOn(day time.Time, years int) int {
	rules, _ := rulesAt(time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC))
	return rules.SeniorityRateBP(years)
}

// AnnualLeaveEntitlementDays returns the Moroccan Code du travail Art. 231-232 annual paid leave days
// (18 working days/year + 1.5 days per 5 years of seniority, capped at 30 days/year).
func AnnualLeaveEntitlementDays(years int) float64 {
	if years < 0 {
		years = 0
	}
	bonus := float64(years/LeaveSeniorityBonusYears) * LeaveSeniorityBonusDays
	return min(LeaveBaseDaysPerYear+bonus, LeaveMaxDaysPerYear)
}

// digitSeparators is built once: strings.Replacer is safe for concurrent use,
// and building one per call (twice per payroll calculation, ~25 times per net
// cible solve) dominated the engine's allocations.
var digitSeparators = strings.NewReplacer(" ", "", "-", "", ".", "")

func compactDigits(value string) string {
	return digitSeparators.Replace(strings.TrimSpace(value))
}

// PaidByTransfer reports whether the employee is paid by bank transfer (the
// default when no payment method is set). Cash (Espèces) and cheque (Chèque)
// employees are left out of bank-transfer files.
func (employee Employee) PaidByTransfer() bool {
	method := strings.ToLower(strings.TrimSpace(employee.PaymentMethod))
	return method == "" || strings.HasPrefix(method, "vir") || method == "transfer"
}
