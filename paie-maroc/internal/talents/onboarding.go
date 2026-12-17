package talents

import "strings"

// Onboarding is the intake checklist for bringing a talent or stagiaire on
// board: the concrete things an HR person collects or decides before the
// person starts (or before an upgrade to collaborateur). It is deliberately a
// sibling record of Talent, keyed by the talent id, rather than a field on the
// Talent row: the checklist is edited on its own screen, grows step by step,
// and a pool talent with no engagement has none at all, so folding it into the
// talent's JSON profile would bloat every listing read.
//
// Conventions follow the rest of the package: ISO AAAA-MM-JJ dates as text, a
// "warn, never block" posture (an incomplete checklist is normal, never an
// error), and no payroll coupling. Progress is derived, never stored, to avoid
// drift with the steps.
type Onboarding struct {
	// TalentID is the Talent.ID this checklist belongs to (the store's primary
	// key for the row). Required.
	TalentID string `json:"talentId"`

	// Steps is the ordered checklist. DefaultSteps seeds a sensible list for the
	// talent's Kind; the caller may add, drop, reorder or annotate steps.
	Steps []OnboardingStep `json:"steps"`

	// Notes is free-text for the onboarding as a whole (warn, never block).
	Notes string `json:"notes,omitempty"`

	// UpdatedAt is the store's paie_now() timestamp (UTC, to the second), set on
	// save; read-only for the caller.
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// OnboardingStepKey identifies a well-known step so the UI can label and order
// it and the report can count a specific milestone. Free-form keys are allowed
// too (a site may add its own), so this is a plain string, not a closed enum.
type OnboardingStepKey string

const (
	// StepDocumentsCollected: identity pieces, RIB, diplomas, photo collected.
	StepDocumentsCollected OnboardingStepKey = "documents_collected"
	// StepConventionSigned: the convention de stage / contrat is signed (stagiaire).
	StepConventionSigned OnboardingStepKey = "convention_signed"
	// StepPosteAssigned: the poste / mission and department are decided.
	StepPosteAssigned OnboardingStepKey = "poste_assigned"
	// StepTuteurAssigned: an encadrant / tuteur is named (stagiaire).
	StepTuteurAssigned OnboardingStepKey = "tuteur_assigned"
	// StepEquipmentProvided: workstation, badge, accounts provisioned.
	StepEquipmentProvided OnboardingStepKey = "equipment_provided"
	// StepCNSSDeclared: CNSS immatriculation / déclaration done (when applicable).
	StepCNSSDeclared OnboardingStepKey = "cnss_declared"
)

// OnboardingStep is one checklist item.
type OnboardingStep struct {
	Key   OnboardingStepKey `json:"key"`
	Label string            `json:"label"`
	Done  bool              `json:"done"`
	// DoneAt (AAAA-MM-JJ) and DoneBy are optional provenance of a done step.
	DoneAt string `json:"doneAt,omitempty"`
	DoneBy string `json:"doneBy,omitempty"`
	Notes  string `json:"notes,omitempty"`
}

// DefaultSteps returns the seed checklist for a talent of the given kind. A
// stagiaire gets the convention and tuteur steps; a pool talent does not. The
// caller stores and then edits the returned slice — DefaultSteps itself is a
// pure helper with no side effects.
func DefaultSteps(kind Kind) []OnboardingStep {
	steps := []OnboardingStep{
		{Key: StepDocumentsCollected, Label: "Pièces et documents collectés"},
		{Key: StepPosteAssigned, Label: "Poste / mission attribué"},
		{Key: StepEquipmentProvided, Label: "Poste de travail, badge et accès"},
	}
	if kind == KindStagiaire {
		steps = append(steps,
			OnboardingStep{Key: StepConventionSigned, Label: "Convention de stage signée"},
			OnboardingStep{Key: StepTuteurAssigned, Label: "Tuteur / encadrant désigné"},
			OnboardingStep{Key: StepCNSSDeclared, Label: "Déclaration CNSS (le cas échéant)"},
		)
	}
	return steps
}

// NewOnboarding builds a default onboarding for a talent (seeded by Kind).
func NewOnboarding(t Talent) Onboarding {
	return Onboarding{TalentID: strings.TrimSpace(t.ID), Steps: DefaultSteps(t.Kind)}
}

// Progress reports how many steps are done out of the total.
func (o Onboarding) Progress() (done, total int) {
	total = len(o.Steps)
	for _, s := range o.Steps {
		if s.Done {
			done++
		}
	}
	return done, total
}

// IsComplete reports whether every step is done (and there is at least one).
func (o Onboarding) IsComplete() bool {
	done, total := o.Progress()
	return total > 0 && done == total
}

// SanitizeOnboarding strips control characters and trims the text fields of an
// onboarding, the same hygiene Sanitize applies to a Talent (a NUL would
// corrupt the row on INSERT). It never changes which steps are done.
func SanitizeOnboarding(o Onboarding) Onboarding {
	clean := func(s string) string { return stripControl(strings.TrimSpace(s)) }
	o.TalentID = clean(o.TalentID)
	o.Notes = clean(o.Notes)
	for i := range o.Steps {
		o.Steps[i].Key = OnboardingStepKey(clean(string(o.Steps[i].Key)))
		o.Steps[i].Label = clean(o.Steps[i].Label)
		o.Steps[i].DoneAt = clean(o.Steps[i].DoneAt)
		o.Steps[i].DoneBy = clean(o.Steps[i].DoneBy)
		o.Steps[i].Notes = clean(o.Steps[i].Notes)
	}
	return o
}
