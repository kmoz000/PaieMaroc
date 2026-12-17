package talents

import (
	"errors"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Upgrade errors.
var (
	// ErrAlreadyConverted refuses upgrading a talent that is already a
	// collaborateur (Status == StatusConverted): re-upgrading would create a
	// duplicate employee for the same person.
	ErrAlreadyConverted = errors.New("ce talent/stagiaire a déjà été converti en collaborateur")
	// ErrMatriculeRequired is returned when no matricule is supplied for the new
	// employee (a talent has no business id of its own).
	ErrMatriculeRequired = errors.New("un matricule est requis pour créer le collaborateur")
)

// UpgradeInput carries the decisions that only a person can make when a talent
// or stagiaire becomes a collaborateur. None of them can be derived from the
// talent: a matricule must be allocated, the hire date is a management choice
// (NOT the stage start — see ToEmployeeDraft), and a salary must be set because
// an indemnité de stage is not a salaire and is never carried over.
type UpgradeInput struct {
	// Matricule is the new employee id. Required. It must satisfy the employee
	// matricule rule ([A-Za-z0-9][A-Za-z0-9._/-]{0,31}); payroll.ValidateForSave
	// enforces it on save.
	Matricule string
	// HireDate (AAAA-MM-JJ) is the collaborateur's date d'embauche, chosen by
	// the caller. It anchors seniority and leave, so it is deliberately a
	// decision, not the stage StartDate.
	HireDate string
	// ContractType is the employment contract ("CDI", "CDD", "ANAPEC", …), free
	// text as in payroll.Employee.
	ContractType string
	// GrossCentimes is the monthly gross salary of the new employee. It must be
	// > 0, otherwise payroll.ValidateForSave blocks the save (a non-itemized
	// employee needs a positive brut). Leave it 0 only when BaseSalaryCentimes
	// is set (itemized pay).
	GrossCentimes int64
	// BaseSalaryCentimes, when > 0, switches the employee to itemized pay
	// (prorated base + overtime + items); GrossCentimes may then be 0.
	BaseSalaryCentimes int64
	// Period (AAAA-MM), optional, anchors year-dependent tax/seniority rules.
	Period string
}

// ToEmployeeDraft maps a talent/stagiaire onto a payroll.Employee ready to be
// created by the caller. It is a PURE function: it never touches the store and
// never creates the employee — the store write and the Status→converted
// transition are a later step (the owning agent / the App), so that the whole
// upgrade can be validated and confirmed before anything is persisted.
//
// What it copies: the identity block (CIN/CNSS/nationality + foreign document),
// birth date, gender, contact, city, job title, department, site, and crucially
// PersonUID — so the relay recognises the same person across installations.
//
// What it deliberately does NOT copy:
//   - the indemnité de stage is NOT mapped to GrossCentimes (an indemnité is
//     not a salaire; the salary is set by the caller via UpgradeInput);
//   - the stage StartDate is NOT mapped to HireDate (whether stage time counts
//     toward seniority is à confirmer, and the hire date is a management
//     decision), so HireDate comes from UpgradeInput.
//
// After this returns, the caller should run payroll.ValidateForSave on the
// draft. payroll.Validate blocks (Error) on: an invalid matricule, an empty
// first or last name, a malformed non-empty CIN/CNSS, and a non-positive
// GrossCentimes for a non-itemized employee. So a draft is blocking-free when
// the talent has both names and the UpgradeInput gives a valid matricule and a
// positive GrossCentimes (or BaseSalaryCentimes); anything else surfaces as a
// warning under the "warn, never block" model. DaysWorked is left 0 (a valid
// 0–30 value) — the monthly worked days are a payroll-entry decision the caller
// sets when the collaborateur is first paid, not an identity attribute.
func (t Talent) ToEmployeeDraft(in UpgradeInput) (payroll.Employee, error) {
	if t.Status == StatusConverted || strings.TrimSpace(t.ConvertedEmployeeID) != "" {
		return payroll.Employee{}, ErrAlreadyConverted
	}
	matricule := strings.TrimSpace(in.Matricule)
	if matricule == "" {
		return payroll.Employee{}, ErrMatriculeRequired
	}
	employee := payroll.Employee{
		ID:        matricule,
		FirstName: strings.TrimSpace(t.FirstName),
		LastName:  strings.TrimSpace(t.LastName),

		CIN:         strings.TrimSpace(t.CIN),
		CNSS:        strings.TrimSpace(t.CNSS),
		Nationality: strings.TrimSpace(t.Nationality),
		IDDocType:   strings.TrimSpace(t.IDDocType),
		IDDocNumber: strings.TrimSpace(t.IDDocNumber),
		IDDocExpiry: strings.TrimSpace(t.IDDocExpiry),
		BirthDate:   strings.TrimSpace(t.BirthDate),
		Gender:      strings.TrimSpace(t.Gender),

		Email:   strings.TrimSpace(t.Email),
		Phone:   strings.TrimSpace(t.Phone),
		Address: strings.TrimSpace(t.Address),
		City:    strings.TrimSpace(t.City),

		SiteID:     strings.TrimSpace(t.SiteID),
		JobTitle:   strings.TrimSpace(t.JobTitle),
		Department: strings.TrimSpace(t.Department),

		// Caller-decided employment terms.
		HireDate:           strings.TrimSpace(in.HireDate),
		ContractType:       strings.TrimSpace(in.ContractType),
		GrossCentimes:      in.GrossCentimes,
		BaseSalaryCentimes: in.BaseSalaryCentimes,
		Period:             strings.TrimSpace(in.Period),

		// Same person across installations: the relay keys on this.
		PersonUID: strings.TrimSpace(t.PersonUID),
	}
	return employee, nil
}
