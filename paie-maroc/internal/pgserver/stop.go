package pgserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// StopOptions inject the operating system into StopCluster.
type StopOptions struct {
	// Run executes a command and returns its combined output.
	Run func(ctx context.Context, name string, args ...string) (string, error)
	// LaunchAgentsDir is ~/Library/LaunchAgents on macOS; "" skips launchd.
	LaunchAgentsDir string
	// Labels are the launchd agents that may supervise the cluster.
	Labels []string
	// Domain is the launchd domain (gui/<uid>).
	Domain string
	// Alive reports whether a process exists.
	Alive func(pid int) bool
	// Interrupt asks a postmaster for a fast shutdown (SIGINT) when the
	// cluster has no pg_ctl of its own (binaries outside root); may be nil.
	Interrupt func(pid int) error
	// Wait bounds how long a stopped server may take to exit (default 30 s).
	Wait time.Duration
}

// StopCluster stops whatever runs the cluster under root before the folder
// moves: a launchd agent whose definition points into root is booted out and
// its plist deleted (agents pointing elsewhere are never touched), then a
// server still holding postmaster.pid is stopped with pg_ctl. It fails if a
// postmaster is still alive afterwards.
func StopCluster(ctx context.Context, root string, opts StopOptions) error {
	if opts.Run == nil || opts.Alive == nil {
		return errors.New("pgserver: StopCluster sans exécuteur")
	}
	data := filepath.Join(root, "pgdata")
	if opts.LaunchAgentsDir != "" {
		for _, label := range opts.Labels {
			plist := filepath.Join(opts.LaunchAgentsDir, label+".plist")
			raw, err := os.ReadFile(plist)
			if err != nil || !strings.Contains(string(raw), "<string>"+xmlEscape(data)+"</string>") {
				continue
			}
			_, _ = opts.Run(ctx, "launchctl", "bootout", opts.Domain+"/"+label)
			if err := os.Remove(plist); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	pid := postmasterPID(data)
	if pid <= 0 || !opts.Alive(pid) {
		return nil // stopped, or a stale pid file PostgreSQL clears itself
	}
	if pgCtl := FindTool(root, "pg_ctl"); pgCtl != "" {
		_, _ = opts.Run(ctx, pgCtl, "-D", data, "-m", "fast", "-w", "-t", "60", "stop")
	} else if opts.Interrupt != nil {
		_ = opts.Interrupt(pid)
	}
	wait := opts.Wait
	if wait == 0 {
		wait = 30 * time.Second
	}
	for deadline := time.Now().Add(wait); ; {
		if pid := postmasterPID(data); pid <= 0 || !opts.Alive(pid) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("PostgreSQL (pid %d) tourne encore sur %s", pid, data)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func xmlEscape(value string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(value)
}

// postmasterPID reads the first line of postmaster.pid; 0 when absent.
func postmasterPID(data string) int {
	raw, err := os.ReadFile(filepath.Join(data, "postmaster.pid"))
	if err != nil {
		return 0
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	pid, _ := strconv.Atoi(strings.TrimSpace(line))
	return pid
}

// FindTool returns root/postgres-<version>/bin/<name>, preferring the bundled
// Version, else the newest extracted one; "" when none.
func FindTool(root, name string) string {
	if dir := BinRel(root); dir != "" {
		return filepath.Join(root, dir, exeName(name))
	}
	return ""
}

// BinRel returns the binaries folder relative to root (postgres-<v>/bin).
func BinRel(root string) string {
	preferred := filepath.Join("postgres-"+Version, "bin")
	if _, err := os.Stat(filepath.Join(root, preferred, exeName("pg_ctl"))); err == nil {
		return preferred
	}
	matches, _ := filepath.Glob(filepath.Join(root, "postgres-*", "bin", exeName("pg_ctl")))
	sort.Strings(matches)
	if len(matches) == 0 {
		return ""
	}
	rel, err := filepath.Rel(root, filepath.Dir(matches[len(matches)-1]))
	if err != nil {
		return ""
	}
	return rel
}

// LaunchAgentPlistFor renders a minimal agent definition for data (tests and
// documentation of what StopCluster recognises).
func LaunchAgentPlistFor(label, data string) string {
	return "<plist><dict><key>Label</key><string>" + xmlEscape(label) + "</string>" +
		"<key>ProgramArguments</key><array><string>postgres</string><string>-D</string><string>" + xmlEscape(data) + "</string></array></dict></plist>"
}
