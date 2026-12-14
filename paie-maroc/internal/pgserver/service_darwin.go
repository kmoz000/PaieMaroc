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
	"time"
)

func hideWindow(*exec.Cmd) {}

// stopAgent boots out this cluster's launchd agent (it would restart a
// stopped server) when its definition points at this data folder. The plist
// stays: the next start bootstraps it again.
func (server *Server) stopAgent(ctx context.Context) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	label := server.serviceName()
	raw, err := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", label+".plist"))
	if err != nil || !strings.Contains(string(raw), "<string>"+xmlEscape(server.data)+"</string>") {
		return
	}
	_, _ = server.run(ctx, "launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+label)
}

// startService installs a launchd agent (no admin rights needed) that starts
// PostgreSQL at login and restarts it if it stops.
func (server *Server) startService(ctx context.Context) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	label := server.serviceName()
	plist := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return "", err
	}
	content := LaunchAgentPlist(label, server.tool("postgres"), server.data, filepath.Join(server.cfg.Root, "postgres-service.log"))
	current, _ := os.ReadFile(plist)
	domain := "gui/" + strconv.Itoa(os.Getuid())
	if string(current) != content {
		// Replace an outdated agent (new binaries path after an upgrade).
		_, _ = server.run(ctx, "launchctl", "bootout", domain+"/"+label)
		if err := os.WriteFile(plist, []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	if out, err := server.run(ctx, "launchctl", "bootstrap", domain, plist); err != nil && !strings.Contains(out, "already") && !strings.Contains(out, "5:") {
		return "", fmt.Errorf("launchctl bootstrap: %v %s", err, strings.TrimSpace(out))
	}
	if out, err := server.run(ctx, "launchctl", "kickstart", domain+"/"+label); err != nil {
		return "", fmt.Errorf("launchctl kickstart: %v %s", err, strings.TrimSpace(out))
	}
	return "agent launchd " + label, nil
}

// LaunchAgentPlist renders the agent definition.
func LaunchAgentPlist(label, postgres, data, logPath string) string {
	esc := func(value string) string {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + esc(label) + `</string>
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
func RemoveService(ctx context.Context, label string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_ = exec.CommandContext(ctx, "launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+label).Run()
	return os.Remove(filepath.Join(home, "Library", "LaunchAgents", label+".plist"))
}

// canStartWithPgCtl: the per-user agent's cluster belongs to the user, so
// pg_ctl may start it when the agent cannot.
const canStartWithPgCtl = true

// kickService asks launchd to start the agent now (no admin rights needed).
func (server *Server) kickService(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	target := "gui/" + strconv.Itoa(os.Getuid()) + "/" + server.serviceName()
	if out, err := server.run(ctx, "launchctl", "kickstart", target); err != nil {
		return fmt.Errorf("launchctl kickstart: %v %s", err, strings.TrimSpace(out))
	}
	return nil
}
