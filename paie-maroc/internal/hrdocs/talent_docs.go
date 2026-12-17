package hrdocs

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// Talent/stagiaire document kinds. They are built-in templates (see
// DefaultTemplates in templates.go) rendered from a talent record rather than a
// payroll.Employee, so a stagiaire — who is usually not a CNSS-affiliated
// employee — can be given an end-of-internship certificate and a recommendation
// letter through the same engine, letterhead and PDF output as the employee
// documents.
const (
	KindAttestationFinStage  = "attestation_fin_stage"
	KindLettreRecommandation = "lettre_recommandation"
)

// TalentDocInput is a talent/stagiaire document request. It carries the plain
// identity and stage fields (so this package does not depend on internal/talents)
// plus the company, letterhead and template shared with the employee documents.
type TalentDocInput struct {
	Kind       string
	Company    Company
	Letterhead Letterhead
	Template   *Template

	IssueDate      string
	SignatoryName  string
	SignatoryTitle string

	// Identity (same meaning as payroll.Employee's identity block).
	FirstName   string
	LastName    string
	Gender      string
	CIN         string
	IDDocType   string // "", "cin", "passport", "residence"
	IDDocNumber string
	Address     string
	BirthDate   string // AAAA-MM-JJ

	// Stage.
	Mission       string
	Etablissement string
	Diploma       string
	Regime        string
	StartDate     string // AAAA-MM-JJ
	EndDate       string // AAAA-MM-JJ
	TuteurName    string

	// Appreciation is the free recommendation text (lettre de recommandation);
	// it is taken from the user's input, never from the talent's internal notes.
	Appreciation string
}

// employee maps the talent identity onto a synthetic payroll.Employee so the
// shared prepare() resolves the civilité/nom/prénom/CIN/adresse placeholders.
// The stage dates and mission ride on HireDate/JobTitle only as a convenience;
// the stage.* placeholders are overlaid explicitly in prepareTalent.
func (in TalentDocInput) employee() payroll.Employee {
	return payroll.Employee{
		FirstName:   in.FirstName,
		LastName:    in.LastName,
		Gender:      in.Gender,
		CIN:         in.CIN,
		IDDocType:   in.IDDocType,
		IDDocNumber: in.IDDocNumber,
		Address:     in.Address,
		BirthDate:   in.BirthDate,
		JobTitle:    in.Mission,
		HireDate:    in.StartDate,
	}
}

func (in TalentDocInput) request() Request {
	return Request{
		Kind:           in.Kind,
		Company:        in.Company,
		Letterhead:     in.Letterhead,
		Template:       in.Template,
		Employee:       in.employee(),
		IssueDate:      in.IssueDate,
		SignatoryName:  in.SignatoryName,
		SignatoryTitle: in.SignatoryTitle,
	}
}

// stageDuration renders the inclusive stage length: whole months (30-day basis
// via monthsBetween, end counted inclusively), falling back to a day count for a
// stage shorter than a month. It returns "" when either date is missing or the
// end precedes the start, so orDots leaves a blank to fill.
func stageDuration(start, end string) string {
	from, err1 := time.Parse("2006-01-02", strings.TrimSpace(start))
	to, err2 := time.Parse("2006-01-02", strings.TrimSpace(end))
	if err1 != nil || err2 != nil || to.Before(from) {
		return ""
	}
	if months := monthsBetween(from, to.AddDate(0, 0, 1)); months >= 1 {
		return fmt.Sprintf("%d mois", months)
	}
	days := int(to.Sub(from).Hours()/24) + 1
	return fmt.Sprintf("%d jour(s)", days)
}

// prepareTalent resolves a talent document: it runs the shared prepare() against
// the synthetic employee request, then overlays the stage.* placeholder values.
func prepareTalent(in TalentDocInput) (*prepared, error) {
	if strings.TrimSpace(in.LastName) == "" {
		return nil, errors.New("le nom du stagiaire est obligatoire")
	}
	p, err := prepare(in.request())
	if err != nil {
		return nil, err
	}
	for key, value := range map[string]string{
		"stage.mission":       orDots(in.Mission),
		"stage.etablissement": orDots(in.Etablissement),
		"stage.diplome":       orDots(in.Diploma),
		"stage.debut":         orDots(frDate(in.StartDate)),
		"stage.fin":           orDots(frDate(in.EndDate)),
		"stage.duree":         orDots(stageDuration(in.StartDate, in.EndDate)),
		"stage.tuteur":        orDots(in.TuteurName),
		"stage.appreciation":  orDots(in.Appreciation),
	} {
		p.values[key] = value
	}
	return p, nil
}

// RenderTalentPDF renders a talent/stagiaire document as an A4 PDF, reusing the
// same page/letterhead/footer pipeline as RenderPDF.
func RenderTalentPDF(in TalentDocInput) (PDF, error) {
	p, err := prepareTalent(in)
	if err != nil {
		return PDF{}, err
	}
	w := newWriter(p.page, p.request.Company, p.request.Letterhead, !p.page.HideHeader, !p.page.HideFooter)
	w.newPage()
	w.blocks(p.resolvedBlocks())
	return w.output(p.title)
}

// TalentDocumentFileName is the suggested PDF name of a talent document.
func TalentDocumentFileName(title, lastName, firstName, issueDate string) string {
	if strings.TrimSpace(issueDate) == "" {
		issueDate = time.Now().Format("2006-01-02")
	}
	return SafeFileName(fmt.Sprintf("%s_%s_%s_%s", title, strings.ToUpper(lastName), firstName, issueDate)) + ".pdf"
}
