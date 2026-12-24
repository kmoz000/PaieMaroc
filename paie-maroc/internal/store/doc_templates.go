package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/hrdocs"
)

func (store *Store) getSetting(ctx context.Context, key string, target any) (bool, error) {
	if err := store.ensureSettingsTable(ctx); err != nil {
		return false, err
	}
	var raw string
	err := store.q().QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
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
	_, err = store.q().ExecContext(ctx, `INSERT INTO app_settings (key, value_json) VALUES (?, ?)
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

// ApplyDocumentTemplate stores one template received from the group (a
// custom template or the override of a built-in, by id); nil removes it. It
// validates the template and writes no history.
func (store *Store) ApplyDocumentTemplate(ctx context.Context, id string, template *hrdocs.Template) error {
	if template != nil {
		if template.ID != id {
			return fmt.Errorf("modèle %q : identifiant %q différent", id, template.ID)
		}
		if err := hrdocs.ValidateTemplate(*template); err != nil {
			return err
		}
	}
	saved, err := store.savedTemplates(ctx)
	if err != nil {
		return err
	}
	// Before the in-place filter below reuses saved's array.
	if err := store.noteTemplateVersions(ctx, id, saved, template); err != nil {
		return err
	}
	kept := saved[:0]
	replaced := false
	for _, t := range saved {
		if t.ID == id {
			if template != nil && !replaced {
				kept = append(kept, *template)
				replaced = true
			}
			continue
		}
		kept = append(kept, t)
	}
	if template != nil && !replaced {
		kept = append(kept, *template)
	}
	return store.setSetting(ctx, "doc_templates", kept)
}

// templateVersionsKey holds, per template id, the fingerprints of the
// versions this poste has held or been sent (newest last, at most
// maxTemplateVersions): a 0.5.32 poste re-sending one of them in its whole set
// is not making a new edit (see relaysync lwwTemplateSet).
const templateVersionsKey = "doc_template_versions"

const maxTemplateVersions = 32

func (store *Store) templateVersions(ctx context.Context) (map[string][]string, error) {
	versions := map[string][]string{}
	if _, err := store.getSetting(ctx, templateVersionsKey, &versions); err != nil {
		return nil, err
	}
	if versions == nil {
		versions = map[string][]string{}
	}
	return versions, nil
}

// NoteTemplateVersion records a version of template id as known here (held,
// deleted or superseded). Writes: app_settings doc_template_versions.
func (store *Store) NoteTemplateVersion(ctx context.Context, id, hash string) error {
	versions, err := store.templateVersions(ctx)
	if err != nil {
		return err
	}
	if slices.Contains(versions[id], hash) {
		return nil
	}
	known := append(versions[id], hash)
	if len(known) > maxTemplateVersions {
		known = known[len(known)-maxTemplateVersions:]
	}
	versions[id] = known
	return store.setSetting(ctx, templateVersionsKey, versions)
}

// TemplateVersions returns the fingerprints of the versions of id known
// here (empty for a template unknown, or deleted before they were kept).
func (store *Store) TemplateVersions(ctx context.Context, id string) ([]string, error) {
	versions, err := store.templateVersions(ctx)
	if err != nil {
		return nil, err
	}
	return versions[id], nil
}

// noteTemplateVersions records the stored version of id (about to be
// replaced or removed) and the new one (nil: removal).
func (store *Store) noteTemplateVersions(ctx context.Context, id string, saved []hrdocs.Template, next *hrdocs.Template) error {
	for _, t := range saved {
		if t.ID == id {
			if err := store.NoteTemplateVersion(ctx, id, hrdocs.TemplateHash(t)); err != nil {
				return err
			}
		}
	}
	if next != nil {
		return store.NoteTemplateVersion(ctx, id, hrdocs.TemplateHash(*next))
	}
	return nil
}

// SyncedDocumentTemplate returns the stored version of one template (custom,
// or the override of a built-in); false when none is stored.
func (store *Store) SyncedDocumentTemplate(ctx context.Context, id string) (hrdocs.Template, bool, error) {
	saved, err := store.savedTemplates(ctx)
	if err != nil {
		return hrdocs.Template{}, false, err
	}
	for _, t := range saved {
		if t.ID == id {
			return t, true, nil
		}
	}
	return hrdocs.Template{}, false, nil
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
	if err := store.noteTemplateVersions(ctx, template.ID, saved, &template); err != nil {
		return hrdocs.Template{}, err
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
	// Before the in-place filter below reuses saved's array.
	if err := store.noteTemplateVersions(ctx, id, saved, nil); err != nil {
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
