package pgserver

// Windows service and folder-protection logic kept free of build constraints
// so that it is tested on every platform with fake runners; the Windows API
// calls themselves live in acl_windows.go / service_windows.go.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// Well-known SIDs allowed on the cluster root.
const (
	SIDSystem         = "S-1-5-18"
	SIDAdministrators = "S-1-5-32-544"
	SIDNetworkService = "S-1-5-20"
)

// ElevationTimeout bounds any UAC-elevated PowerShell: a prompt left open (or
// impossible, e.g. without a desktop) must not keep the app from starting.
var ElevationTimeout = 90 * time.Second

// ErrNotAdministrator: the user cannot elevate, so no service is registered;
// PostgreSQL runs as this user's background process instead.
var ErrNotAdministrator = errors.New("compte standard : le service Windows n'est pas installé, PostgreSQL tourne en arrière-plan pour cet utilisateur")

var sidPattern = regexp.MustCompile(`^S-1-[0-9]+(-[0-9]+)+$`)

// ValidSID reports a textual SID (S-1-…), safe to embed in a script.
func ValidSID(sid string) bool { return sidPattern.MatchString(sid) }

// RootACE is one allowed entry of the cluster root: a SID with full ("F") or
// modify ("M") rights, inherited by every file below.
type RootACE struct {
	SID    string
	Access string
}

// RootACL is the only access allowed on the cluster root (it holds
// pg-credentials.json): the user, SYSTEM, Administrators, plus NetworkService
// when the Windows service runs the cluster.
func RootACL(userSID string, service bool) []RootACE {
	entries := []RootACE{{userSID, "F"}, {SIDSystem, "F"}, {SIDAdministrators, "F"}}
	if service {
		entries = append(entries, RootACE{SIDNetworkService, "M"})
	}
	return entries
}

// ACLTooOpen reports a root DACL that must be rewritten: inheritance still
// enabled (ProgramData lets BUILTIN\Users read) or an entry for any SID
// outside allowed (Users, Everyone, Authenticated Users…).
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

// serviceRegistered reports whether the Windows service exists.
func (server *Server) serviceRegistered(ctx context.Context) bool {
	if runtime.GOOS != "windows" && server.runFn == nil {
		return false
	}
	_, err := server.run(ctx, "sc.exe", "query", server.serviceName())
	return err == nil
}

// startWindowsService starts the Windows service: as is when running, through
// a plain `sc start` when registered, and only registers it (one UAC prompt,
// bounded by ElevationTimeout) when the user can elevate. A standard user gets
// ErrNotAdministrator at once: Ensure then runs PostgreSQL with pg_ctl.
func (server *Server) startWindowsService(ctx context.Context, canElevate bool, userSID string) (string, error) {
	name := server.serviceName()
	out, err := server.run(ctx, "sc.exe", "query", name)
	registered := err == nil
	if registered && strings.Contains(out, "RUNNING") {
		return "service Windows " + name, nil
	}
	if registered {
		if _, startErr := server.run(ctx, "sc.exe", "start", name); startErr == nil {
			return "service Windows " + name, nil
		}
	}
	if !canElevate {
		return "", ErrNotAdministrator
	}
	if err := server.elevateServiceScript(ctx, registered, userSID); err != nil {
		return "", err
	}
	return "service Windows " + name, nil
}

// elevateServiceScript runs ServiceScript elevated, giving up after
// ElevationTimeout (prompt ignored or no desktop to show it).
func (server *Server) elevateServiceScript(ctx context.Context, registered bool, userSID string) error {
	ctx, cancel := context.WithTimeout(ctx, ElevationTimeout)
	defer cancel()
	script := ServiceScript(server.serviceName(), server.tool("pg_ctl"), server.cfg.Root, server.data, userSID, registered)
	out, err := server.run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script))
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("demande d'autorisation administrateur sans réponse après %d s : service Windows non installé", int(ElevationTimeout/time.Second))
	}
	if err != nil {
		return fmt.Errorf("enregistrement du service refusé ou impossible: %v %s", err, strings.TrimSpace(out))
	}
	return nil
}

// ServiceInstallable reports a Windows cluster run as the user's process
// that an administrator may move under the Windows service.
func (server *Server) ServiceInstallable() bool {
	return (runtime.GOOS == "windows" || server.runFn != nil) && server.cfg.Mode == ModeService && server.Supervisor == "processus en arrière-plan"
}

// InstallService moves the cluster from the user's pg_ctl process to the
// Windows service (« Installer le service Windows (administrateur) »). The
// cluster is stopped first so the service can take the data directory; on
// any failure (UAC refused, timeout) it is started again with pg_ctl.
func (server *Server) InstallService(ctx context.Context) error {
	if !server.ServiceInstallable() {
		return errors.New("le service Windows est déjà en place ou n'est pas disponible sur ce système")
	}
	userSID, _ := currentUserSID()
	registered := server.serviceRegistered(ctx)
	_, _ = server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-m", "fast", "-w", "-t", "30", "stop")
	if err := server.elevateServiceScript(ctx, registered, userSID); err != nil {
		if out, startErr := server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-l", filepath.Join(server.cfg.Root, "postgres.log"), "-w", "-t", "60", "start"); startErr != nil {
			return fmt.Errorf("%v ; redémarrage de PostgreSQL impossible: %s", err, tail(out, 300))
		}
		return err
	}
	server.Supervisor = "service Windows " + server.serviceName()
	return nil
}
