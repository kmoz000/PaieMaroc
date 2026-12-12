package pgserver

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRunner records commands; reply decides each answer.
type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	reply func(ctx context.Context, name string, args []string) (string, error)
}

func (f *fakeRunner) run(ctx context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	f.mu.Unlock()
	return f.reply(ctx, name, args)
}

func (f *fakeRunner) called(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, call := range f.calls {
		if strings.HasPrefix(call, prefix) {
			return true
		}
	}
	return false
}

func fakeWindowsServer(t *testing.T, reply func(ctx context.Context, name string, args []string) (string, error)) (*Server, *fakeRunner) {
	root := t.TempDir()
	runner := &fakeRunner{reply: reply}
	server := &Server{cfg: Config{Root: root, Mode: ModeService, Service: ServiceName}, data: filepath.Join(root, "pgdata"), bin: root, runFn: runner.run}
	return server, runner
}

var errNoService = errors.New("exit status 1060")

// A standard user is never asked for administrator credentials: no elevated
// PowerShell at all, ErrNotAdministrator at once (Ensure then uses pg_ctl).
func TestStandardUserNeverTriggersElevation(t *testing.T) {
	server, runner := fakeWindowsServer(t, func(_ context.Context, name string, _ []string) (string, error) {
		if name == "sc.exe" {
			return "", errNoService
		}
		t.Errorf("unexpected command %s", name)
		return "", nil
	})
	started := time.Now()
	_, err := server.startWindowsService(context.Background(), false, "S-1-5-21-1-2-3-1001")
	if !errors.Is(err, ErrNotAdministrator) || time.Since(started) > time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(started))
	}
	if runner.called("powershell.exe") {
		t.Fatalf("elevation attempted for a standard user: %v", runner.calls)
	}
}

// A registered but stopped service is started with a plain sc start (no UAC).
func TestRegisteredServiceStartsWithoutElevation(t *testing.T) {
	server, runner := fakeWindowsServer(t, func(_ context.Context, name string, args []string) (string, error) {
		if name == "sc.exe" && args[0] == "query" {
			return "STATE : 1 STOPPED", nil
		}
		if name == "sc.exe" && args[0] == "start" {
			return "START_PENDING", nil
		}
		return "", errors.New("unexpected")
	})
	supervisor, err := server.startWindowsService(context.Background(), false, "")
	if err != nil || supervisor != "service Windows "+ServiceName || runner.called("powershell.exe") {
		t.Fatalf("supervisor %q, %v, calls %v", supervisor, err, runner.calls)
	}
}

// An elevation prompt nobody answers (or without a desktop) gives up after
// ElevationTimeout instead of blocking the start for ever.
func TestElevationPromptLeftOpenTimesOut(t *testing.T) {
	previous := ElevationTimeout
	ElevationTimeout = 200 * time.Millisecond
	t.Cleanup(func() { ElevationTimeout = previous })
	server, runner := fakeWindowsServer(t, func(ctx context.Context, name string, _ []string) (string, error) {
		if name == "powershell.exe" {
			<-ctx.Done() // Start-Process -Verb RunAs -Wait never returns
			return "", ctx.Err()
		}
		return "", errNoService
	})
	started := time.Now()
	_, err := server.startWindowsService(context.Background(), true, "S-1-5-21-1-2-3-1001")
	if err == nil || !strings.Contains(err.Error(), "sans réponse") || time.Since(started) > 3*time.Second {
		t.Fatalf("err = %v after %v", err, time.Since(started))
	}
	if !runner.called("powershell.exe") {
		t.Fatal("an administrator must still be offered the service")
	}
}

// « Installer le service Windows » stops the user's cluster, elevates, and
// starts the cluster again with pg_ctl when the elevation fails.
func TestInstallServiceFallsBackToProcessOnRefusal(t *testing.T) {
	server, runner := fakeWindowsServer(t, func(_ context.Context, name string, args []string) (string, error) {
		switch {
		case name == "sc.exe":
			return "", errNoService
		case name == "powershell.exe":
			return "", errors.New("exit status 1223") // UAC refused
		}
		return "", nil
	})
	server.Supervisor = "processus en arrière-plan"
	if !server.ServiceInstallable() {
		t.Fatal("process-mode cluster must be installable as a service")
	}
	if err := server.InstallService(context.Background()); err == nil {
		t.Fatal("refused elevation reported as success")
	}
	order := strings.Join(runner.calls, "\n")
	stop, elevate, start := strings.Index(order, " stop"), strings.Index(order, "powershell.exe"), strings.LastIndex(order, " start")
	if stop < 0 || elevate < stop || start < elevate || server.Supervisor != "processus en arrière-plan" {
		t.Fatalf("calls:\n%s\nsupervisor %q", order, server.Supervisor)
	}
}

func TestRootACLAndTooOpenDetection(t *testing.T) {
	user := "S-1-5-21-1-2-3-1001"
	plain := RootACL(user, false)
	if len(plain) != 3 || plain[0] != (RootACE{user, "F"}) {
		t.Fatalf("RootACL = %+v", plain)
	}
	withService := RootACL(user, true)
	if withService[len(withService)-1] != (RootACE{SIDNetworkService, "M"}) {
		t.Fatalf("NetworkService missing: %+v", withService)
	}
	cases := []struct {
		name      string
		protected bool
		present   []string
		open      bool
	}{
		{"inherited from ProgramData", false, []string{user, SIDSystem, SIDAdministrators}, true},
		{"BUILTIN\\Users", true, []string{user, SIDSystem, SIDAdministrators, "S-1-5-32-545"}, true},
		{"Everyone", true, []string{user, "S-1-1-0"}, true},
		{"NetworkService without service", true, []string{user, SIDNetworkService}, true},
		{"locked down", true, []string{user, SIDSystem, SIDAdministrators}, false},
	}
	for _, c := range cases {
		if got := ACLTooOpen(c.protected, c.present, plain); got != c.open {
			t.Errorf("%s: ACLTooOpen = %v", c.name, got)
		}
	}
	if !ValidSID(user) || ValidSID("WORKGROUP\\argon") || ValidSID("S-1-5-21-1'; x") {
		t.Fatal("ValidSID")
	}
}

// The root is protected before pg-credentials.json (the superuser password)
// exists, and again on every start (repair of older installs).
func TestRootIsSecuredBeforeCredentialsAreWritten(t *testing.T) {
	bin := os.Getenv("PAIEMAROC_PG_BIN")
	if bin == "" {
		t.Skip("PAIEMAROC_PG_BIN non défini")
	}
	root := t.TempDir()
	var secured []bool // credentials present at each call
	previous := secureRootHook
	secureRootHook = func(_ context.Context, server *Server) error {
		_, err := os.Stat(server.credentialsPath())
		secured = append(secured, err == nil)
		return nil
	}
	t.Cleanup(func() { secureRootHook = previous })
	cfg := Config{Root: root, BinDir: bin, Port: freeTestPort(t), Mode: ModeProcess}
	server, err := Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Stop(context.Background()) })
	if _, err := Ensure(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if len(secured) != 2 || secured[0] {
		t.Fatalf("secure calls (credentials present?) = %v", secured)
	}
}

func freeTestPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
