//go:build windows

package pgserver

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// startService starts the RadexPaieRHDB service. Registering it takes one UAC
// prompt, bounded by ElevationTimeout, and is never attempted for a standard
// user (ErrNotAdministrator): Ensure then falls back to pg_ctl as this user.
// The service runs as NetworkService on the cluster in
// %ProgramData%\RadexPaieRH\postgres, starts with Windows and is restricted to
// localhost.
func (server *Server) startService(ctx context.Context) (string, error) {
	userSID, _ := currentUserSID()
	return server.startWindowsService(ctx, canElevate(), userSID)
}

// RemoveService stops and unregisters the service (elevated; uninstall).
func RemoveService(ctx context.Context, name string) error {
	script := "Stop-Service -Name " + name + " -ErrorAction SilentlyContinue\n& sc.exe delete " + name + " | Out-Null"
	return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script)).Run()
}

// canStartWithPgCtl: the service's cluster lives in %ProgramData% under
// NetworkService; the user's pg_ctl must not start it in their own session.
const canStartWithPgCtl = false

// kickService starts the registered service without elevation (sc start is
// allowed to users by the service's security descriptor; when refused the
// watchdog backs off instead of prompting UAC again and again).
func (server *Server) kickService(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	name := server.serviceName()
	out, err := server.run(ctx, "sc.exe", "start", name)
	if err != nil && !strings.Contains(out, "1056") { // 1056: already running
		return fmt.Errorf("sc start %s: %v %s", name, err, strings.TrimSpace(out))
	}
	return nil
}
