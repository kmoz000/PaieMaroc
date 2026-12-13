//go:build !windows

package pgserver

import (
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// listProcesses: on macOS and Linux PostgreSQL itself detects a stale
// postmaster.pid (kill 0 and the shared memory key of the data folder), so
// ownership falls back to pg_ctl status (nil, nil = not available).
func listProcesses() ([]Proc, error) { return nil, nil }

func killProcess(pid int) error { return syscall.Kill(pid, syscall.SIGKILL) }

// lockRoot takes an exclusive flock on root/.radexpaierh.lock.
func lockRoot(root string, wait time.Duration) (func(), error) {
	file, err := os.OpenFile(filepath.Join(root, ".radexpaierh.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return func() {
				_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
				_ = file.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			_ = file.Close()
			return nil, errRootLocked
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func freeDiskBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func shortPath(string) string { return "" }

func longPath(string) string { return "" }
