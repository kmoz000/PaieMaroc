package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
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
			status.Port, status.URL = port, mcpURL(port)
		}
	}
	if tools, err := buildMCPTools(); err == nil {
		status.ToolCount = len(tools) + 5 // + mcp_whoami, sql_query, sql_execute, e2e_devices, e2e_step
	}
	return status, nil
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
