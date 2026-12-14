package main

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
)

// ---------- En-tête et pied de page (designed layout) ----------

// LetterheadDesigner is what the header/footer editor needs.
type LetterheadDesigner struct {
	Fields  []hrdocs.Placeholder `json:"fields"`
	Default hrdocs.Frames        `json:"default"`
}

// GetLetterheadDesigner returns the dynamic fields and a starting layout
// equivalent to the classic letterhead (administrators only).
func (app *App) GetLetterheadDesigner() (LetterheadDesigner, error) {
	if _, err := app.requireAdmin(); err != nil {
		return LetterheadDesigner{}, err
	}
	letterhead, err := app.store.GetLetterhead(app.ctx)
	if err != nil {
		return LetterheadDesigner{}, err
	}
	return LetterheadDesigner{Fields: hrdocs.FrameFields, Default: hrdocs.DefaultFrames(letterhead)}, nil
}

// NormalizeLetterheadImage converts an uploaded PNG/JPEG (base64 or data URL)
// to the PNG stored in a header/footer image (up to 1800 px).
func (app *App) NormalizeLetterheadImage(contentBase64 string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	if comma := strings.Index(contentBase64, ","); strings.HasPrefix(contentBase64, "data:") && comma > 0 {
		contentBase64 = contentBase64[comma+1:]
	}
	data, err := base64.StdEncoding.DecodeString(contentBase64)
	if err != nil {
		return "", errors.New("fichier illisible")
	}
	normalized, err := hrdocs.NormalizeFrameImage(data)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(normalized), nil
}

// letterheadSample is the two-page body of the « Aperçu PDF »: enough text to
// show the first-page and the following-page header and footer.
func letterheadSample() *hrdocs.Template {
	paragraph := "<p>Texte d'exemple du corps du document : l'en-tête et le pied de page ci-dessus et ci-dessous sont ceux " +
		"qui seront imprimés sur les attestations, certificats, bulletins et le Livre de paie.</p>"
	return &hrdocs.Template{ID: "apercu_entete", Title: "Aperçu de l'en-tête", Format: hrdocs.FormatHTML,
		Body: "<h1>APERÇU DE L'EN-TÊTE ET DU PIED DE PAGE</h1>" + strings.Repeat(paragraph, 34)}
}

// PreviewLetterheadPDF renders the unsaved letterhead on a two-page sample
// with the same writer as every generated document.
func (app *App) PreviewLetterheadPDF(letterhead hrdocs.Letterhead) (PDFFile, error) {
	if _, err := app.requireAdmin(); err != nil {
		return PDFFile{}, err
	}
	letterhead = letterhead.Sanitized()
	if err := letterhead.Validate(); err != nil {
		return PDFFile{}, err
	}
	company, _, err := app.documentIdentity()
	if err != nil {
		return PDFFile{}, err
	}
	if strings.TrimSpace(company.Name) == "" {
		company.Name = "Raison sociale"
	}
	pdf, err := hrdocs.RenderPDF(hrdocs.Request{Kind: "apercu_entete", Company: company, Letterhead: letterhead,
		Employee: payroll.Employee{ID: "00001", FirstName: "Prénom", LastName: "Nom"}, IssueDate: time.Now().Format("2006-01-02"),
		Template: letterheadSample()})
	if err != nil {
		return PDFFile{}, err
	}
	return PDFFile{Name: "Apercu_en-tete.pdf", Title: pdf.Title, PDFBase64: base64.StdEncoding.EncodeToString(pdf.Data), Pages: pdf.Pages}, nil
}
