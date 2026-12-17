// Package talents models the people a company tracks BEFORE they become
// salaried collaborateurs: talents (a recruitment "vivier" / pool) and
// stagiaires (interns under a convention or an ANAPEC insertion contract).
//
// Why a package of its own. Talents and stagiaires are deliberately kept out of
// internal/payroll.Employee: a stagiaire is usually not a CNSS-affiliated
// employee, an indemnité de stage is not a salaire, and a pool talent has no
// pay at all. Mixing them into the employee table would force payroll, exports
// (e-BDS, SIMT, Sage) and the CNSS declarations to special-case non-employees
// on every path. Instead they live in their own table (internal/store, file
// talents.go) and are promoted into a payroll.Employee only on an explicit
// upgrade (see upgrade.go).
//
// Conventions mirror internal/payroll so the two feel native together: amounts
// are integer centimes, dates are ISO AAAA-MM-JJ text, descriptive and
// stage-specific fields ride in a JSON profile blob, and validation follows the
// "warn, never block" model (validate.go). Every Moroccan regulation figure
// lives in rules.go, year-keyed, with a Source and an à-confirmer flag.
package talents

import (
	"strings"
	"time"
)

// Kind separates the two populations this package manages. It is the primary
// discriminator stored on the row (column "kind").
type Kind string

const (
	// KindTalent is a person in the recruitment pool / vivier: a prospect or a
	// future hire, with no stage and no pay yet.
	KindTalent Kind = "talent"
	// KindStagiaire is an intern: a person engaged under a convention de stage
	// or an ANAPEC contrat d'insertion (see StageConvention / StageRegime).
	KindStagiaire Kind = "stagiaire"
)

// Status is the lifecycle of a talent or stagiaire (column "status").
type Status string

const (
	// StatusCandidate is in the pool / pending: no active engagement.
	StatusCandidate Status = "candidate"
	// StatusActive is an ongoing stage or an engaged talent.
	StatusActive Status = "active"
	// StatusEnded is a finished stage (or a dropped candidate) not converted.
	StatusEnded Status = "ended"
	// StatusConverted means the person was upgraded to a collaborateur: the
	// resulting matricule is in Talent.ConvertedEmployeeID. A converted record
	// is kept for history and is never re-upgraded.
	StatusConverted Status = "converted"
)

// StageRegime is the legal regime of a stage. It drives the Moroccan tax/CNSS
// treatment in rules.go. It is empty for a KindTalent (no stage).
type StageRegime string

const (
	// RegimeNone is "no stage" (a pool talent).
	RegimeNone StageRegime = ""
	// RegimeAcademic is a student stage under a tripartite convention
	// (école/université ↔ entreprise ↔ étudiant), e.g. a stage de fin d'études
	// (PFE). The stagiaire is not an employee.
	RegimeAcademic StageRegime = "stage_academique"
	// RegimePreEmploi is a pre-hiring / observation stage outside a school
	// convention (e.g. a période d'immersion before a CDD/CDI offer).
	RegimePreEmploi StageRegime = "stage_pre_embauche"
	// RegimeANAPEC is an ANAPEC contrat d'insertion (programme Idmaj) for
	// laureates, which carries the CGI indemnité-de-stage IR exemption (rules.go).
	RegimeANAPEC StageRegime = "contrat_insertion_anapec"
)

// Talent is one person in the pre-employee population. The same struct holds a
// pool talent (Kind == KindTalent, Stage == nil) and an intern
// (Kind == KindStagiaire, Stage set). The field layout mirrors
// payroll.Employee's identity block so the upgrade mapping (upgrade.go) is a
// field-to-field copy.
//
// Design note: one table with a Kind/Status discriminator and an optional Stage
// sub-record was chosen over two tables (talents, stagiaires). A pool talent
// and an intern share the whole identity block and the same upgrade target, so
// a single row with a nil-able Stage avoids a JOIN and a second CRUD surface;
// the cost is a few columns that stay empty for a pure talent. The two-table
// alternative would isolate stage columns but duplicate identity and listing.
type Talent struct {
	// ID is the stable primary key (a generated UUID, set by the store on
	// create — unlike an employee matricule, a talent has no business id yet).
	ID     string `json:"id"`
	Kind   Kind   `json:"kind"`
	Status Status `json:"status"`

	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`

	// Identity, same rules as payroll.Employee (see internal/mavalid):
	// the CIN is required for Moroccans; a foreign person gives a passport or a
	// carte de séjour via IDDocType/IDDocNumber. CNSS is usually empty for a
	// stagiaire (not affiliated) and is validated for length only when present.
	CIN         string `json:"cin,omitempty"`
	CNSS        string `json:"cnss,omitempty"`
	Nationality string `json:"nationality,omitempty"`
	IDDocType   string `json:"idDocType,omitempty"` // "", "cin", "passport", "residence"
	IDDocNumber string `json:"idDocNumber,omitempty"`
	IDDocExpiry string `json:"idDocExpiry,omitempty"` // AAAA-MM-JJ
	BirthDate   string `json:"birthDate,omitempty"`   // AAAA-MM-JJ

	Gender  string `json:"gender,omitempty"`
	Email   string `json:"email,omitempty"`
	Phone   string `json:"phone,omitempty"`
	Address string `json:"address,omitempty"`
	City    string `json:"city,omitempty"`

	// Organisation. SiteID scopes the record like an employee's site (list
	// filtering in the store mirrors ListInSites). JobTitle is the poste/mission.
	SiteID     string `json:"siteId,omitempty"`
	JobTitle   string `json:"jobTitle,omitempty"`
	Department string `json:"department,omitempty"`

	// Stage holds the convention de stage and the indemnité; nil for a pool
	// talent. It is required when Kind == KindStagiaire (validate.go warns if
	// missing — warn, never block).
	Stage *StageConvention `json:"stage,omitempty"`

	// Pool/recruitment metadata (free text, KindTalent-oriented).
	Skills []string `json:"skills,omitempty"` // compétences / tags
	Source string   `json:"source,omitempty"` // provenance (ANAPEC, cooptation, site carrière…)
	Notes  string   `json:"notes,omitempty"`

	// ConvertedEmployeeID is the matricule created when this person was upgraded
	// to a collaborateur (Status == StatusConverted); empty otherwise.
	ConvertedEmployeeID string `json:"convertedEmployeeId,omitempty"`

	// PersonUID is the stable cross-installation identity of the person (set by
	// the store, UUID v4, never edited). It is carried into
	// payroll.Employee.PersonUID on upgrade so the relay recognises the same
	// person. See internal/store resolvePersonUID.
	PersonUID string `json:"personUid,omitempty"`

	// UpdatedAt is the store's paie_now() timestamp (UTC, to the second).
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// StageConvention carries the convention de stage and the indemnité. All of it
// is nil/zero for a pool talent.
type StageConvention struct {
	Regime StageRegime `json:"regime"`

	// Start/EndDate bound the stage (ISO AAAA-MM-JJ). Durée is derived
	// (DurationDays / DurationMonths) rather than stored, to avoid drift.
	StartDate string `json:"startDate,omitempty"`
	EndDate   string `json:"endDate,omitempty"`

	// Établissement de formation (école/université) and the diplôme prepared or
	// obtained, for an academic stage; ANAPECNumber is the n° d'inscription
	// ANAPEC of a contrat d'insertion (programme Idmaj).
	Etablissement string `json:"etablissement,omitempty"`
	Diploma       string `json:"diploma,omitempty"`
	ANAPECNumber  string `json:"anapecNumber,omitempty"`

	// Tuteur / encadrant inside the company.
	TuteurName  string `json:"tuteurName,omitempty"`
	TuteurEmail string `json:"tuteurEmail,omitempty"`

	// IndemniteMonthlyCentimes is the monthly indemnité/gratification de stage,
	// in integer centimes (an indemnité is NOT a salaire: it is never copied to
	// payroll on upgrade — see upgrade.go). Its IR/CNSS treatment is in rules.go.
	IndemniteMonthlyCentimes int64 `json:"indemniteMonthlyCentimes,omitempty"`

	// ConventionRef is the reference of the signed convention document.
	ConventionRef string `json:"conventionRef,omitempty"`
}

// IsStagiaire reports whether this record is an intern (has a stage regime).
func (t Talent) IsStagiaire() bool {
	return t.Kind == KindStagiaire
}

// Regime returns the stage regime ("" for a pool talent or a stage without one).
func (t Talent) Regime() StageRegime {
	if t.Stage == nil {
		return RegimeNone
	}
	return t.Stage.Regime
}

// DurationDays returns the inclusive length of the stage in calendar days, and
// ok=false when either bound is missing or unparseable or the end precedes the
// start.
func (s StageConvention) DurationDays() (days int, ok bool) {
	start, err := time.Parse("2006-01-02", strings.TrimSpace(s.StartDate))
	if err != nil {
		return 0, false
	}
	end, err := time.Parse("2006-01-02", strings.TrimSpace(s.EndDate))
	if err != nil {
		return 0, false
	}
	if end.Before(start) {
		return 0, false
	}
	return int(end.Sub(start).Hours()/24) + 1, true
}

// DurationMonths returns the stage length in whole months (30-day basis), and
// ok=false when the dates are missing or invalid. It is a convenience for the
// rules.go duration ceilings; it is not a legal month count.
func (s StageConvention) DurationMonths() (months int, ok bool) {
	days, ok := s.DurationDays()
	if !ok {
		return 0, false
	}
	return days / 30, true
}
