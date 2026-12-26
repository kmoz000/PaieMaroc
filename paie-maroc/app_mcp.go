package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Paramètres › MCP (administrators only). These functions are excluded from
// MCP itself: a key can never create, list or revoke keys.

// GetMCPStatus returns the switch, the listener state and what the setup snippets need.
func (app *App) GetMCPStatus() (MCPStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return MCPStatus{}, err
	}
	settings, err := app.store.GetMCPServerSettings(app.ctx)
	if err != nil {
		return MCPStatus{}, err
	}
	active, err := app.store.CountActiveMCPKeys(app.ctx, time.Now())
	if err != nil {
		return MCPStatus{}, err
	}
	status := MCPStatus{Enabled: settings.Enabled, Port: settings.Port, URL: mcpURL(settings.Port), ActiveKeys: active,
		Scopes: store.MCPScopes, ExePath: mcpBridgeExecutable()}
	if app.mcp != nil {
		running, port, errText := app.mcp.status()
		status.Running, status.Error = running, errText
		if running {
			status.Port = port
		}
	}
	if tools, err := buildMCPTools(); err == nil {
		status.ToolCount = len(tools) + 5 // + mcp_whoami, sql_query, sql_execute, e2e_devices, e2e_step
	}
	status.HTTPS = settings.HTTPS
	status.URL = mcpServerURL(status.Port, settings.HTTPS)
	if app.mcp != nil {
		app.mcp.fillCertStatus(&status, settings.HTTPS)
	}
	return status, nil
}

// SetMCPHTTPS switches the local MCP server to HTTPS only (or back to HTTP).
// The installation's CA is made the first time; HTTP is then refused.
func (app *App) SetMCPHTTPS(enabled bool) (MCPStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return MCPStatus{}, err
	}
	settings, err := app.store.GetMCPServerSettings(app.ctx)
	if err != nil {
		return MCPStatus{}, err
	}
	if app.mcp == nil { // tests build App without NewApp
		app.mcp = &mcpService{app: &App{appCore: app.appCore}}
	}
	if enabled {
		// The CA first (made the first time): if it cannot be loaded, the
		// switch stays off and the server keeps its current mode.
		app.mcp.mu.Lock()
		_, certErr := app.mcp.certificatesLocked()
		app.mcp.mu.Unlock()
		if certErr != nil {
			return MCPStatus{}, certErr
		}
	}
	settings.HTTPS = enabled
	if err := app.store.SaveMCPServerSettings(app.ctx, settings); err != nil {
		return MCPStatus{}, err
	}
	app.mcp.apply(settings)
	return app.GetMCPStatus()
}

// TrustMCPCertificate adds the local CA to the current user's trust store
// (the OS asks for confirmation). Administrators only.
func (app *App) TrustMCPCertificate() (MCPStatus, error) {
	return app.changeMCPTrust(true)
}

// UntrustMCPCertificate removes the local CA from the current user's trust store.
func (app *App) UntrustMCPCertificate() (MCPStatus, error) {
	return app.changeMCPTrust(false)
}

func (app *App) changeMCPTrust(install bool) (MCPStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return MCPStatus{}, err
	}
	if app.mcp == nil {
		return MCPStatus{}, errors.New("serveur MCP indisponible")
	}
	app.mcp.mu.Lock()
	certs, err := app.mcp.certificatesLocked()
	trust := app.mcp.trust
	app.mcp.mu.Unlock()
	if err != nil {
		return MCPStatus{}, err
	}
	if trust == nil {
		return MCPStatus{}, errors.New("magasin de certificats indisponible")
	}
	ca, _ := certs.current()
	// The OS prompt waits for the user: no lock held meanwhile.
	ctx, cancel := context.WithTimeout(app.ctx, 3*time.Minute)
	defer cancel()
	if install {
		err = trust.Install(ctx, certs.caPath(), ca)
	} else {
		err = trust.Remove(ctx, certs.caPath(), ca)
	}
	if err != nil {
		return MCPStatus{}, err
	}
	// A CA replaced by this version (IP-constrained, refused by some
	// clients) leaves the trust store on the next trust change; its key is
	// already gone. Failure keeps the file for the next attempt.
	if legacy := certs.legacyCA(); legacy != nil {
		if trust.Remove(ctx, certs.legacyCAPath(), legacy) == nil {
			_ = os.Remove(certs.legacyCAPath())
		}
	}
	return app.GetMCPStatus()
}

// ExportMCPCertificate saves a copy of the local CA certificate (public, PEM)
// for clients that do not read the OS trust store. Returns the path.
func (app *App) ExportMCPCertificate() (string, error) {
	if _, err := app.requireAdmin(); err != nil {
		return "", err
	}
	if app.mcp == nil {
		return "", errors.New("serveur MCP indisponible")
	}
	app.mcp.mu.Lock()
	certs, err := app.mcp.certificatesLocked()
	app.mcp.mu.Unlock()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(certs.caPath())
	if err != nil {
		return "", err
	}
	path, err := app.saveFileDialog(saveDialogOptions{
		DefaultFilename: mcpCACertFile,
		Filters:         []wailsruntime.FileFilter{{DisplayName: "Certificat PEM (*.pem)", Pattern: "*.pem"}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if err := atomicfile.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// SetMCPServer switches the local MCP server on or off (port 0 = default).
func (app *App) SetMCPServer(enabled bool, port int) (MCPStatus, error) {
	if _, err := app.requireAdmin(); err != nil {
		return MCPStatus{}, err
	}
	settings := store.MCPServerSettings{Enabled: enabled, Port: port}
	if err := app.store.SaveMCPServerSettings(app.ctx, settings); err != nil {
		return MCPStatus{}, err
	}
	saved, err := app.store.GetMCPServerSettings(app.ctx)
	if err != nil {
		return MCPStatus{}, err
	}
	if app.mcp == nil { // tests build App without NewApp
		app.mcp = &mcpService{app: &App{appCore: app.appCore}}
	}
	app.mcp.apply(saved)
	return app.GetMCPStatus()
}

// ListMCPKeys returns every key (never the secret).
func (app *App) ListMCPKeys() ([]store.MCPKey, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	return app.store.ListMCPKeys(app.ctx)
}

// CreatedMCPKey is returned once, with the secret to copy.
type CreatedMCPKey struct {
	Key    store.MCPKey `json:"key"`
	Secret string       `json:"secret"`
}

// CreateMCPKey creates a key. A key limited to some sites cannot get the SQL
// scopes (SQL bypasses the site checks of the application).
func (app *App) CreateMCPKey(input store.MCPKeyInput) (CreatedMCPKey, error) {
	admin, err := app.requireAdmin()
	if err != nil {
		return CreatedMCPKey{}, err
	}
	if len(input.SiteIDs) > 0 {
		for _, scope := range input.Scopes {
			if scope == store.MCPScopeSQLRead || scope == store.MCPScopeSQLWrite || scope == store.MCPScopeFull {
				return CreatedMCPKey{}, errors.New("scopes: une clé limitée à certains sites ne peut pas accéder au SQL ni avoir l'accès complet")
			}
		}
	}
	key, secret, err := app.store.CreateMCPKey(app.ctx, input, admin.ID, time.Now())
	if err != nil {
		return CreatedMCPKey{}, err
	}
	return CreatedMCPKey{Key: key, Secret: secret}, nil
}

// RevokeMCPKey revokes a key at once (its next call is refused).
func (app *App) RevokeMCPKey(id int64) error {
	if _, err := app.requireAdmin(); err != nil {
		return err
	}
	return app.store.RevokeMCPKey(app.ctx, id)
}

// ListMCPAudit returns the latest MCP calls (100), before beforeID (0 = newest).
func (app *App) ListMCPAudit(beforeID int64) ([]store.MCPAuditEntry, error) {
	if _, err := app.requireAdmin(); err != nil {
		return nil, err
	}
	return app.store.ListMCPAudit(app.ctx, 100, beforeID)
}

// mcpBridgeExecutable is the command AI clients launch for the stdio bridge.
// The MSIX installs an execution alias (radexpaierh-mcp.exe) because
// programs inside WindowsApps cannot be started by path.
func mcpBridgeExecutable() string {
	if runtime.GOOS == "windows" && runningAsPackage() {
		return "radexpaierh-mcp.exe"
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}
