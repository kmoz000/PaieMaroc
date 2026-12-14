//go:build !darwin && !windows

package pgserver

import (
	"context"
	"errors"
	"os/exec"
)

func hideWindow(*exec.Cmd) {}

// Linux packages run PostgreSQL as a detached pg_ctl process started by the app.
func (server *Server) startService(context.Context) (string, error) {
	return "", errors.New("service non pris en charge sur ce système")
}

// stopAgent: no supervisor outside macOS and Windows.
func (server *Server) stopAgent(context.Context) {}

// RemoveService is a no-op outside macOS and Windows.
func RemoveService(context.Context, string) error { return nil }

const canStartWithPgCtl = true

func (server *Server) kickService(context.Context) error {
	return errors.New("service non pris en charge sur ce système")
}
