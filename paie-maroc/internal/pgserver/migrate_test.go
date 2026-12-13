package pgserver

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writeCluster(t *testing.T, root string, pid string) {
	t.Helper()
	bin := filepath.Join(root, "postgres-"+Version, "bin")
	for _, dir := range []string{bin, filepath.Join(root, "pgdata")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, exeName("pg_ctl")), nil, 0o700); err != nil {
		t.Fatal(err)
	}
	if pid != "" {
		if err := os.WriteFile(filepath.Join(root, "pgdata", "postmaster.pid"), []byte(pid+"\n/data\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStopClusterBootsOutOnlyAgentsOfThisClusterThenStopsPostgres(t *testing.T) {
	root := filepath.Join(t.TempDir(), "PaieMaroc", "postgres")
	writeCluster(t, root, "4242")
	agents := t.TempDir()
	mine := LaunchAgentPlistFor(LegacyLaunchAgentLabel, filepath.Join(root, "pgdata"))
	other := LaunchAgentPlistFor(LaunchAgentLabel, "/Users/someone/Library/Application Support/PaieMaroc/postgres/pgdata")
	if err := os.WriteFile(filepath.Join(agents, LegacyLaunchAgentLabel+".plist"), []byte(mine), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, LaunchAgentLabel+".plist"), []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	alive := true
	var calls []string
	err := StopCluster(context.Background(), root, StopOptions{
		LaunchAgentsDir: agents, Labels: []string{LegacyLaunchAgentLabel, LaunchAgentLabel}, Domain: "gui/501",
		Alive: func(pid int) bool { return pid == 4242 && alive },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			calls = append(calls, filepath.Base(name)+" "+strings.Join(args, " "))
			if strings.HasPrefix(filepath.Base(name), "pg_ctl") {
				alive = false
			}
			return "", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 || calls[0] != "launchctl bootout gui/501/"+LegacyLaunchAgentLabel || !strings.Contains(calls[1], "-m fast") {
		t.Fatalf("calls = %q", calls)
	}
	if _, err := os.Stat(filepath.Join(agents, LegacyLaunchAgentLabel+".plist")); !os.IsNotExist(err) {
		t.Error("legacy plist not deleted")
	}
	if _, err := os.Stat(filepath.Join(agents, LaunchAgentLabel+".plist")); err != nil {
		t.Error("an agent of another cluster was deleted")
	}
}

func TestStopClusterFailsWhileServerStillRuns(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "4242")
	err := StopCluster(context.Background(), root, StopOptions{Wait: 300 * time.Millisecond,
		Alive: func(int) bool { return true },
		Run:   func(context.Context, string, ...string) (string, error) { return "", nil },
	})
	if err == nil || !strings.Contains(err.Error(), "tourne encore") {
		t.Fatalf("err = %v", err)
	}
}

func TestStopClusterInterruptsPostmasterWithoutLocalBinaries(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pgdata"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "pgdata", "postmaster.pid"), []byte("777\n"), 0o600)
	alive := true
	err := StopCluster(context.Background(), root, StopOptions{
		Alive:     func(int) bool { return alive },
		Interrupt: func(pid int) error { alive = pid != 777; return nil },
		Run:       func(context.Context, string, ...string) (string, error) { return "", nil },
	})
	if err != nil || alive {
		t.Fatalf("err = %v, alive = %v", err, alive)
	}
}

func TestStopClusterIgnoresStalePidFile(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "4242")
	err := StopCluster(context.Background(), root, StopOptions{
		Alive: func(int) bool { return false },
		Run: func(context.Context, string, ...string) (string, error) {
			t.Error("nothing to stop")
			return "", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBinRelPrefersBundledVersion(t *testing.T) {
	root := t.TempDir()
	writeCluster(t, root, "")
	old := filepath.Join(root, "postgres-16.0.0", "bin")
	_ = os.MkdirAll(old, 0o700)
	_ = os.WriteFile(filepath.Join(old, exeName("pg_ctl")), nil, 0o700)
	if got := BinRel(root); got != filepath.Join("postgres-"+Version, "bin") {
		t.Fatalf("BinRel = %q", got)
	}
	if runtime.GOOS != "windows" && FindTool(t.TempDir(), "pg_ctl") != "" {
		t.Fatal("FindTool on an empty root")
	}
}
