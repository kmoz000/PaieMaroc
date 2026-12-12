//go:build windows

package pgserver

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
)

func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// startService starts the RadexPaieRHDB service, registering it first with one
// UAC prompt. The service runs as NetworkService on the cluster in
// %ProgramData%\RadexPaieRH\postgres, starts with Windows and is restricted to
// localhost. If the user declines UAC, Ensure falls back to pg_ctl.
func (server *Server) startService(ctx context.Context) (string, error) {
	name := server.serviceName()
	out, err := server.run(ctx, "sc.exe", "query", name)
	if err == nil && strings.Contains(out, "RUNNING") {
		return "service Windows " + name, nil
	}
	script := ServiceScript(name, server.tool("pg_ctl"), server.cfg.Root, server.data, err == nil)
	if out, err := server.run(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script)); err != nil {
		return "", fmt.Errorf("enregistrement du service refusé ou impossible: %v %s", err, strings.TrimSpace(out))
	}
	return "service Windows " + name, nil
}

// RemoveService stops and unregisters the service (elevated; uninstall).
func RemoveService(ctx context.Context, name string) error {
	script := "Stop-Service -Name " + name + " -ErrorAction SilentlyContinue\n& sc.exe delete " + name + " | Out-Null"
	return exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", ElevatedCommand(script)).Run()
}
