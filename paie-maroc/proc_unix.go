//go:build !windows

package main

import (
	"context"
	"errors"
	"os/exec"
	"syscall"
)

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func runCommand(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(out), err
}

// interruptProcess asks PostgreSQL for a fast shutdown.
func interruptProcess(pid int) error { return syscall.Kill(pid, syscall.SIGINT) }
