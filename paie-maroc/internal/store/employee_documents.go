package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Documents of an employee (fiche collaborateur › Documents): a contract, a
// CIN scan, certificates... PDF, JPEG, PNG or HEIC (by content, never by
// name), at most 5 MB each. Stored with their content (bytea), backed up,
// synchronised (employee_document.save, chunked on the employee's site
// domain) and removed with the employee (user delete, move to a site this
// poste does not hold).
//
// A delete keeps a tombstone row (deleted, no content): last writer wins per
// document id on the record clocks (relaysync « empdoc:<id> »), so a late save
// never brings a deleted document back. No foreign key: the rows go with
// their employee explicitly (deleteEmployeeJournals, DropEmployeeOutOfScope).

// MaxEmployeeDocumentBytes is the largest document accepted (5 MB).
const MaxEmployeeDocumentBytes = 5 << 20

// Limits of the free texts of a document.
const (
	maxEmployeeDocumentName  = 180
	maxEmployeeDocumentLabel = 80
)

var employeeDocumentSchemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS employee_documents (
		id TEXT PRIMARY KEY,
		employee_id TEXT NOT NULL,
		file_name TEXT NOT NULL DEFAULT '',
		mime TEXT NOT NULL DEFAULT '',
		size BIGINT NOT NULL DEFAULT 0,
		sha256 TEXT NOT NULL DEFAULT '',
		label TEXT NOT NULL DEFAULT '',
		uploaded_at TEXT NOT NULL DEFAULT paie_now(),
		uploaded_by TEXT NOT NULL DEFAULT '',
		updated_at TEXT NOT NULL DEFAULT paie_now(),
		deleted BOOLEAN NOT NULL DEFAULT FALSE,
		content BYTEA
	)`,
	`CREATE INDEX IF NOT EXISTS employee_documents_employee ON employee_documents (employee_id)`,
}

// EmployeeDocument is one document of an employee. Content (base64) is set
// only when the document is read for a preview, a download or the sync.
type EmployeeDocument struct {
	ID         string `json:"id"`
	EmployeeID string `json:"employeeId"`
	FileName   string `json:"fileName"`
	Mime       string `json:"mime"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	Label      string `json:"label,omitempty"`
	UploadedAt string `json:"uploadedAt"`
	UploadedBy string `json:"uploadedBy,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
	Deleted    bool   `json:"deleted,omitempty"`
	Content    string `json:"content,omitempty"`
}

// Errors of the documents (French, shown as they are).
var (
	ErrEmployeeDocumentNotFound = errors.New("document introuvable")
	ErrEmployeeDocumentTooLarge = errors.New("document trop volumineux : 5 Mo au maximum")
	ErrEmployeeDocumentType     = errors.New("format non pris en charge : PDF, JPEG, PNG ou HEIC uniquement")
	ErrEmployeeDocumentEmpty    = errors.New("document vide")
	// ErrEmployeeDocumentPending: a document received before what it needs
	// here (its employee, or its content for a rename): not applied, nothing
	// written; the anti-entropy repair sends it whole later.
	ErrEmployeeDocumentPending = errors.New("document en attente")
	// ErrEmployeeDocumentConflict: a document id held here for another
	// employee (refused, quarantined).
	ErrEmployeeDocumentConflict = errors.New("document rattaché à un autre salarié sur ce poste")
)

// SniffEmployeeDocument returns the MIME type of a document from its first
// bytes ("" when it is not a PDF, JPEG, PNG or HEIC). Twin of
// frontend/src/employee-documents.tsx documentKind.
func SniffEmployeeDocument(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		return "application/pdf"
	case len(data) >= 8 && bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return "image/png"
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return "image/jpeg"
	case len(data) >= 12 && string(data[4:8]) == "ftyp" && heicBrand(string(data[8:12])):
		return "image/heic"
	}
	return ""
}

func heicBrand(brand string) bool {
	switch brand {
	case "heic", "heix", "heim", "heis", "hevc", "hevx", "mif1", "msf1":
		return true
	}
	return false
}

// CheckEmployeeDocumentContent checks a document's bytes (not empty, at most
// 5 MB, a supported format) and returns its MIME type.
func CheckEmployeeDocumentContent(data []byte) (string, error) {
	if len(data) == 0 {
		return "", ErrEmployeeDocumentEmpty
	}
	if len(data) > MaxEmployeeDocumentBytes {
		return "", ErrEmployeeDocumentTooLarge
	}
	mime := SniffEmployeeDocument(data)
	if mime == "" {
		return "", ErrEmployeeDocumentType
	}
	return mime, nil
}

// DocumentSHA256 is the hex SHA-256 of a document's content.
func DocumentSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// CleanEmployeeDocumentName trims a file name to its base name (no folders,
// no control characters, at most 180 characters).
func CleanEmployeeDocumentName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if slash := strings.LastIndex(name, "/"); slash >= 0 {
		name = name[slash+1:]
	}
	return limitText(cleanControl(name), maxEmployeeDocumentName)
}

// CleanEmployeeDocumentLabel trims a label (at most 80 characters).
func CleanEmployeeDocumentLabel(label string) string {
	return limitText(cleanControl(label), maxEmployeeDocumentLabel)
}

func cleanControl(text string) string {
	text = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	return strings.TrimSpace(text)
}

func limitText(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:limit]))
}

// ValidateEmployeeDocument checks a document record (a local save or a
// synchronised one). The content, when present, must match the size, type
// and SHA-256 it is declared with; a tombstone carries none.
func ValidateEmployeeDocument(doc EmployeeDocument) error {
	if strings.TrimSpace(doc.ID) == "" || strings.TrimSpace(doc.EmployeeID) == "" {
		return errors.New("document sans identifiant ou sans salarié")
	}
	if doc.Deleted {
		if doc.Content != "" {
			return errors.New("document supprimé avec un contenu")
		}
		return nil
	}
	if CleanEmployeeDocumentName(doc.FileName) == "" {
		return errors.New("nom de document vide")
	}
	if utf8.RuneCountInString(doc.FileName) > maxEmployeeDocumentName || utf8.RuneCountInString(doc.Label) > maxEmployeeDocumentLabel {
		return errors.New("nom ou libellé de document trop long")
	}
	if doc.Size <= 0 || doc.Size > MaxEmployeeDocumentBytes {
		return ErrEmployeeDocumentTooLarge
	}
	if len(doc.SHA256) != 64 {
		return errors.New("empreinte du document invalide")
	}
	if doc.Content == "" {
		return nil // metadata only (a rename): the content is already held
	}
	if base64.StdEncoding.DecodedLen(len(doc.Content)) > MaxEmployeeDocumentBytes+3 {
		return ErrEmployeeDocumentTooLarge
	}
	raw, err := base64.StdEncoding.DecodeString(doc.Content)
	if err != nil {
		return errors.New("contenu du document illisible")
	}
	mime, err := CheckEmployeeDocumentContent(raw)
	if err != nil {
		return err
	}
	if mime != doc.Mime || int64(len(raw)) != doc.Size || DocumentSHA256(raw) != doc.SHA256 {
		return errors.New("contenu du document différent de sa description (type, taille ou empreinte)")
	}
	return nil
}

func newEmployeeDocumentID() string {
	var raw [12]byte
	_, _ = rand.Read(raw[:])
	return "doc-" + hex.EncodeToString(raw[:])
}

const employeeDocumentColumns = `id, employee_id, file_name, mime, size, sha256, label, uploaded_at, uploaded_by, updated_at, deleted`

func scanEmployeeDocument(scan func(dest ...any) error) (EmployeeDocument, error) {
	var doc EmployeeDocument
	err := scan(&doc.ID, &doc.EmployeeID, &doc.FileName, &doc.Mime, &doc.Size, &doc.SHA256, &doc.Label,
		&doc.UploadedAt, &doc.UploadedBy, &doc.UpdatedAt, &doc.Deleted)
	return doc, err
}

// AddEmployeeDocument stores a new document of an employee (content checked
// by its bytes) and returns it without its content.
func (store *Store) AddEmployeeDocument(ctx context.Context, employeeID, fileName, label string, content []byte) (EmployeeDocument, error) {
	employeeID = strings.TrimSpace(employeeID)
	mime, err := CheckEmployeeDocumentContent(content)
	if err != nil {
		return EmployeeDocument{}, err
	}
	name := CleanEmployeeDocumentName(fileName)
	if name == "" {
		return EmployeeDocument{}, errors.New("nom de document vide")
	}
	var exists bool
	if err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = ?)`, employeeID).Scan(&exists); err != nil {
		return EmployeeDocument{}, fmt.Errorf("document du salarié: %w", err)
	}
	if !exists {
		return EmployeeDocument{}, errors.New("salarié introuvable : enregistrez d'abord la fiche")
	}
	_, author := actorFrom(ctx)
	id := newEmployeeDocumentID()
	if _, err := store.q().ExecContext(ctx, `INSERT INTO employee_documents
		(id, employee_id, file_name, mime, size, sha256, label, uploaded_by, content)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, employeeID, name, mime, int64(len(content)), DocumentSHA256(content), CleanEmployeeDocumentLabel(label),
		limitText(author, 120), content); err != nil {
		return EmployeeDocument{}, fmt.Errorf("enregistrement du document: %w", err)
	}
	return store.GetEmployeeDocument(ctx, id, false)
}

// ListEmployeeDocuments returns an employee's documents (no content, no
// tombstones), newest first.
func (store *Store) ListEmployeeDocuments(ctx context.Context, employeeID string) ([]EmployeeDocument, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT `+employeeDocumentColumns+` FROM employee_documents
		WHERE employee_id = ? AND NOT deleted ORDER BY uploaded_at DESC, id`, strings.TrimSpace(employeeID))
	if err != nil {
		return nil, fmt.Errorf("documents du salarié: %w", err)
	}
	defer rows.Close()
	out := []EmployeeDocument{}
	for rows.Next() {
		doc, err := scanEmployeeDocument(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("documents du salarié: %w", err)
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

// AllEmployeeDocuments returns every document row, tombstones included, with
// no content (anti-entropy digest, group seed).
func (store *Store) AllEmployeeDocuments(ctx context.Context) ([]EmployeeDocument, error) {
	rows, err := store.q().QueryContext(ctx, `SELECT `+employeeDocumentColumns+` FROM employee_documents ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("documents des salariés: %w", err)
	}
	defer rows.Close()
	var out []EmployeeDocument
	for rows.Next() {
		doc, err := scanEmployeeDocument(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("documents des salariés: %w", err)
		}
		out = append(out, doc)
	}
	return out, rows.Err()
}

// GetEmployeeDocument returns one document (a tombstone too), with its
// content (base64) when withContent.
func (store *Store) GetEmployeeDocument(ctx context.Context, id string, withContent bool) (EmployeeDocument, error) {
	var content []byte
	doc, err := scanEmployeeDocument(func(dest ...any) error {
		return store.q().QueryRowContext(ctx, `SELECT `+employeeDocumentColumns+`, CASE WHEN ? THEN content END
			FROM employee_documents WHERE id = ?`, withContent, strings.TrimSpace(id)).Scan(append(dest, &content)...)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return EmployeeDocument{}, ErrEmployeeDocumentNotFound
	}
	if err != nil {
		return EmployeeDocument{}, fmt.Errorf("document du salarié: %w", err)
	}
	if withContent && len(content) > 0 {
		doc.Content = base64.StdEncoding.EncodeToString(content)
	}
	return doc, nil
}

// RenameEmployeeDocument changes a document's file name and label.
func (store *Store) RenameEmployeeDocument(ctx context.Context, id, fileName, label string) (EmployeeDocument, error) {
	name := CleanEmployeeDocumentName(fileName)
	if name == "" {
		return EmployeeDocument{}, errors.New("nom de document vide")
	}
	result, err := store.q().ExecContext(ctx, `UPDATE employee_documents SET file_name = ?, label = ?, updated_at = paie_now()
		WHERE id = ? AND NOT deleted`, name, CleanEmployeeDocumentLabel(label), strings.TrimSpace(id))
	if err != nil {
		return EmployeeDocument{}, fmt.Errorf("renommage du document: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return EmployeeDocument{}, ErrEmployeeDocumentNotFound
	}
	return store.GetEmployeeDocument(ctx, id, false)
}

// DeleteEmployeeDocument deletes a document: its content goes, a tombstone
// stays (so the group's older copies are not brought back).
func (store *Store) DeleteEmployeeDocument(ctx context.Context, id string) (EmployeeDocument, error) {
	result, err := store.q().ExecContext(ctx, `UPDATE employee_documents SET deleted = TRUE, content = NULL, updated_at = paie_now()
		WHERE id = ? AND NOT deleted`, strings.TrimSpace(id))
	if err != nil {
		return EmployeeDocument{}, fmt.Errorf("suppression du document: %w", err)
	}
	if affected, err := result.RowsAffected(); err == nil && affected == 0 {
		return EmployeeDocument{}, ErrEmployeeDocumentNotFound
	}
	return store.GetEmployeeDocument(ctx, id, false)
}

// ApplyRemoteEmployeeDocument writes a document received from the group
// (last writer wins is decided by the caller on the record clocks). The
// employee must be held here. A save without content (a rename) applies only
// to the same document already held here; a tombstone drops the content.
// Received before its employee or its content: ErrEmployeeDocumentPending
// (nothing written); held for another employee: ErrEmployeeDocumentConflict.
// Runs on the caller's transaction (ctx): no other connection is used.
func (store *Store) ApplyRemoteEmployeeDocument(ctx context.Context, doc EmployeeDocument) error {
	if err := ValidateEmployeeDocument(doc); err != nil {
		return err
	}
	var exists bool
	if err := store.q().QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = ?)`, doc.EmployeeID).Scan(&exists); err != nil {
		return fmt.Errorf("document du salarié: %w", err)
	}
	if !exists {
		return fmt.Errorf("%w : document %s, salarié %s pas encore sur ce poste", ErrEmployeeDocumentPending, doc.ID, doc.EmployeeID)
	}
	var storedEmployee, storedSHA string
	var storedDeleted, held bool
	err := store.q().QueryRowContext(ctx, `SELECT employee_id, sha256, deleted, content IS NOT NULL FROM employee_documents WHERE id = ?`, doc.ID).
		Scan(&storedEmployee, &storedSHA, &storedDeleted, &held)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("document du salarié: %w", err)
	}
	if found && storedEmployee != doc.EmployeeID {
		return fmt.Errorf("document %s : %w", doc.ID, ErrEmployeeDocumentConflict)
	}
	var content []byte
	switch {
	case doc.Deleted:
	case doc.Content != "":
		content, _ = base64.StdEncoding.DecodeString(doc.Content) // checked by ValidateEmployeeDocument
	case found && !storedDeleted && held && storedSHA == doc.SHA256:
		// A rename: the content held here stays.
		_, err := store.q().ExecContext(ctx, `UPDATE employee_documents SET file_name = ?, label = ?, updated_at = ? WHERE id = ?`,
			CleanEmployeeDocumentName(doc.FileName), CleanEmployeeDocumentLabel(doc.Label), nonEmpty(doc.UpdatedAt, doc.UploadedAt), doc.ID)
		return err
	default:
		// Its content never reached this poste: refused (not applied, no
		// clock), so the anti-entropy repair sends it whole later.
		return fmt.Errorf("%w : document %s, contenu pas encore sur ce poste", ErrEmployeeDocumentPending, doc.ID)
	}
	_, err = store.q().ExecContext(ctx, `INSERT INTO employee_documents
		(id, employee_id, file_name, mime, size, sha256, label, uploaded_at, uploaded_by, updated_at, deleted, content)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET file_name = EXCLUDED.file_name, mime = EXCLUDED.mime, size = EXCLUDED.size,
			sha256 = EXCLUDED.sha256, label = EXCLUDED.label, uploaded_at = EXCLUDED.uploaded_at,
			uploaded_by = EXCLUDED.uploaded_by, updated_at = EXCLUDED.updated_at, deleted = EXCLUDED.deleted,
			content = EXCLUDED.content`,
		doc.ID, doc.EmployeeID, CleanEmployeeDocumentName(doc.FileName), doc.Mime, doc.Size, doc.SHA256,
		CleanEmployeeDocumentLabel(doc.Label), nonEmpty(doc.UploadedAt, "1970-01-01 00:00:00"), limitText(doc.UploadedBy, 120),
		nonEmpty(doc.UpdatedAt, doc.UploadedAt), doc.Deleted, content)
	if err != nil {
		return fmt.Errorf("document du salarié: %w", err)
	}
	return nil
}

func nonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}
