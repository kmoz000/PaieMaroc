//go:build !windows

package pgserver

import (
	"context"
	"os"
)

// secureRoot: on Unix the root is created 0700 by Ensure; nothing else to do.
func (server *Server) secureRoot(context.Context) error { return os.Chmod(server.cfg.Root, 0o700) }

func currentUserSID() (string, error) { return "", nil }
