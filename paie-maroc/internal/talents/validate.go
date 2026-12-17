package talents

import (
	"strings"
	"time"
	"unicode"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Sanitize strips control characters (a NUL would corrupt the row on INSERT)
// and trims every text field of a Talent, including the stage sub-record and
// the skills. The store calls it on every save path before validating, as the
// moroccan-data-formats convention requires ("the server re-checks on every
// save path"). It does not change identifiers' meaning, only removes bytes that
// cannot be stored.
func Sanitize(t Talent) Talent {
	clean := func(s string) string { return stripControl(strings.TrimSpace(s)) }
	t.FirstName, t.LastName = clean(t.FirstName), clean(t.LastName)
	t.CIN, t.CNSS = clean(t.CIN), clean(t.CNSS)
	t.Nationality = clean(t.Nationality)
	t.IDDocType, t.IDDocNumber, t.IDDocExpiry = clean(t.IDDocType), clean(t.IDDocNumber), clean(t.IDDocExpiry)
	t.BirthDate, t.Gender = clean(t.BirthDate), clean(t.Gender)
	t.Email, t.Phone, t.Address, t.City = clean(t.Email), clean(t.Phone), clean(t.Address), clean(t.City)
	t.SiteID, t.JobTitle, t.Department = clean(t.SiteID), clean(t.JobTitle), clean(t.Department)
	t.Source, t.Notes = clean(t.Source), clean(t.Notes)
	t.ConvertedEmployeeID, t.PersonUID = clean(t.ConvertedEmployeeID), clean(t.PersonUID)
	for i := range t.Skills {
		t.Skills[i] = clean(t.Skills[i])
	}
	if t.Stage != nil {
		s := *t.Stage
		s.StartDate, s.EndDate = clean(s.StartDate), clean(s.EndDate)
		s.Etablissement, s.Diploma, s.ANAPECNumber = clean(s.Etablissement), clean(s.Diploma), clean(s.ANAPECNumber)
		s.TuteurName, s.TuteurEmail = clean(s.TuteurName), clean(s.TuteurEmail)
		s.ConventionRef = clean(s.ConventionRef)
		t.Stage = &s
	}
	return t
}

func stripControl(s string) string {
	if strings.IndexFunc(s, unicode.IsControl) < 0 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// ValidateForSave checks a Talent before it is stored. It follows the
// repository's "warn, never block" model (see payroll.ValidateForSave): the
// only Errors are structural fields the table's CHECK constraints would reject
// (an unknown Kind or Status); everything else — missing identity, an odd CNSS,
// a stage without a convention, dates out of order — is a Warning that is
// surfaced but saved. Control characters are removed by Sanitize, not reported
// here.
//
// It returns payroll.ValidationIssue so the existing UI/notice plumbing can
// render talent issues exactly like employee issues. Use payroll.BlockingIssues
// to extract the Errors.
func ValidateForSave(t Talent) []payroll.ValidationIssue {
	issues := []payroll.ValidationIssue{}
	block := func(field, message string) {
		issues = append(issues, payroll.ValidationIssue{EmployeeID: t.ID, Field: field, Message: message, Severity: payroll.SeverityError})
	}
	warn := func(field, message string) {
		issues = append(issues, payroll.ValidationIssue{EmployeeID: t.ID, Field: field, Message: message, Severity: payroll.SeverityWarning})
	}

	// Structural fields the store cannot persist otherwise (CHECK constraints).
	switch t.Kind {
	case KindTalent, KindStagiaire:
	default:
		block("kind", "Type inconnu : « talent » ou « stagiaire ».")
	}
	switch t.Status {
	case StatusCandidate, StatusActive, StatusEnded, StatusConverted:
	default:
		block("status", "Statut inconnu : « candidate », « active », « ended » ou « converted ».")
	}

	// Names and free text: strip control characters (a NUL would corrupt the
	// row) and cap the length — warn, never block.
	for _, f := range []struct {
		field string
		value string
		max   int
	}{
		{"firstName", t.FirstName, mavalid.NameMaxLength},
		{"lastName", t.LastName, mavalid.NameMaxLength},
		{"jobTitle", t.JobTitle, mavalid.NameMaxLength},
		{"department", t.Department, mavalid.NameMaxLength},
		{"city", t.City, mavalid.NameMaxLength},
		{"nationality", t.Nationality, mavalid.NameMaxLength},
		{"source", t.Source, mavalid.NameMaxLength},
		{"address", t.Address, mavalid.AddressMaxLength},
		{"notes", t.Notes, mavalid.AddressMaxLength},
	} {
		if _, err := mavalid.Text(f.value, f.max); err != nil {
			warn(f.field, err.Error())
		}
	}

	validateIdentity(t, warn)
	if t.Email != "" {
		if _, err := mavalid.Email(t.Email); err != nil {
			warn("email", err.Error())
		}
	}
	if t.Phone != "" {
		if _, err := mavalid.Phone(t.Phone); err != nil {
			warn("phone", err.Error())
		}
	}

	validateStage(t, warn)
	return issues
}

// validateIdentity mirrors payroll.validateIdentityForSave for the subset a
// talent carries: the CIN for Moroccans, a passport / carte de séjour for a
// foreign person, and a length-only CNSS (usually empty for a stagiaire).
func validateIdentity(t Talent, warn func(field, message string)) {
	switch t.IDDocType {
	case "", payroll.IDDocCIN, payroll.IDDocPassport, payroll.IDDocResidence:
	default:
		warn("idDocType", "Type de pièce d'identité inconnu (CIN, passeport ou carte de séjour).")
	}
	if t.CIN != "" {
		if _, err := mavalid.CIN(t.CIN); err != nil {
			warn("cin", err.Error())
		}
	}
	if t.CNSS != "" {
		if _, err := mavalid.CNSSNumber(t.CNSS); err != nil {
			warn("cnss", err.Error())
		}
	}
	if isForeignDocument(t.IDDocType) {
		validate := mavalid.Passport
		if t.IDDocType == payroll.IDDocResidence {
			validate = mavalid.ResidenceCard
		}
		if _, err := validate(t.IDDocNumber); err != nil {
			warn("idDocNumber", err.Error())
		}
	}
	for _, f := range []struct {
		field, value string
	}{{"birthDate", t.BirthDate}, {"idDocExpiry", t.IDDocExpiry}} {
		if v := strings.TrimSpace(f.value); v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				warn(f.field, "La date doit être au format AAAA-MM-JJ.")
			}
		}
	}
}

// validateStage checks the convention de stage: a stagiaire should have one,
// the dates should be consistent, and an ANAPEC regime should carry its number.
// All warnings (flexibility: a convention may be collected later).
func validateStage(t Talent, warn func(field, message string)) {
	if t.Kind == KindStagiaire && t.Stage == nil {
		warn("stage", "Un stagiaire devrait avoir une convention de stage.")
		return
	}
	if t.Kind == KindTalent && t.Stage != nil {
		warn("stage", "Un talent du vivier ne devrait pas porter de convention de stage.")
	}
	if t.Stage == nil {
		return
	}
	s := t.Stage
	switch s.Regime {
	case RegimeNone, RegimeAcademic, RegimePreEmploi, RegimeANAPEC:
	default:
		warn("stage.regime", "Régime de stage inconnu.")
	}
	for _, f := range []struct {
		field, value string
	}{{"stage.startDate", s.StartDate}, {"stage.endDate", s.EndDate}} {
		if v := strings.TrimSpace(f.value); v != "" {
			if _, err := time.Parse("2006-01-02", v); err != nil {
				warn(f.field, "La date doit être au format AAAA-MM-JJ.")
			}
		}
	}
	if start := strings.TrimSpace(s.StartDate); start != "" {
		if end := strings.TrimSpace(s.EndDate); end != "" {
			if _, ok := s.DurationDays(); !ok {
				warn("stage.endDate", "La date de fin doit être postérieure ou égale à la date de début.")
			}
		}
	}
	if s.IndemniteMonthlyCentimes < 0 {
		warn("stage.indemniteMonthlyCentimes", "L'indemnité de stage ne peut pas être négative.")
	}
	if s.Regime == RegimeANAPEC && strings.TrimSpace(s.ANAPECNumber) == "" {
		warn("stage.anapecNumber", "Un contrat d'insertion ANAPEC devrait porter son numéro d'inscription.")
	}
	if s.TuteurEmail != "" {
		if _, err := mavalid.Email(s.TuteurEmail); err != nil {
			warn("stage.tuteurEmail", err.Error())
		}
	}
}

func isForeignDocument(docType string) bool {
	return docType == payroll.IDDocPassport || docType == payroll.IDDocResidence
}
