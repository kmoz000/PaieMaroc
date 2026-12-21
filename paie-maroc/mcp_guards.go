package main

// MCP hardening (mcp_server.go):
//
//   - every tool call runs as the user signed in to the window: while nobody
//     is signed in, calls are refused (the keys stay valid);
//   - administrator accounts are never created or changed over MCP;
//   - file paths are confined to the MCP exports / imports folders;
//   - a token bucket per key, and one call at a time per heavy tool.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// ---------------------------------------------------------------- session

var errMCPNoSession = errors.New("aucune session ouverte dans Radex Paie & RH : connectez-vous dans la fenêtre de l'application pour utiliser MCP (la clé reste valide)")

var errMCPAdminSession = errors.New("cet outil MCP demande qu'un administrateur soit connecté dans la fenêtre de l'application")

// sessionUser is the user signed in to the window (never restored from a
// remembered token here: only the window does that).
func (svc *mcpService) sessionUser() (auth.User, error) {
	if _, err := svc.app.liveStore(); err != nil {
		return auth.User{}, err
	}
	window := &App{appCore: svc.app.appCore}
	if !window.sessionStillOpen() {
		return auth.User{}, errMCPNoSession
	}
	user, err := window.currentUser()
	if err != nil {
		if !window.sessionStillOpen() { // closed meanwhile (paused, disabled, deleted)
			return auth.User{}, errMCPNoSession
		}
		return auth.User{}, err // database unavailable: not a logout
	}
	if user.MustChangePassword {
		return auth.User{}, errMustChangePassword
	}
	return user, nil
}

// mcpPrincipal: the signed-in user seen through the key (its sites limit
// the user's, never widen them).
func mcpPrincipal(key store.MCPKey, user auth.User) (auth.User, error) {
	principal := user
	principal.AllowedModules = append([]string(nil), user.AllowedModules...)
	principal.SiteIDs = append([]string(nil), user.SiteIDs...)
	principal.DisplayName = user.DisplayName + " · MCP " + key.Name
	if len(key.SiteIDs) == 0 {
		return principal, nil
	}
	sites := append([]string(nil), key.SiteIDs...)
	if userSites := allowedSites(user); userSites != nil {
		sites = sites[:0]
		for _, site := range key.SiteIDs {
			for _, own := range userSites {
				if site == own {
					sites = append(sites, site)
					break
				}
			}
		}
	}
	if len(sites) == 0 {
		return auth.User{}, errors.New("aucun site commun entre la clé MCP et le compte connecté dans l'application")
	}
	if principal.Role == auth.RoleAdmin {
		// A site-limited key works like a payroll manager of those sites.
		principal.Role = auth.RoleManager
		principal.AllowedModules = nil
	}
	principal.SiteIDs = sites
	return principal, nil
}

// sessionView is the App of one MCP call: the signed-in user through the key.
func (svc *mcpService) sessionView(key store.MCPKey, files *mcpFilePlan) (*App, error) {
	if err := svc.creatorActive(key); err != nil {
		return nil, err
	}
	user, err := svc.sessionUser()
	if err != nil {
		return nil, err
	}
	principal, err := mcpPrincipal(key, user)
	if err != nil {
		return nil, err
	}
	return &App{appCore: svc.app.appCore, principal: &principal, files: files}, nil
}

// mcpAdminSessionTools bypass the per-user checks of the app (SQL on the
// whole base, steps on other devices): an administrator must be signed in.
func mcpAdminSessionTool(tool string) bool {
	return tool == "sql_query" || tool == "sql_execute" || strings.HasPrefix(tool, "e2e_")
}

// checkSession refuses a call while nobody is signed in to the window.
func (svc *mcpService) checkSession(tool string) error {
	user, err := svc.sessionUser()
	if err != nil {
		return err
	}
	if mcpAdminSessionTool(tool) && user.Role != auth.RoleAdmin {
		return errMCPAdminSession
	}
	return nil
}

// ---------------------------------------------------------------- admin accounts

var errMCPAdminAccount = errors.New("refusé via MCP : créer un administrateur ou modifier un compte administrateur (rôle, mot de passe, pause, activation, droits, suppression) se fait uniquement dans la fenêtre de l'application")

// mcpGuardNewUser: over MCP, only payroll managers can be created.
func (app *App) mcpGuardNewUser(input auth.CreateInput) error {
	if app.principal != nil && input.Role != auth.RoleManager {
		return errMCPAdminAccount
	}
	return nil
}

// mcpGuardUserTarget: over MCP, an administrator account is never changed.
// The target is read first; any read error refuses.
func (app *App) mcpGuardUserTarget(id int64) error {
	if app.principal == nil {
		return nil
	}
	target, err := app.store.GetUser(app.ctx, id)
	if err != nil {
		return err
	}
	if target.Role == auth.RoleAdmin {
		return errMCPAdminAccount
	}
	return nil
}

// ---------------------------------------------------------------- files

const (
	mcpFilesDirName  = "mcp-fichiers"
	mcpExportsFolder = "exports"
	mcpImportsFolder = "imports"
)

// fileFolders returns the folders MCP file tools may use: savePaths in
// exports, openPaths in imports (created on demand).
func (svc *mcpService) fileFolders() (exports, imports string, err error) {
	svc.guardMu.Lock()
	if svc.filesDir == "" {
		if dir, dirErr := appDataDir(); dirErr == nil && dir != "" {
			svc.filesDir = filepath.Join(dir, mcpFilesDirName)
		}
	}
	root := svc.filesDir
	svc.guardMu.Unlock()
	if root == "" {
		return "", "", errors.New("fichiers MCP indisponibles : dossier de l'application inconnu")
	}
	exports, imports = filepath.Join(root, mcpExportsFolder), filepath.Join(root, mcpImportsFolder)
	for _, dir := range []string{exports, imports} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", "", fmt.Errorf("dossier MCP %s: %w", filepath.Base(dir), err)
		}
	}
	return exports, imports, nil
}

func errMCPPathOutside(folder string) error {
	return fmt.Errorf("chemin refusé : via MCP, les fichiers sont lus et écrits uniquement dans le dossier %s (voir mcp_whoami)", folder)
}

// mcpConfinePath resolves a file name (or a path) inside root: no "..",
// no symbolic link (folder or file) leading out, no link as the file itself.
func mcpConfinePath(root, given string) (string, error) {
	outside := errMCPPathOutside(root)
	given = strings.TrimSpace(given)
	if given == "" || strings.ContainsRune(given, 0) {
		return "", errors.New("chemin de fichier vide ou invalide")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", outside
	}
	path := given
	if !filepath.IsAbs(path) {
		if filepath.VolumeName(path) != "" || strings.HasPrefix(path, `\`) || strings.HasPrefix(path, "/") {
			return "", outside
		}
		path = filepath.Join(realRoot, path)
	}
	path = filepath.Clean(path)
	name := filepath.Base(path)
	if name == "." || name == ".." || name == string(filepath.Separator) || strings.ContainsRune(name, ':') {
		return "", outside // ":" also refuses NTFS alternate streams
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", outside
	}
	full := filepath.Join(parent, name)
	rel, err := filepath.Rel(realRoot, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", outside
	}
	if info, err := os.Lstat(full); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() || !info.Mode().IsRegular() {
			return "", outside
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", outside
	}
	return full, nil
}

// confine checks every path of the plan before the method runs.
func (svc *mcpService) confine(plan *mcpFilePlan) error {
	if plan == nil || len(plan.save)+len(plan.open) == 0 {
		return nil
	}
	exports, imports, err := svc.fileFolders()
	if err != nil {
		return err
	}
	for _, list := range []struct {
		root  string
		paths []string
	}{{exports, plan.save}, {imports, plan.open}} {
		for i, given := range list.paths {
			resolved, err := mcpConfinePath(list.root, given)
			if err != nil {
				return err
			}
			list.paths[i] = resolved
		}
	}
	return nil
}

// ---------------------------------------------------------------- rate limit

const (
	mcpRatePerSecond = 10
	mcpRateBurst     = 30
)

type mcpBucket struct {
	tokens float64
	last   time.Time
}

// mcpRateLimiter: one token bucket per key.
type mcpRateLimiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	now     func() time.Time
	buckets map[int64]*mcpBucket
}

func newMCPRateLimiter(rate, burst float64) *mcpRateLimiter {
	return &mcpRateLimiter{rate: rate, burst: burst, now: time.Now, buckets: map[int64]*mcpBucket{}}
}

// allow takes one token of the key, or says how long to wait for one.
func (limiter *mcpRateLimiter) allow(keyID int64) (bool, time.Duration) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := limiter.now()
	bucket, ok := limiter.buckets[keyID]
	if !ok {
		if len(limiter.buckets) >= 1024 { // keys are few; never grows unbounded
			limiter.buckets = map[int64]*mcpBucket{}
		}
		bucket = &mcpBucket{tokens: limiter.burst, last: now}
		limiter.buckets[keyID] = bucket
	}
	if elapsed := now.Sub(bucket.last).Seconds(); elapsed > 0 {
		bucket.tokens = math.Min(limiter.burst, bucket.tokens+elapsed*limiter.rate)
	}
	bucket.last = now
	if bucket.tokens >= 1 {
		bucket.tokens--
		return true, 0
	}
	wait := time.Duration((1 - bucket.tokens) / limiter.rate * float64(time.Second))
	return false, wait
}

func (svc *mcpService) rateLimiter() *mcpRateLimiter {
	svc.guardMu.Lock()
	defer svc.guardMu.Unlock()
	if svc.limiter == nil {
		svc.limiter = newMCPRateLimiter(mcpRatePerSecond, mcpRateBurst)
	}
	return svc.limiter
}

// writeMCPRateLimited answers 429 with a JSON-RPC error body.
func writeMCPRateLimited(w http.ResponseWriter, wait time.Duration) {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{
		"code": -32029, "message": "trop de requêtes pour cette clé MCP (10 par seconde, rafale de 30) : réessayez dans " + strconv.Itoa(seconds) + " s"}})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write(body)
}

// ---------------------------------------------------------------- heavy tools

// Heavy tools run one call at a time (whatever the key): PDF rendering,
// exports, imports, snapshots, payroll of a whole period, SQL.
var mcpHeavyMethods = []string{
	"BackupDatabase", "RestoreSnapshot", "TakeSnapshotNow", "CalculatePeriod", "CalculateQuinzainePeriod", "ValidatePayroll",
	"GetAnnualSummary", "GetDashboard", "RenderHRDocumentPDF", "RenderLivrePDF", "RenderPayslipsPDF", "RenderTalentDocumentPDF",
	"PreviewHRDocumentPDF", "PreviewLetterheadPDF", "PreviewTalentDocumentPDF", "SaveLivrePDF", "SavePayslipsPDF", "SaveHRDocumentPDF",
	"SaveTalentDocumentPDF", "SaveTemplatePreviewPDF", "SaveExport", "SaveAllEmployeesExport", "SaveMultiPeriodExport",
	"SaveAnalyticsExport", "SaveAnnualSummary", "SaveAttendanceExport", "GenerateCNSSBDS", "ExportEmployeesCSV",
	"ImportEmployeesCSV", "ImportEmployeesCSVToPeriod", "LoadDemoData", "SyncAttendanceDevice", "DiscoverAttendanceDevices",
	"SyncWithRemoteSite", "ExportLocalSyncSnapshot", "ImportRemoteSyncSnapshot", "RelayBackupUpload", "RelayBackupRestore",
}

var mcpHeavyTools = func() map[string]bool {
	tools := map[string]bool{"sql_query": true, "sql_execute": true}
	for _, method := range mcpHeavyMethods {
		tools[mcpToolName(method)] = true
	}
	return tools
}()

// startHeavy reserves a heavy tool; the returned func releases it.
func (svc *mcpService) startHeavy(tool string) (func(), error) {
	if !mcpHeavyTools[tool] {
		return func() {}, nil
	}
	svc.heavyMu.Lock()
	defer svc.heavyMu.Unlock()
	if svc.heavyBusy[tool] {
		return nil, fmt.Errorf("%s est déjà en cours : attendez la fin de l'appel précédent", tool)
	}
	if svc.heavyBusy == nil {
		svc.heavyBusy = map[string]bool{}
	}
	svc.heavyBusy[tool] = true
	return func() {
		svc.heavyMu.Lock()
		delete(svc.heavyBusy, tool)
		svc.heavyMu.Unlock()
	}, nil
}
