//go:build windows

package pgserver

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

func hideWindow(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// errNoWindowsService: since every Windows account has its own cluster in its
// profile, PostgreSQL always runs as the user's background process (pg_ctl).
// No service is ever registered, so a normal start never shows a UAC prompt.
var errNoWindowsService = errors.New("PostgreSQL tourne en arrière-plan pour cet utilisateur (pas de service Windows)")

// stopAgent: no service supervises a Windows cluster.
func (server *Server) stopAgent(context.Context) {}

func (server *Server) startService(context.Context) (string, error) {
	return "", errNoWindowsService
}

// RemoveService removes one legacy service (elevated, one prompt).
func RemoveService(ctx context.Context, name string) error {
	return RemoveLegacyServices(ctx, func(ctx context.Context, name string, args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		return string(out), err
	}, []string{name})
}

// canStartWithPgCtl: the cluster belongs to the user (profile folder).
const canStartWithPgCtl = true

func (server *Server) kickService(context.Context) error { return errNoWindowsService }
