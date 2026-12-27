package main

//go:generate go run ./scripts/mcpgen

// Local MCP server (Paramètres › MCP).
//
// Off until an administrator switches it on. It listens on 127.0.0.1 only
// (Streamable HTTP, stateless, path /mcp) and every request carries an MCP
// key (Authorization: Bearer rxp_…) created by an administrator: scopes,
// site scope and expiry are checked on every call, and every call is written
// to mcp_audit (tool, outcome, short error; never arguments or data).
//
// Every exported *App function is a tool (snake_case name), classified in
// mcpMethodScopes below: read, write, manage, or excluded (login and
// passwords, MCP key management, updates, database rescue, window-only
// helpers). A call runs on an App view whose principal is the user signed in
// to the window, limited by the key (its sites): the app's own checks
// (requireAdmin, module and site checks, safety snapshots) apply exactly as
// in the window, and the window session is never touched. While nobody is
// signed in, every call is refused (mcp_guards.go). File dialogs are
// replaced by savePaths / openPaths, confined to the MCP exports / imports
// folders. Each key is rate limited (10/s, burst 30) and heavy tools run one
// call at a time.
//
// Two SQL tools complete it: sql_query (db.read, READ ONLY transaction) and
// sql_execute (db.write, one statement, snapshot first, no DDL, never the
// MCP or user tables). Keys limited to some sites cannot get SQL scopes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"crypto/tls"
	"io"
	"path/filepath"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/usererr"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type (
	saveDialogOptions = runtime.SaveDialogOptions
	openDialogOptions = runtime.OpenDialogOptions
)

type mcpMethodMeta struct {
	Params []string
	Doc    string
}

const (
	mcpExcluded = ""
	mcpRead     = store.MCPScopeRead
	mcpWrite    = store.MCPScopeWrite
	mcpManage   = store.MCPScopeManage
)

// mcpMethodScopes classifies EVERY exported *App method (TestMCPEveryMethodClassified).
// A new method must be added here; "" keeps it out of MCP.
var mcpMethodScopes = map[string]string{
	// Excluded: session, passwords, MCP keys, updates, rescue, window helpers.
	"AnswerSnapshotWarning": mcpExcluded, "ResetDatabaseToZero": mcpExcluded, "ChangeOwnPassword": mcpExcluded, "CreateInitialAdmin": mcpExcluded,
	"GetAuthState": mcpExcluded, "Login": mcpExcluded, "Logout": mcpExcluded, "ResetUserPassword": mcpExcluded,
	"LoginRemember": mcpExcluded, "ListRememberedSessions": mcpExcluded, "RevokeRememberedSession": mcpExcluded,
	"SetMyLanguage": mcpExcluded, "CheckForUpdates": mcpExcluded, "DismissUpdateNotice": mcpExcluded,
	"GetUpdateJournal": mcpExcluded, "GetUpdateStatus": mcpExcluded, "RestartToUpdate": mcpExcluded, "InstallWindowsUpdate": mcpExcluded,
	"SetSilentUpdates": mcpExcluded, "RepairDatabase": mcpExcluded, "RescueDatabaseFromSnapshot": mcpExcluded,
	"RetryStartup": mcpExcluded, "PickFiles": mcpExcluded, "TakeDroppedFiles": mcpExcluded, "RemoveLegacyDatabaseServices": mcpExcluded, "RequestSystemPermission": mcpExcluded,
	"ReportFrontendError": mcpExcluded, "TrackFeature": mcpExcluded, "TrackTiming": mcpExcluded,
	"DismissDatabaseNotice": mcpExcluded, "DismissUpgradeBackupNotice": mcpExcluded,
	"GetMCPStatus": mcpExcluded, "SetMCPServer": mcpExcluded, "ListMCPKeys": mcpExcluded, "CreateMCPKey": mcpExcluded,
	"RevokeMCPKey": mcpExcluded, "ListMCPAudit": mcpExcluded,
	"SetMCPHTTPS": mcpExcluded, "TrustMCPCertificate": mcpExcluded, "UntrustMCPCertificate": mcpExcluded, "ExportMCPCertificate": mcpExcluded,
	// Replaces the whole base (its users and passwords included) by any dump:
	// a crafted file would bring its own administrator. Window only.
	"RestoreDatabase": mcpExcluded,
	// Creates accounts or resets passwords on other sites and returns the
	// temporary password: like ResetUserPassword, never over MCP.
	"RelayUserCommand": mcpExcluded,
	// Owner key backup (passphrase-sealed sync identity): never over MCP.
	"RelayKeyBackupUpload": mcpExcluded, "RelayKeyBackupDelete": mcpExcluded, "RelayKeyBackupRestore": mcpExcluded,
	// Device trust and remote control (PROTOCOL.md V3.2–V3.3): an AI key can neither mark
	// devices verified, change the key rotation, nor turn on the e2e test mode.
	"RelaySetVerified": mcpExcluded, "RelaySetRotation": mcpExcluded, "RelaySetTestMode": mcpExcluded,

	// Read.
	"AttendanceProfiles": mcpRead, "CalculatePayroll": mcpRead, "CalculatePeriod": mcpRead, "CalculateQuinzainePeriod": mcpRead, "CheckDocumentTemplate": mcpRead, "ComputeSTC": mcpRead,
	"DefaultDocumentTemplate": mcpRead, "DefaultSageConfig": mcpRead, "GetSiteLetterheadLogos": mcpRead, "ExportNavetteCSV": mcpRead,
	"GetAnnualSummary": mcpRead, "GetAttendanceWorkPolicy": mcpRead, "GetCompanySettings": mcpRead, "GetCNSSExportSettings": mcpRead, "GetDashboard": mcpRead,
	"GetDatabaseNotice": mcpRead, "GetDatabaseStatus": mcpRead, "GetDataNotices": mcpRead, "GetEmployeeCumuls": mcpRead,
	"GetEmployeeNavette": mcpRead, "GetEmployeePhoto": mcpRead, "GetEmployeePhotoThumbs": mcpRead, "GetEmployeeTimeline": mcpRead, "GetLeaveBalance": mcpRead, "GetLetterhead": mcpRead, "GetLetterheadDesigner": mcpRead,
	"GetMatriculeNumbering": mcpRead, "GetMatriculeScheme": mcpRead, "GetPointerConnectivity": mcpRead,
	"GetPrinterState": mcpRead, "GetRestorableSnapshot": mcpRead, "GetSetupChecklist": mcpRead, "GetSiteIdentities": mcpRead, "GetSnapshotStatus": mcpRead,
	"GetStartupDiagnostic": mcpRead, "GetStartupStatus": mcpRead, "GetSystemPermissions": mcpRead,
	"GetTelemetrySettings": mcpRead, "GetUpgradeBackupNotice": mcpRead, "ListAttendanceDevices": mcpRead,
	"ListAttendanceHolidays": mcpRead, "ListAttendancePunchChanges": mcpRead, "ListAttendancePunches": mcpRead,
	"ListCrashReports": mcpRead, "ListDocumentPrinters": mcpRead, "ListDocumentTemplateHistory": mcpRead,
	"ListDocumentTemplates": mcpRead, "ListEmployeeLeaves": mcpRead, "ListEmployees": mcpRead, "ListNavette": mcpRead,
	"ListPeriodEmployees": mcpRead, "ListPeriods": mcpRead, "ListSignatureTemplates": mcpRead, "ListSites": mcpRead,
	"ListUsers": mcpRead, "NormalizeDocumentAsset": mcpRead, "RelayQuarantinedCount": mcpRead, "NormalizeLetterheadImage": mcpRead, "NormalizeLogo": mcpRead, "PeekMatricule": mcpRead, "PreviewMatriculeRenumber": mcpRead, "ResolvePeriodEmployeeID": mcpRead,
	"PreviewCrashReport": mcpRead, "PreviewExport": mcpRead, "PreviewHRDocument": mcpRead, "PreviewHRDocumentPDF": mcpRead,
	"PreviewLetterheadPDF": mcpRead, "RelayBackupList": mcpRead, "RelayMembers": mcpRead, "RelaySafetyNumber": mcpRead, "RelayStatus": mcpRead, "HourlyPayStatus": mcpRead,
	"RelayUserDirectory": mcpRead, "RenderHRDocumentPDF": mcpRead, "RenderLivrePDF": mcpRead, "RenderPayslipsPDF": mcpRead, "PreviewPayslip": mcpRead,
	"RenderTalentDocumentPDF": mcpRead, "PreviewTalentDocumentPDF": mcpRead, "ListTalents": mcpRead, "GetTalent": mcpRead,
	"TalentReport": mcpRead, "GetTalentOnboarding": mcpRead, "ListChangeLog": mcpRead,
	"SearchEmployees": mcpRead, "SuggestValues": mcpRead, "SummarizeAttendancePeriod": mcpRead,
	"TestAttendanceDevice": mcpRead, "TestPointerWireGuard": mcpRead, "ValidatePayroll": mcpRead,
	"ListAnnualReminders": mcpRead,

	// Write (create / update / compute; no month closing, export or delete).
	"AddEmployeesToPeriod": mcpWrite, "ApplyNavetteToPeriod": mcpWrite, "CreateEmployee": mcpWrite, "CreatePeriod": mcpWrite,
	"FillNavetteDefaults": mcpWrite, "GenerateHRDocument": mcpWrite, "ImportNavetteCSV": mcpWrite,
	"SaveTalent": mcpWrite, "SaveTalentOnboarding": mcpWrite, "UpgradeTalentToEmployee": mcpWrite,
	"LinkAttendanceEmployee": mcpWrite, "SaveAttendancePunch": mcpWrite,
	"SaveEmployee": mcpWrite, "SaveEmployeeEdit": mcpWrite, "SaveEmployeeLeave": mcpWrite, "SaveNavetteBulk": mcpWrite, "SaveNavetteEntry": mcpWrite,
	"SavePeriodEmployee": mcpWrite, "SaveSetupChecklist": mcpWrite, "SyncAttendanceDevice": mcpWrite, "TakeSnapshotNow": mcpWrite,

	// Manage (closing, exports and files, deletes, users, settings, backups, sync).
	"BackupDatabase": mcpManage, "ChooseBackupToRestore": mcpManage, "ClearCrashReports": mcpManage, "ClosePeriod": mcpManage,
	"CreateUser": mcpManage, "DeleteAttendanceHoliday": mcpManage, "DeleteAttendancePunch": mcpManage, "DeleteDocumentTemplate": mcpManage,
	"DeleteEmployee": mcpManage, "DeleteEmployeeLeave": mcpManage, "DeletePeriod": mcpManage,
	"DeleteTalent": mcpManage, "DeleteTalentOnboarding": mcpManage, "RemoveEmployeeFromPeriod": mcpManage,
	"DeleteSignatureTemplate": mcpManage, "DeleteSite": mcpManage, "DeleteUser": mcpManage, "ExportEmployeesCSV": mcpManage,
	"ExportLocalSyncSnapshot": mcpManage, "GenerateCNSSBDS": mcpManage, "GeneratePointerWireGuardIdentity": mcpManage,
	"GenerateSiteSyncToken": mcpManage, "ImportEmployeesCSV": mcpManage, "ImportEmployeesCSVToPeriod": mcpManage,
	"ImportRemoteSyncSnapshot": mcpManage, "LoadDemoData": mcpManage, "OpenNavetteCSVFile": mcpManage,
	"PrintHRDocument": mcpManage, "PrintLivre": mcpManage, "PrintPayslips": mcpManage, "PrintSignedDocument": mcpManage,
	"PrintTalentDocument": mcpManage, "SaveTalentDocumentPDF": mcpManage,
	"RelayBackupDelete": mcpManage, "RelayBackupRestore": mcpManage, "RelayBackupUpload": mcpManage,
	"RelayCreateGroup": mcpManage, "RelayIssueJoinToken": mcpManage, "RelayJoin": mcpManage, "RelayJoinPreview": mcpExcluded, "RelayReset": mcpManage,
	// Join by device ID: the window only (the poste's own device keys; an
	// owner checks the poste before authorising it).
	"RelayDeviceInfo": mcpExcluded, "RelayDeviceRequest": mcpExcluded, "RelayDeviceCheck": mcpExcluded,
	"RelayLookupDevice": mcpExcluded, "RelayNearbyDevices": mcpExcluded, "RelayAuthorizeDevice": mcpExcluded,
	"RelayRevokeDevice": mcpExcluded, "RelayAuthorizedDevices": mcpExcluded,
	"RelayRegrantMember": mcpManage, "RelayRevokeMember": mcpManage, "RelaySetDailyBackup": mcpManage, "RelaySetEnabled": mcpManage,
	"RelaySetOwnerOnlyAdmit": mcpManage, "ReopenPeriod": mcpManage,
	"ResetTelemetryID": mcpManage, "ResolveSyncConflict": mcpManage,
	"RestoreSnapshot": mcpManage, "SaveAllEmployeesExport": mcpManage, "SaveAnalyticsExport": mcpManage,
	"SaveAnnualSummary": mcpManage, "SaveMultiPeriodExport": mcpManage,
	"SaveAttendanceDevice": mcpManage, "DiscoverAttendanceDevices": mcpManage, "SaveAttendanceExport": mcpManage, "SaveAttendanceHoliday": mcpManage,
	"SaveAttendanceWorkPolicy": mcpManage, "SaveCompanySettings": mcpManage, "SaveCompanySettingsEdit": mcpManage, "SaveCNSSExportSettings": mcpManage, "SaveCNSSSituation": mcpManage, "SaveDocumentTemplate": mcpManage,
	"SaveExport": mcpManage, "SaveHRDocumentPDF": mcpManage, "SaveLetterhead": mcpManage, "SaveLetterheadEdit": mcpManage, "SaveLivrePDF": mcpManage,
	"SaveMatriculeScheme": mcpManage, "RenumberMatricules": mcpManage, "SaveNavetteCSVFile": mcpManage, "SavePayslipsPDF": mcpManage, "SaveSageConfigKit": mcpManage,
	"SavePointerConnectivity": mcpManage, "SaveSignatureTemplate": mcpManage, "SaveSignedDocument": mcpManage,
	"SaveSite": mcpManage, "SaveSiteEdit": mcpManage, "SaveSiteIdentity": mcpManage, "SaveSiteIdentityEdit": mcpManage, "SetSiteLogo": mcpManage, "SetEmployeePhoto": mcpManage, "SaveTelemetrySettings": mcpManage, "SaveTemplatePreviewPDF": mcpManage,
	"SendCrashReport": mcpManage, "SetDefaultPrinter": mcpManage, "SetSnapshotLimit": mcpManage,
	"MarkAnnualReminderDone": mcpManage, "SnoozeAnnualReminder": mcpManage,
	"SetUserEnabled": mcpManage, "SetUserPaused": mcpManage, "SetUserPermissions": mcpManage,
	"SyncWithRemoteSite": mcpManage, "VerifySiteSyncToken": mcpManage,
	// Employee documents (fiche collaborateur › Documents): read like the photo,
	// written like it; the download asks for a path (mcpFileMethods).
	"ListEmployeeDocuments": mcpRead, "GetEmployeeDocument": mcpRead,
	"UploadEmployeeDocument": mcpManage, "RenameEmployeeDocument": mcpManage, "DeleteEmployeeDocument": mcpManage,
	"SaveEmployeeDocumentFile": mcpManage,
}

// Methods that ask for a file in the window: over MCP the paths are given as
// savePaths / openPaths (used in order), inside the MCP exports / imports
// folders only (mcpConfinePath).
var mcpFileMethods = map[string]bool{
	"BackupDatabase": true, "ChooseBackupToRestore": true, "SaveNavetteCSVFile": true, "OpenNavetteCSVFile": true,
	"ExportEmployeesCSV": true, "SaveAnnualSummary": true, "ImportEmployeesCSV": true, "ImportEmployeesCSVToPeriod": true,
	"SaveExport": true, "SaveAllEmployeesExport": true, "GenerateCNSSBDS": true, "SaveAttendanceExport": true,
	"SaveSignedDocument": true, "SaveHRDocumentPDF": true, "SaveLivrePDF": true, "SavePayslipsPDF": true,
	"SaveTemplatePreviewPDF": true, "SaveMultiPeriodExport": true, "SaveAnalyticsExport": true,
	"SaveTalentDocumentPDF": true, "SaveSageConfigKit": true, "SaveEmployeeDocumentFile": true,
}

// mcpFilePlan: the paths an MCP call gives in place of the file dialogs.
type mcpFilePlan struct {
	mu   sync.Mutex
	save []string
	open []string
}

func (plan *mcpFilePlan) next(kind string) (string, error) {
	if plan == nil {
		return "", fmt.Errorf("cette fonction choisit un fichier : passez %sPaths (noms de fichiers du dossier MCP, voir mcp_whoami)", kind)
	}
	plan.mu.Lock()
	defer plan.mu.Unlock()
	list := &plan.save
	if kind == "open" {
		list = &plan.open
	}
	if len(*list) == 0 {
		return "", fmt.Errorf("cette fonction choisit un fichier : passez %sPaths (noms de fichiers du dossier MCP, voir mcp_whoami)", kind)
	}
	path := (*list)[0]
	*list = (*list)[1:]
	return path, nil
}

// saveFileDialog asks where to save: the window's dialog, or the path given by an MCP call.
func (app *App) saveFileDialog(options saveDialogOptions) (string, error) {
	if app.principal != nil {
		return app.files.next("save")
	}
	return saveFileDialog(app.ctx, options)
}

// openFileDialog asks which file to open: the window's dialog, or the path given by an MCP call.
func (app *App) openFileDialog(options openDialogOptions) (string, error) {
	if app.principal != nil {
		return app.files.next("open")
	}
	return openFileDialog(app.ctx, options)
}

// mcpToolName: ListEmployees -> list_employees.
func mcpToolName(method string) string {
	var out []rune
	runes := []rune(method)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			prevLower := i > 0 && unicode.IsLower(runes[i-1])
			if i > 0 && (prevLower || nextLower) {
				out = append(out, '_')
			}
			out = append(out, unicode.ToLower(r))
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

type mcpTool struct {
	method string
	scope  string
	tool   *mcp.Tool
}

var (
	mcpToolsOnce sync.Once
	mcpTools     []mcpTool
	mcpToolsErr  error
)

var mcpScopeLabel = map[string]string{
	mcpRead:   "lecture",
	mcpWrite:  "écriture",
	mcpManage: "gestion",
}

// buildMCPTools describes every classified method once (schemas from the Go types).
func buildMCPTools() ([]mcpTool, error) {
	mcpToolsOnce.Do(func() {
		appType := reflect.TypeOf(&App{})
		for i := range appType.NumMethod() {
			method := appType.Method(i)
			scope, ok := mcpMethodScopes[method.Name]
			if !ok || scope == mcpExcluded {
				continue
			}
			meta := mcpMethodInfo[method.Name]
			fn := method.Type // includes the receiver
			if fn.NumIn()-1 != len(meta.Params) {
				mcpToolsErr = fmt.Errorf("mcp: %s: %d paramètres, %d noms", method.Name, fn.NumIn()-1, len(meta.Params))
				return
			}
			properties := map[string]*jsonschema.Schema{}
			required := []string{}
			for p, name := range meta.Params {
				schema, err := jsonschema.ForType(fn.In(p+1), &jsonschema.ForOptions{IgnoreInvalidTypes: true})
				if err != nil {
					schema = &jsonschema.Schema{}
				}
				properties[name] = schema
				required = append(required, name)
			}
			if mcpFileMethods[method.Name] {
				properties["savePaths"] = &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Type: "string"},
					Description: "Fichiers à écrire, dans l'ordre, à la place de la fenêtre de choix : noms (ou chemins) dans le dossier MCP « exports » (voir mcp_whoami). Tout autre emplacement est refusé."}
				properties["openPaths"] = &jsonschema.Schema{Type: "array", Items: &jsonschema.Schema{Type: "string"},
					Description: "Fichiers à lire, dans l'ordre, à la place de la fenêtre de choix : noms (ou chemins) dans le dossier MCP « imports » (voir mcp_whoami). Tout autre emplacement est refusé."}
			}
			description := meta.Doc
			if description == "" {
				description = method.Name
			}
			description += " [portée : " + mcpScopeLabel[scope] + "]"
			mcpTools = append(mcpTools, mcpTool{method: method.Name, scope: scope, tool: &mcp.Tool{
				Name:        mcpToolName(method.Name),
				Description: description,
				InputSchema: &jsonschema.Schema{Type: "object", Properties: properties, Required: required},
			}})
		}
	})
	return mcpTools, mcpToolsErr
}

// mcpService runs the local listener.
type mcpService struct {
	app      *App
	mu       sync.Mutex
	server   *http.Server
	port     int
	startErr string
	https    bool // the running listener serves TLS only
	// certDir holds the local CA and server certificate (mcp_tls.go); empty
	// = <data folder>/mcp-tls. trust installs the CA for the current user;
	// nil refuses (tests inject a fake, only startMCP sets the real one).
	certDir string
	trust   mcpTrustStore
	certs   *mcpCerts
	// servers caches the MCP server of each key (its tool list depends only
	// on the key's id, scopes and sites): building one costs ~19 ms and
	// ~10 MB of allocations. The key itself is still verified on every
	// request (revocation, expiry).
	serversMu sync.Mutex
	servers   map[string]*mcp.Server
	// lastSQLSnapshot: when each key last took the sql_execute safety
	// snapshot. A burst of statements shares one snapshot (taken before the
	// first) instead of writing a full dump per statement.
	sqlSnapshotMu   sync.Mutex
	lastSQLSnapshot map[int64]time.Time
	// guardMu guards filesDir and limiter (never svc.mu: apply holds it
	// while the server shuts down and waits for running requests).
	guardMu sync.Mutex
	// filesDir holds the exports / imports folders of the file tools
	// (mcp_guards.go); empty = <data folder>/mcp-fichiers, set on first use.
	filesDir string
	// limiter: token bucket per key (nil = 10/s, burst 30).
	limiter *mcpRateLimiter
	// heavyBusy: heavy tools running now (one call at a time each).
	heavyMu   sync.Mutex
	heavyBusy map[string]bool
}

const mcpSQLSnapshotWindow = 10 * time.Minute

// needsSQLSnapshot reports whether this key's next write needs a new snapshot.
func (svc *mcpService) needsSQLSnapshot(keyID int64, now time.Time) bool {
	svc.sqlSnapshotMu.Lock()
	defer svc.sqlSnapshotMu.Unlock()
	last, ok := svc.lastSQLSnapshot[keyID]
	return !ok || now.Sub(last) >= mcpSQLSnapshotWindow
}

func (svc *mcpService) recordSQLSnapshot(keyID int64, now time.Time) {
	svc.sqlSnapshotMu.Lock()
	defer svc.sqlSnapshotMu.Unlock()
	if svc.lastSQLSnapshot == nil {
		svc.lastSQLSnapshot = map[int64]time.Time{}
	}
	svc.lastSQLSnapshot[keyID] = now
}

func mcpServerCacheKey(key store.MCPKey) string {
	return strconv.FormatInt(key.ID, 10) + "|" + strings.Join(key.Scopes, ",") + "|" + strings.Join(key.SiteIDs, ",") + "|" + key.Name
}

// cachedServerFor returns the key's MCP server, built once.
func (svc *mcpService) cachedServerFor(key store.MCPKey) *mcp.Server {
	cacheKey := mcpServerCacheKey(key)
	svc.serversMu.Lock()
	defer svc.serversMu.Unlock()
	if server, ok := svc.servers[cacheKey]; ok {
		return server
	}
	if svc.servers == nil || len(svc.servers) > 64 {
		svc.servers = map[string]*mcp.Server{}
	}
	server := svc.serverFor(key)
	svc.servers[cacheKey] = server
	return server
}

type mcpKeyContext struct{}

// MCPStatus is shown in Paramètres › MCP.
type MCPStatus struct {
	Enabled    bool     `json:"enabled"`
	Running    bool     `json:"running"`
	Port       int      `json:"port"`
	URL        string   `json:"url"`
	Error      string   `json:"error"`
	ExePath    string   `json:"exePath"`
	ActiveKeys int      `json:"activeKeys"`
	Scopes     []string `json:"scopes"`
	ToolCount  int      `json:"toolCount"`
	// HTTPS: the saved switch; the certificate fields are filled once the
	// local CA exists (CertTrusted: the OS accepts the server certificate).
	HTTPS       bool   `json:"https"`
	CAPath      string `json:"caPath"`
	CertTrusted bool   `json:"certTrusted"`
	CertExpires string `json:"certExpires"`
}

func mcpURL(port int) string { return "http://127.0.0.1:" + strconv.Itoa(port) + "/mcp" }

// mcpServerURL: https (IP SAN 127.0.0.1 of the server certificate) or http.
func mcpServerURL(port int, https bool) string {
	if https {
		return "https://127.0.0.1:" + strconv.Itoa(port) + "/mcp"
	}
	return mcpURL(port)
}

// startMCP applies the saved switch (after the database opened).
func (app *App) startMCP(ctx context.Context) {
	if app.mcp == nil { // tests build App without NewApp
		app.mcp = &mcpService{app: &App{appCore: app.appCore}}
	}
	app.mcp.mu.Lock()
	if app.mcp.trust == nil {
		app.mcp.trust = systemTrustStore{}
	}
	if app.mcp.certDir == "" {
		if dir, err := appDataDir(); err == nil && dir != "" {
			app.mcp.certDir = filepath.Join(dir, mcpTLSDirName)
		}
	}
	app.mcp.mu.Unlock()
	settings, err := app.store.GetMCPServerSettings(ctx)
	if err != nil {
		log.Printf("mcp: réglages illisibles: %v", err)
		return
	}
	app.mcp.apply(settings)
}

// certificates returns the installation's certificates, loaded (and made
// the first time) on demand. Without a folder, HTTPS is unavailable.
func (svc *mcpService) certificatesLocked() (*mcpCerts, error) {
	if svc.certDir == "" {
		return nil, errors.New("HTTPS indisponible : dossier des certificats inconnu")
	}
	if svc.certs == nil || svc.certs.dir != svc.certDir {
		svc.certs = newMCPCerts(svc.certDir, nil)
	}
	if err := svc.certs.ensure(); err != nil {
		return nil, err
	}
	return svc.certs, nil
}

func (app *App) stopMCP() {
	if app.mcp != nil {
		app.mcp.apply(store.MCPServerSettings{})
	}
}

func (svc *mcpService) apply(settings store.MCPServerSettings) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	if svc.server != nil && (!settings.Enabled || settings.Port != svc.port || settings.HTTPS != svc.https) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = svc.server.Shutdown(ctx)
		cancel()
		svc.server = nil
	}
	svc.startErr = ""
	if !settings.Enabled || svc.server != nil {
		return
	}
	if _, err := buildMCPTools(); err != nil {
		svc.startErr = err.Error()
		return
	}
	var certs *mcpCerts
	if settings.HTTPS {
		var err error
		if certs, err = svc.certificatesLocked(); err != nil {
			// No silent fallback to plain HTTP.
			svc.startErr = "HTTPS : " + err.Error()
			return
		}
	}
	// IPv4 loopback only: the URL given to clients is 127.0.0.1.
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(settings.Port))
	if err != nil {
		svc.startErr = fmt.Sprintf("le port %d est déjà utilisé ou indisponible (%v)", settings.Port, err)
		return
	}
	if certs != nil {
		// TLS only: a plain HTTP request gets « 400 Client sent an HTTP request to an HTTPS server ».
		listener = tls.NewListener(listener, certs.tlsConfig())
	}
	svc.port, svc.https = settings.Port, settings.HTTPS
	svc.server = &http.Server{
		Handler:           svc.handler(settings.Port),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second, // the body (limited to 4 MiB by the MCP handler)
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
		// No WriteTimeout: a tool (e2e_step, PDF rendering) may run up to 120 s.
		ErrorLog: log.New(io.Discard, "", 0), // TLS handshake noise from port scans
	}
	go func(server *http.Server) {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("mcp: %v", err)
		}
	}(svc.server)
}

func (svc *mcpService) status() (running bool, port int, errText string) {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	return svc.server != nil, svc.port, svc.startErr
}

// handler: loopback Host only, no browser Origin, a valid key, then MCP.
func (svc *mcpService) handler(port int) http.Handler {
	hosts := map[string]bool{"127.0.0.1:" + strconv.Itoa(port): true, "localhost:" + strconv.Itoa(port): true}
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		key, _ := r.Context().Value(mcpKeyContext{}).(store.MCPKey)
		return svc.cachedServerFor(key)
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		// DNS rebinding and browser pages: refuse anything but a local client.
		if !hosts[r.Host] {
			http.Error(w, "hôte refusé", http.StatusForbidden)
			return
		}
		// Any Origin, "null" included (sandboxed frames, file:// pages): browsers only.
		if _, browser := r.Header["Origin"]; browser {
			http.Error(w, "origine refusée", http.StatusForbidden)
			return
		}
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="radex-paie"`)
			http.Error(w, "clé MCP requise (Authorization: Bearer rxp_…)", http.StatusUnauthorized)
			return
		}
		st, err := svc.app.liveStore()
		if err != nil {
			http.Error(w, usererr.Message(err), http.StatusServiceUnavailable)
			return
		}
		key, err := st.VerifyMCPKey(r.Context(), strings.TrimSpace(secret), time.Now())
		if errors.Is(err, store.ErrMCPKeyInvalid) || errors.Is(err, store.ErrMCPKeyRevoked) || errors.Is(err, store.ErrMCPKeyExpired) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="radex-paie", error="invalid_token"`)
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		if err != nil {
			log.Printf("mcp: vérification de clé: %v", err)
			http.Error(w, "base locale indisponible, réessayez", http.StatusServiceUnavailable)
			return
		}
		// Every tool (SQL and e2e included) needs the key's creator to still
		// be an enabled, unpaused administrator.
		if err := svc.creatorActive(key); err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if ok, wait := svc.rateLimiter().allow(key.ID); !ok {
			writeMCPRateLimited(w, wait)
			return
		}
		mcpHandler.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), mcpKeyContext{}, key)))
	})
	return mux
}

// liveStore returns the open database (nil while it restarts).
func (app *App) liveStore() (*store.Store, error) {
	app.dbMu.RLock()
	current := app.store
	app.dbMu.RUnlock()
	if current == nil {
		if err := app.ready(); err != nil {
			return nil, err
		}
		return nil, errors.New("la base locale n'est pas prête")
	}
	return current, nil
}

// serverFor builds the tool list of one key (stateless: per request).
func (svc *mcpService) serverFor(key store.MCPKey) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "radex-paie", Title: "Radex Paie & RH", Version: version}, &mcp.ServerOptions{
		Instructions: "Radex Paie & RH (paie marocaine). Montants en centimes entiers (MAD × 100), périodes au format AAAA-MM, " +
			"sites SITE-01… Les fonctions vérifient les droits et les formats marocains (ICE, CNSS, RIB, CIN). " +
			"Commencez par mcp_whoami puis list_sites, list_periods, get_company_settings.",
	})
	tools, _ := buildMCPTools()
	for _, entry := range tools {
		if !key.HasScope(entry.scope) {
			continue
		}
		entry := entry
		server.AddTool(entry.tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return svc.audit(ctx, key, entry.tool.Name, func() (any, error) {
				return svc.callTool(key, entry.method, req.Params.Arguments)
			})
		})
	}
	server.AddTool(&mcp.Tool{Name: "mcp_whoami", Description: "Nom, permissions et sites de la clé MCP utilisée.",
		InputSchema: &jsonschema.Schema{Type: "object"}}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return svc.audit(ctx, key, "mcp_whoami", func() (any, error) {
			view, err := svc.sessionView(key, nil)
			if err != nil {
				return nil, err
			}
			exports, imports, err := svc.fileFolders()
			if err != nil {
				exports, imports = "", ""
			}
			return map[string]any{"name": key.Name, "scopes": key.Scopes, "siteIds": key.SiteIDs, "expiresAt": key.ExpiresAt,
				"user": view.principal.Username, "role": view.principal.Role, "userSiteIds": view.principal.SiteIDs,
				"exportsDir": exports, "importsDir": imports,
				"note": "Les appels s'exécutent au nom du compte connecté dans la fenêtre de l'application (refusés si personne n'est connecté). " +
					"siteIds vide = tous les sites ; une clé limitée à des sites n'a pas les fonctions réservées aux administrateurs. " +
					"Les fichiers (savePaths / openPaths) sont écrits dans exportsDir et lus dans importsDir uniquement."}, nil
		})
	})
	if key.HasScope(mcpWrite) && len(key.SiteIDs) == 0 {
		// e2e coordination (PROTOCOL.md V3.3): runs tools on other devices
		// without this key's site limits, so all-sites keys only.
		svc.addE2ETools(server, key)
	}
	if key.HasScope(store.MCPScopeSQLRead) && len(key.SiteIDs) == 0 {
		server.AddTool(&mcp.Tool{Name: "sql_query", Description: "Requête SQL en lecture seule sur la base PostgreSQL de l'application " +
			"(transaction READ ONLY, 30 s, 500 lignes par défaut). Paramètres $1, $2… via args. [portée : db.read]",
			InputSchema: sqlSchema(true)}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return svc.audit(ctx, key, "sql_query", func() (any, error) {
				var in sqlInput
				if err := json.Unmarshal(orEmpty(req.Params.Arguments), &in); err != nil {
					return nil, err
				}
				st, err := svc.app.liveStore()
				if err != nil {
					return nil, err
				}
				return st.MCPQuery(ctx, in.SQL, in.Args, in.MaxRows)
			})
		})
	}
	if key.HasScope(store.MCPScopeSQLWrite) && len(key.SiteIDs) == 0 {
		server.AddTool(&mcp.Tool{Name: "sql_execute", Description: "Une instruction INSERT / UPDATE / DELETE (avec RETURNING si besoin) " +
			"dans sa propre transaction, après un snapshot de sécurité. Refusé : DDL, tables mcp_*, users, app_settings, paie_schema, catalogues pg_. " +
			"Préférez les fonctions de l'application, qui valident les données. [portée : db.write]",
			InputSchema: sqlSchema(false)}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return svc.audit(ctx, key, "sql_execute", func() (any, error) {
				var in sqlInput
				if err := json.Unmarshal(orEmpty(req.Params.Arguments), &in); err != nil {
					return nil, err
				}
				if err := store.CheckMCPWriteSQL(in.SQL); err != nil {
					return nil, err
				}
				view, err := svc.view(key, nil)
				if err != nil {
					return nil, err
				}
				if now := time.Now(); svc.needsSQLSnapshot(key.ID, now) {
					if err := view.snapshotBefore("mcp-sql", "Écriture SQL via MCP ("+key.Name+")"); err != nil {
						return nil, err
					}
					svc.recordSQLSnapshot(key.ID, now)
				}
				st, err := svc.app.liveStore()
				if err != nil {
					return nil, err
				}
				return st.MCPExecute(ctx, in.SQL, in.Args)
			})
		})
	}
	return server
}

type sqlInput struct {
	SQL     string `json:"sql"`
	Args    []any  `json:"args"`
	MaxRows int    `json:"maxRows"`
}

func sqlSchema(withMax bool) *jsonschema.Schema {
	properties := map[string]*jsonschema.Schema{
		"sql":  {Type: "string", Description: "Une instruction SQL (PostgreSQL)."},
		"args": {Type: "array", Description: "Valeurs des paramètres $1, $2…", Items: &jsonschema.Schema{}},
	}
	if withMax {
		properties["maxRows"] = &jsonschema.Schema{Type: "integer", Description: "Lignes maximum (défaut 500, max 5000)."}
	}
	return &jsonschema.Schema{Type: "object", Properties: properties, Required: []string{"sql"}}
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}

var errMCPCreatorInactive = errors.New("clé MCP inutilisable : l'administrateur qui l'a créée n'est plus actif")

// creatorActive refuses a key whose creator is no longer an active administrator.
func (svc *mcpService) creatorActive(key store.MCPKey) error {
	st, err := svc.app.liveStore()
	if err != nil {
		return err
	}
	creator, err := st.GetUser(svc.app.ctx, key.CreatedBy)
	if err != nil || !creator.Enabled || creator.Paused || creator.Role != auth.RoleAdmin {
		return errMCPCreatorInactive
	}
	return nil
}

// view is the App of an e2e test step (mcp_e2e.go, test mode turned on by
// an administrator) and of the sql_execute snapshot: the key creator's
// identity over the shared core. Tools of MCP clients use sessionView (the
// user signed in to the window).
func (svc *mcpService) view(key store.MCPKey, files *mcpFilePlan) (*App, error) {
	st, err := svc.app.liveStore()
	if err != nil {
		return nil, err
	}
	creator, err := st.GetUser(svc.app.ctx, key.CreatedBy)
	if err != nil || !creator.Enabled || creator.Paused || creator.Role != auth.RoleAdmin {
		return nil, errMCPCreatorInactive
	}
	principal := auth.User{
		ID:          creator.ID,
		Username:    creator.Username,
		DisplayName: creator.DisplayName + " · MCP " + key.Name,
		Role:        auth.RoleAdmin,
		Enabled:     true,
		Language:    creator.Language,
	}
	if len(key.SiteIDs) > 0 {
		// A site-limited key works like a payroll manager of those sites.
		principal.Role = auth.RoleManager
		principal.SiteIDs = append([]string(nil), key.SiteIDs...)
	}
	return &App{appCore: svc.app.appCore, principal: &principal, files: files}, nil
}

// callMethod runs an e2e test step (as the administrator who turned test mode on).
func (svc *mcpService) callMethod(key store.MCPKey, name string, raw json.RawMessage) (any, error) {
	return svc.invoke(name, raw, func(files *mcpFilePlan) (*App, error) { return svc.view(key, files) })
}

// callTool runs a tool of an MCP client, as the user signed in to the window.
func (svc *mcpService) callTool(key store.MCPKey, name string, raw json.RawMessage) (any, error) {
	return svc.invoke(name, raw, func(files *mcpFilePlan) (*App, error) { return svc.sessionView(key, files) })
}

func (svc *mcpService) invoke(name string, raw json.RawMessage, viewFor func(*mcpFilePlan) (*App, error)) (result any, err error) {
	var args map[string]json.RawMessage
	if err := json.Unmarshal(orEmpty(raw), &args); err != nil {
		return nil, fmt.Errorf("arguments JSON invalides: %w", err)
	}
	var files *mcpFilePlan
	if mcpFileMethods[name] {
		files = &mcpFilePlan{}
		for _, field := range []struct {
			name string
			list *[]string
		}{{"savePaths", &files.save}, {"openPaths", &files.open}} {
			if value, ok := args[field.name]; ok {
				if err := json.Unmarshal(value, field.list); err != nil {
					return nil, fmt.Errorf("%s: liste de chemins attendue", field.name)
				}
			}
		}
		if err := svc.confine(files); err != nil {
			return nil, err
		}
	}
	view, err := viewFor(files)
	if err != nil {
		return nil, err
	}
	method := reflect.ValueOf(view).MethodByName(name)
	if !method.IsValid() {
		return nil, fmt.Errorf("fonction inconnue: %s", name)
	}
	meta := mcpMethodInfo[name]
	fn := method.Type()
	in := make([]reflect.Value, fn.NumIn())
	for i := range in {
		value := reflect.New(fn.In(i))
		if rawArg, ok := args[meta.Params[i]]; ok && len(rawArg) > 0 && string(rawArg) != "null" {
			if err := json.Unmarshal(rawArg, value.Interface()); err != nil {
				return nil, fmt.Errorf("%s: %w", meta.Params[i], err)
			}
		}
		in[i] = value.Elem()
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("mcp: %s: erreur interne", name) // the panic value may carry data
			result, err = nil, errors.New("erreur interne de l'application")
		}
	}()
	out := method.Call(in)
	errorType := reflect.TypeFor[error]()
	values := []any{}
	for _, value := range out {
		if value.Type() == errorType {
			if !value.IsNil() {
				return nil, value.Interface().(error)
			}
			continue
		}
		values = append(values, value.Interface())
	}
	switch len(values) {
	case 0:
		return map[string]any{"ok": true}, nil
	case 1:
		return values[0], nil
	}
	return values, nil
}

// Secrets never leave through MCP, whatever the function returns. A sync
// group invitation ("token" of relay_issue_join_token) is not one of them:
// handing it out is that tool's purpose (manage scope).
var mcpSecretKeys = map[string]bool{"password": true, "passwordhash": true, "synctoken": true, "secret": true,
	"privatekey": true, "clientsecret": true, "apikey": true, "keyhash": true, "seeds": true}

func scrubSecrets(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for key, inner := range v {
			if mcpSecretKeys[strings.ToLower(key)] {
				delete(v, key)
				continue
			}
			v[key] = scrubSecrets(inner)
		}
	case []any:
		for i := range v {
			v[i] = scrubSecrets(v[i])
		}
	}
	return value
}

// mcpAuditDetail: the journal keeps metadata only. A PostgreSQL error from
// the SQL tools quotes row values (« Key (cin)=(…) »), so only its code is kept.
func mcpAuditDetail(tool string, err error) string {
	if tool == "sql_query" || tool == "sql_execute" {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return "SQLSTATE " + pgErr.Code
		}
	}
	return usererr.Message(err)
}

// audit runs a tool, writes the audit row and shapes the MCP result.
func (svc *mcpService) audit(ctx context.Context, key store.MCPKey, tool string, run func() (any, error)) (*mcp.CallToolResult, error) {
	started := time.Now()
	value, err := svc.guardedRun(tool, run)
	entry := store.MCPAuditEntry{KeyID: key.ID, KeyName: key.Name, Tool: tool, OK: err == nil, DurationMs: time.Since(started).Milliseconds()}
	if err != nil {
		entry.Detail = mcpAuditDetail(tool, err)
	}
	if st, storeErr := svc.app.liveStore(); storeErr == nil {
		if auditErr := st.AppendMCPAudit(context.WithoutCancel(ctx), entry); auditErr != nil {
			log.Printf("mcp: journal: %v", auditErr)
		}
	}
	if err != nil {
		return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: usererr.Message(err)}}}, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var generic any
	if err := json.Unmarshal(encoded, &generic); err != nil {
		return nil, err
	}
	clean, err := json.Marshal(scrubSecrets(generic))
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(clean)}}}, nil
}

// guardedRun: nobody signed in to the window refuses; a heavy tool already
// running refuses.
func (svc *mcpService) guardedRun(tool string, run func() (any, error)) (any, error) {
	if err := svc.checkSession(tool); err != nil {
		return nil, err
	}
	release, err := svc.startHeavy(tool)
	if err != nil {
		return nil, err
	}
	defer release()
	return run()
}
