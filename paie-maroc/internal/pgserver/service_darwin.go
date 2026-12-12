//go:build darwin

package pgserver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// LaunchAgentLabel identifies the per-user launchd job running PostgreSQL.
const LaunchAgentLabel = "ma.paiemaroc.postgres"

func hideWindow(*exec.Cmd) {}

// startService installs a launchd agent (no admin rights needed) that starts
// PostgreSQL at login and restarts it if it stops.
func (server *Server) startService(ctx context.Context) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return "", err
	}
	content := LaunchAgentPlist(server.tool("postgres"), server.data, filepath.Join(server.cfg.Root, "postgres-service.log"))
	current, _ := os.ReadFile(plist)
	domain := "gui/" + strconv.Itoa(os.Getuid())
	if string(current) != content {
		// Replace an outdated agent (new binaries path after an upgrade).
		_, _ = server.run(ctx, "launchctl", "bootout", domain+"/"+LaunchAgentLabel)
		if err := os.WriteFile(plist, []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	if out, err := server.run(ctx, "launchctl", "bootstrap", domain, plist); err != nil && !strings.Contains(out, "already") && !strings.Contains(out, "5:") {
		return "", fmt.Errorf("launchctl bootstrap: %v %s", err, strings.TrimSpace(out))
	}
	if out, err := server.run(ctx, "launchctl", "kickstart", domain+"/"+LaunchAgentLabel); err != nil {
		return "", fmt.Errorf("launchctl kickstart: %v %s", err, strings.TrimSpace(out))
	}
	return "agent launchd " + LaunchAgentLabel, nil
}

// LaunchAgentPlist renders the agent definition.
func LaunchAgentPlist(postgres, data, logPath string) string {
	esc := func(value string) string {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + LaunchAgentLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + esc(postgres) + `</string>
    <string>-D</string>
    <string>` + esc(data) + `</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ProcessType</key><string>Background</string>
  <key>StandardErrorPath</key><string>` + esc(logPath) + `</string>
  <key>StandardOutPath</key><string>` + esc(logPath) + `</string>
</dict>
</plist>
`
}

// RemoveService unloads and deletes the agent (uninstall).
func RemoveService(ctx context.Context) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_ = exec.CommandContext(ctx, "launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+LaunchAgentLabel).Run()
	return os.Remove(filepath.Join(home, "Library", "LaunchAgents", LaunchAgentLabel+".plist"))
}
