package main

import (
	"encoding/base64"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// TalentDocumentInput is what the UI sends to generate a talent/stagiaire
// document (attestation de fin de stage, lettre de recommandation). The talent
// supplies the identity and stage; only the signatory, issue date and the free
// appreciation text come from the form.
type TalentDocumentInput struct {
	Kind           string `json:"kind"`
	TalentID       string `json:"talentId"`
	IssueDate      string `json:"issueDate"`
	SignatoryName  string `json:"signatoryName"`
	SignatoryTitle string `json:"signatoryTitle"`
	Appreciation   string `json:"appreciation"`
}

// talentDocument checks access, loads the talent, its site identity and the
// template, and builds the hrdocs input. When template is nil the saved/built-in
// template of input.Kind is used (same resolution as the employee documents).
func (app *App) talentDocument(input TalentDocumentInput, template *hrdocs.Template) (hrdocs.TalentDocInput, error) {
	user, err := app.requireAnyModule(modulesHRDocs...)
	if err != nil {
		return hrdocs.TalentDocInput{}, err
	}
	talent, err := app.store.GetTalent(app.ctx, input.TalentID)
	if err != nil {
		return hrdocs.TalentDocInput{}, err
	}
	if !siteAllowed(user, talent.SiteID) {
		return hrdocs.TalentDocInput{}, errSiteRestricted
	}
	if template == nil {
		saved, err := app.store.DocumentTemplate(app.ctx, input.Kind)
		if err != nil {
			return hrdocs.TalentDocInput{}, err
		}
		template = &saved
	}
	company, letterhead, err := app.siteDocumentIdentity(talent.SiteID)
	if err != nil {
		return hrdocs.TalentDocInput{}, err
	}
	stage := talent.Stage
	if stage == nil {
		stage = &talents.StageConvention{}
	}
	return hrdocs.TalentDocInput{
		Kind:           input.Kind,
		Company:        company,
		Letterhead:     letterhead,
		Template:       template,
		IssueDate:      input.IssueDate,
		SignatoryName:  input.SignatoryName,
		SignatoryTitle: input.SignatoryTitle,
		FirstName:      talent.FirstName,
		LastName:       talent.LastName,
		Gender:         talent.Gender,
		CIN:            talent.CIN,
		IDDocType:      talent.IDDocType,
		IDDocNumber:    talent.IDDocNumber,
		Address:        talent.Address,
		BirthDate:      talent.BirthDate,
		Mission:        talent.JobTitle,
		Etablissement:  stage.Etablissement,
		Diploma:        stage.Diploma,
		Regime:         string(stage.Regime),
		StartDate:      stage.StartDate,
		EndDate:        stage.EndDate,
		TuteurName:     stage.TuteurName,
		Appreciation:   input.Appreciation,
	}, nil
}

func talentPDFFile(in hrdocs.TalentDocInput) (PDFFile, error) {
	pdf, err := hrdocs.RenderTalentPDF(in)
	if err != nil {
		return PDFFile{}, err
	}
	return PDFFile{
		Name:      hrdocs.TalentDocumentFileName(pdf.Title, in.LastName, in.FirstName, in.IssueDate),
		Title:     pdf.Title,
		PDFBase64: base64.StdEncoding.EncodeToString(pdf.Data),
		Pages:     pdf.Pages,
	}, nil
}

// RenderTalentDocumentPDF returns the A4 PDF of a talent/stagiaire document.
func (app *App) RenderTalentDocumentPDF(input TalentDocumentInput) (PDFFile, error) {
	defer telemetrySince("pdf_generation", time.Now())
	in, err := app.talentDocument(input, nil)
	if err != nil {
		return PDFFile{}, err
	}
	return talentPDFFile(in)
}

// PreviewTalentDocumentPDF renders an unsaved template filled with a talent's data.
func (app *App) PreviewTalentDocumentPDF(input TalentDocumentInput, template hrdocs.Template) (PDFFile, error) {
	in, err := app.talentDocument(input, &template)
	if err != nil {
		return PDFFile{}, err
	}
	return talentPDFFile(in)
}

// SaveTalentDocumentPDF generates the PDF and asks where to save it.
func (app *App) SaveTalentDocumentPDF(input TalentDocumentInput) (SavedFile, error) {
	in, err := app.talentDocument(input, nil)
	if err != nil {
		return SavedFile{}, err
	}
	file, err := talentPDFFile(in)
	if err != nil {
		return SavedFile{}, err
	}
	return app.savePDF("Enregistrer le document du stagiaire", file)
}

// PrintTalentDocument sends the document to a printer (default printer when empty).
func (app *App) PrintTalentDocument(input TalentDocumentInput, options PrintOptions) error {
	in, err := app.talentDocument(input, nil)
	if err != nil {
		return err
	}
	file, err := talentPDFFile(in)
	if err != nil {
		return err
	}
	return app.printPDF(file, options)
}
