package store

import (
	"context"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

// GetLetterhead returns the company letterhead (logo, contacts, footer).
// It lives in app_settings, so backups include it.
func (store *Store) GetLetterhead(ctx context.Context) (hrdocs.Letterhead, error) {
	letterhead := hrdocs.Letterhead{}
	_, err := store.getSetting(ctx, "letterhead", &letterhead)
	return letterhead, err
}

// SaveLetterhead validates and stores the letterhead.
// The designed header/footer is sanitized before it is stored.
func (store *Store) SaveLetterhead(ctx context.Context, letterhead hrdocs.Letterhead) (hrdocs.Letterhead, error) {
	letterhead = letterhead.Sanitized()
	if err := letterhead.Validate(); err != nil {
		return hrdocs.Letterhead{}, err
	}
	if err := store.setSetting(ctx, "letterhead", letterhead); err != nil {
		return hrdocs.Letterhead{}, err
	}
	return letterhead, nil
}

// TemplateVersion is one saved state of a template (version history).
type TemplateVersion struct {
	SavedAt string           `json:"savedAt"`
	Author  string           `json:"author"`
	Title   string           `json:"title"`
	Body    string           `json:"body"`
	Format  string           `json:"format"`
	Page    hrdocs.PageSetup `json:"page"`
}

const templateHistoryLimit = 10

// DocumentTemplateHistory returns the last saves of a template, newest first.
func (store *Store) DocumentTemplateHistory(ctx context.Context, id string) ([]TemplateVersion, error) {
	history := map[string][]TemplateVersion{}
	if _, err := store.getSetting(ctx, "doc_template_history", &history); err != nil {
		return nil, err
	}
	versions := history[id]
	if versions == nil {
		versions = []TemplateVersion{}
	}
	return versions, nil
}

// recordTemplateVersion prepends a version, keeping the last ten.
func (store *Store) recordTemplateVersion(ctx context.Context, template hrdocs.Template, author string) error {
	history := map[string][]TemplateVersion{}
	if _, err := store.getSetting(ctx, "doc_template_history", &history); err != nil {
		return err
	}
	version := TemplateVersion{SavedAt: time.Now().Format(time.RFC3339), Author: author, Title: template.Title,
		Body: template.Body, Format: template.Format, Page: template.Page}
	versions := append([]TemplateVersion{version}, history[template.ID]...)
	if len(versions) > templateHistoryLimit {
		versions = versions[:templateHistoryLimit]
	}
	history[template.ID] = versions
	return store.setSetting(ctx, "doc_template_history", history)
}

// SaveDocumentTemplateVersioned sanitizes, saves and records the template in its history.
func (store *Store) SaveDocumentTemplateVersioned(ctx context.Context, template hrdocs.Template, author string) (hrdocs.Template, error) {
	template = hrdocs.NormalizeTemplate(template)
	saved, err := store.SaveDocumentTemplate(ctx, template)
	if err != nil {
		return hrdocs.Template{}, err
	}
	if err := store.recordTemplateVersion(ctx, template, author); err != nil {
		return hrdocs.Template{}, err
	}
	return saved, nil
}
