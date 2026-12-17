package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

func (store *Store) getSetting(ctx context.Context, key string, target any) (bool, error) {
	if err := store.ensureSettingsTable(ctx); err != nil {
		return false, err
	}
	var raw string
	err := store.db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lecture paramètre %s: %w", key, err)
	}
	return true, json.Unmarshal([]byte(raw), target)
}

func (store *Store) setSetting(ctx context.Context, key string, value any) error {
	if err := store.ensureSettingsTable(ctx); err != nil {
		return err
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = store.db.ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value_json = excluded.value_json, updated_at = paie_now()`, key, string(raw))
	if err != nil {
		return fmt.Errorf("enregistrement paramètre %s: %w", key, err)
	}
	return nil
}

func (store *Store) savedTemplates(ctx context.Context) ([]hrdocs.Template, error) {
	saved := []hrdocs.Template{}
	if _, err := store.getSetting(ctx, "doc_templates", &saved); err != nil {
		return nil, err
	}
	return saved, nil
}

// SyncedDocumentTemplates returns the stored template overrides and custom
// templates (the raw "doc_templates" set, before the built-ins are merged in).
// This is the exact value shared company-wide by the relay sync.
func (store *Store) SyncedDocumentTemplates(ctx context.Context) ([]hrdocs.Template, error) {
	return store.savedTemplates(ctx)
}

// ApplyDocumentTemplatesSet replaces the whole stored template set with a
// remote save (company-wide; last-writer-wins by the relay chain order, like
// SaveCompanySettings). It validates each template and writes no history.
func (store *Store) ApplyDocumentTemplatesSet(ctx context.Context, templates []hrdocs.Template) error {
	for _, t := range templates {
		if err := hrdocs.ValidateTemplate(t); err != nil {
			return err
		}
	}
	return store.setSetting(ctx, "doc_templates", templates)
}

// ListDocumentTemplates returns built-in templates (with saved overrides) and custom ones.
func (store *Store) ListDocumentTemplates(ctx context.Context) ([]hrdocs.Template, error) {
	saved, err := store.savedTemplates(ctx)
	if err != nil {
		return nil, err
	}
	return hrdocs.MergeTemplates(saved), nil
}

// DocumentTemplate returns one merged template.
func (store *Store) DocumentTemplate(ctx context.Context, id string) (hrdocs.Template, error) {
	templates, err := store.ListDocumentTemplates(ctx)
	if err != nil {
		return hrdocs.Template{}, err
	}
	for _, t := range templates {
		if t.ID == id {
			return t, nil
		}
	}
	return hrdocs.Template{}, fmt.Errorf("modèle %q introuvable", id)
}

// SaveDocumentTemplate stores an override of a built-in template or a custom template.
func (store *Store) SaveDocumentTemplate(ctx context.Context, template hrdocs.Template) (hrdocs.Template, error) {
	if err := hrdocs.ValidateTemplate(template); err != nil {
		return hrdocs.Template{}, err
	}
	saved, err := store.savedTemplates(ctx)
	if err != nil {
		return hrdocs.Template{}, err
	}
	replaced := false
	for i := range saved {
		if saved[i].ID == template.ID {
			saved[i] = template
			replaced = true
		}
	}
	if !replaced {
		if len(saved) >= 100 {
			return hrdocs.Template{}, errors.New("100 modèles maximum")
		}
		saved = append(saved, template)
	}
	if err := store.setSetting(ctx, "doc_templates", saved); err != nil {
		return hrdocs.Template{}, err
	}
	return store.DocumentTemplate(ctx, template.ID)
}

// DeleteDocumentTemplate removes a custom template, or resets a built-in one to its default.
func (store *Store) DeleteDocumentTemplate(ctx context.Context, id string) error {
	saved, err := store.savedTemplates(ctx)
	if err != nil {
		return err
	}
	kept := saved[:0]
	found := false
	for _, t := range saved {
		if t.ID == id {
			found = true
			continue
		}
		kept = append(kept, t)
	}
	if !found {
		return fmt.Errorf("modèle %q sans personnalisation", id)
	}
	return store.setSetting(ctx, "doc_templates", kept)
}
