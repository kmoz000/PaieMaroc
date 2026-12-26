package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/attendance"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/cnss"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/exporter"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pointerservice"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App is the Wails boundary. Business rules remain in internal packages.
// App is what Wails binds. All state lives in the shared *appCore; an App
// value only adds who is calling. The window's App has principal == nil and
// uses the signed-in session; an MCP key gets its own App view over the same
// core with principal set (see mcp_server.go), so both run side by side and a
// database restore or reconnect is seen by both.
type App struct {
	*appCore
	principal *auth.User
	// files: paths given by an MCP call in place of the file dialogs.
	files *mcpFilePlan
}

type appCore struct {
	ctx                    context.Context
	store                  *store.Store
	startupErr             error
	dbMu                   sync.RWMutex
	dbAppDir               string
	dbOverride             bool
	currentPlace           clusterPlace
	pgServer               *pgserver.Server
	pgWatchdog             *pgserver.Watchdog
	migrationInfoPath      string
	legacyDatabasePath     string
	sessionMu              sync.RWMutex
	sessionID              int64
	groupSession           groupSessionState // one session per user across the sync group
	attendanceSyncMu       sync.Mutex
	attendanceSyncCancel   context.CancelFunc
	attendanceSyncWG       sync.WaitGroup
	pointerManager         *pointerservice.Manager
	pointerConfigPath      string
	pointerStartupErr      error
	printingConfigPath     string
	signatureTemplatesPath string
	relay                  *relayRuntime
	mcp                    *mcpService // local MCP server (mcp_server.go)
}

type AuthState struct {
	SetupRequired bool       `json:"setupRequired"`
	Authenticated bool       `json:"authenticated"`
	User          *auth.User `json:"user"`
	// SessionEnded is why the last session ended without a logout
	// ("other_poste": the same user signed in on another poste of the group).
	SessionEnded string `json:"sessionEnded,omitempty"`
}

type ExportInput struct {
	Format        exporter.Format    `json:"format"`
	Company       exporter.Company   `json:"company"`
	Employees     []payroll.Employee `json:"employees"`
	Period        string             `json:"period"`
	ExecutionDate string             `json:"executionDate"`
	BatchNumber   int                `json:"batchNumber"`
	// StartDay / EndDay pay only part of the month in a bank transfer file
	// (SIMT 500, ISO 20022), prorated by employment days; 0/0 = whole month.
	StartDay int `json:"startDay,omitempty"`
	EndDay   int `json:"endDay,omitempty"`
}

type ExportPreview struct {
	Name          string `json:"name"`
	MediaType     string `json:"mediaType"`
	ContentBase64 string `json:"contentBase64"`
	RecordCount   int    `json:"recordCount"`
	TotalCentimes int64  `json:"totalCentimes"`
	Contract      string `json:"contract"`
	// Warnings: rows left out or cells left blank so the file stays valid.
	Warnings []exporter.Warning `json:"warnings"`
}

type ExportResult struct {
	Path          string             `json:"path"`
	RecordCount   int                `json:"recordCount"`
	TotalCentimes int64              `json:"totalCentimes"`
	Contract      string             `json:"contract"`
	Warnings      []exporter.Warning `json:"warnings"`
}

type LargeExportInput struct {
	Format        exporter.Format  `json:"format"`
	Company       exporter.Company `json:"company"`
	Period        string           `json:"period"`
	ExecutionDate string           `json:"executionDate"`
	BatchNumber   int              `json:"batchNumber"`
	// SiteID limits the export to one site ("" or "ALL" = every site), like
	// the site selector of the payroll pages.
	SiteID string `json:"siteId"`
}

type CNSSResult struct {
	Path           string `json:"path"`
	Imported       int64  `json:"imported"`
	ExistingCount  int64  `json:"existingCount"`
	EntrantCount   int64  `json:"entrantCount"`
	EmployeeCount  int64  `json:"employeeCount"`
	GrossCentimes  int64  `json:"grossCentimes"`
	CappedCentimes int64  `json:"cappedCentimes"`
	// DaysCapped: employees declared with 26 days although they worked more
	// (only when « Plafonner à 26 jours » is off: a warning, never a block).
	DaysCapped []string `json:"daysCapped,omitempty"`
	// Warnings: employee lines left out of the declaration (the file stays
	// valid without them), shown in the export feedback panel.
	Warnings []exporter.Warning `json:"warnings"`
	// PreEstablished: the préétabli employees the payroll could not declare,
	// with the situation chosen for each ("" = left out of the file).
	PreEstablished []cnss.PreEstablishedLine `json:"preEstablished"`
}

// SaveCNSSSituation stores the e-BDS situation (SO, CS…) chosen for a
// préétabli employee of period ("" clears it); the next BDS writes the line
// with 0 jour / 0 salaire and that code.
func (app *App) SaveCNSSSituation(period, cnssNumber, code string) error {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return err
	}
	site := app.cnssSituationSite(cnssNumber)
	release, err := app.relayEdit(relaysync.KindCNSSSituationSave, site)
	defer release()
	if err != nil {
		return err
	}
	if err := app.store.SaveCNSSSituation(app.ctx, period, cnssNumber, code); err != nil {
		return err
	}
	// The other postes of the group get the same choice (last writer wins).
	app.relayEmit(relaysync.KindCNSSSituationSave, site, relaysync.CNSSSituation{
		Period: strings.TrimSpace(period), CNSS: strings.TrimSpace(cnssNumber), Code: strings.ToUpper(strings.TrimSpace(code))})
	return nil
}

// cnssSituationSite is the sync domain of a situation: the site of the
// employee with that CNSS number, the main site when nobody here holds it.
func (app *App) cnssSituationSite(number string) string {
	if site, err := app.store.EmployeeSiteByCNSS(app.ctx, number); err == nil && strings.TrimSpace(site) != "" {
		return site
	}
	return "SITE-01"
}

type AttendanceExportInput struct {
	Filter  attendance.PunchFilter `json:"filter"`
	Columns []string               `json:"columns"`
}

type AttendanceExportResult struct {
	Path        string `json:"path"`
	RecordCount int64  `json:"recordCount"`
}

func NewApp() *App {
	core := &appCore{}
	// The MCP service exists from the start: the startup goroutine and the
	// settings page never race to create it.
	core.mcp = &mcpService{app: &App{appCore: core}}
	return &App{appCore: core}
}

func (app *App) startup(ctx context.Context) {
	app.ctx = ctx
	// A failed safety snapshot is asked in the window (app_snapshots.go).
	enableSnapshotPrompt(ctx)
	// Join progress and live reloads after a group join (app_relay_join.go).
	enableRelayEvents(ctx)
	// Files dropped on the window (main.go DragAndDrop, app_filepick.go).
	enableFileDrops(ctx)
	// <config>/RadexPaieRH (migrated from <config>/PaieMaroc by main), or a
	// sandbox set by RADEXPAIERH_DATA_DIR / PAIEMAROC_DATA_DIR.
	resolved, override, err := resolveDataDir(false)
	if err != nil {
		app.startupErr = fmt.Errorf("dossier de configuration: %w", err)
		return
	}
	appDir := resolved.Dir
	if err := os.MkdirAll(appDir, 0o700); err != nil {
		app.startupErr = fmt.Errorf("création du dossier de données: %w", err)
		return
	}
	app.startTelemetry(ctx, appDir)
	app.printingConfigPath = filepath.Join(appDir, "printing.json")
	app.signatureTemplatesPath = filepath.Join(appDir, "signature-templates.json")
	app.dbAppDir, app.dbOverride = appDir, override
	startup.mu.Lock()
	startup.appDir = appDir
	startup.mu.Unlock()
	// The window shows the progress screen meanwhile (GetStartupStatus).
	app.launchDatabaseStart(false)
}

// afterDatabaseOpened starts what needs the database (once).
func (app *App) afterDatabaseOpened(ctx context.Context) {
	appDir := app.dbAppDir
	// Integrity check, empty-base detection and daily snapshots (background).
	app.startSnapshots(ctx, app.store, appDir)
	app.pointerConfigPath = filepath.Join(appDir, "pointer-connectivity.json")
	app.pointerManager = pointerservice.NewManager(app.beginADMSImport)
	pointerConfig, configErr := pointerservice.LoadConfig(app.pointerConfigPath)
	if configErr != nil {
		app.pointerStartupErr = configErr
	} else if applyErr := app.pointerManager.Apply(pointerConfig); applyErr != nil {
		app.pointerStartupErr = applyErr
	}
	app.startAttendanceAutoSync(ctx)
	app.startRelay(ctx, appDir)
	app.startPosteGate(ctx) // group versions for hourly pay (app_hourly_gate.go)
	app.startMCP(ctx)
}

func (app *App) shutdown(context.Context) {
	stopTelemetry()
	stopSnapshots()
	if app.attendanceSyncCancel != nil {
		app.attendanceSyncCancel()
		app.attendanceSyncWG.Wait()
	}
	if app.pointerManager != nil {
		app.pointerManager.Close()
	}
	app.stopRelay()
	app.stopMCP()
	if app.pgWatchdog != nil {
		app.pgWatchdog.Stop()
	}
	// PostgreSQL keeps running: it is an OS service shared across sessions.
	if app.store != nil {
		_ = app.store.Close()
	}
}

func (app *App) GetAuthState() (AuthState, error) {
	if err := app.ready(); err != nil {
		return AuthState{}, err
	}
	hasUsers, err := app.store.HasUsers(app.ctx)
	if err != nil {
		return AuthState{}, err
	}
	if !hasUsers {
		// Empty base (reset, first run): no remembered session survives it.
		if app.principal == nil {
			_ = app.rememberVault().Clear()
		}
		return AuthState{SetupRequired: true}, nil
	}
	if !app.sessionStillOpen() {
		// « Rester connecté »: reopen the session of this device's token.
		if _, err := app.restoreRememberedSession(); err != nil {
			return AuthState{}, err
		}
	}
	user, err := app.currentUser()
	if err != nil {
		if app.sessionStillOpen() {
			// Database error, not a logout: say so instead of showing the login screen.
			return AuthState{}, err
		}
		return AuthState{SessionEnded: app.groupSessionEnded()}, nil
	}
	return AuthState{Authenticated: true, User: &user}, nil
}

func (app *App) CreateInitialAdmin(input auth.CreateInput) (AuthState, error) {
	if err := app.ready(); err != nil {
		return AuthState{}, err
	}
	user, err := app.store.CreateInitialAdmin(app.ctx, input)
	if err != nil {
		return AuthState{}, err
	}
	app.openGroupSession(user.ID, user.Username, time.Now(), true)
	return AuthState{Authenticated: true, User: &user}, nil
}

func (app *App) Login(username, password string) (AuthState, error) {
	return app.login(username, password, false)
}

// Logout ends the session and forgets this device's « Rester connecté ».
func (app *App) Logout() {
	if app.principal == nil {
		app.forgetLocalRemembered()
	}
	app.setSession(0)
	app.closeGroupSession("")
}

// ListUsers lists the local user accounts (never passwords).
func (app *App) ListUsers() ([]auth.User, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return nil, err
	}
	return app.store.ListUsers(app.ctx, user.ID)
}

// CreateUser creates a local user account (administrators only): role admin or manager, modules and sites it may access.
func (app *App) CreateUser(input auth.CreateInput) (auth.User, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return auth.User{}, err
	}
	if err := app.mcpGuardNewUser(input); err != nil {
		return auth.User{}, err
	}
	created, err := app.store.CreateUser(app.ctx, user.ID, input)
	if err == nil {
		go app.relayPublishUserDirectory()
	}
	return created, err
}

// SetUserEnabled enables or disables a user account.
func (app *App) SetUserEnabled(id int64, enabled bool) error {
	user, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.mcpGuardUserTarget(id); err != nil {
		return err
	}
	if err := app.store.SetUserEnabled(app.ctx, user.ID, id, enabled); err != nil {
		return err
	}
	if !enabled {
		app.revokeRememberedFor(id)
	}
	return app.afterUserChange(nil)
}

func (app *App) ResetUserPassword(id int64, password string) error {
	user, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.store.ResetUserPassword(app.ctx, user.ID, id, password); err != nil {
		return err
	}
	app.revokeRememberedFor(id)
	return nil
}

// ListEmployees lists employees in matricule order, paginated (cursor from the previous page, prefix filters the matricule, limit ≤ 500).
func (app *App) ListEmployees(cursor, prefix string, limit int) (store.Page, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return store.Page{}, err
	}
	result, err := app.store.ListInSites(app.ctx, cursor, prefix, limit, allowedSites(user))
	return redactEmployees(user, result), err
}

// SaveEmployee updates an employee's record (identity, contract, pay, bank); every Moroccan format is validated (CIN, CNSS, RIB, ICE…).
func (app *App) SaveEmployee(employee payroll.Employee) (EmployeeSaveResult, error) {
	return app.saveEmployee(employee, nil)
}

// employeeForEdit reads the stored fiche a form save merges into (a test
// injects a transient error here).
var employeeForEdit = func(ctx context.Context, db *store.Store, id string) (payroll.Employee, error) {
	return db.GetEmployee(ctx, id)
}

// SaveEmployeeEdit saves the fiche edited in a form: only the fields the
// user changed (form value differs from base, the record as the form loaded
// it) are written over the current record, and only they are synchronised as
// changed. A change received meanwhile on another field is kept.
func (app *App) SaveEmployeeEdit(base, employee payroll.Employee) (EmployeeSaveResult, error) {
	current, err := employeeForEdit(app.ctx, app.store, employee.ID)
	if errors.Is(err, store.ErrEmployeeNotFound) || base.ID != employee.ID {
		return app.saveEmployee(employee, nil) // a new fiche, or an unknown base
	}
	if err != nil {
		return EmployeeSaveResult{}, err // never a whole-record save on a read error
	}
	var merged payroll.Employee
	edited, err := formEdit(base, employee, current, &merged)
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	return app.saveEmployee(merged, edited)
}

func (app *App) saveEmployee(employee payroll.Employee, edited []string) (EmployeeSaveResult, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	if !siteAllowed(user, employee.SiteID) {
		return EmployeeSaveResult{}, errSiteRestricted
	}
	if err := app.requireEmployeeSite(user, employee.ID); err != nil {
		return EmployeeSaveResult{}, err
	}
	clean, warnings, err := prepareEmployeeForSave("", employee)
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	if err := app.refuseNewHourlyPay(app.ctx, clean); err != nil {
		return EmployeeSaveResult{}, err
	}
	employee = clean // persist the sanitized record
	if err := app.relayAllowStoredEmployee(relaysync.KindEmployeeSave, employee.ID); err != nil {
		return EmployeeSaveResult{}, err
	}
	release, err := app.relayEdit(relaysync.KindEmployeeSave, employee.SiteID)
	defer release()
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	// The person identity is server-owned: the store keeps the stored one.
	employee.PersonUID = ""
	previousSite := ""
	if before, err := app.store.GetEmployee(app.ctx, employee.ID); err == nil {
		previousSite = before.SiteID
	}
	if err := app.store.Upsert(app.actorContext(user), employee); err != nil {
		return EmployeeSaveResult{}, err
	}
	if stored, err := app.store.GetEmployee(app.ctx, employee.ID); err == nil {
		employee.PersonUID = stored.PersonUID
	}
	moved := previousSite != "" && !strings.EqualFold(normalizedSiteID(previousSite), normalizedSiteID(employee.SiteID))
	if photo, _ := app.store.GetEmployeePhoto(app.ctx, employee.ID); moved && photo != "" {
		// A branch of the new site has never seen the photo: it travels along.
		if edited != nil {
			edited = append(edited, "photo")
		}
		app.relayEmitEdited(relaysync.KindEmployeeSave, employee.SiteID, relaysync.EmployeeSaveData{Employee: employee, Photo: &photo}, edited)
	} else {
		app.relayEmitEdited(relaysync.KindEmployeeSave, employee.SiteID, employee, edited)
	}
	// Moved to another site: the old site's branch drops its copy (it cannot
	// read the new site's domain, so it would otherwise keep a stale one).
	if moved {
		app.relayEmit(relaysync.KindEmployeeDelete, previousSite, relaysync.EmployeeDelete{ID: employee.ID, To: employee.SiteID})
		// The new site's branch has only the record: its pays, navette,
		// leaves and punches follow (app_relay_entities.go).
		app.relayEmitAfter("données du salarié "+employee.ID+" sur son nouveau site", func(ctx context.Context, engine *relaysync.Engine) error {
			changes, err := app.relayEmployeeDataChanges(ctx, employee.ID)
			if err != nil {
				return err
			}
			return app.relayEmitMany(ctx, engine, changes)
		})
	}
	return EmployeeSaveResult{Employee: employee, Warnings: warnings}, nil
}

// DeleteEmployee deletes an employee and their history after a safety snapshot; prefer an exit date for someone who left.
func (app *App) DeleteEmployee(id string) error {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return err
	}
	if err := app.requireEmployeeSite(user, id); err != nil {
		return err
	}
	site := ""
	if existing, err := app.store.GetEmployee(app.ctx, id); err == nil {
		site = existing.SiteID
	}
	release, err := app.relayEdit(relaysync.KindEmployeeDelete, site)
	defer release()
	if err != nil {
		return err
	}
	if err := app.store.Delete(app.ctx, id); err != nil {
		return err
	}
	app.relayEmit(relaysync.KindEmployeeDelete, site, relaysync.EmployeeDelete{ID: id})
	return nil
}

// ImportEmployeesCSV imports employees from a CSV file (openPaths): each row is validated; returns imported / rejected counts with reasons.
func (app *App) ImportEmployeesCSV() (store.ImportStats, error) {
	if _, err := app.requireAnyModuleAllSites(modulesEmployeeEdit...); err != nil {
		return store.ImportStats{}, err
	}
	path, err := app.openFileDialog(runtime.OpenDialogOptions{
		Title: "Importer les salariés depuis un CSV",
		Filters: []runtime.FileFilter{
			{DisplayName: "Fichier CSV (*.csv)", Pattern: "*.csv"},
		},
	})
	if err != nil {
		return store.ImportStats{}, fmt.Errorf("ouverture du sélecteur: %w", err)
	}
	if path == "" {
		return store.ImportStats{}, errors.New("import annulé")
	}
	input, err := openImportFile(path)
	if err != nil {
		return store.ImportStats{}, err
	}
	defer input.Close()
	if err := app.snapshotBefore("import-salaries", "Avant import CSV des salariés"); err != nil {
		return store.ImportStats{}, err
	}
	stats, err := app.store.ImportCSV(app.importGateContext(app.ctx), input)
	if err == nil {
		app.relayEmitAfter("import", app.relayEmitAllEmployees)
	}
	return stats, err
}

// ImportEmployeesCSVToPeriod imports employees from a CSV file (openPaths) and adds them to the pay month period.
func (app *App) ImportEmployeesCSVToPeriod(period string) (store.ImportStats, error) {
	if _, err := app.requireAnyModuleAllSites(modulesEmployeeEdit...); err != nil {
		return store.ImportStats{}, err
	}
	path, err := app.openFileDialog(runtime.OpenDialogOptions{
		Title: "Importer les salariés dans la paie " + period,
		Filters: []runtime.FileFilter{
			{DisplayName: "Fichier CSV (*.csv)", Pattern: "*.csv"},
		},
	})
	if err != nil {
		return store.ImportStats{}, fmt.Errorf("ouverture du sélecteur: %w", err)
	}
	if path == "" {
		return store.ImportStats{}, errors.New("import annulé")
	}
	input, err := openImportFile(path)
	if err != nil {
		return store.ImportStats{}, err
	}
	defer input.Close()
	if err := app.snapshotBefore("import-paie", "Avant import CSV dans la paie "+period); err != nil {
		return store.ImportStats{}, err
	}
	stats, err := app.store.ImportCSVForPeriod(app.importGateContext(app.ctx), period, input)
	if err == nil {
		app.relayEmitAfter("import", func(ctx context.Context, engine *relaysync.Engine) error {
			return app.relayEmitPeriodEmployees(ctx, engine, period)
		})
	}
	return stats, err
}

// CalculatePayroll computes the payroll of the given employees (CNSS, AMO, IR, net) without saving anything; amounts in centimes.
func (app *App) CalculatePayroll(employees []payroll.Employee) (payroll.BatchResult, error) {
	if _, err := app.requireAnyModule(modulesPayrollCalc...); err != nil {
		return payroll.BatchResult{}, err
	}
	defer telemetrySince("payroll_calc", time.Now())
	result, issues := payroll.CalculateBatch(employees)
	if len(issues) > 0 {
		return payroll.BatchResult{}, fmt.Errorf(
			"%s (%s): %s",
			issues[0].EmployeeID,
			issues[0].Field,
			issues[0].Message,
		)
	}
	return result, nil
}

// ValidatePayroll returns the issues (by employee and field) that would block the payroll of the given employees.
func (app *App) ValidatePayroll(employees []payroll.Employee) ([]payroll.ValidationIssue, error) {
	if _, err := app.requireAnyModule(modulesPayrollCalc...); err != nil {
		return nil, err
	}
	_, issues := payroll.CalculateBatch(employees)
	return issues, nil
}

// PreviewExport checks a bank, CNSS or accounting export (format, period, employees) and returns its totals and issues without writing a file. Bank transfers (simt500, iso20022) accept startDay/endDay to pay part of the month (prorated by employment days; not recorded as paid).
func (app *App) PreviewExport(input ExportInput) (ExportPreview, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return ExportPreview{}, err
	}
	file, err := app.generateExport(input)
	if err != nil {
		return ExportPreview{}, err
	}
	return ExportPreview{
		Name:          file.Name,
		MediaType:     file.MediaType,
		ContentBase64: base64.StdEncoding.EncodeToString(file.Content),
		RecordCount:   file.RecordCount,
		TotalCentimes: file.TotalCentimes,
		Contract:      file.Contract,
		Warnings:      file.Warnings,
	}, nil
}

// SaveExport generates a bank transfer (SIMT 500, ISO 20022), CSV, CNSS control, Sage 100 or livre de paie file and writes it (savePaths). Transfer files only include employees paid by transfer; startDay/endDay restrict a transfer to part of the month (an advance, not recorded as paid).
func (app *App) SaveExport(input ExportInput) (ExportResult, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return ExportResult{}, err
	}
	file, err := app.generateExport(input)
	if err != nil {
		return ExportResult{}, err
	}

	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Enregistrer le fichier de paie",
		DefaultFilename: file.Name,
	})
	if err != nil {
		return ExportResult{}, fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return ExportResult{}, errors.New("enregistrement annulé")
	}

	if err := writeExportFile(path, file.Content); err != nil {
		return ExportResult{}, err
	}

	return ExportResult{
		Path:          path,
		RecordCount:   file.RecordCount,
		TotalCentimes: file.TotalCentimes,
		Contract:      file.Contract,
		Warnings:      file.Warnings,
	}, nil
}

// SaveAllEmployeesExport streams the complete disk-backed payroll. SIMT500 is
// returned as a ZIP and split at its five-digit record-count boundary.
func (app *App) SaveAllEmployeesExport(input LargeExportInput) (exporter.StreamResult, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return exporter.StreamResult{}, err
	}
	executionAt, err := time.Parse("2006-01-02", input.ExecutionDate)
	if err != nil {
		return exporter.StreamResult{}, errors.New("la date d'exécution doit respecter AAAA-MM-JJ")
	}
	extension := ".csv"
	if input.Format == exporter.FormatSIMT500 {
		extension = ".zip"
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Exporter toute la paie",
		DefaultFilename: "PAIE_" + strings.ToUpper(string(input.Format)) + "_" + input.Period + extension,
	})
	if err != nil {
		return exporter.StreamResult{}, fmt.Errorf("ouverture du dialogue d'enregistrement: %w", err)
	}
	if path == "" {
		return exporter.StreamResult{}, errors.New("enregistrement annulé")
	}
	// Written beside the destination, renamed once complete: a failed export
	// never truncates or deletes a file already at that path.
	output, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return exporter.StreamResult{}, fmt.Errorf("création du fichier: %w", err)
	}
	var calcWarnings []exporter.Warning
	var calcSkipped int64
	walker := app.exportWalker(input.Period, input.SiteID, func(warning exporter.Warning) {
		calcSkipped++
		calcWarnings = exporter.AppendWarnings(calcWarnings, warning)
	})
	streamStart := time.Now() // after the save dialog: generation time only
	result, streamErr := exporter.Stream(
		app.ctx,
		exporter.StreamRequest{
			Format: input.Format, Company: input.Company, Period: input.Period,
			ExecutionAt: executionAt, BatchNumber: input.BatchNumber,
		},
		walker,
		output,
	)
	closeErr := output.Close()
	if streamErr != nil {
		_ = os.Remove(output.Name())
		return exporter.StreamResult{}, streamErr
	}
	if closeErr != nil {
		_ = os.Remove(output.Name())
		return exporter.StreamResult{}, fmt.Errorf("finalisation du fichier: %w", closeErr)
	}
	if err := atomicfile.Replace(output.Name(), path); err != nil {
		_ = os.Remove(output.Name())
		return exporter.StreamResult{}, fmt.Errorf("finalisation du fichier: %w", err)
	}
	telemetrySince("export", streamStart)
	result.SkippedCount += calcSkipped
	calcWarnings = exporter.AppendWarnings(exporter.RulesWarningsFor(input.Period), calcWarnings...)
	result.Warnings = exporter.AppendWarnings(calcWarnings, result.Warnings...)
	if result.Warnings == nil {
		result.Warnings = []exporter.Warning{}
	}
	return result, nil
}

// GenerateCNSSBDS combines one CNSS pre-established file with the employee
// values already saved in the selected payroll period. A temporary on-disk
// index keeps matching and entrant detection bounded for very large employers.
func (app *App) GenerateCNSSBDS(period string) (CNSSResult, error) {
	if _, err := app.requireAnyModuleAllSites(modulesExports...); err != nil {
		return CNSSResult{}, err
	}
	period = strings.TrimSpace(period)
	if err := app.store.RequirePeriod(app.ctx, period); err != nil {
		return CNSSResult{}, err
	}
	preEstablishedPath, err := app.openFileDialog(runtime.OpenDialogOptions{
		Title:   "1/2 — Choisir le fichier préétabli CNSS",
		Filters: currentCNSSPreEstablishedFilters(),
	})
	if err != nil {
		return CNSSResult{}, fmt.Errorf("sélection du préétabli: %w", err)
	}
	if preEstablishedPath == "" {
		return CNSSResult{}, errors.New("génération CNSS annulée")
	}
	outputPath, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "2/2 — Enregistrer le BDS contrôlé",
		DefaultFilename: "DS_CNSS_" + period + ".txt",
	})
	if err != nil {
		return CNSSResult{}, fmt.Errorf("sélection de la destination: %w", err)
	}
	if outputPath == "" {
		return CNSSResult{}, errors.New("génération CNSS annulée")
	}
	return app.generateCNSSBDS(period, preEstablishedPath, outputPath)
}

func (app *App) generateCNSSBDS(period, preEstablishedPath, outputPath string) (CNSSResult, error) {
	defer telemetrySince("cnss_export", time.Now())
	preEstablished, err := os.Open(preEstablishedPath)
	if err != nil {
		return CNSSResult{}, fmt.Errorf("ouverture du préétabli: %w", err)
	}
	defer preEstablished.Close()
	temporary, err := os.CreateTemp("", "radexpaierh-cnss-*.db")
	if err != nil {
		return CNSSResult{}, fmt.Errorf("création de l'index CNSS: %w", err)
	}
	temporaryPath := temporary.Name()
	if err := temporary.Close(); err != nil {
		return CNSSResult{}, err
	}
	if err := os.Remove(temporaryPath); err != nil {
		return CNSSResult{}, err
	}
	exportSettings, err := app.store.GetCNSSExportSettings(app.ctx)
	if err != nil {
		return CNSSResult{}, err
	}
	options := cnss.DeclarationOptions{}
	options.CapDays = exportSettings.ForceFullMonth
	if exportSettings.SMIGFloor {
		options.MinimumMonthlyCentimes = exportSettings.EffectiveSMIG()
	}
	source, stats, err := cnss.OpenPayrollSourceWith(app.ctx, temporaryPath, func(yield func(payroll.Employee) error) error {
		return app.store.WalkPeriodEmployees(app.ctx, period, yield)
	}, options)
	if err != nil {
		return CNSSResult{}, err
	}
	defer source.Close()

	// Written beside the destination and renamed only once complete: a
	// failed generation never truncates or deletes a BDS already there.
	output, err := os.CreateTemp(filepath.Dir(outputPath), "."+filepath.Base(outputPath)+"-*.tmp")
	if err != nil {
		return CNSSResult{}, fmt.Errorf("création du BDS: %w", err)
	}
	situations, err := app.store.CNSSSituations(app.ctx, period)
	if err != nil {
		_ = output.Close()
		_ = os.Remove(output.Name())
		return CNSSResult{}, err
	}
	totals, generateErr := cnss.GenerateWithSituations(
		preEstablished,
		output,
		source,
		strings.ReplaceAll(period, "-", ""),
		situations,
	)
	closeErr := output.Close()
	if generateErr != nil {
		_ = os.Remove(output.Name())
		if len(totals.PreEstablished) > 0 {
			// No file, but the préétabli employees can get a situation:
			// returned (no path) so the screen offers the choice.
			warnings := []exporter.Warning{{Field: "BDS", Message: generateErr.Error(), Action: "aucun fichier écrit"}}
			return CNSSResult{Imported: stats.Imported, PreEstablished: totals.PreEstablished,
				Warnings: append(warnings, cnssWarnings(totals)...)}, nil
		}
		return CNSSResult{}, generateErr
	}
	if closeErr != nil {
		_ = os.Remove(output.Name())
		return CNSSResult{}, fmt.Errorf("finalisation du BDS: %w", closeErr)
	}
	if err := atomicfile.Replace(output.Name(), outputPath); err != nil {
		_ = os.Remove(output.Name())
		return CNSSResult{}, fmt.Errorf("finalisation du BDS: %w", err)
	}
	warnings := cnssWarnings(totals)
	return CNSSResult{
		Path: outputPath, Imported: stats.Imported, ExistingCount: totals.ExistingCount,
		EntrantCount: totals.EntrantCount, EmployeeCount: totals.EmployeeCount,
		GrossCentimes: totals.GrossCentimes, CappedCentimes: totals.CappedCentimes, DaysCapped: stats.DaysCapped,
		Warnings: warnings, PreEstablished: totals.PreEstablished,
	}, nil
}

// cnssWarnings lists the BDS warnings, the Damancom one first when préétabli
// employees have no line.
func cnssWarnings(totals cnss.Totals) []exporter.Warning {
	warnings := make([]exporter.Warning, 0, len(totals.Warnings)+1)
	if totals.MissingPreEstablished > 0 {
		warnings = append(warnings, exporter.Warning(cnss.MissingPreEstablishedWarning(totals.MissingPreEstablished)))
	}
	for _, warning := range totals.Warnings {
		warnings = append(warnings, exporter.Warning(warning))
	}
	return warnings
}

func (app *App) generateExport(input ExportInput) (exporter.File, error) {
	defer telemetrySince("export", time.Now())
	if len(input.Employees) > 10_000 {
		return exporter.File{}, errors.New("utilisez l'export massif sur disque au-delà de 10 000 salariés")
	}
	if err := exporter.ValidateDaySlice(input.Format, input.Period, input.StartDay, input.EndDay); err != nil {
		return exporter.File{}, err
	}
	for i := range input.Employees {
		if input.Employees[i].Period == "" {
			input.Employees[i].Period = input.Period
		}
	}
	executionAt, err := time.Parse("2006-01-02", input.ExecutionDate)
	if err != nil {
		return exporter.File{}, errors.New("la date d'exécution doit respecter AAAA-MM-JJ")
	}
	// An employee that cannot be calculated is left out with a warning; it
	// never blocks the others.
	batch, warnings := exporter.BuildBatch(input.Employees)
	// The Sage OD of a month with nothing to post is an empty, valid file
	// with the warnings (never a refusal); other formats need a row.
	if len(batch.Rows) == 0 && len(warnings) > 0 && input.Format != exporter.FormatSage100 {
		return exporter.File{Warnings: warnings}, fmt.Errorf("aucun salarié calculable : corrigez %s (%s) : %s",
			warnings[0].EmployeeID, warnings[0].Field, warnings[0].Message)
	}
	file, err := exporter.Generate(exporter.Request{
		Format:      input.Format,
		Company:     input.Company,
		Payroll:     batch,
		Period:      input.Period,
		ExecutionAt: executionAt,
		BatchNumber: input.BatchNumber,
		Sage:        app.sageConfig(),
		StartDay:    input.StartDay,
		EndDay:      input.EndDay,
	})
	file.Warnings = exporter.AppendWarnings(warnings, file.Warnings...)
	return file, err
}

func (app *App) ready() error {
	app.dbMu.RLock()
	defer app.dbMu.RUnlock()
	if app.store != nil {
		return nil
	}
	if app.startupErr != nil {
		return app.startupErr
	}
	return errors.New("la base locale n'est pas prête")
}

// ListPeriods lists the pay months (AAAA-MM) with status (draft / closed), employee count and gross total.
func (app *App) ListPeriods() ([]store.Period, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return nil, err
	}
	result, err := app.store.ListPeriods(app.ctx)
	return redactPeriods(user, result), err
}

// CreatePeriod opens a pay month (AAAA-MM) with every active employee; copyFrom (AAAA-MM) copies that month's variables.
func (app *App) CreatePeriod(input store.CreatePeriodInput) (store.Period, error) {
	if _, err := app.requireAnyModuleAllSites(modulesPeriodEdit...); err != nil {
		return store.Period{}, err
	}
	if err := app.relayAllow(relaysync.KindPeriodCreate, "ALL"); err != nil {
		return store.Period{}, err
	}
	period, err := app.store.CreatePeriod(app.ctx, input)
	if err == nil {
		// CopyFrom is local (twins may lack the source period); the copied
		// amounts follow as period_employee changes.
		app.relayEmit(relaysync.KindPeriodCreate, "ALL", store.CreatePeriodInput{Period: period.Period})
		// The copied amounts come from this instance's previous period.
		app.relayEmitAfter("période", func(ctx context.Context, engine *relaysync.Engine) error {
			return app.relayEmitPeriodEmployees(ctx, engine, period.Period)
		})
	}
	return period, err
}

// ListPeriodEmployees lists a pay month's employees with that month's variables (days, overtime, advances, items), paginated like ListEmployees.
func (app *App) ListPeriodEmployees(period, cursor, prefix string, limit int) (store.Page, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return store.Page{}, err
	}
	result, err := app.store.ListPeriodEmployeesInSites(app.ctx, period, cursor, prefix, limit, allowedSites(user))
	return redactEmployees(user, result), err
}

// SavePeriodEmployee stores one employee's variables for a pay month (days worked, overtime, advanceCentimes, pay items, mutuelle).
func (app *App) SavePeriodEmployee(period string, employee payroll.Employee) (EmployeeSaveResult, error) {
	user, err := app.requireAnyModule(modulesEmployeeEdit...)
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	if !siteAllowed(user, employee.SiteID) {
		return EmployeeSaveResult{}, errSiteRestricted
	}
	if err := app.requireEmployeeSite(user, employee.ID); err != nil {
		return EmployeeSaveResult{}, err
	}
	clean, warnings, err := prepareEmployeeForSave(period, employee)
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	if err := app.refuseNewHourlyPay(app.ctx, clean); err != nil {
		return EmployeeSaveResult{}, err
	}
	if err := app.refuseNewHalfDay(app.ctx, period, clean); err != nil {
		return EmployeeSaveResult{}, err
	}
	employee = clean // persist the sanitized record
	// This version always stores « soumis ancienneté »: an item without it
	// (MCP, scripts) takes the default of its type. Only data from older
	// clients (relay) stays unflagged, out of the seniority base.
	employee.Items = payroll.WithSeniorityFlags(employee.Items, true)
	if err := app.relayAllowStoredEmployee(relaysync.KindPeriodEmployeeSave, employee.ID); err != nil {
		return EmployeeSaveResult{}, err
	}
	release, err := app.relayEdit(relaysync.KindPeriodEmployeeSave, employee.SiteID)
	defer release()
	if err != nil {
		return EmployeeSaveResult{}, err
	}
	if err := app.store.SavePeriodEmployee(app.actorContext(user), period, employee); err != nil {
		return EmployeeSaveResult{}, err
	}
	// The CNSS days as stored (kept or dropped by the store): receivers take
	// them as sent.
	if stored, err := app.store.GetPeriodEmployee(app.ctx, period, employee.ID); err == nil {
		employee.CNSSDays = stored.CNSSDays
	}
	app.relayEmit(relaysync.KindPeriodEmployeeSave, employee.SiteID, relaysync.PeriodEmployee{Period: period, Employee: employee})
	return EmployeeSaveResult{Employee: employee, Warnings: warnings}, nil
}

// ClosePeriod closes a pay month (AAAA-MM) after a safety snapshot: its payslips become final until it is reopened.
func (app *App) ClosePeriod(period string) error {
	if _, err := app.requireAnyModuleAllSites(modulesPeriodEdit...); err != nil {
		return err
	}
	if err := app.relayAllow(relaysync.KindPeriodClose, "ALL"); err != nil {
		return err
	}
	if err := app.snapshotBefore("cloture", "Avant clôture de "+period); err != nil {
		return err
	}
	if err := app.store.ClosePeriod(app.ctx, period); err != nil {
		return err
	}
	app.relayEmitAfter("clôture", func(ctx context.Context, engine *relaysync.Engine) error {
		return app.relayEmitPeriodClose(ctx, engine, period)
	})
	return nil
}

// ReopenPeriod reopens a closed pay month after a safety snapshot so it can be corrected.
func (app *App) ReopenPeriod(period string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	if err := app.relayAllow(relaysync.KindPeriodReopen, "ALL"); err != nil {
		return err
	}
	if err := app.snapshotBefore("reouverture", "Avant réouverture de "+period); err != nil {
		return err
	}
	if err := app.store.ReopenPeriod(app.ctx, period); err != nil {
		return err
	}
	app.relayEmit(relaysync.KindPeriodReopen, "ALL", relaysync.PeriodRef{Period: period})
	return nil
}

// DeletePeriod deletes an open pay month and its entries after a safety snapshot (a closed month must be reopened first).
func (app *App) DeletePeriod(period string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	if err := app.relayAllow(relaysync.KindPeriodDelete, "ALL"); err != nil {
		return err
	}
	if err := app.snapshotBefore("suppression-mois", "Avant suppression du mois "+period); err != nil {
		return err
	}
	if err := app.store.DeletePeriod(app.ctx, period); err != nil {
		return err
	}
	app.relayEmit(relaysync.KindPeriodDelete, "ALL", relaysync.PeriodRef{Period: period})
	return nil
}

// AttendanceProfiles lists the supported time-clock (pointeuse) models and their connection profiles.
func (app *App) AttendanceProfiles() []attendance.Profile {
	return []attendance.Profile{attendance.MB10VLProfile()}
}

// GetPointerConnectivity returns the time-clock network settings and their live status.
func (app *App) GetPointerConnectivity() (pointerservice.Status, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return pointerservice.Status{}, err
	}
	if app.pointerManager == nil {
		return pointerservice.Status{}, errors.New("service réseau des pointeuses indisponible")
	}
	status := app.pointerManager.Status()
	if app.pointerStartupErr != nil && status.LastError == "" {
		status.LastError = app.pointerStartupErr.Error()
	}
	return status, nil
}

// GeneratePointerWireGuardIdentity creates the WireGuard key pair used to reach remote time clocks.
func (app *App) GeneratePointerWireGuardIdentity() (pointerservice.Identity, error) {
	if _, err := app.requireAdmin(); err != nil {
		return pointerservice.Identity{}, err
	}
	return pointerservice.GenerateIdentity()
}

// SavePointerConnectivity stores the time-clock network settings (LAN, ADMS port, WireGuard).
func (app *App) SavePointerConnectivity(config pointerservice.Config) (pointerservice.Status, error) {
	if _, err := app.requireAdmin(); err != nil {
		return pointerservice.Status{}, err
	}
	if app.pointerManager == nil {
		return pointerservice.Status{}, errors.New("service réseau des pointeuses indisponible")
	}
	previous := app.pointerManager.CurrentConfig()
	config = pointerservice.MergeSecrets(config, previous)
	if err := app.pointerManager.Apply(config); err != nil {
		_ = app.pointerManager.Apply(previous)
		return pointerservice.Status{}, err
	}
	if err := pointerservice.SaveConfig(app.pointerConfigPath, config); err != nil {
		_ = app.pointerManager.Apply(previous)
		return pointerservice.Status{}, err
	}
	app.pointerStartupErr = nil
	return app.pointerManager.Status(), nil
}

// TestPointerWireGuard checks that a target is reachable through the WireGuard tunnel.
func (app *App) TestPointerWireGuard(target string) (pointerservice.ConnectivityTestResult, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return pointerservice.ConnectivityTestResult{}, err
	}
	if app.pointerManager == nil {
		return pointerservice.ConnectivityTestResult{}, errors.New("service réseau des pointeuses indisponible")
	}
	testContext, cancel := context.WithTimeout(app.ctx, 7*time.Second)
	defer cancel()
	return app.pointerManager.TestWireGuard(testContext, strings.TrimSpace(target))
}

// ListAttendanceDevices lists the configured time clocks (pointeuses) and their last sync.
func (app *App) ListAttendanceDevices() ([]attendance.Device, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return nil, err
	}
	return app.store.ListAttendanceDevices(app.ctx)
}

// SaveAttendanceDevice creates or updates a time-clock configuration (address, protocol, site).
func (app *App) SaveAttendanceDevice(device attendance.Device) (attendance.Device, error) {
	if _, err := app.requireAdmin(); err != nil {
		return attendance.Device{}, err
	}
	validated, err := attendance.ValidateDevice(device)
	if err != nil {
		return attendance.Device{}, err
	}
	if validated.Transport == attendance.TransportWireGuard {
		if app.pointerManager == nil || !app.pointerManager.Status().Config.WireGuard.Enabled {
			return attendance.Device{}, errors.New("configurez et activez d’abord WireGuard dans la passerelle Pointeuses")
		}
		if !app.pointerManager.AllowsAddress(validated.Host) {
			return attendance.Device{}, errors.New("l’adresse IP de la pointeuse est hors des sous-réseaux WireGuard autorisés")
		}
	}
	return app.store.SaveAttendanceDevice(app.ctx, validated)
}

// TestAttendanceDevice checks that a time clock answers (without saving it).
func (app *App) TestAttendanceDevice(device attendance.Device) (attendance.ProbeResult, error) {
	if _, err := app.requireAdmin(); err != nil {
		return attendance.ProbeResult{}, err
	}
	dialer, err := app.attendanceDialer(device)
	if err != nil {
		return attendance.ProbeResult{}, err
	}
	result, err := attendance.ProbeWithDialer(app.ctx, device, dialer)
	if err != nil {
		return attendance.ProbeResult{}, err
	}
	if device.ID != 0 {
		if err := app.store.RecordDeviceProbe(app.ctx, device.ID, result); err != nil {
			return attendance.ProbeResult{}, err
		}
	}
	return result, nil
}

// LinkAttendanceEmployee links a time-clock user id (deviceUserID on deviceID) to an employee.
func (app *App) LinkAttendanceEmployee(deviceID int64, employeeID, deviceUserID string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	if err := app.store.LinkAttendanceEmployee(app.ctx, deviceID, employeeID, deviceUserID); err != nil {
		return err
	}
	// Punches already downloaded for this device user are now linked: publish them.
	if app.relayEngine() != nil {
		if ids, err := app.store.PunchSyncIDsForDeviceUser(app.ctx, deviceID, deviceUserID); err == nil {
			app.relayEmitPunches(app.ctx, ids)
		}
	}
	return nil
}

// ListAttendancePunches lists attendance punches matching the filter (dates, employee, device, text), paginated.
func (app *App) ListAttendancePunches(filter attendance.PunchFilter) (attendance.PunchPage, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return attendance.PunchPage{}, err
	}
	return app.store.ListAttendancePunches(app.ctx, filter)
}

// SaveAttendancePunch creates or corrects an attendance punch; a correction needs a reason and is kept in the audit trail.
func (app *App) SaveAttendancePunch(input attendance.PunchInput) (attendance.Punch, error) {
	user, err := app.requireAdmin()
	if err != nil {
		return attendance.Punch{}, err
	}
	if err := app.relayAllowPunch(input); err != nil {
		return attendance.Punch{}, err
	}
	punch, err := app.store.SaveAttendancePunch(app.ctx, user.ID, input)
	if err != nil {
		return punch, err
	}
	app.relayEmitPunchCorrection(punch.ID)
	return punch, nil
}

// relayAllowPunch refuses a punch edit outside this instance's group sites
// (both the punch's current employee and the new one).
func (app *App) relayAllowPunch(input attendance.PunchInput) error {
	if app.relayEngine() == nil {
		return nil
	}
	sites := []string{app.employeeSiteOf(input.EmployeeID)}
	if input.ID != 0 {
		if before, err := app.store.AttendancePunchByID(app.ctx, input.ID); err == nil && before.EmployeeID != "" {
			sites = append(sites, app.employeeSiteOf(before.EmployeeID))
		}
	}
	for _, site := range sites {
		if err := app.relayAllow(relaysync.KindPunchCorrect, site); err != nil {
			return err
		}
	}
	return nil
}

// ListAttendancePunchChanges returns the audit trail (corrections with reason) of one punch.
func (app *App) ListAttendancePunchChanges(punchID int64) ([]attendance.PunchChange, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	return app.store.ListAttendancePunchChanges(app.ctx, punchID)
}

// SyncAttendanceDevice downloads the new punches from a time clock now.
func (app *App) SyncAttendanceDevice(deviceID int64) (attendance.SyncResult, error) {
	if _, err := app.requireAdmin(); err != nil {
		return attendance.SyncResult{}, err
	}
	return app.syncAttendanceDevice(app.ctx, deviceID)
}

// ListAttendanceHolidays lists the public holidays of a month (AAAA-MM).
func (app *App) ListAttendanceHolidays(month string) ([]attendance.Holiday, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return nil, err
	}
	return app.store.ListAttendanceHolidays(app.ctx, month)
}

// SaveAttendanceHoliday adds or updates a public holiday in the attendance calendar.
func (app *App) SaveAttendanceHoliday(holiday attendance.Holiday) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	return app.store.SaveAttendanceHoliday(app.ctx, holiday)
}

// DeleteAttendanceHoliday removes a public holiday (AAAA-MM-JJ) from the attendance calendar.
func (app *App) DeleteAttendanceHoliday(date string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	return app.store.DeleteAttendanceHoliday(app.ctx, date)
}

// GetAttendanceWorkPolicy returns the working-time rules (hours per day, rest day, tolerances) used by the attendance journal.
func (app *App) GetAttendanceWorkPolicy() (attendance.WorkPolicy, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return attendance.WorkPolicy{}, err
	}
	return app.store.GetAttendanceWorkPolicy(app.ctx)
}

// SaveAttendanceWorkPolicy stores the working-time rules used by the attendance journal.
func (app *App) SaveAttendanceWorkPolicy(policy attendance.WorkPolicy) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	return app.store.SaveAttendanceWorkPolicy(app.ctx, policy)
}

// SaveAttendanceExport writes the attendance journal of a period to a file (savePaths).
func (app *App) SaveAttendanceExport(input AttendanceExportInput) (AttendanceExportResult, error) {
	if _, err := app.requireAdmin(); err != nil {
		return AttendanceExportResult{}, err
	}
	columns, err := attendance.ValidateExportColumns(input.Columns)
	if err != nil {
		return AttendanceExportResult{}, err
	}
	path, err := app.saveFileDialog(runtime.SaveDialogOptions{
		Title:           "Exporter le journal de pointage",
		DefaultFilename: "JOURNAL_POINTAGE_" + input.Filter.From + "_" + input.Filter.To + ".csv",
		Filters:         []runtime.FileFilter{{DisplayName: "CSV compatible Excel (*.csv)", Pattern: "*.csv"}},
	})
	if err != nil {
		return AttendanceExportResult{}, fmt.Errorf("sélection de la destination: %w", err)
	}
	if path == "" {
		return AttendanceExportResult{}, errors.New("export annulé")
	}
	output, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return AttendanceExportResult{}, fmt.Errorf("création de l’export: %w", err)
	}
	if _, err := output.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		_ = output.Close()
		return AttendanceExportResult{}, err
	}
	writer := csv.NewWriter(output)
	writer.Comma = ';'
	if err := writer.Write(attendanceExportHeaders(columns)); err != nil {
		_ = output.Close()
		return AttendanceExportResult{}, err
	}
	var count int64
	walkErr := app.store.WalkAttendancePunches(app.ctx, input.Filter, func(punch attendance.Punch) error {
		count++
		return writer.Write(attendanceExportRow(columns, punch))
	})
	writer.Flush()
	flushErr := writer.Error()
	closeErr := output.Close()
	if walkErr != nil || flushErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if walkErr != nil {
			return AttendanceExportResult{}, walkErr
		}
		if flushErr != nil {
			return AttendanceExportResult{}, flushErr
		}
		return AttendanceExportResult{}, closeErr
	}
	return AttendanceExportResult{Path: path, RecordCount: count}, nil
}

func (app *App) syncAttendanceDevice(ctx context.Context, deviceID int64) (attendance.SyncResult, error) {
	app.attendanceSyncMu.Lock()
	defer app.attendanceSyncMu.Unlock()
	device, err := app.store.AttendanceDeviceByID(ctx, deviceID)
	if err != nil {
		return attendance.SyncResult{}, err
	}
	if !device.Enabled {
		return attendance.SyncResult{}, errors.New("la synchronisation est désactivée pour cette pointeuse")
	}
	if device.Protocol != attendance.ProtocolStandalone {
		return attendance.SyncResult{}, errors.New("la synchronisation automatique directe exige le mode Standalone TCP/IP; ADMS et ZKBio Time utilisent leur adaptateur serveur")
	}
	since, err := app.store.LastAttendanceSync(ctx, deviceID)
	if err != nil {
		return attendance.SyncResult{}, err
	}
	importSession, err := app.store.BeginAttendanceImport(ctx, deviceID)
	if err != nil {
		return attendance.SyncResult{}, err
	}
	result := attendance.SyncResult{DeviceID: deviceID}
	dialer, err := app.attendanceDialer(device)
	if err != nil {
		return result, err
	}
	readStats, err := attendance.StreamStandaloneWithDialer(ctx, device, since.Add(-time.Minute), dialer, func(batch []attendance.RawPunch) error {
		batchResult, importErr := importSession.ImportBatch(ctx, batch)
		app.relayEmitPunches(ctx, importSession.TakeImported())
		result.Imported += batchResult.Imported
		result.Ignored += batchResult.Ignored
		result.Unlinked += batchResult.Unlinked
		return importErr
	})
	result.Read = readStats.Read
	result.Skipped = readStats.Skipped
	if err != nil {
		app.store.RecordAttendanceSyncError(ctx, deviceID, err)
		return result, err
	}
	if err := app.store.CompleteAttendanceSync(ctx, deviceID, readStats.Latest); err != nil {
		app.store.RecordAttendanceSyncError(ctx, deviceID, err)
		return result, err
	}
	result.Message = fmt.Sprintf("%d nouveau(x), %d déjà présent(s), %d non lié(s), %d rejeté(s)",
		result.Imported, result.Ignored, result.Unlinked, result.Skipped)
	return result, nil
}

func (app *App) attendanceDialer(device attendance.Device) (attendance.ContextDialer, error) {
	if device.Transport != attendance.TransportWireGuard {
		return &net.Dialer{Timeout: 8 * time.Second}, nil
	}
	if app.pointerManager == nil {
		return nil, errors.New("service WireGuard des pointeuses indisponible")
	}
	return app.pointerManager, nil
}

type admsImportSession struct {
	app      *App
	store    *store.Store
	deviceID int64
	session  *store.AttendanceImportSession
}

func (session *admsImportSession) ImportBatch(ctx context.Context, batch []attendance.RawPunch) error {
	_, err := session.session.ImportBatch(ctx, batch)
	if session.app != nil {
		session.app.relayEmitPunches(ctx, session.session.TakeImported())
	}
	if err != nil {
		session.store.RecordAttendanceSyncError(ctx, session.deviceID, err)
	}
	return err
}

func (session *admsImportSession) Complete(ctx context.Context, latest time.Time) error {
	if err := session.store.CompleteAttendanceSync(ctx, session.deviceID, latest); err != nil {
		session.store.RecordAttendanceSyncError(ctx, session.deviceID, err)
		return err
	}
	return nil
}

func (app *App) beginADMSImport(ctx context.Context, serial string) (pointerservice.PunchSession, error) {
	device, err := app.store.AttendanceDeviceBySerial(ctx, serial)
	if err != nil {
		return nil, err
	}
	if !device.Enabled || device.Protocol != attendance.ProtocolADMS {
		return nil, errors.New("pointeuse PUSH / ADMS inconnue ou désactivée")
	}
	// When the device has a fixed IP, only that host may push for its serial.
	if configured, err := netip.ParseAddr(strings.TrimSpace(device.Host)); err == nil {
		remote, err := netip.ParseAddr(pointerservice.RemoteIPFromContext(ctx))
		if err != nil || remote.Unmap() != configured.Unmap() {
			// The device keeps its punches and retries; surface the refusal on the device
			// card so a DHCP/NAT address change is noticed and the address corrected.
			refusal := fmt.Errorf("pointeuse PUSH / ADMS %s : envoi refusé depuis %s, adresse configurée %s — mettez à jour l'adresse IP de la pointeuse (les pointages restent en mémoire sur l'appareil)",
				serial, pointerservice.RemoteIPFromContext(ctx), configured)
			app.store.RecordAttendanceSyncError(ctx, device.ID, refusal)
			return nil, refusal
		}
	}
	session, err := app.store.BeginAttendanceImport(ctx, device.ID)
	if err != nil {
		return nil, err
	}
	return &admsImportSession{app: app, store: app.store, deviceID: device.ID, session: session}, nil
}

func (app *App) startAttendanceAutoSync(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	app.attendanceSyncCancel = cancel
	app.attendanceSyncWG.Add(1)
	telemetry.Go("attendance", func() {
		defer app.attendanceSyncWG.Done()
		timer := time.NewTimer(30 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			devices, err := app.store.ListAttendanceDevices(ctx)
			if err == nil {
				for _, device := range devices {
					if device.Enabled && device.Protocol == attendance.ProtocolStandalone {
						_, _ = app.syncAttendanceDevice(ctx, device.ID)
					}
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func attendanceExportHeaders(columns []string) []string {
	labels := map[string]string{
		"employeeId": "Matricule", "employeeName": "Salarié", "occurredAt": "Date et heure",
		"direction": "Sens", "deviceName": "Pointeuse", "deviceUserId": "ID pointeuse",
		"verification": "Vérification", "source": "Source", "note": "Note", "edited": "Corrigé",
	}
	result := make([]string, len(columns))
	for index, column := range columns {
		result[index] = labels[column]
	}
	return result
}

func attendanceExportRow(columns []string, punch attendance.Punch) []string {
	values := map[string]string{
		"employeeId": punch.EmployeeID, "employeeName": punch.EmployeeName,
		"occurredAt": punch.OccurredAt, "direction": punch.Direction,
		"deviceName": punch.DeviceName, "deviceUserId": punch.DeviceUserID,
		"verification": punch.Verification, "source": punch.Source, "note": punch.Note,
		"edited": map[bool]string{true: "Oui", false: "Non"}[punch.Edited],
	}
	result := make([]string, len(columns))
	for index, column := range columns {
		result[index] = safeAttendanceSpreadsheetCell(values[column])
	}
	return result
}

func safeAttendanceSpreadsheetCell(value string) string {
	trimmed := strings.TrimLeft(value, " \t\r\n")
	if trimmed != "" && strings.ContainsRune("=+-@", rune(trimmed[0])) {
		return "'" + value
	}
	return value
}

// SummarizeAttendancePeriod aggregates attendance punches, overtime, late minutes,
// and holiday work for a YYYY-MM month using the configured WorkPolicy.
func (app *App) SummarizeAttendancePeriod(month string) ([]attendance.PeriodSummaryRow, error) {
	if _, err := app.requireAnyModule(modulesAttendance...); err != nil {
		return nil, err
	}
	month = strings.TrimSpace(month)
	if len(month) != 7 {
		return nil, errors.New("mois invalide (format attendu AAAA-MM)")
	}
	start, err := time.Parse("2006-01", month)
	if err != nil {
		return nil, errors.New("mois invalide (format attendu AAAA-MM)")
	}
	from := start.Format("2006-01-02")
	to := start.AddDate(0, 1, -1).Format("2006-01-02")

	policy, err := app.store.GetAttendanceWorkPolicy(app.ctx)
	if err != nil {
		return nil, err
	}
	holidaysList, err := app.store.ListAttendanceHolidays(app.ctx, month)
	if err != nil {
		return nil, err
	}
	holidays := make(map[string]attendance.Holiday, len(holidaysList))
	for _, h := range holidaysList {
		holidays[h.Date] = h
	}
	var punches []attendance.Punch
	if err := app.store.WalkAttendancePunches(app.ctx, attendance.PunchFilter{From: from, To: to}, func(p attendance.Punch) error {
		punches = append(punches, p)
		return nil
	}); err != nil {
		return nil, err
	}
	return attendance.SummarizePeriod(punches, holidays, policy), nil
}

// ListEmployeeLeaves lists an employee's recorded leaves.
func (app *App) ListEmployeeLeaves(employeeID string) ([]store.LeaveRecord, error) {
	user, err := app.requireAnyModule(modulesLeaves...)
	if err != nil {
		return nil, err
	}
	if err := app.requireEmployeeSite(user, employeeID); err != nil {
		return nil, err
	}
	leaves, err := app.store.ListLeaves(app.ctx, employeeID)
	if err != nil || allowedSites(user) == nil {
		return leaves, err
	}
	visible := make([]store.LeaveRecord, 0, len(leaves))
	allowed := map[string]bool{}
	for _, leave := range leaves {
		ok, seen := allowed[leave.EmployeeID]
		if !seen {
			ok = app.requireEmployeeSite(user, leave.EmployeeID) == nil
			allowed[leave.EmployeeID] = ok
		}
		if ok {
			visible = append(visible, leave)
		}
	}
	return visible, nil
}

// SaveEmployeeLeave records a leave (type, dates, days) for an employee.
func (app *App) SaveEmployeeLeave(input store.LeaveInput) (store.LeaveRecord, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.LeaveRecord{}, err
	}
	release, err := app.relayEdit(relaysync.KindLeaveSave, app.employeeSiteOf(input.EmployeeID))
	defer release()
	if err != nil {
		return store.LeaveRecord{}, err
	}
	var previousSite string
	if input.ID != 0 {
		if before, err := app.store.LeaveForSync(app.ctx, input.ID); err == nil {
			previousSite = app.employeeSiteOf(before.EmployeeID)
			if err := app.relayAllow(relaysync.KindLeaveSave, previousSite); err != nil {
				return store.LeaveRecord{}, err
			}
		}
	}
	record, err := app.store.SaveLeave(app.ctx, input)
	if err != nil {
		return record, err
	}
	if app.relayEngine() != nil {
		if leave, err := app.store.LeaveForSync(app.ctx, record.ID); err == nil {
			app.relayEmit(relaysync.KindLeaveSave, app.employeeSiteOf(leave.EmployeeID), leave)
		}
	}
	return record, nil
}

// DeleteEmployeeLeave deletes a recorded leave (by id).
func (app *App) DeleteEmployeeLeave(id int64) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	leave, known := store.LeaveSync{}, false
	if app.relayEngine() != nil {
		if found, err := app.store.LeaveForSync(app.ctx, id); err == nil {
			leave, known = found, true
			release, err := app.relayEdit(relaysync.KindLeaveDelete, app.employeeSiteOf(leave.EmployeeID))
			defer release()
			if err != nil {
				return err
			}
		}
	}
	if err := app.store.DeleteLeave(app.ctx, id); err != nil {
		return err
	}
	if known {
		app.relayEmit(relaysync.KindLeaveDelete, app.employeeSiteOf(leave.EmployeeID), relaysync.LeaveDelete{SyncID: leave.SyncID})
	}
	return nil
}

// GetLeaveBalance returns an employee's leave balance (acquired, taken, remaining days) at refDate (AAAA-MM-JJ).
func (app *App) GetLeaveBalance(employeeID, refDate string) (store.LeaveBalance, error) {
	user, err := app.requireAnyModule(modulesLeaves...)
	if err != nil {
		return store.LeaveBalance{}, err
	}
	if err := app.requireEmployeeSite(user, employeeID); err != nil {
		return store.LeaveBalance{}, err
	}
	return app.store.GetLeaveBalance(app.ctx, employeeID, refDate)
}

func (app *App) setSession(id int64) {
	app.sessionMu.Lock()
	app.sessionID = id
	app.sessionMu.Unlock()
}

func (app *App) currentSessionID() int64 {
	app.sessionMu.RLock()
	defer app.sessionMu.RUnlock()
	return app.sessionID
}

func (app *App) sessionStillOpen() bool {
	app.sessionMu.RLock()
	defer app.sessionMu.RUnlock()
	return app.sessionID != 0
}

func (app *App) currentUser() (auth.User, error) {
	if app.principal != nil {
		return *app.principal, nil
	}
	app.sessionMu.RLock()
	id := app.sessionID
	app.sessionMu.RUnlock()
	if id == 0 {
		return auth.User{}, errors.New("connexion requise")
	}
	user, err := app.store.GetUser(app.ctx, id)
	if err != nil && !errors.Is(err, store.ErrUserNotFound) {
		// PostgreSQL down or restarting: keep the session, the next call retries.
		if usererr.IsDatabaseUnavailable(err) {
			return auth.User{}, usererr.Unreachable(err)
		}
		return auth.User{}, fmt.Errorf("lecture de la session: %w", err)
	}
	if err != nil || !user.Enabled || user.Paused {
		app.setSession(0)
		if user.Paused {
			return auth.User{}, errors.New("compte mis en pause par l’administrateur")
		}
		return auth.User{}, errors.New("connexion requise")
	}
	return user, nil
}

func (app *App) requireAuthenticated() (auth.User, error) {
	if err := app.ready(); err != nil {
		return auth.User{}, err
	}
	user, err := app.currentUser()
	if err == nil && user.MustChangePassword {
		// Temporary password set by the main administrator: ChangeOwnPassword first.
		return auth.User{}, errMustChangePassword
	}
	return user, err
}

var errMustChangePassword = errors.New("choisissez d’abord votre nouveau mot de passe (mot de passe temporaire)")

func (app *App) requireModule(module string) (auth.User, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return auth.User{}, err
	}
	if !user.HasModuleAccess(module) {
		return auth.User{}, fmt.Errorf("accès restreint au module %s", module)
	}
	return user, nil
}

func (app *App) requireAdmin() (auth.User, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return auth.User{}, err
	}
	if user.Role != auth.RoleAdmin {
		return auth.User{}, store.ErrAdminRequired
	}
	return user, nil
}

// Navette Pointage (multi-site monthly attendance matrix)
func (app *App) ListNavette(siteID, month string) ([]store.NavetteRow, error) {
	user, err := app.requireModule("attendance")
	if err != nil {
		return nil, err
	}
	if err := requireSiteScope(user, siteID); err != nil {
		return nil, err
	}
	return app.store.ListNavette(app.ctx, siteID, month)
}

// SaveNavetteEntry stores one attendance-sheet (état navette) cell: employee, day and code.
func (app *App) SaveNavetteEntry(entry store.NavetteEntry) error {
	user, err := app.requireModule("attendance")
	if err != nil {
		return err
	}
	if err := requireSiteScope(user, entry.SiteID); err != nil {
		return err
	}
	if err := app.requireEmployeeSite(user, entry.EmployeeID); err != nil {
		return err
	}
	if err := app.relayAllowStoredEmployee(relaysync.KindNavetteSave, entry.EmployeeID); err != nil {
		return err
	}
	release, err := app.relayEdit(relaysync.KindNavetteSave, entry.SiteID)
	defer release()
	if err != nil {
		return err
	}
	if err := app.store.SaveNavetteEntry(app.halfDayGateContext([]store.NavetteEntry{entry}), entry); err != nil {
		return err
	}
	app.relayEmitNavette(entry.Month, []store.NavetteEntry{entry})
	return nil
}

// Multi-Site & Live Sync over WireGuard
func (app *App) ListSites() ([]store.Site, error) {
	user, err := app.requireAuthenticated()
	if err != nil {
		return nil, err
	}
	sites, err := app.store.ListSites(app.ctx)
	if err != nil || allowedSites(user) == nil {
		return sites, err
	}
	visible := make([]store.Site, 0, len(sites))
	for _, site := range sites {
		if siteAllowed(user, site.ID) {
			visible = append(visible, site)
		}
	}
	return visible, nil
}

// SaveSite creates or updates a site (code SITE-xx, name, address, CNSS affiliation, RIB, colour, sync settings).
func (app *App) SaveSite(site store.Site) (store.Site, error) {
	return app.saveSite(site, nil)
}

// SaveSiteEdit saves a site edited in a form: only the fields changed in the
// form (versus base, the site as loaded) go over the current site.
func (app *App) SaveSiteEdit(base, site store.Site) (store.Site, error) {
	current, err := app.store.SiteByID(app.ctx, site.ID)
	if errors.Is(err, sql.ErrNoRows) || !strings.EqualFold(base.ID, site.ID) {
		return app.saveSite(site, nil) // a new site, or an unknown base
	}
	if err != nil {
		return store.Site{}, err
	}
	var merged store.Site
	edited, err := formEdit(base, site, current, &merged)
	if err != nil {
		return store.Site{}, err
	}
	return app.saveSite(merged, edited)
}

func (app *App) saveSite(site store.Site, edited []string) (store.Site, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.Site{}, err
	}
	if err := app.relayAllowSite(site.ID); err != nil {
		return store.Site{}, err
	}
	release, err := app.relayEdit(relaysync.KindSiteSave, site.ID)
	defer release()
	if err != nil {
		return store.Site{}, err
	}
	saved, err := app.store.SaveSite(app.ctx, site)
	if err == nil {
		app.relayEmitEdited(relaysync.KindSiteSave, saved.ID, siteData(saved), edited)
	}
	return saved, err
}

// DeleteSite deletes a site that has no employees left (SITE-01 cannot be deleted).
func (app *App) DeleteSite(id string) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	if err := app.relayAllow(relaysync.KindSiteDelete, id); err != nil {
		return err
	}
	if err := app.store.DeleteSite(app.ctx, id); err != nil {
		return err
	}
	app.relayEmit(relaysync.KindSiteDelete, id, relaysync.SiteDelete{ID: strings.ToUpper(strings.TrimSpace(id))})
	return nil
}

// SyncWithRemoteSite runs a sync exchange with another site of the group now.
func (app *App) SyncWithRemoteSite(siteID string) (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	site, err := app.store.SiteByID(app.ctx, siteID)
	if err != nil {
		return "", err
	}
	if !site.Enabled {
		return "", errors.New("ce site est désactivé")
	}
	if strings.TrimSpace(site.SyncEndpoint) == "" {
		return "", errors.New("adresse de synchronisation (WireGuard/LAN) manquante")
	}
	localSnap, err := app.store.ExportSyncSnapshot(app.ctx, "SITE-01")
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(localSnap)
	if err != nil {
		return "", err
	}
	endpoint := site.SyncEndpoint
	if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
		endpoint = "http://" + endpoint
	}
	if err := checkSyncTransport(endpoint, site.UseWireGuard); err != nil {
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: "+err.Error())
		return "", err
	}
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
	}
	if site.UseWireGuard && app.pointerManager != nil {
		transport.DialContext = app.pointerManager.DialContext
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(app.ctx, http.MethodPost, strings.TrimRight(endpoint, "/")+"/api/sync", bytes.NewReader(payload))
	if err != nil {
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: "+err.Error())
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if site.SyncToken != "" {
		req.Header.Set("Authorization", "Bearer "+site.SyncToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: "+err.Error())
		return "", fmt.Errorf("échec connexion site %s: %w", site.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: "+msg)
		return "", fmt.Errorf("réponse distante invalide (%s)", msg)
	}
	var remoteSnap store.SyncSnapshot
	if err := json.NewDecoder(resp.Body).Decode(&remoteSnap); err != nil {
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: décodage")
		return "", err
	}
	// The remote is only trusted as the site we called, whatever it claims.
	remoteSnap.OriginSiteID = site.ID
	applied, err := app.store.ApplySyncSnapshot(app.ctx, remoteSnap)
	if err != nil {
		app.store.RecordSiteSyncStatus(app.ctx, site.ID, "error: "+err.Error())
		return "", err
	}
	status := fmt.Sprintf("ok (%d enregistrements)", applied)
	app.store.RecordSiteSyncStatus(app.ctx, site.ID, status)
	return fmt.Sprintf("Synchronisation %s réussie : %d enregistrement(s) fusionné(s).", site.Name, applied), nil
}

// ExportLocalSyncSnapshot returns this installation's data as a multi-site sync snapshot.
func (app *App) ExportLocalSyncSnapshot() (store.SyncSnapshot, error) {
	if _, err := app.requireAdmin(); err != nil {
		return store.SyncSnapshot{}, err
	}
	return app.store.ExportSyncSnapshot(app.ctx, "SITE-01")
}

// ImportRemoteSyncSnapshot merges another site's sync snapshot into this installation.
func (app *App) ImportRemoteSyncSnapshot(snap store.SyncSnapshot) (int, error) {
	if _, err := app.requireAdmin(); err != nil {
		return 0, err
	}
	if err := app.snapshotBefore("import-site", "Avant import des données d'un site"); err != nil {
		return 0, err
	}
	return app.store.ApplySyncSnapshot(app.ctx, snap)
}

// Multi-user pause & module access control
func (app *App) SetUserPaused(id int64, paused bool) error {
	actor, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.mcpGuardUserTarget(id); err != nil {
		return err
	}
	if err := app.store.SetUserPaused(app.ctx, actor.ID, id, paused); err != nil {
		return err
	}
	if paused {
		app.revokeRememberedFor(id)
	}
	return app.afterUserChange(nil)
}

// SetUserPermissions sets the modules and sites a user may access.
func (app *App) SetUserPermissions(id int64, allowedModules, siteIDs []string) error {
	actor, err := app.requireAdmin()
	if err != nil {
		return err
	}
	if err := app.mcpGuardUserTarget(id); err != nil {
		return err
	}
	return app.afterUserChange(app.store.SetUserPermissions(app.ctx, actor.ID, id, allowedModules, siteIDs))
}

// EmployeeSaveResult is returned by the employee save bindings: the record as
// it was persisted (sanitized) and the non-blocking warnings to surface.
type EmployeeSaveResult struct {
	Employee payroll.Employee          `json:"employee"`
	Warnings []payroll.ValidationIssue `json:"warnings"`
}

// prepareEmployeeForSave applies the "warn, never block" save model: it
// sanitizes the free-text fields (control characters removed, over-length
// truncated), runs the save-time checks and returns the cleaned record plus the
// warnings to surface. period is "" for the master record. A non-nil error
// means an Error-severity issue remains and the save must be refused; the
// returned warnings always exclude the blocking issue.
func prepareEmployeeForSave(period string, employee payroll.Employee) (payroll.Employee, []payroll.ValidationIssue, error) {
	clean, warnings := payroll.Sanitize(employee)
	forCheck := clean
	forCheck.Period = period // the hire-date-vs-month check only; not persisted
	issues := append(warnings, payroll.ValidateForSave(forCheck)...)
	if blocking := payroll.BlockingIssues(issues); len(blocking) > 0 {
		return clean, nil, fmt.Errorf("%s: %s", blocking[0].Field, blocking[0].Message)
	}
	return clean, issues, nil
}

// normalizedSiteID is a site id as compared by the sync ("" = SITE-01).
func normalizedSiteID(site string) string {
	site = strings.ToUpper(strings.TrimSpace(site))
	if site == "" {
		return "SITE-01"
	}
	return site
}
