//go:build darwin

package pgserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// launchdFake records launchctl calls and answers `launchctl print` with the
// job currently loaded (loaded == "" means none).
type launchdFake struct {
	loaded string
	// printErr: `launchctl print` fails for another reason (transient error).
	printErr bool
	calls    []string
}

func (f *launchdFake) run(_ context.Context, name string, args ...string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if name == "launchctl" && len(args) > 0 && args[0] == "print" {
		if f.printErr {
			return "Bad request.", os.ErrPermission
		}
		if f.loaded == "" {
			return "Could not find service", os.ErrNotExist
		}
		return "gui/501/ma.radex.paierh.postgres = {\n\tactive count = 1\n\targuments = {\n\t\t/opt/pg/bin/postgres\n\t\t-D\n\t\t" + f.loaded + "\n\t}\n}\n", nil
	}
	return "", nil
}

func (f *launchdFake) did(prefix string) bool {
	for _, call := range f.calls {
		if strings.HasPrefix(call, prefix) {
			return true
		}
	}
	return false
}

func agentServer(t *testing.T, fake *launchdFake, logs *[]string) (*Server, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	server := &Server{
		cfg:   Config{Root: root, Log: func(line string) { *logs = append(*logs, line) }},
		bin:   "/opt/pg/bin",
		data:  filepath.Join(root, "pgdata"),
		runFn: fake.run,
	}
	return server, filepath.Join(home, "Library", "LaunchAgents", LaunchAgentLabel+".plist")
}

func TestStartServiceLeavesAnotherClustersLoadedAgentAlone(t *testing.T) {
	// The 2026-12-26 case: a sandbox data folder (other HOME, no plist there)
	// started in service mode while the user's real agent was loaded.
	real := "/Users/someone/Library/Application Support/RadexPaieRH/postgres/pgdata"
	fake := &launchdFake{loaded: real}
	var logs []string
	server, plist := agentServer(t, fake, &logs)
	if _, err := server.startService(context.Background()); err == nil {
		t.Fatal("startService must refuse an agent serving another cluster")
	}
	if fake.did("launchctl bootout") || fake.did("launchctl bootstrap") || fake.did("launchctl kickstart") {
		t.Fatalf("touched the other cluster's agent: %v", fake.calls)
	}
	if _, err := os.Stat(plist); !os.IsNotExist(err) {
		t.Fatalf("wrote an agent definition: %v", err)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "ALERTE") || !strings.Contains(logs[0], real) {
		t.Fatalf("no loud log: %v", logs)
	}
}

func TestStartServiceLeavesAnotherClustersPlistAlone(t *testing.T) {
	fake := &launchdFake{}
	var logs []string
	server, plist := agentServer(t, fake, &logs)
	other := LaunchAgentPlist(LaunchAgentLabel, "/opt/pg/bin/postgres", "/elsewhere/pgdata", "/elsewhere/log")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte(other), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := server.startService(context.Background()); err == nil {
		t.Fatal("startService must refuse a plist serving another cluster")
	}
	if raw, _ := os.ReadFile(plist); string(raw) != other {
		t.Fatal("replaced another cluster's agent definition")
	}
	if fake.did("launchctl bootout") || fake.did("launchctl bootstrap") {
		t.Fatalf("touched launchd: %v", fake.calls)
	}
	if len(logs) == 0 || !strings.Contains(logs[0], "ALERTE") {
		t.Fatalf("no loud log: %v", logs)
	}
}

func TestStartServiceStillUpgradesItsOwnAgent(t *testing.T) {
	fake := &launchdFake{}
	var logs []string
	server, plist := agentServer(t, fake, &logs)
	fake.loaded = server.data
	// Same cluster, old binaries path (after an update): replaced as before.
	old := LaunchAgentPlist(LaunchAgentLabel, "/old/bin/postgres", server.data, "/old/log")
	_ = os.MkdirAll(filepath.Dir(plist), 0o755)
	_ = os.WriteFile(plist, []byte(old), 0o644)
	if _, err := server.startService(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !fake.did("launchctl bootout") || !fake.did("launchctl bootstrap") || !fake.did("launchctl kickstart") {
		t.Fatalf("own agent not refreshed: %v", fake.calls)
	}
	if raw, _ := os.ReadFile(plist); !strings.Contains(string(raw), "/opt/pg/bin/postgres") {
		t.Fatal("definition not updated")
	}
}

func TestStopAgentLeavesAnotherClustersLoadedAgentAlone(t *testing.T) {
	fake := &launchdFake{loaded: "/real/pgdata"}
	var logs []string
	server, plist := agentServer(t, fake, &logs)
	// This folder's plist (sandbox HOME) names this cluster, but launchd runs another one.
	_ = os.MkdirAll(filepath.Dir(plist), 0o755)
	_ = os.WriteFile(plist, []byte(LaunchAgentPlist(LaunchAgentLabel, "/opt/pg/bin/postgres", server.data, "/log")), 0o644)
	server.stopAgent(context.Background())
	if fake.did("launchctl bootout") {
		t.Fatalf("booted out another cluster's agent: %v", fake.calls)
	}
	fake.loaded = server.data
	server.stopAgent(context.Background())
	if !fake.did("launchctl bootout") {
		t.Fatal("own agent not stopped")
	}
}

func TestPrintedAgentData(t *testing.T) {
	out := "x = {\n\tprogram = /p\n\targuments = {\n\t\t/p/postgres\n\t\t-D\n\t\t/a b/pgdata\n\t}\n}"
	if got := printedAgentData(out); got != "/a b/pgdata" {
		t.Fatalf("got %q", got)
	}
	if got := printedAgentData("arguments = {\n\t/p\n}"); got != "" {
		t.Fatalf("got %q", got)
	}
	if got := agentPlistData(LaunchAgentPlist("l", "/p", "/x & y/pgdata", "/log")); got != "/x & y/pgdata" {
		t.Fatalf("got %q", got)
	}
}

func TestServiceLeavesTheAgentAloneWhenLaunchdCannotBeRead(t *testing.T) {
	// A transient launchctl failure is not « no job loaded »: never on an error path.
	fake := &launchdFake{printErr: true}
	var logs []string
	server, plist := agentServer(t, fake, &logs)
	if _, err := server.startService(context.Background()); err == nil {
		t.Fatal("startService must refuse when launchd cannot be read")
	}
	_ = os.MkdirAll(filepath.Dir(plist), 0o755)
	_ = os.WriteFile(plist, []byte(LaunchAgentPlist(LaunchAgentLabel, "/opt/pg/bin/postgres", server.data, "/log")), 0o644)
	server.stopAgent(context.Background())
	if fake.did("launchctl bootout") || fake.did("launchctl bootstrap") || fake.did("launchctl kickstart") {
		t.Fatalf("acted on an unreadable launchd answer: %v", fake.calls)
	}
	if len(logs) < 2 || !strings.Contains(logs[0], "ALERTE") || !strings.Contains(logs[1], "ALERTE") {
		t.Fatalf("no loud log: %v", logs)
	}
}

func TestSameDataDirResolvesSymlinks(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	_ = os.Mkdir(real, 0o755)
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if !sameDataDir(link, real+"/") || sameDataDir(real, dir) {
		t.Fatal("sameDataDir")
	}
}
