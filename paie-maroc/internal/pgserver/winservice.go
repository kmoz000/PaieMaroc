package pgserver

// Windows folder-protection and legacy-service logic kept free of build
// constraints so that it is tested on every platform with fake runners; the
// Windows API calls themselves live in acl_windows.go / service_windows.go.
//
// Since 0.5.2 every Windows account has its own private cluster in its
// profile (%LOCALAPPDATA%\RadexPaieRH\postgres), run as the user's own
// background process: no Windows service, no UAC prompt on a normal start.
// Earlier versions registered a machine-wide RadexPaieRHDB (or PaieMarocDB)
// service; it is only detected here, and removed when an administrator
// clicks the one-time button in Paramètres.

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Well-known SIDs allowed on the cluster root.
const (
	SIDSystem         = "S-1-5-18"
	SIDAdministrators = "S-1-5-32-544"
)

// ElevationTimeout bounds any UAC-elevated PowerShell: a prompt left open (or
// impossible, e.g. without a desktop) must not keep the app waiting.
var ElevationTimeout = 90 * time.Second

var sidPattern = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)

// ValidSID reports a textual SID (S-1-…), safe to embed in a script.
func ValidSID(sid string) bool { return sidPattern.MatchString(sid) }

// RootACE is one allowed entry of the cluster root: a SID with full ("F")
// rights, inherited by every file below.
type RootACE struct {
	SID    string
	Access string
}

// RootACL is the only access allowed on the cluster root (it holds
// pg-credentials.json): the user, SYSTEM and Administrators, by SID.
func RootACL(userSID string) []RootACE {
	return []RootACE{{userSID, "F"}, {SIDSystem, "F"}, {SIDAdministrators, "F"}}
}

// ACLTooOpen reports a root DACL that must be rewritten: inheritance still
// enabled (a parent folder may let BUILTIN\Users read) or an entry for any SID
// outside allowed (Users, Everyone, Authenticated Users, NetworkService…).
func ACLTooOpen(protected bool, present []string, allowed []RootACE) bool {
	if !protected {
		return true
	}
	ok := map[string]bool{}
	for _, entry := range allowed {
		ok[entry.SID] = true
	}
	for _, sid := range present {
		if !ok[sid] {
			return true
		}
	}
	return false
}

// secureRootHook protects the cluster root before any file is written in it
// (Ensure). Replaced in tests.
var secureRootHook = func(ctx context.Context, server *Server) error { return server.secureRoot(ctx) }

// LegacyServiceNames are the Windows services registered by earlier versions.
var LegacyServiceNames = []string{ServiceName, LegacyServiceName}

// RegisteredServices returns which of names exist, with `sc.exe query`
// (allowed to every user, never elevated).
func RegisteredServices(ctx context.Context, run func(ctx context.Context, name string, args ...string) (string, error), names []string) []string {
	found := []string{}
	for _, name := range names {
		if _, err := run(ctx, "sc.exe", "query", name); err == nil {
			found = append(found, name)
		}
	}
	return found
}

// ServiceRunning reports a registered service in the RUNNING state.
func ServiceRunning(ctx context.Context, run func(ctx context.Context, name string, args ...string) (string, error), name string) bool {
	out, err := run(ctx, "sc.exe", "query", name)
	return err == nil && strings.Contains(out, "RUNNING")
}

// RemoveServicesScript stops and deletes the given services (run elevated,
// once, from the « Retirer l'ancien service Windows » button). The payroll
// data is never touched.
func RemoveServicesScript(names []string) (string, error) {
	lines := []string{"$ErrorActionPreference = 'Continue'", "$failed = 0"}
	for _, name := range names {
		if name != ServiceName && name != LegacyServiceName {
			return "", fmt.Errorf("service inconnu: %q", name)
		}
		lines = append(lines,
			"if (Get-Service -Name "+name+" -ErrorAction SilentlyContinue) {",
			"  Stop-Service -Name "+name+" -Force -ErrorAction SilentlyContinue",
			"  & sc.exe delete "+name+" | Out-Null",
			"  if ($LASTEXITCODE -ne 0 -and $LASTEXITCODE -ne 1072) { $failed = 1 }",
			"}",
		)
	}
	lines = append(lines, "exit $failed")
	return strings.Join(lines, "\n"), nil
}

// RemoveLegacyServices removes the services with one UAC prompt, bounded by
// ElevationTimeout. run executes powershell.exe (injected for tests).
func RemoveLegacyServices(ctx context.Context, run func(ctx context.Context, name string, args ...string) (string, error), names []string) error {
	if len(names) == 0 {
		return nil
	}
	script, err := RemoveServicesScript(names)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, ElevationTimeout)
	defer cancel()
	out, err := run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("demande d'autorisation administrateur sans réponse après %d s : ancien service conservé", int(ElevationTimeout/time.Second))
	}
	if err != nil {
		return fmt.Errorf("suppression de l'ancien service refusée ou impossible (%v %s)", err, strings.TrimSpace(out))
	}
	return nil
}
