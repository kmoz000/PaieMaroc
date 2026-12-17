package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/talents"
)

// This file is the App (Wails binding) surface of the talents/stagiaires module
// (internal/talents, persistence in internal/store/talents.go and
// talent_onboarding.go). It mirrors the employee bindings in app.go /
// app_matricule.go: every exported method is gated (modules + site scope) and
// returns sanitized records with the "warn, never block" warnings.
//
// Permission model. Talents are the pre-employee population managed by the same
// HR/payroll staff, so the gates reuse the employee module sets rather than a
// brand-new module id (which would need registering in internal/auth and the
// frontend — a shared-file edit left as a note): reads require any
// employee-data module, writes require an employee-edit module.

// TalentSaveResult is a saved talent with its non-blocking warnings (same shape
// as EmployeeSaveResult).
type TalentSaveResult struct {
	Talent   talents.Talent            `json:"talent"`
	Warnings []payroll.ValidationIssue `json:"warnings"`
}

// TalentUpgradeResult is the outcome of converting a talent/stagiaire into a
// collaborateur: the created employee, the save-time warnings, and the talent
// now marked converted (its ConvertedEmployeeID points at the employee).
type TalentUpgradeResult struct {
	Employee payroll.Employee          `json:"employee"`
	Warnings []payroll.ValidationIssue `json:"warnings"`
	Talent   talents.Talent            `json:"talent"`
}

// warningIssues keeps only the non-blocking issues (severity != error) of a
// validation run — the complement of payroll.BlockingIssues.
func warningIssues(issues []payroll.ValidationIssue) []payroll.ValidationIssue {
	out := make([]payroll.ValidationIssue, 0, len(issues))
	for _, issue := range issues {
		if issue.Severity != payroll.SeverityError {
			out = append(out, issue)
		}
	}
	return out
}

// requireTalentSite checks that an existing talent (if any) belongs to a site
// the user may access. Unknown talent: let the operation itself report it.
func (app *App) requireTalentSite(user auth.User, talentID string) error {
	if allowedSites(user) == nil {
		return nil
	}
	t, err := app.store.GetTalent(app.ctx, talentID)
	if err != nil {
		return nil
	}
	if !siteAllowed(user, t.SiteID) {
		return errSiteRestricted
	}
	return nil
}

// ListTalents lists talents and stagiaires in id order, paginated (cursor from the previous page, prefix filters id/last name/CNSS). kind ("talent"/"stagiaire") and status filter the list; both empty mean every row.
func (app *App) ListTalents(cursor, prefix, kind, status string, limit int) (store.TalentPage, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return store.TalentPage{}, err
	}
	filter := store.TalentFilter{
		Kind:   talents.Kind(strings.TrimSpace(kind)),
		Status: talents.Status(strings.TrimSpace(status)),
		Sites:  allowedSites(user),
		Prefix: prefix,
	}
	return app.store.ListTalents(app.ctx, cursor, limit, filter)
}

// GetTalent returns one talent or stagiaire by id.
func (app *App) GetTalent(id string) (talents.Talent, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return talents.Talent{}, err
	}
	t, err := app.store.GetTalent(app.ctx, id)
	if err != nil {
		return talents.Talent{}, err
	}
	if !siteAllowed(user, t.SiteID) {
		return talents.Talent{}, errSiteRestricted
	}
	return t, nil
}

// SaveTalent creates or updates a talent/stagiaire; Moroccan formats are validated (warn, never block). A new record (empty id) is assigned a UUID; a conversion is never changed here.
func (app *App) SaveTalent(t talents.Talent) (TalentSaveResult, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return TalentSaveResult{}, err
	}
	// Check the incoming site, and the stored site of an existing record, exactly
	// as SaveEmployee does — a site-limited user may not move a talent in or out.
	if !siteAllowed(user, t.SiteID) {
		return TalentSaveResult{}, errSiteRestricted
	}
	if err := app.requireTalentSite(user, t.ID); err != nil {
		return TalentSaveResult{}, err
	}
	warnings := warningIssues(talents.ValidateForSave(talents.Sanitize(t)))
	if err := app.relayAllow(relaysync.KindTalentSave, t.SiteID); err != nil {
		return TalentSaveResult{}, err
	}
	previousSite := ""
	if before, err := app.store.GetTalent(app.ctx, t.ID); err == nil {
		previousSite = before.SiteID
	}
	stored, err := app.store.SaveTalent(app.ctx, t)
	if err != nil {
		return TalentSaveResult{}, err
	}
	app.relayEmitTalent(stored, previousSite)
	for i := range warnings {
		warnings[i].EmployeeID = stored.ID
	}
	return TalentSaveResult{Talent: stored, Warnings: warnings}, nil
}

// DeleteTalent removes a talent/stagiaire and its onboarding checklist. A converted record is kept for history and cannot be deleted.
func (app *App) DeleteTalent(id string) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	// A site-limited user must be able to read the talent to prove its site; a
	// read error is surfaced rather than silently allowing the delete.
	if allowedSites(user) != nil {
		t, err := app.store.GetTalent(app.ctx, id)
		if err != nil {
			return err
		}
		if !siteAllowed(user, t.SiteID) {
			return errSiteRestricted
		}
	}
	site := ""
	if existing, err := app.store.GetTalent(app.ctx, id); err == nil {
		site = existing.SiteID
	}
	if err := app.relayAllow(relaysync.KindTalentDelete, site); err != nil {
		return err
	}
	if err := app.store.DeleteTalent(app.ctx, id); err != nil {
		return err
	}
	app.relayEmitTalentDelete(id, site)
	// The app owns talent/onboarding consistency (the rows are not FK-linked):
	// drop the orphaned checklist; a missing row is already the desired state.
	if err := app.store.DeleteTalentOnboarding(app.ctx, id); err != nil && !errors.Is(err, store.ErrOnboardingNotFound) {
		log.Printf("talent %q supprimé mais onboarding non supprimé: %v", id, err)
	}
	return nil
}

// GetTalentOnboarding returns the onboarding checklist of a talent, seeding a default (unsaved) checklist when none exists yet.
func (app *App) GetTalentOnboarding(talentID string) (talents.Onboarding, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return talents.Onboarding{}, err
	}
	t, err := app.store.GetTalent(app.ctx, talentID)
	if err != nil {
		return talents.Onboarding{}, err
	}
	if !siteAllowed(user, t.SiteID) {
		return talents.Onboarding{}, errSiteRestricted
	}
	onboarding, err := app.store.GetTalentOnboarding(app.ctx, talentID)
	if errors.Is(err, store.ErrOnboardingNotFound) {
		// No row yet: return a default checklist seeded by the talent's kind. It is
		// not persisted until the caller saves it. A transient read error (anything
		// but the sentinel) is surfaced, so a blank default never overwrites a real
		// checklist on the next save.
		return talents.NewOnboarding(t), nil
	}
	if err != nil {
		return talents.Onboarding{}, err
	}
	return onboarding, nil
}

// SaveTalentOnboarding stores a talent's onboarding checklist (steps done/notes).
func (app *App) SaveTalentOnboarding(onboarding talents.Onboarding) (talents.Onboarding, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return talents.Onboarding{}, err
	}
	// The onboarding is scoped through its talent's site.
	t, err := app.store.GetTalent(app.ctx, onboarding.TalentID)
	if err != nil {
		return talents.Onboarding{}, err
	}
	if !siteAllowed(user, t.SiteID) {
		return talents.Onboarding{}, errSiteRestricted
	}
	if err := app.relayAllow(relaysync.KindTalentOnboardingSave, t.SiteID); err != nil {
		return talents.Onboarding{}, err
	}
	stored, err := app.store.SaveTalentOnboarding(app.ctx, onboarding)
	if err != nil {
		return talents.Onboarding{}, err
	}
	app.relayEmitTalentOnboarding(stored, t.SiteID)
	return stored, nil
}

// DeleteTalentOnboarding removes a talent's onboarding checklist.
func (app *App) DeleteTalentOnboarding(talentID string) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	// A site-limited user must prove the talent's site; a full-site user may clear
	// an orphaned checklist whose talent is already gone.
	if allowedSites(user) != nil {
		t, err := app.store.GetTalent(app.ctx, talentID)
		if err != nil {
			return err
		}
		if !siteAllowed(user, t.SiteID) {
			return errSiteRestricted
		}
	}
	site := ""
	if t, err := app.store.GetTalent(app.ctx, talentID); err == nil {
		site = t.SiteID
	}
	if err := app.relayAllow(relaysync.KindTalentOnboardingDelete, site); err != nil {
		return err
	}
	if err := app.store.DeleteTalentOnboarding(app.ctx, talentID); err != nil {
		return err
	}
	app.relayEmitTalentOnboardingDelete(talentID, site)
	return nil
}

// TalentReport returns summary statistics over the talents/stagiaires the user may see: counts by kind, status and site, conversions, and stages ending within withinDays (default 30). Read-only.
func (app *App) TalentReport(withinDays int) (talents.Report, error) {
	user, err := app.requireAnyModule(modulesEmployeeData...)
	if err != nil {
		return talents.Report{}, err
	}
	if withinDays <= 0 {
		withinDays = 30
	}
	// Page the whole (site-scoped) population into the pure report builder.
	filter := store.TalentFilter{Sites: allowedSites(user)}
	var all []talents.Talent
	cursor := ""
	for {
		page, err := app.store.ListTalents(app.ctx, cursor, maxTalentReportPage, filter)
		if err != nil {
			return talents.Report{}, err
		}
		all = append(all, page.Items...)
		if page.NextCursor == "" || len(page.Items) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	return talents.BuildReport(all, time.Now().UTC(), withinDays), nil
}

// maxTalentReportPage is the page size TalentReport walks the table with.
const maxTalentReportPage = 200

// talentUpgradeMu single-flights UpgradeTalentToEmployee so two concurrent
// upgrades of the same talent cannot both create an employee before either
// marks it converted. It is process-local — a note for the caller: a second
// installation (or a retry with a different matricule) is not covered, so the
// store's converted-is-sticky guard (MarkTalentConverted / ToEmployeeDraft) is
// the real backstop, this mutex only tightens the local window.
var talentUpgradeMu sync.Mutex

// UpgradeTalentToEmployee converts a talent/stagiaire into a collaborateur. It loads the talent, maps it to an employee draft (identity carried over; the indemnité de stage is NOT a salaire and is not carried over), creates the employee through the guarded CreateEmployee path (full validation, refuses overwriting an existing matricule), then marks the talent converted. Refuses an already-converted talent and never creates an employee on an error path.
func (app *App) UpgradeTalentToEmployee(talentID string, in talents.UpgradeInput) (TalentUpgradeResult, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return TalentUpgradeResult{}, err
	}

	// Single-flight: one upgrade of any talent at a time (see talentUpgradeMu).
	talentUpgradeMu.Lock()
	defer talentUpgradeMu.Unlock()

	talentID = strings.TrimSpace(talentID)
	t, err := app.store.GetTalent(app.ctx, talentID)
	if err != nil {
		return TalentUpgradeResult{}, err
	}
	if !siteAllowed(user, t.SiteID) {
		return TalentUpgradeResult{}, errSiteRestricted
	}

	// ToEmployeeDraft is pure and guards against a double conversion (a converted
	// talent, or one that already carries a ConvertedEmployeeID, is refused BEFORE
	// anything is written). Creation is therefore never reached on that error.
	draft, err := t.ToEmployeeDraft(in)
	if err != nil {
		return TalentUpgradeResult{}, err
	}

	// Persist through the guarded creation path: CreateEmployee re-runs the module
	// and site gates, the full payroll validation, and refuses to overwrite an
	// existing matricule (a creation never clobbers another person's record).
	created, err := app.CreateEmployee(draft)
	if err != nil {
		return TalentUpgradeResult{}, err
	}

	// Record the conversion with the matricule the store actually assigned (an
	// automatic scheme may renumber it, so trust created.Employee.ID, not in).
	updated, err := app.store.MarkTalentConverted(app.ctx, talentID, created.Employee.ID)
	if err != nil {
		// The employee exists but the talent could not be flagged converted. Do NOT
		// delete or "repair" the employee on this error path (repo rule): log loudly
		// with ids only (no CIN/email) and surface the matricule so an operator can
		// finish the mark by hand.
		log.Printf("ALERTE conversion talent: collaborateur %q créé mais talent %q non marqué converti: %v",
			created.Employee.ID, talentID, err)
		return TalentUpgradeResult{}, fmt.Errorf("le collaborateur %q a été créé mais le talent n'a pas pu être marqué converti — ne relancez PAS la conversion (un second appel créerait un doublon), marquez-le à la main: %w", created.Employee.ID, err)
	}

	log.Printf("conversion talent %q -> collaborateur %q", talentID, created.Employee.ID)
	// The converted status is a sticky latch on every installation.
	app.relayEmitTalent(updated, "")
	return TalentUpgradeResult{Employee: created.Employee, Warnings: created.Warnings, Talent: updated}, nil
}
