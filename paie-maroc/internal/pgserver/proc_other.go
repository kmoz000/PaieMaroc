//go:build !windows

package pgserver

import "syscall"

// processAlive reports a running process (postmaster.pid).
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
