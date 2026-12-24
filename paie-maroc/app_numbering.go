package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Matricules across the sites of a sync group:
//   - the numbering scheme is set by the main site (group owner) and relayed
//     (matricule_scheme.save); the other installations cannot change it;
//   - every installation adds its own installation code to the automatic
//     matricules. The code is required while relay sync is on, proposed from
//     the installation's site, and unique in the group: it is published
//     (installation.code) and the first claim in chain order wins — every
//     instance, the main site included, records a later duplicate as a
//     conflict (notifications), and the duplicate installation cannot number
//     automatically until it picks another code.

// relayActive returns the relay status when sync is on for this instance.
func (app *App) relayActive() (relaysync.Status, bool) {
	engine := app.relayEngine()
	if engine == nil {
		return relaysync.Status{}, false
	}
	status := engine.Status(app.ctx)
	if !status.Enabled || status.State == "pending" || status.State == "revoked" {
		return status, false
	}
	return status, true
}

// installationGuard is the store's check before automatic numbering.
func (app *App) installationGuard(ctx context.Context, code string) error {
	status, active := app.relayActive()
	if !active {
		return nil
	}
	if strings.TrimSpace(code) == "" {
		return errors.New("installationCode: la synchronisation est active : définissez le code d'installation (Paramètres › Numérotation des matricules) avant de créer des collaborateurs")
	}
	owner, err := app.store.InstallationCodeOwner(ctx, code)
	if err != nil {
		return err
	}
	if owner != "" && owner != status.Kid {
		return store.ErrInstallationCodeTaken
	}
	return nil
}

// attachInstallationGuard installs the guard on a newly opened database.
func (app *App) attachInstallationGuard(database *store.Store) {
	if database != nil {
		database.SetInstallationGuard(app.installationGuard)
		// Active local accounts limit (sync group's max_users_per_installation, default 10).
		database.SetUserLimit(app.maxLocalUsers)
	}
}

// MatriculeNumbering is the numbering screen state.
type MatriculeNumbering struct {
	Scheme store.MatriculeScheme `json:"scheme"`
	// SyncActive: relay sync is on (installation code required).
	SyncActive bool `json:"syncActive"`
	// SharedLocked: the scheme is set by the main site (this installation
	// only edits its installation code).
	SharedLocked bool `json:"sharedLocked"`
	// ProposedCode: a free code derived from this installation's site.
	ProposedCode string `json:"proposedCode"`
	// CodeConflict: the code is already claimed by another installation.
	CodeConflict bool `json:"codeConflict"`
}

// GetMatriculeNumbering returns the scheme with its synchronisation state.
func (app *App) GetMatriculeNumbering() (MatriculeNumbering, error) {
	if _, err := app.requireAnyModule(modulesCompany...); err != nil {
		return MatriculeNumbering{}, err
	}
	scheme, err := app.store.GetMatriculeScheme(app.ctx)
	if err != nil {
		return MatriculeNumbering{}, err
	}
	view := MatriculeNumbering{Scheme: scheme}
	status, active := app.relayActive()
	view.SyncActive = active
	view.SharedLocked = active && status.Role != relaysync.RoleOwner
	if active {
		view.ProposedCode, _ = app.proposeInstallationCode(status)
		if scheme.InstallationCode != "" {
			owner, err := app.store.InstallationCodeOwner(app.ctx, scheme.InstallationCode)
			if err != nil {
				return MatriculeNumbering{}, err
			}
			view.CodeConflict = owner != "" && owner != status.Kid
		}
	}
	return view, nil
}

var nonCodeChars = regexp.MustCompile(`[^A-Z0-9]`)

// proposeInstallationCode derives a free code from the installation's first
// site: its matricule site code, else its id ("SITE-02" → "S02"); the
// main site with every site proposes "SIEGE". A digit is appended until the
// code is free in the group.
func (app *App) proposeInstallationCode(status relaysync.Status) (string, error) {
	scheme, err := app.store.GetMatriculeScheme(app.ctx)
	if err != nil {
		return "", err
	}
	base := "SIEGE"
	if status.Sites != "*" && strings.TrimSpace(status.Sites) != "" {
		site := strings.ToUpper(firstSite(status.Sites))
		code := scheme.SiteCodes[site]
		if code == "" {
			code = site
		}
		code = nonCodeChars.ReplaceAllString(strings.ToUpper(code), "")
		if strings.HasPrefix(code, "SITE") && len(code) > 4 {
			code = "S" + code[4:]
		}
		if code != "" {
			base = code
		}
	}
	if len(base) > 6 {
		base = base[:6]
	}
	codes, err := app.store.InstallationCodes(app.ctx)
	if err != nil {
		return "", err
	}
	taken := map[string]bool{}
	for kid, code := range codes {
		if kid != status.Kid {
			taken[code] = true
		}
	}
	candidate := base
	if taken[candidate] {
		// Derived from this poste's device ID: stable across a reinstall
		// and distinct between clones of the same site.
		if id := app.deviceID(); id != "" {
			stem := base
			if len(stem) > 4 {
				stem = stem[:4]
			}
			candidate = stem + id[:2]
		}
	}
	for n := 2; taken[candidate] && n < 100; n++ {
		suffix := fmt.Sprint(n)
		stem := base
		if len(stem)+len(suffix) > 6 {
			stem = stem[:6-len(suffix)]
		}
		candidate = stem + suffix
	}
	return candidate, nil
}

// SaveMatriculeScheme stores the numbering (administrators only). While relay
// sync is on, only the main site changes the scheme (relayed to the group);
// the other installations only set their installation code, which is then
// required and must be free in the group.
func (app *App) SaveMatriculeScheme(scheme store.MatriculeScheme) (store.MatriculeScheme, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.MatriculeScheme{}, err
	}
	scheme = scheme.Normalize()
	current, err := app.store.GetMatriculeScheme(app.ctx)
	if err != nil {
		return store.MatriculeScheme{}, err
	}
	status, active := app.relayActive()
	if active {
		if status.Role != relaysync.RoleOwner && !scheme.SameShared(current) {
			return store.MatriculeScheme{}, errors.New("mode: la numérotation est fixée par le site principal du groupe ; seul le code d'installation se règle ici")
		}
		if scheme.InstallationCode == "" {
			return store.MatriculeScheme{}, errors.New("installationCode: obligatoire tant que la synchronisation est active (proposition : " + app.mustPropose(status) + ")")
		}
		owner, err := app.store.InstallationCodeOwner(app.ctx, scheme.InstallationCode)
		if err != nil {
			return store.MatriculeScheme{}, err
		}
		if owner != "" && owner != status.Kid {
			return store.MatriculeScheme{}, store.ErrInstallationCodeTaken
		}
	}
	saved, err := app.store.SaveMatriculeScheme(app.ctx, scheme)
	if err != nil {
		return store.MatriculeScheme{}, err
	}
	if active {
		if status.Role == relaysync.RoleOwner && !saved.SameShared(current) {
			app.relayEmit(relaysync.KindMatriculeScheme, "*", saved.SharedScheme())
		}
		if saved.InstallationCode != current.InstallationCode {
			app.relayPublishInstallationCode()
		}
	}
	return saved, nil
}

func (app *App) mustPropose(status relaysync.Status) string {
	code, err := app.proposeInstallationCode(status)
	if err != nil || code == "" {
		return "—"
	}
	return code
}

// relayPublishInstallationCode claims this installation's code in the group
// (idempotent; also sent at start-up and when a group is created).
func (app *App) relayPublishInstallationCode() {
	engine := app.relayEngine()
	status, active := app.relayActive()
	if engine == nil || !active || !relaysync.RoleAllows(status.Role, relaysync.ScopeOf(relaysync.KindInstallationCode)) {
		return
	}
	scheme, err := app.store.GetMatriculeScheme(app.ctx)
	if err != nil {
		return
	}
	if scheme.InstallationCode == "" {
		// Nothing to type: the code is derived (site code, else the device
		// ID) and can still be changed in Paramètres › Numérotation.
		code, err := app.proposeInstallationCode(status)
		if err != nil || code == "" {
			return
		}
		scheme.InstallationCode = code
		if _, err := app.store.SaveMatriculeScheme(app.ctx, scheme); err != nil {
			log.Printf("relais: code d'installation %s non enregistré: %v", code, err)
			return
		}
		log.Printf("relais: code d'installation %s attribué automatiquement", code)
	}
	change, err := relaysync.NewChange(relaysync.KindInstallationCode, firstSite(status.Sites), relaysync.InstallationCode{Code: scheme.InstallationCode})
	if err == nil {
		err = engine.Enqueue(app.ctx, change)
	}
	if err != nil {
		log.Printf("relais: code d'installation non publié: %v", err)
	}
}

// relayNumberingChanges are the numbering changes of a new group's snapshot:
// the scheme (the creator is the main site) and its installation code.
func (app *App) relayNumberingChanges(ctx context.Context, status relaysync.Status) []relaysync.Change {
	scheme, err := app.store.GetMatriculeScheme(ctx)
	if err != nil {
		return nil
	}
	var changes []relaysync.Change
	if status.Role == relaysync.RoleOwner {
		if change, err := relaysync.NewChange(relaysync.KindMatriculeScheme, "*", scheme.SharedScheme()); err == nil {
			changes = append(changes, change)
		}
	}
	if scheme.InstallationCode != "" {
		if change, err := relaysync.NewChange(relaysync.KindInstallationCode, firstSite(status.Sites), relaysync.InstallationCode{Code: scheme.InstallationCode}); err == nil {
			changes = append(changes, change)
		}
	}
	return changes
}

// ---------------------------------------------------------------- roster

// RemoveEmployeeFromPeriod takes a collaborateur out of a draft month
// (« Retirer de ce mois », confirmed in the UI). The month's values of that
// collaborateur are deleted; « Réintégrer » puts them back with the fiche's
// defaults. Synchronised as period_employee.remove.
func (app *App) RemoveEmployeeFromPeriod(period, employeeID string) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	period, employeeID = strings.TrimSpace(period), strings.TrimSpace(employeeID)
	employee, err := app.store.GetEmployee(app.ctx, employeeID)
	if err != nil {
		return errors.New("salarié introuvable")
	}
	if !siteAllowed(user, employee.SiteID) {
		return errSiteRestricted
	}
	if err := app.relayAllow(relaysync.KindPeriodEmployeeRemove, employee.SiteID); err != nil {
		return err
	}
	removed, err := app.store.RemoveEmployeeFromPeriod(app.actorContext(user), period, employeeID)
	if err != nil {
		return err
	}
	if removed {
		app.relayEmit(relaysync.KindPeriodEmployeeRemove, employee.SiteID,
			relaysync.PeriodEmployeeRemove{Period: period, EmployeeID: employeeID})
	}
	return nil
}

// ---------------------------------------------------------------- conflicts

// ResolveSyncConflict marks a synchronisation conflict as handled (it leaves
// the notifications). A matricule conflict is resolved by a user of the
// employee's site; an installation-code conflict by an administrator.
func (app *App) ResolveSyncConflict(id int64) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	conflict, err := app.store.SyncConflictByID(app.ctx, id)
	if err != nil {
		return err
	}
	if conflict.SiteID == "" {
		if _, err := app.requireAdmin(); err != nil {
			return err
		}
	} else if !siteAllowed(user, conflict.SiteID) {
		return errSiteRestricted
	}
	return app.store.ResolveSyncConflict(app.ctx, id)
}

// ---------------------------------------------------------------- export

// ExportEmployeesCSV saves the employee register of the user's sites as a
// CSV that ImportEmployeesCSV reads back (descriptive columns included).
func (app *App) ExportEmployeesCSV() (int, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return 0, err
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Exporter les collaborateurs",
		DefaultFilename: "COLLABORATEURS.csv",
		Filters:         []runtime.FileFilter{{DisplayName: "CSV compatible Excel (*.csv)", Pattern: "*.csv"}},
	})
	if err != nil {
		return 0, fmt.Errorf("sélection de la destination: %w", err)
	}
	if path == "" {
		return 0, errors.New("export annulé")
	}
	output, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, fmt.Errorf("création de l’export: %w", err)
	}
	count, writeErr := app.store.WriteEmployeesCSV(app.ctx, output, allowedSites(user))
	closeErr := output.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return 0, writeErr
		}
		return 0, closeErr
	}
	return count, nil
}
