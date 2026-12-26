package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/imgasset"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/osperm"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/printing"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// HRDocumentInput is what the UI sends to generate an HR document.
type HRDocumentInput struct {
	Kind           string           `json:"kind"`
	EmployeeID     string           `json:"employeeId"`
	IssueDate      string           `json:"issueDate"`
	ExitDate       string           `json:"exitDate"`
	SignatoryName  string           `json:"signatoryName"`
	SignatoryTitle string           `json:"signatoryTitle"`
	STC            *hrdocs.STCInput `json:"stc,omitempty"`
}

// PDFFile is a generated PDF sent to the UI (preview, Windows print rasterisation).
type PDFFile struct {
	Name      string `json:"name"`
	Title     string `json:"title"`
	PDFBase64 string `json:"pdfBase64"`
	Pages     int    `json:"pages"`
	// Warnings: employees left out because their payroll cannot be calculated.
	Warnings []exporter.Warning `json:"warnings,omitempty"`
}

// SavedFile is where a document was written.
type SavedFile struct {
	Path     string             `json:"path"`
	Warnings []exporter.Warning `json:"warnings,omitempty"`
}

// calculableBatch calculates a document batch without letting one employee
// block the others: an employee whose payroll cannot be calculated is left
// out with a warning (exporter.BuildBatch). Only when nobody is left is it an
// error. Shared-RIB notices are not relevant to a printed document.
func calculableBatch(employees []payroll.Employee) (payroll.BatchResult, []exporter.Warning, error) {
	batch, all := exporter.BuildBatch(employees)
	warnings := make([]exporter.Warning, 0, len(all))
	for _, warning := range all {
		if warning.Action != exporter.ActionKept {
			warnings = append(warnings, warning)
		}
	}
	if len(batch.Rows) == 0 && len(warnings) > 0 {
		return batch, warnings, fmt.Errorf("aucun salarié calculable : corrigez %s (%s) : %s",
			warnings[0].EmployeeID, warnings[0].Field, warnings[0].Message)
	}
	return batch, warnings, nil
}

// PrintOptions selects the printer. PageImages (JPEG base64, one per page) are
// only needed on Windows, where the print spooler prints images.
type PrintOptions struct {
	Printer    string   `json:"printer"`
	Copies     int      `json:"copies"`
	PageImages []string `json:"pageImages"`
}

// GenerateHRDocument renders an HR document (built-in or custom template) as HTML.
func (app *App) GenerateHRDocument(input HRDocumentInput) (hrdocs.Document, error) {
	request, err := app.hrDocumentRequest(input, nil)
	if err != nil {
		return hrdocs.Document{}, err
	}
	return hrdocs.Render(request)
}

// PreviewHRDocument renders an unsaved template being edited.
func (app *App) PreviewHRDocument(input HRDocumentInput, template hrdocs.Template) (hrdocs.Document, error) {
	request, err := app.hrDocumentRequest(input, &template)
	if err != nil {
		return hrdocs.Document{}, err
	}
	return hrdocs.Render(request)
}

// RenderHRDocumentPDF returns the A4 PDF of a document (preview and Windows printing).
func (app *App) RenderHRDocumentPDF(input HRDocumentInput) (PDFFile, error) {
	defer telemetrySince("pdf_generation", time.Now())
	request, err := app.hrDocumentRequest(input, nil)
	if err != nil {
		return PDFFile{}, err
	}
	file, err := renderHRPDF(request, input)
	if err == nil {
		app.recordHRDocument(input, file.Title, "generate")
	}
	return file, err
}

// PreviewHRDocumentPDF renders an unsaved template as a PDF with real data.
func (app *App) PreviewHRDocumentPDF(input HRDocumentInput, template hrdocs.Template) (PDFFile, error) {
	request, err := app.hrDocumentRequest(input, &template)
	if err != nil {
		return PDFFile{}, err
	}
	return renderHRPDF(request, input)
}

// SaveHRDocumentPDF generates the PDF and asks where to save it.
func (app *App) SaveHRDocumentPDF(input HRDocumentInput) (SavedFile, error) {
	request, err := app.hrDocumentRequest(input, nil)
	if err != nil {
		return SavedFile{}, err
	}
	file, err := renderHRPDF(request, input)
	if err != nil {
		return SavedFile{}, err
	}
	saved, err := app.savePDF("Enregistrer le document RH", file)
	if err == nil {
		app.recordHRDocument(input, file.Title, "save")
	}
	return saved, err
}

// SaveTemplatePreviewPDF exports an unsaved template filled with an employee's data.
func (app *App) SaveTemplatePreviewPDF(input HRDocumentInput, template hrdocs.Template) (SavedFile, error) {
	file, err := app.PreviewHRDocumentPDF(input, template)
	if err != nil {
		return SavedFile{}, err
	}
	return app.savePDF("Exporter le modèle en PDF", file)
}

// PrintHRDocument sends the document to a printer (default printer when empty).
func (app *App) PrintHRDocument(input HRDocumentInput, options PrintOptions) error {
	request, err := app.hrDocumentRequest(input, nil)
	if err != nil {
		return err
	}
	file, err := renderHRPDF(request, input)
	if err != nil {
		return err
	}
	if err := app.printPDF(file, options); err != nil {
		return err
	}
	app.recordHRDocument(input, file.Title, "print")
	return nil
}

func renderHRPDF(request hrdocs.Request, input HRDocumentInput) (PDFFile, error) {
	pdf, err := hrdocs.RenderPDF(request)
	if err != nil {
		return PDFFile{}, err
	}
	return PDFFile{
		Name:      hrdocs.DocumentFileName(input.Kind, pdf.Title, request.Employee, request.IssueDate),
		Title:     pdf.Title,
		PDFBase64: base64.StdEncoding.EncodeToString(pdf.Data),
		Pages:     pdf.Pages,
	}, nil
}

func (app *App) savePDF(title string, file PDFFile) (SavedFile, error) {
	return app.saveBytes(title, file.Name, "PDF", "*.pdf", func() ([]byte, error) {
		return base64.StdEncoding.DecodeString(file.PDFBase64)
	})
}

func (app *App) saveBytes(title, name, filterName, pattern string, content func() ([]byte, error)) (SavedFile, error) {
	data, err := content()
	if err != nil {
		return SavedFile{}, err
	}
	if len(data) == 0 {
		return SavedFile{}, errors.New("document vide")
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           title,
		DefaultFilename: name,
		Filters:         []runtime.FileFilter{{DisplayName: filterName, Pattern: pattern}},
	})
	if err != nil {
		return SavedFile{}, fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return SavedFile{}, errors.New("enregistrement annulé")
	}
	if err := atomicfile.WriteFile(path, data, 0o600); err != nil {
		if osperm.IsPermissionError(err) {
			return SavedFile{}, errors.New("écriture refusée par le système dans ce dossier : autorisez l'accès aux fichiers dans Paramètres › Autorisations système, ou choisissez un autre dossier")
		}
		return SavedFile{}, fmt.Errorf("écriture du fichier: %w", err)
	}
	return SavedFile{Path: path}, nil
}

func (app *App) printPDF(file PDFFile, options PrintOptions) error {
	printer := strings.TrimSpace(options.Printer)
	if printer == "" {
		settings, err := printing.LoadSettings(app.printingConfigPath)
		if err != nil {
			return err
		}
		printer = settings.DefaultPrinter
	}
	if printer == "" {
		return errors.New("aucune imprimante par défaut : choisissez une imprimante")
	}
	return printing.Print(printing.Request{
		DocumentName: strings.TrimSuffix(file.Name, ".pdf"),
		Printer:      printer,
		Copies:       options.Copies,
		PDFBase64:    file.PDFBase64,
		PageImages:   options.PageImages,
	})
}

// hrDocumentPeriod is the pay month whose rules value a document: the exit
// month for an STC or any document tied to an exit (a December 2026 exit
// issued in January 2027 keeps the 2026 rules), otherwise the month of the
// issue date, and only without either the current month.
func hrDocumentPeriod(input HRDocumentInput, employee payroll.Employee, now time.Time) string {
	candidates := []string{input.ExitDate}
	if input.STC != nil {
		candidates = append(candidates, input.STC.ExitDate, employee.ExitDate)
	}
	candidates = append(candidates, input.IssueDate)
	for _, value := range candidates {
		if day, err := time.Parse("2006-01-02", strings.TrimSpace(value)); err == nil {
			return day.Format("2006-01")
		}
	}
	return now.Format("2006-01")
}

// hrDocumentRequest checks access and gathers employee, company and letterhead.
func (app *App) hrDocumentRequest(input HRDocumentInput, template *hrdocs.Template) (hrdocs.Request, error) {
	user, err := app.requireAnyModule(modulesHRDocs...)
	if err != nil {
		return hrdocs.Request{}, err
	}
	if err := app.requireEmployeeSite(user, input.EmployeeID); err != nil {
		return hrdocs.Request{}, err
	}
	if template == nil {
		saved, err := app.store.DocumentTemplate(app.ctx, input.Kind)
		if err != nil {
			return hrdocs.Request{}, err
		}
		template = &saved
	}
	employee, err := app.store.GetEmployee(app.ctx, input.EmployeeID)
	if err != nil {
		return hrdocs.Request{}, err
	}
	company, letterhead, err := app.siteDocumentIdentity(employee.SiteID)
	if err != nil {
		return hrdocs.Request{}, err
	}
	employee.Period = hrDocumentPeriod(input, employee, time.Now())
	if employee.DaysWorked == 0 {
		employee.DaysWorked = payroll.StandardMonthlyDays
	}
	monthly, calcErr := payroll.Calculate(employee)
	request := hrdocs.Request{
		Kind:           input.Kind,
		Company:        company,
		Letterhead:     letterhead,
		Employee:       employee,
		IssueDate:      input.IssueDate,
		ExitDate:       input.ExitDate,
		SignatoryName:  input.SignatoryName,
		SignatoryTitle: input.SignatoryTitle,
		STC:            input.STC,
	}
	if calcErr == nil {
		request.MonthlyGross = monthly.Employee.GrossCentimes
		request.MonthlyNet = monthly.NetPay + monthly.Employee.AdvanceCentimes + monthly.OtherDeductions
	} else if input.Kind == hrdocs.KindAttestationSalaire || strings.Contains(template.Body, "tableau_salaire") || strings.Contains(template.Body, "salaire_") {
		return hrdocs.Request{}, errors.New("salaire non calculable : " + calcErr.Error())
	}
	if request.STC != nil && request.STC.MonthlyGrossCentimes == 0 {
		request.STC.MonthlyGrossCentimes = request.MonthlyGross
	}
	if request.STC != nil && request.STC.RemainingLeaveDays == 0 && input.ExitDate != "" {
		if balance, err := app.store.GetLeaveBalance(app.ctx, employee.ID, input.ExitDate); err == nil && balance.RemainingDays > 0 {
			request.STC.RemainingLeaveDays = balance.RemainingDays
		}
	}
	request.Template = template
	return request, nil
}

func (app *App) documentIdentity() (hrdocs.Company, hrdocs.Letterhead, error) {
	return app.store.DocumentIdentity(app.ctx, "")
}

// siteDocumentIdentity: the identity printed for an employee of siteID
// (the site's legal identity and letterhead when it has one).
func (app *App) siteDocumentIdentity(siteID string) (hrdocs.Company, hrdocs.Letterhead, error) {
	return app.store.DocumentIdentity(app.ctx, siteID)
}

// ---------- Templates ----------

// DocumentTemplateCatalog is what the template editor needs.
type DocumentTemplateCatalog struct {
	Templates    []hrdocs.Template    `json:"templates"`
	Placeholders []hrdocs.Placeholder `json:"placeholders"`
	Fonts        []string             `json:"fonts"`
}

// ListDocumentTemplates returns every HR document template (rich-text format;
// plain-text ones are converted on load) and the usable placeholders.
func (app *App) ListDocumentTemplates() (DocumentTemplateCatalog, error) {
	if _, err := app.requireAnyModule(modulesTemplates...); err != nil {
		return DocumentTemplateCatalog{}, err
	}
	templates, err := app.store.ListDocumentTemplates(app.ctx)
	if err != nil {
		return DocumentTemplateCatalog{}, err
	}
	for i := range templates {
		templates[i] = hrdocs.UpgradeTemplate(templates[i])
		templates[i].Body = hrdocs.SanitizeHTML(templates[i].Body)
	}
	return DocumentTemplateCatalog{Templates: templates, Placeholders: hrdocs.Placeholders(), Fonts: hrdocs.FontFamilies}, nil
}

// DefaultDocumentTemplate returns the built-in version of a template (« Rétablir le modèle par défaut » preview).
func (app *App) DefaultDocumentTemplate(id string) (hrdocs.Template, error) {
	if _, err := app.requireAnyModule(modulesTemplates...); err != nil {
		return hrdocs.Template{}, err
	}
	for _, t := range hrdocs.DefaultTemplates() {
		if t.ID == id {
			return t, nil
		}
	}
	return hrdocs.Template{}, fmt.Errorf("modèle %q sans version par défaut", id)
}

// CheckDocumentTemplate lists the problems of an edited template.
func (app *App) CheckDocumentTemplate(template hrdocs.Template) ([]hrdocs.TemplateIssue, error) {
	if _, err := app.requireAnyModule(modulesTemplates...); err != nil {
		return nil, err
	}
	return hrdocs.CheckTemplate(template), nil
}

// SaveDocumentTemplate saves a custom template or an edited built-in (administrators only).
// The body is sanitized and the previous state kept in the version history.
func (app *App) SaveDocumentTemplate(template hrdocs.Template) (hrdocs.Template, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return hrdocs.Template{}, err
	}
	release, err := app.relayEdit(relaysync.KindDocTemplatesSave, "ALL")
	defer release()
	if err != nil {
		return hrdocs.Template{}, err
	}
	saved, err := app.store.SaveDocumentTemplateVersioned(app.ctx, template, user.DisplayName)
	if err != nil {
		return hrdocs.Template{}, err
	}
	app.relayEmitDocTemplate(saved.ID)
	saved = hrdocs.UpgradeTemplate(saved)
	saved.Body = hrdocs.SanitizeHTML(saved.Body)
	return saved, nil
}

// relayEmitDocTemplate publishes one document template (a custom template
// or the override of a built-in, as stored), or its removal when none is
// stored any more: merged per template on every poste, so two postes editing
// two templates at the same moment keep both.
func (app *App) relayEmitDocTemplate(id string) {
	if app.relayEngine() == nil {
		return
	}
	template, stored, err := app.store.SyncedDocumentTemplate(app.ctx, id)
	if err != nil {
		log.Printf("relais: modèle de document %s non synchronisé: %v", id, err)
		return
	}
	data := relaysync.DocTemplateData{ID: id, Deleted: true}
	if stored {
		data = relaysync.DocTemplateData{ID: id, Template: &template}
	}
	app.relayEmitChunked(relaysync.KindDocTemplateSave, "ALL", data)
	app.relayEmitLegacyTemplates()
}

// legacyTemplatesDelay groups the template edits of a few seconds into one
// whole-set copy.
var legacyTemplatesDelay = 3 * time.Second

// relayEmitLegacyTemplates also sends, debounced, the whole template set as
// a 0.5.32 poste reads it (doc_templates.save; it ignores doc_template.save),
// built from the current local state when sent, so an old poste stays
// current and does not re-send a stale set. 0.5.33+ postes ignore it.
func (app *App) relayEmitLegacyTemplates() {
	if app.relay == nil || app.relayEngine() == nil {
		return
	}
	runtime := app.relay
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.legacyTemplates != nil {
		runtime.legacyTemplates.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(legacyTemplatesDelay, func() {
		runtime.mu.Lock()
		if runtime.legacyTemplates == timer {
			runtime.legacyTemplates = nil
		}
		runtime.mu.Unlock()
		app.sendLegacyTemplates()
	})
	runtime.legacyTemplates = timer
}

// flushLegacyTemplates sends now a pending whole-set copy (sync stopping or
// the app quitting: it is queued in the outbox, not lost).
func (app *App) flushLegacyTemplates() {
	if app.relay == nil {
		return
	}
	app.relay.mu.Lock()
	timer := app.relay.legacyTemplates
	app.relay.legacyTemplates = nil
	app.relay.mu.Unlock()
	if timer != nil && timer.Stop() {
		app.sendLegacyTemplates()
	}
}

func (app *App) sendLegacyTemplates() {
	app.dbMu.RLock()
	db := app.store
	app.dbMu.RUnlock()
	if db == nil {
		return
	}
	templates, err := db.SyncedDocumentTemplates(app.ctx)
	if err != nil {
		log.Printf("relais: modèles de document (copie 0.5.32) non synchronisés: %v", err)
		return
	}
	app.relayEmitChunked(relaysync.KindDocTemplatesSave, "ALL", templates)
}

// ListDocumentTemplateHistory returns the last ten saves of a template.
func (app *App) ListDocumentTemplateHistory(id string) ([]store.TemplateVersion, error) {
	if _, err := app.requireAnyModule(modulesTemplates...); err != nil {
		return nil, err
	}
	return app.store.DocumentTemplateHistory(app.ctx, id)
}

// DeleteDocumentTemplate deletes a custom template or resets a built-in one.
func (app *App) DeleteDocumentTemplate(id string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	release, err := app.relayEdit(relaysync.KindDocTemplatesSave, "ALL")
	defer release()
	if err != nil {
		return err
	}
	if err := app.store.DeleteDocumentTemplate(app.ctx, id); err != nil {
		return err
	}
	app.relayEmitDocTemplate(id)
	return nil
}

// ComputeSTC previews the solde de tout compte amounts.
func (app *App) ComputeSTC(input hrdocs.STCInput) (hrdocs.STCResult, error) {
	if _, err := app.requireAnyModule(modulesHRDocs...); err != nil {
		return hrdocs.STCResult{}, err
	}
	return hrdocs.ComputeSTC(input)
}

// ---------- Letterhead ----------

// GetLetterhead returns the company letterhead (any user who prints documents).
func (app *App) GetLetterhead() (hrdocs.Letterhead, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return hrdocs.Letterhead{}, err
	}
	return app.store.GetLetterhead(app.ctx)
}

// SaveLetterhead stores the letterhead (administrators only).
func (app *App) SaveLetterhead(letterhead hrdocs.Letterhead) (hrdocs.Letterhead, error) {
	return app.saveLetterhead(letterhead, nil)
}

// SaveLetterheadEdit saves the letterhead edited in a form: only the fields
// changed in the form (versus base, as loaded) go over the current one.
func (app *App) SaveLetterheadEdit(base, letterhead hrdocs.Letterhead) (hrdocs.Letterhead, error) {
	current, err := app.store.GetLetterhead(app.ctx)
	if err != nil {
		return hrdocs.Letterhead{}, err
	}
	var merged hrdocs.Letterhead
	edited, err := formEdit(base, letterhead, current, &merged)
	if err != nil {
		return hrdocs.Letterhead{}, err
	}
	return app.saveLetterhead(merged, edited)
}

func (app *App) saveLetterhead(letterhead hrdocs.Letterhead, edited []string) (hrdocs.Letterhead, error) {
	if _, err := app.requireAdmin(); err != nil {
		return hrdocs.Letterhead{}, err
	}
	release, err := app.relayEdit(relaysync.KindLetterheadSave, "ALL")
	defer release()
	if err != nil {
		return hrdocs.Letterhead{}, err
	}
	saved, err := app.store.SaveLetterhead(app.ctx, letterhead)
	if err == nil {
		app.relayEmitChunkedEdited(relaysync.KindLetterheadSave, "ALL", saved, edited)
	}
	return saved, err
}

// NormalizeLogo converts an uploaded PNG/JPEG (base64) to the stored PNG form.
func (app *App) NormalizeLogo(contentBase64 string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	data, err := imgasset.DecodeUploadMax(contentBase64, imgasset.MaxUploadBytes)
	if err != nil {
		return "", refusedPicture("Logo refusé", err)
	}
	normalized, err := hrdocs.NormalizeLogo(data)
	if err != nil {
		return "", refusedPicture("Logo refusé", err)
	}
	return base64.StdEncoding.EncodeToString(normalized), nil
}

// NormalizeDocumentAsset converts an uploaded company stamp (kind "cachet")
// or signature (kind "signature"), PNG or JPEG as base64 or data URL, to the
// stored PNG: at most 600 px, paper made transparent (administrators only).
func (app *App) NormalizeDocumentAsset(kind string, contentBase64 string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	normalize, what := hrdocs.NormalizeStamp, "Cachet refusé"
	switch kind {
	case "cachet":
	case "signature":
		normalize, what = hrdocs.NormalizeSignature, "Signature refusée"
	default:
		return "", errors.New("type d'image inconnu")
	}
	data, err := imgasset.DecodeUploadMax(contentBase64, imgasset.MaxUploadBytes)
	if err != nil {
		return "", refusedPicture(what, err)
	}
	normalized, err := normalize(data)
	if err != nil {
		return "", refusedPicture(what, err)
	}
	return base64.StdEncoding.EncodeToString(normalized), nil
}

// ---------- Payslips ----------

// PayslipExportRequest selects the payslips of a month (all when EmployeeIDs is empty).
type PayslipExportRequest struct {
	Period      string   `json:"period"`
	EmployeeIDs []string `json:"employeeIds"`
	Zip         bool     `json:"zip"` // save one PDF per employee in a ZIP archive
	// StartDay / EndDay print a part-month bulletin (days 1-31 of the period;
	// 0/0 or 1..last day = the whole month): every amount is the monthly one
	// prorated like the part-month bank transfer (exporter.DayShare).
	StartDay int `json:"startDay,omitempty"`
	EndDay   int `json:"endDay,omitempty"`
}

// partial reports whether the request asks for less than the whole month.
func (request PayslipExportRequest) partial() bool {
	return !exporter.IsWholeMonth(request.Period, request.StartDay, request.EndDay)
}

func (app *App) payslips(request PayslipExportRequest) ([]hrdocs.Payslip, hrdocs.Company, hrdocs.Letterhead, []exporter.Warning, error) {
	user, err := app.requireAnyModule(modulesPayrollCalc...)
	if err != nil {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, nil, err
	}
	if err := exporter.ValidateDayRange(request.Period, request.StartDay, request.EndDay); err != nil {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, nil, err
	}
	month, _ := time.Parse("2006-01", request.Period)
	wanted := map[string]bool{}
	for _, id := range request.EmployeeIDs {
		wanted[id] = true
	}
	employees := []payroll.Employee{}
	if err := app.store.WalkPeriodEmployees(app.ctx, request.Period, func(employee payroll.Employee) error {
		if (len(wanted) == 0 || wanted[employee.ID]) && siteAllowed(user, employee.SiteID) {
			employees = append(employees, employee)
		}
		return nil
	}); err != nil {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, nil, err
	}
	if len(employees) == 0 {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, nil, errors.New("aucun bulletin pour cette sélection")
	}
	batch, warnings, err := calculableBatch(employees)
	if err != nil {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, warnings, err
	}
	// Identities are read once for the batch; slips of a site share them.
	identities, err := app.store.DocumentIdentities(app.ctx)
	if err != nil {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, warnings, fmt.Errorf("identité de l'entreprise: %w", err)
	}
	slips := make([]hrdocs.Payslip, 0, len(batch.Rows))
	for _, row := range batch.Rows {
		slip := hrdocs.Payslip{Period: request.Period, Row: row}
		slip.Company, slip.Letterhead = identities.For(row.Employee.SiteID)
		if request.partial() {
			// Part-month bulletin: no year-to-date block (the part payment is not recorded).
			share, ok := exporter.EmploymentShare(row.Employee, month, request.StartDay, request.EndDay)
			if !ok {
				continue // no employment day in the slice
			}
			slip.Slice = &hrdocs.PayslipSlice{StartDay: request.StartDay, EndDay: request.EndDay, Share: share}
			slips = append(slips, slip)
			continue
		}
		cumuls, err := app.store.EmployeeCumuls(app.ctx, request.Period, row.Employee.ID)
		if err != nil {
			// A wrong year-to-date block is worse than no bulletin: report it.
			return nil, hrdocs.Company{}, hrdocs.Letterhead{}, warnings, fmt.Errorf("cumuls de %s: %w", row.Employee.ID, err)
		}
		if cumuls.Months > 0 {
			slip.Cumuls = &hrdocs.PayslipCumuls{Gross: cumuls.Gross, NetTaxable: cumuls.NetTaxable, EmployeeSocial: cumuls.EmployeeSocial,
				CNSSBase: cumuls.CNSSBase, IncomeTax: cumuls.IncomeTax, FamilyRelief: cumuls.FamilyRelief, DaysWorked: cumuls.DaysWorked, NetPay: cumuls.NetPay}
		}
		slips = append(slips, slip)
	}
	if len(slips) == 0 {
		return nil, hrdocs.Company{}, hrdocs.Letterhead{}, warnings, fmt.Errorf("startDay: aucun salarié de cette sélection n'a de jour d'emploi du %02d au %02d %s", request.StartDay, request.EndDay, request.Period)
	}
	company, letterhead, err := identities.Default()
	return slips, company, letterhead, warnings, err
}

// payslipBatchName is the base name of a batch of bulletins (« -J01A15 » for a part month).
func payslipBatchName(request PayslipExportRequest) string {
	name := "Bulletins_de_paie_" + request.Period
	if request.partial() {
		name += fmt.Sprintf("-J%02dA%02d", request.StartDay, request.EndDay)
	}
	return hrdocs.SafeFileName(name)
}

func payslipFile(company hrdocs.Company, letterhead hrdocs.Letterhead, slips []hrdocs.Payslip, request PayslipExportRequest) (PDFFile, error) {
	pdf, err := hrdocs.RenderPayslipsPDF(company, letterhead, slips)
	if err != nil {
		return PDFFile{}, err
	}
	name := payslipBatchName(request) + ".pdf"
	if len(slips) == 1 {
		name = slips[0].FileName()
	}
	return PDFFile{Name: name, Title: pdf.Title, PDFBase64: base64.StdEncoding.EncodeToString(pdf.Data), Pages: pdf.Pages}, nil
}

// RenderPayslipsPDF returns the payslips of a month as one PDF (two per A4 sheet).
func (app *App) RenderPayslipsPDF(request PayslipExportRequest) (PDFFile, error) {
	defer telemetrySince("pdf_generation", time.Now())
	slips, company, letterhead, warnings, err := app.payslips(request)
	if err != nil {
		return PDFFile{}, err
	}
	file, err := payslipFile(company, letterhead, slips, request)
	file.Warnings = warnings
	return file, err
}

// PreviewPayslip returns the printed content of one employee's bulletin (the
// part-month preview of the payslip dialog; same figures as its PDF).
func (app *App) PreviewPayslip(request PayslipExportRequest) (hrdocs.PayslipView, error) {
	if len(request.EmployeeIDs) != 1 {
		return hrdocs.PayslipView{}, errors.New("employeeIds: un seul salarié par aperçu")
	}
	slips, _, _, _, err := app.payslips(request)
	if err != nil {
		return hrdocs.PayslipView{}, err
	}
	return hrdocs.ViewOf(slips[0]), nil
}

// SavePayslipsPDF saves the payslips as one PDF, or as a ZIP of one PDF per employee.
func (app *App) SavePayslipsPDF(request PayslipExportRequest) (SavedFile, error) {
	slips, company, letterhead, warnings, err := app.payslips(request)
	if err != nil {
		return SavedFile{}, err
	}
	if !request.Zip || len(slips) == 1 {
		file, err := payslipFile(company, letterhead, slips, request)
		if err != nil {
			return SavedFile{}, err
		}
		saved, err := app.savePDF("Enregistrer les bulletins de paie", file)
		saved.Warnings = warnings
		return saved, err
	}
	name := payslipBatchName(request) + ".zip"
	saved, err := app.saveBytes("Enregistrer les bulletins de paie (ZIP)", name, "Archive ZIP", "*.zip", func() ([]byte, error) {
		var buf bytes.Buffer
		archive := zip.NewWriter(&buf)
		for _, slip := range slips {
			pdf, err := hrdocs.RenderPayslipsPDF(company, letterhead, []hrdocs.Payslip{slip})
			if err != nil {
				return nil, err
			}
			entry, err := archive.CreateHeader(&zip.FileHeader{Name: slip.FileName(), Method: zip.Deflate, Modified: time.Now()})
			if err != nil {
				return nil, err
			}
			if _, err := entry.Write(pdf.Data); err != nil {
				return nil, err
			}
		}
		if err := archive.Close(); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	})
	saved.Warnings = warnings
	return saved, err
}

// PrintPayslips prints the payslips of a month on the chosen printer and
// returns the employees left out (payroll not calculable).
func (app *App) PrintPayslips(request PayslipExportRequest, options PrintOptions) ([]exporter.Warning, error) {
	file, err := app.RenderPayslipsPDF(request)
	if err != nil {
		return nil, err
	}
	return file.Warnings, app.printPDF(file, options)
}

// ---------- Livre de paie ----------

// livreFile renders the monthly Livre de paie (landscape A4) of the employees
// the user may see.
func (app *App) livreFile(period string) (PDFFile, error) {
	user, err := app.requireAnyModule(modulesPayrollCalc...)
	if err != nil {
		return PDFFile{}, err
	}
	employees := []payroll.Employee{}
	if err := app.store.WalkPeriodEmployees(app.ctx, period, func(employee payroll.Employee) error {
		if siteAllowed(user, employee.SiteID) {
			employees = append(employees, employee)
		}
		return nil
	}); err != nil {
		return PDFFile{}, err
	}
	if len(employees) == 0 {
		return PDFFile{}, errors.New("aucun salarié dans cette période")
	}
	// An employee whose payroll cannot be calculated is left out of the
	// register with a warning (the totals cover the employees listed).
	batch, warnings, err := calculableBatch(employees)
	if err != nil {
		return PDFFile{}, err
	}
	company, _, err := app.documentIdentity()
	if err != nil {
		return PDFFile{}, err
	}
	pdf, err := hrdocs.RenderLivrePDF(company, period, batch.RulesVersion, batch.Rows)
	if err != nil {
		return PDFFile{}, err
	}
	name := hrdocs.SafeFileName("Livre_de_paie_"+period) + ".pdf"
	return PDFFile{Name: name, Title: pdf.Title, PDFBase64: base64.StdEncoding.EncodeToString(pdf.Data), Pages: pdf.Pages, Warnings: warnings}, nil
}

// RenderLivrePDF returns the Livre de paie of a month as a landscape A4 PDF.
func (app *App) RenderLivrePDF(period string) (PDFFile, error) {
	defer telemetrySince("pdf_generation", time.Now())
	return app.livreFile(period)
}

// SaveLivrePDF saves the Livre de paie PDF through the native save dialog.
func (app *App) SaveLivrePDF(period string) (SavedFile, error) {
	file, err := app.livreFile(period)
	if err != nil {
		return SavedFile{}, err
	}
	saved, err := app.savePDF("Enregistrer le Livre de paie", file)
	saved.Warnings = file.Warnings
	return saved, err
}

// PrintLivre prints the Livre de paie on the chosen printer and returns the
// employees left out (payroll not calculable).
func (app *App) PrintLivre(period string, options PrintOptions) ([]exporter.Warning, error) {
	file, err := app.livreFile(period)
	if err != nil {
		return nil, err
	}
	return file.Warnings, app.printPDF(file, options)
}

// ListDocumentPrinters lists the printers for HR documents and payslips
// (the stored default is shared with the signature module).
func (app *App) ListDocumentPrinters() (PrinterState, error) {
	if _, err := app.requireAnyModule(append(append([]string{}, modulesHRDocs...), modulesPayrollCalc...)...); err != nil {
		return PrinterState{}, err
	}
	settings, err := printing.LoadSettings(app.printingConfigPath)
	if err != nil {
		return PrinterState{}, err
	}
	printers, err := printing.List(settings.DefaultPrinter)
	if err != nil {
		return PrinterState{}, err
	}
	return PrinterState{Printers: printers, DefaultPrinter: settings.DefaultPrinter, Configured: settings.DefaultPrinter != ""}, nil
}
