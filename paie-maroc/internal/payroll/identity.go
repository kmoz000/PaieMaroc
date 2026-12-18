package payroll

import (
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/mavalid"
)

// Identity document types (Employee.IDDocType).
const (
	IDDocCIN       = "cin"
	IDDocPassport  = "passport"
	IDDocResidence = "residence"
)

// Exit reasons (Employee.ExitReason). The first five are the reasons of the
// solde de tout compte (internal/hrdocs).
var ExitReasons = []string{"demission", "licenciement", "fin_cdd", "rupture_conventionnelle", "retraite", "deces", "autre"}

// moroccanNationality lists the folded spellings read as Moroccan.
var moroccanNationality = map[string]bool{
	"": true, "ma": true, "mar": true, "maroc": true, "marocaine": true, "marocain": true,
	"morocco": true, "moroccan": true, "مغربية": true, "مغربي": true, "المغرب": true,
}

func foldNationality(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return nationalityAccents.Replace(value)
}

var nationalityAccents = strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ï", "i", "î", "i")

// IsMoroccan reports whether the employee is Moroccan (empty nationality
// included, for records saved before the field existed).
func (employee Employee) IsMoroccan() bool {
	return moroccanNationality[foldNationality(employee.Nationality)]
}

// ForeignDocument reports whether the identity document is a passport or a
// carte de séjour (rather than the CIN).
func (employee Employee) ForeignDocument() bool {
	return employee.IDDocType == IDDocPassport || employee.IDDocType == IDDocResidence
}

// NormalizedCIN is the CIN as stored and compared (upper case, no spaces).
func NormalizedCIN(value string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), " ", ""))
}

// IdentityKey is a comparable identity of the person: the CIN when present,
// else the foreign document type and number; "" when none is known.
func (employee Employee) IdentityKey() string {
	if cin := NormalizedCIN(employee.CIN); cin != "" {
		return "cin:" + cin
	}
	if employee.ForeignDocument() {
		if number := strings.ToUpper(mavalid.Compact(employee.IDDocNumber)); number != "" {
			return employee.IDDocType + ":" + number
		}
	}
	return ""
}

// IdentityDocument is the identity shown on documents: the CIN, else the
// foreign document with its kind ("Passeport X", "Carte de séjour X").
func (employee Employee) IdentityDocument() string {
	if cin := strings.TrimSpace(employee.CIN); cin != "" {
		return cin
	}
	number := strings.TrimSpace(employee.IDDocNumber)
	switch {
	case number == "":
		return ""
	case employee.IDDocType == IDDocPassport:
		return "Passeport " + number
	case employee.IDDocType == IDDocResidence:
		return "Carte de séjour " + number
	}
	return number
}

// SamePerson reports whether two records of one matricule describe the same
// person. The person UID decides when both have one (a CIN typo can be fixed),
// unless the identity documents are equal; otherwise the identity documents
// decide. Without any comparable identity the records are assumed to match
// (legacy data: the CIN is mandatory for Moroccans, the document for others).
func SamePerson(local, incoming Employee) bool {
	localKey, incomingKey := local.IdentityKey(), incoming.IdentityKey()
	if localKey != "" && localKey == incomingKey {
		return true
	}
	localUID, incomingUID := strings.TrimSpace(local.PersonUID), strings.TrimSpace(incoming.PersonUID)
	if localUID != "" && incomingUID != "" {
		return localUID == incomingUID
	}
	if localKey != "" && incomingKey != "" {
		return false
	}
	return true
}

// ExitMonth returns the AAAA-MM of a valid exit date ("" otherwise).
func (employee Employee) ExitMonth() string {
	exit := strings.TrimSpace(employee.ExitDate)
	if _, err := time.Parse("2006-01-02", exit); err != nil {
		return ""
	}
	return exit[:7]
}

func validExitReason(reason string) bool {
	for _, known := range ExitReasons {
		if reason == known {
			return true
		}
	}
	return false
}

var idDocTypeFold = strings.NewReplacer("é", "e", "è", "e", "'", " ", "_", " ", "-", " ")

// ParseIDDocType reads a document type typed by a person or a CSV ("CIN",
// "Passeport", "Carte de séjour"…); ok is false for an unknown value.
func ParseIDDocType(value string) (string, bool) {
	folded := idDocTypeFold.Replace(strings.ToLower(strings.TrimSpace(value)))
	folded = strings.Join(strings.Fields(folded), " ")
	switch folded {
	case "":
		return "", true
	case "cin", "cnie", "carte nationale":
		return IDDocCIN, true
	case "passport", "passeport", "passport number":
		return IDDocPassport, true
	case "residence", "carte de sejour", "carte sejour", "sejour", "titre de sejour", "carte d immatriculation", "residence card":
		return IDDocResidence, true
	}
	return "", false
}

// ValidateIdentityFields returns the save-time checks of the identity
// document, the descriptive fields and the exit (CSV import uses them
// without the other plausibility checks of ValidateForSave).
func ValidateIdentityFields(employee Employee) []ValidationIssue {
	issues := []ValidationIssue{}
	// Identity/exit plausibility is advisory (warn, never block): an import keeps
	// the row and surfaces the notice.
	validateIdentityForSave(employee, func(field, message string) {
		issues = append(issues, ValidationIssue{EmployeeID: employee.ID, Field: field, Message: message, Severity: SeverityWarning})
	})
	return issues
}

// validateIdentityForSave checks nationality, identity document, the new
// descriptive fields and the exit (save time only, see ValidateForSave).
func validateIdentityForSave(employee Employee, add func(field, message string)) {
	for _, check := range []struct {
		field string
		value string
	}{
		{"city", employee.City}, {"nationality", employee.Nationality},
		{"category", employee.Category}, {"costCenter", employee.CostCenter},
	} {
		if _, err := mavalid.Text(check.value, mavalid.NameMaxLength); err != nil {
			add(check.field, err.Error())
		}
	}
	switch employee.IDDocType {
	case "", IDDocCIN, IDDocPassport, IDDocResidence:
	default:
		add("idDocType", "Type de pièce d'identité inconnu (CIN, passeport ou carte de séjour).")
	}
	if !employee.IsMoroccan() && strings.TrimSpace(employee.CIN) == "" {
		if !employee.ForeignDocument() {
			add("idDocType", "Salarié étranger sans CIN : choisissez le passeport ou la carte de séjour.")
		} else if strings.TrimSpace(employee.IDDocNumber) == "" {
			add("idDocNumber", "Saisissez le numéro de la pièce d'identité.")
		}
	}
	if employee.ForeignDocument() {
		validate := mavalid.Passport
		if employee.IDDocType == IDDocResidence {
			validate = mavalid.ResidenceCard
		}
		if _, err := validate(employee.IDDocNumber); err != nil {
			add("idDocNumber", err.Error())
		}
	}
	if expiry := strings.TrimSpace(employee.IDDocExpiry); expiry != "" {
		if _, err := time.Parse("2006-01-02", expiry); err != nil {
			add("idDocExpiry", "La date d'expiration doit être au format AAAA-MM-JJ.")
		}
	}
	exit := strings.TrimSpace(employee.ExitDate)
	if exit != "" {
		exitDate, err := time.Parse("2006-01-02", exit)
		if err != nil {
			add("exitDate", "La date de sortie doit être au format AAAA-MM-JJ.")
		} else if hire, err := time.Parse("2006-01-02", strings.TrimSpace(employee.HireDate)); err == nil && exitDate.Before(hire) {
			add("exitDate", "La date de sortie doit être postérieure ou égale à la date d'embauche.")
		}
		if strings.TrimSpace(employee.ExitReason) == "" {
			add("exitReason", "Indiquez le motif de sortie.")
		}
	}
	if reason := strings.TrimSpace(employee.ExitReason); reason != "" {
		if !validExitReason(reason) {
			add("exitReason", "Motif de sortie inconnu.")
		} else if exit == "" {
			add("exitDate", "Indiquez la date de sortie.")
		}
	}
}
