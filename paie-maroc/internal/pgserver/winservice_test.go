package pgserver

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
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

var errNoService = errors.New("exit status 1060")

func TestRootACLAndTooOpenDetection(t *testing.T) {
	user := "S-1-5-21-1-2-3-1001"
	plain := RootACL(user)
	if len(plain) != 3 || plain[0] != (RootACE{user, "F"}) || plain[1].SID != SIDSystem || plain[2].SID != SIDAdministrators {
		t.Fatalf("RootACL = %+v", plain)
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
		{"NetworkService of the old service", true, []string{user, "S-1-5-20"}, true},
		{"another Windows account", true, []string{user, "S-1-5-21-1-2-3-1002"}, true},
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
