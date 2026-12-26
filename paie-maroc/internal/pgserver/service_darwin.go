//go:build darwin

package pgserver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	domain := "gui/" + strconv.Itoa(os.Getuid())
	// The job loaded under this label may be another cluster's (launchd
	// labels are per user, not per HOME or data folder).
	if other, sure := server.loadedAgentData(ctx, domain, label); !sure || (other != "" && !sameDataDir(other, server.data)) {
		server.logf("ALERTE : l'agent launchd %s sert un autre cluster ou n'a pas pu être lu (%q) ; il n'est pas arrêté.", label, other)
		return
	}
	_, _ = server.run(ctx, "launchctl", "bootout", domain+"/"+label)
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
	// Never boot out or replace an agent that serves another cluster: the
	// label is shared by every data folder of this user (a test or sandbox
	// folder, another HOME), and a bootout would stop that cluster. The
	// caller falls back to a background pg_ctl for this cluster.
	if other := agentPlistData(string(current)); other != "" && !sameDataDir(other, server.data) {
		server.logf("ALERTE : %s définit l'agent %s pour un autre cluster (%s) ; il n'est ni arrêté ni remplacé.", plist, label, other)
		return "", fmt.Errorf("agent launchd %s réservé à un autre cluster (%s)", label, other)
	}
	// Only a definite answer allows a bootout: launchd has no job under this
	// label, or the loaded job runs this very cluster. An unreadable answer
	// (launchctl failed, unknown output) leaves the agent alone.
	other, sure := server.loadedAgentData(ctx, domain, label)
	if !sure {
		server.logf("ALERTE : l'agent launchd %s n'a pas pu être vérifié ; il n'est ni arrêté ni remplacé.", label)
		return "", fmt.Errorf("agent launchd %s : vérification impossible", label)
	}
	if other != "" && !sameDataDir(other, server.data) {
		server.logf("ALERTE : l'agent launchd %s chargé sert un autre cluster (%s) ; il n'est ni arrêté ni remplacé.", label, other)
		return "", fmt.Errorf("agent launchd %s réservé à un autre cluster (%s)", label, other)
	}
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

// agentPlistData is the -D data folder of an agent definition ("" when none).
func agentPlistData(plist string) string {
	match := plistDataDir.FindStringSubmatch(plist)
	if match == nil {
		return ""
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(match[1])
}

var plistDataDir = regexp.MustCompile(`<string>-D</string>\s*<string>([^<]*)</string>`)

// loadedAgentData is the -D data folder of the job launchd has loaded under
// label. sure is false when the answer is not definite (launchctl failed for
// another reason than « no such job », or its output has no data folder).
func (server *Server) loadedAgentData(ctx context.Context, domain, label string) (data string, sure bool) {
	out, err := server.run(ctx, "launchctl", "print", domain+"/"+label)
	if err != nil {
		// `launchctl print` exits 113 with this text when nothing is loaded.
		return "", strings.Contains(out, "Could not find service")
	}
	data = printedAgentData(out)
	return data, data != ""
}

// printedAgentData reads the data folder from `launchctl print` output:
//
//	arguments = {
//		/…/postgres
//		-D
//		/…/pgdata
//	}
func printedAgentData(out string) string {
	inArgs, next := false, false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "arguments = {"):
			inArgs = true
		case inArgs && line == "}":
			return ""
		case inArgs && next:
			return line
		case inArgs && line == "-D":
			next = true
		}
	}
	return ""
}

// sameDataDir compares two data folders after resolving symbolic links
// (/var and /private/var on macOS).
func sameDataDir(a, b string) bool {
	resolve := func(path string) string {
		if real, err := filepath.EvalSymlinks(path); err == nil {
			return real
		}
		return filepath.Clean(path)
	}
	return resolve(a) == resolve(b)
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
