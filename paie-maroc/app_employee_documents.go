package main

import (
	"encoding/base64"
	"errors"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Employee documents (fiche collaborateur › Documents): PDF, JPEG, PNG or
// HEIC uploads of at most 5 MB, checked by their bytes, stored with the
// employee and synchronised on the employee's site (employee_document.save,
// chunked). Reading needs an employee-data module, writing an employee-edit
// module; both stay inside the account's sites and the poste's group claim.

// decodeEmployeeDocument decodes a base64 upload (or data: URL) of at most
// 5 MB, refusing a bigger one before decoding it.
func decodeEmployeeDocument(content string) ([]byte, error) {
	content = strings.TrimSpace(content)
	if comma := strings.Index(content, ","); strings.HasPrefix(content, "data:") && comma > 0 {
		content = content[comma+1:]
	}
	if content == "" {
		return nil, store.ErrEmployeeDocumentEmpty
	}
	if base64.StdEncoding.DecodedLen(len(content)) > store.MaxEmployeeDocumentBytes+3 {
		return nil, store.ErrEmployeeDocumentTooLarge
	}
	data, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, errors.New("fichier illisible")
	}
	return data, nil
}

// employeeForDocuments returns an employee the signed-in user may reach.
func (app *App) employeeForDocuments(user auth.User, employeeID string) (payroll.Employee, error) {
	employee, err := app.store.GetEmployee(app.ctx, strings.TrimSpace(employeeID))
	if err != nil {
		return payroll.Employee{}, errors.New("salarié introuvable : enregistrez d'abord la fiche")
	}
	if !siteAllowed(user, employee.SiteID) {
		return payroll.Employee{}, errSiteRestricted
	}
	return employee, nil
}

// documentForUser returns a live document and its employee, both reachable
// by the user.
func (app *App) documentForUser(user auth.User, id string, withContent bool) (store.EmployeeDocument, payroll.Employee, error) {
	doc, err := app.store.GetEmployeeDocument(app.ctx, id, withContent)
	if err != nil {
		return store.EmployeeDocument{}, payroll.Employee{}, err
	}
	if doc.Deleted {
		return store.EmployeeDocument{}, payroll.Employee{}, store.ErrEmployeeDocumentNotFound
	}
	employee, err := app.employeeForDocuments(user, doc.EmployeeID)
	if err != nil {
		return store.EmployeeDocument{}, payroll.Employee{}, err
	}
	return doc, employee, nil
}

// ListEmployeeDocuments returns an employee's documents (metadata only).
func (app *App) ListEmployeeDocuments(employeeID string) ([]store.EmployeeDocument, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return nil, err
	}
	if _, err := app.employeeForDocuments(user, employeeID); err != nil {
		return nil, err
	}
	return app.store.ListEmployeeDocuments(app.ctx, employeeID)
}

// UploadEmployeeDocument adds a document (base64 or data: URL) to an
// employee, with an optional short label. Returns it without its content.
func (app *App) UploadEmployeeDocument(employeeID, fileName, label, contentBase64 string) (store.EmployeeDocument, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	employee, err := app.employeeForDocuments(user, employeeID)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	data, err := decodeEmployeeDocument(contentBase64)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	if _, err := store.CheckEmployeeDocumentContent(data); err != nil {
		return store.EmployeeDocument{}, err
	}
	release, err := app.relayEdit(relaysync.KindEmployeeDocumentSave, employee.SiteID)
	defer release()
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	saved, err := app.store.AddEmployeeDocument(app.actorContext(user), employee.ID, fileName, label, data)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	sent := saved
	sent.Content = base64.StdEncoding.EncodeToString(data)
	app.relayEmitChunked(relaysync.KindEmployeeDocumentSave, employee.SiteID, sent)
	return saved, nil
}

// GetEmployeeDocument returns a document with its content (base64), for a
// preview.
func (app *App) GetEmployeeDocument(id string) (store.EmployeeDocument, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	doc, _, err := app.documentForUser(user, id, true)
	return doc, err
}

// RenameEmployeeDocument changes a document's file name and label (the
// change synchronised carries no content: the peers keep theirs).
func (app *App) RenameEmployeeDocument(id, fileName, label string) (store.EmployeeDocument, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	_, employee, err := app.documentForUser(user, id, false)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	release, err := app.relayEdit(relaysync.KindEmployeeDocumentSave, employee.SiteID)
	defer release()
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	saved, err := app.store.RenameEmployeeDocument(app.ctx, id, fileName, label)
	if err != nil {
		return store.EmployeeDocument{}, err
	}
	app.relayEmit(relaysync.KindEmployeeDocumentSave, employee.SiteID, saved)
	return saved, nil
}

// DeleteEmployeeDocument deletes a document (a tombstone is kept and synced).
func (app *App) DeleteEmployeeDocument(id string) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	_, employee, err := app.documentForUser(user, id, false)
	if err != nil {
		return err
	}
	release, err := app.relayEdit(relaysync.KindEmployeeDocumentSave, employee.SiteID)
	defer release()
	if err != nil {
		return err
	}
	tombstone, err := app.store.DeleteEmployeeDocument(app.ctx, id)
	if err != nil {
		return err
	}
	app.relayEmit(relaysync.KindEmployeeDocumentSave, employee.SiteID, tombstone)
	return nil
}

// SaveEmployeeDocumentFile writes a document to a file chosen in the native
// save dialog.
func (app *App) SaveEmployeeDocumentFile(id string) (SavedFile, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return SavedFile{}, err
	}
	doc, _, err := app.documentForUser(user, id, true)
	if err != nil {
		return SavedFile{}, err
	}
	filter, pattern := "Document", "*.*"
	switch doc.Mime {
	case "application/pdf":
		filter, pattern = "PDF", "*.pdf"
	case "image/png":
		filter, pattern = "Image PNG", "*.png"
	case "image/jpeg":
		filter, pattern = "Image JPEG", "*.jpg;*.jpeg"
	case "image/heic":
		filter, pattern = "Image HEIC", "*.heic;*.heif"
	}
	return app.saveBytes("Télécharger le document", doc.FileName, filter, pattern, func() ([]byte, error) {
		return base64.StdEncoding.DecodeString(doc.Content)
	})
}
