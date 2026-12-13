package pgserver

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

var migrationNow = time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)

// machineCluster writes a stopped machine-wide cluster (ProgramData layout).
func machineCluster(t *testing.T, root string) {
	t.Helper()
	for name, content := range map[string]string{
		"pgdata/PG_VERSION":               "17\n",
		"pgdata/postgresql.conf":          "port = 54329\n",
		"pgdata/base/16384/1259":          "payroll rows",
		"pgdata/global/pg_control":        "control",
		"pg-credentials.json":             `{"user":"paiemaroc","password":"secret","port":54329,"version":"17.12.0"}`,
		"postgres-17.12.0/bin/pg_ctl.exe": "",
		"postgres-17.12.0/bin/pg_ctl":     "",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

type perUserFixture struct {
	programData, newRoot, current, legacy string
	runner                                *fakeRunner
	opts                                  PerUserOptions
}

func newPerUserFixture(t *testing.T, reply func(ctx context.Context, name string, args []string) (string, error)) *perUserFixture {
	t.Helper()
	base := t.TempDir()
	f := &perUserFixture{
		programData: filepath.Join(base, "ProgramData"),
		newRoot:     filepath.Join(base, "Users", "argon", "AppData", "Local", "RadexPaieRH", "postgres"),
	}
	f.current = filepath.Join(f.programData, "RadexPaieRH", "postgres")
	f.legacy = filepath.Join(f.programData, "PaieMaroc", "postgres")
	if reply == nil {
		reply = func(_ context.Context, name string, _ []string) (string, error) {
			if name == "sc.exe" {
				return "", errNoService
			}
			return "", nil
		}
	}
	f.runner = &fakeRunner{reply: reply}
	f.opts = PerUserOptions{
		NewRoot:  f.newRoot,
		Legacy:   []LegacyRoot{{Root: f.current, Service: ServiceName}, {Root: f.legacy, Service: LegacyServiceName}},
		Run:      f.runner.run,
		Alive:    func(int) bool { return false },
		Answers:  func(context.Context, Credentials) bool { return false },
		Now:      func() time.Time { return migrationNow },
		StopWait: 200 * time.Millisecond,
	}
	return f
}

func (f *perUserFixture) elevated() bool { return f.runner.called("powershell.exe") }

func TestPerUserFreshInstallUsesProfile(t *testing.T) {
	f := newPerUserFixture(t, nil)
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.newRoot || place.InPlace || place.Notice != nil || place.Source != "" || f.elevated() {
		t.Fatalf("place = %+v", place)
	}
}

// A machine-wide cluster this account can read is copied into the profile;
// the source stays untouched until the copy has opened (Finalize), then is
// renamed *.migre-<date>, never deleted.
func TestPerUserMigratesReadableMachineCluster(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	if err := os.WriteFile(filepath.Join(f.current, "pgdata", "postmaster.pid"), []byte("999999\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.newRoot || place.InPlace || place.Source != f.current || place.Notice == nil || place.Notice.Kind != NoticeMigrated {
		t.Fatalf("place = %+v", place)
	}
	if place.Fallback == nil || place.Fallback.Root != f.current || !place.Fallback.InPlace {
		t.Fatalf("fallback = %+v", place.Fallback)
	}
	raw, err := os.ReadFile(filepath.Join(f.newRoot, "pgdata", "base", "16384", "1259"))
	if err != nil || string(raw) != "payroll rows" {
		t.Fatalf("copied data = %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(f.newRoot, "pgdata", "postmaster.pid")); !os.IsNotExist(err) {
		t.Fatal("postmaster.pid copied")
	}
	if _, err := os.Stat(filepath.Join(f.newRoot, "postgres-17.12.0")); !os.IsNotExist(err) {
		t.Fatal("binaries copied (they are extracted from the bundled archive)")
	}
	if !clusterPresent(f.current) {
		t.Fatal("source touched before the copy opened")
	}
	if f.elevated() {
		t.Fatal("UAC prompt during migration")
	}
	if err := place.Finalize(migrationNow); err != nil {
		t.Fatal(err)
	}
	renamed := f.current + ".migre-20261213"
	if !clusterPresent(renamed) || clusterPresent(f.current) {
		t.Fatalf("source not renamed to %s", renamed)
	}
	again := PlacePerUser(context.Background(), f.opts)
	if again.Root != f.newRoot || again.Notice != nil || again.Source != "" {
		t.Fatalf("second start = %+v", again)
	}
}

// The update was rolled back before the copy opened: the old version kept
// writing to the source, so the next start copies it again (the provisional
// copy is set aside, not deleted).
func TestPerUserRecopiesWhenSourceNeverFinalized(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	_ = PlacePerUser(context.Background(), f.opts)
	if err := os.WriteFile(filepath.Join(f.current, "pgdata", "base", "16384", "1259"), []byte("rows written after rollback"), 0o600); err != nil {
		t.Fatal(err)
	}
	place := PlacePerUser(context.Background(), f.opts)
	raw, _ := os.ReadFile(filepath.Join(f.newRoot, "pgdata", "base", "16384", "1259"))
	if place.Source != f.current || string(raw) != "rows written after rollback" {
		t.Fatalf("place %+v, data %q", place, raw)
	}
	aside, _ := filepath.Glob(f.newRoot + ".copie-provisoire-*")
	if len(aside) != 1 {
		t.Fatalf("provisional copy not kept: %v", aside)
	}
}

// The old service still runs the cluster and a standard session cannot stop
// it: the cluster is used in place, a notice offers the one-time button, and
// nothing is elevated.
func TestPerUserKeepsServiceClusterInPlaceWithoutUAC(t *testing.T) {
	f := newPerUserFixture(t, func(_ context.Context, name string, args []string) (string, error) {
		if name == "sc.exe" && args[1] == ServiceName {
			if args[0] == "stop" {
				return "[SC] OpenService FAILED 5: Access is denied.", os.ErrPermission
			}
			return "STATE : 4 RUNNING", nil
		}
		if name == "sc.exe" {
			return "", errNoService
		}
		return "", nil
	})
	machineCluster(t, f.current)
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.current || !place.InPlace || place.Notice == nil || place.Notice.Kind != NoticeService {
		t.Fatalf("place = %+v", place)
	}
	if len(place.Services) != 1 || place.Services[0] != ServiceName || f.elevated() {
		t.Fatalf("services %v, elevated %v", place.Services, f.elevated())
	}
	if clusterPresent(f.newRoot) {
		t.Fatal("running cluster copied")
	}
}

// Another account owns the machine-wide cluster: a fresh private cluster and
// a notice explaining how to bring the data over.
func TestPerUserForeignClusterGetsFreshDatabaseAndNotice(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions Unix requises")
	}
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	if err := os.Chmod(filepath.Join(f.current, "pgdata"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(f.current, "pgdata"), 0o700) })
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.newRoot || place.InPlace || place.Source != "" || place.Notice == nil || place.Notice.Kind != NoticeForeign {
		t.Fatalf("place = %+v", place)
	}
	for _, want := range []string{"autre compte Windows", "Sauvegarder", "restaurez", f.current} {
		if !strings.Contains(place.Notice.Message, want) {
			t.Errorf("notice lacks %q: %s", want, place.Notice.Message)
		}
	}
}

// Account A already moved the cluster: account B is told so instead of
// silently getting an empty database.
func TestPerUserClusterMovedByAnotherAccount(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current+".migre-20261201")
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.newRoot || place.Notice == nil || place.Notice.Kind != NoticeMoved {
		t.Fatalf("place = %+v", place)
	}
	// Same when the source could only be marked.
	g := newPerUserFixture(t, nil)
	machineCluster(t, g.current)
	if err := os.WriteFile(filepath.Join(g.current, MovedMarkerName), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if place := PlacePerUser(context.Background(), g.opts); place.Notice == nil || place.Notice.Kind != NoticeMoved || place.InPlace {
		t.Fatalf("marked source: %+v", place)
	}
}

// A copy that fails leaves the source untouched and removes only our partial copy.
func TestPerUserFailedCopyUsesSourceInPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("liens symboliques")
	}
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	if err := os.Symlink("/tmp", filepath.Join(f.current, "pgdata", "pg_tblspc_link")); err != nil {
		t.Fatal(err)
	}
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.current || !place.InPlace || place.Notice == nil || place.Notice.Kind != NoticeFailed {
		t.Fatalf("place = %+v", place)
	}
	if partial, _ := filepath.Glob(filepath.Join(f.newRoot, "pgdata.copie-*")); len(partial) != 0 || clusterPresent(f.newRoot) {
		t.Fatalf("partial copy left: %v", partial)
	}
	if !clusterPresent(f.current) {
		t.Fatal("source damaged")
	}
}

// Our own pg_ctl process still runs the old cluster: stopped first, then copied.
func TestPerUserStopsOwnServerBeforeCopy(t *testing.T) {
	stopped := false
	f := newPerUserFixture(t, func(_ context.Context, name string, args []string) (string, error) {
		if name == "sc.exe" {
			return "", errNoService
		}
		if strings.Contains(name, "pg_ctl") && len(args) > 0 && args[len(args)-1] == "stop" {
			stopped = true
		}
		return "", nil
	})
	machineCluster(t, f.current)
	if err := os.WriteFile(filepath.Join(f.current, "pgdata", "postmaster.pid"), []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.opts.Alive = func(int) bool { return !stopped }
	place := PlacePerUser(context.Background(), f.opts)
	if !stopped || place.InPlace || !clusterPresent(f.newRoot) {
		t.Fatalf("stopped %v, place %+v", stopped, place)
	}
	// A server that will not stop is never copied.
	g := newPerUserFixture(t, nil)
	machineCluster(t, g.current)
	if err := os.WriteFile(filepath.Join(g.current, "pgdata", "postmaster.pid"), []byte("4242\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	g.opts.Alive = func(int) bool { return true }
	if place := PlacePerUser(context.Background(), g.opts); !place.InPlace || clusterPresent(g.newRoot) {
		t.Fatalf("running server copied: %+v", place)
	}
}

// Without the right to rename the old folder (another account created its
// parent), Finalize leaves a marker inside it instead.
func TestPerUserFinalizeMarksWhenRenameRefused(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("permissions Unix requises")
	}
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	place := PlacePerUser(context.Background(), f.opts)
	parent := filepath.Dir(f.current)
	if err := os.Chmod(parent, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	if err := place.Finalize(migrationNow); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.current, MovedMarkerName)); err != nil {
		t.Fatalf("marker missing: %v", err)
	}
	record, _ := readMigrationRecord(f.newRoot)
	if !record.Finalized {
		t.Fatal("record not finalized")
	}
}

func TestPerUserDevelopmentBuildNeverMoves(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	f.opts.NoMove = true
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.current || !place.InPlace || clusterPresent(f.newRoot) {
		t.Fatalf("place = %+v", place)
	}
}

func TestFreePortSkipsBusyPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	busy := listener.Addr().(*net.TCPAddr).Port
	port, err := FreePort(busy)
	if err != nil || port == busy {
		t.Fatalf("FreePort(%d) = %d, %v", busy, port, err)
	}
}

// The stored port is taken (another Windows session's cluster): the cluster
// moves to a free port, in postgresql.conf and pg-credentials.json.
func TestRelocatePortRewritesConfAndCredentials(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	busy := listener.Addr().(*net.TCPAddr).Port
	root := t.TempDir()
	server := &Server{cfg: Config{Root: root, Mode: ModeProcess}, data: filepath.Join(root, "pgdata"),
		creds: Credentials{User: User, Password: "x", Port: busy}}
	if err := os.MkdirAll(server.data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server.data, "postgresql.conf"), []byte("port = "+strconv.Itoa(busy)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := server.relocatePort(); err != nil {
		t.Fatal(err)
	}
	if server.creds.Port == busy {
		t.Fatal("port unchanged")
	}
	conf, _ := os.ReadFile(filepath.Join(server.data, "postgresql.conf"))
	lines := strings.Split(strings.TrimSpace(string(conf)), "\n")
	if lines[len(lines)-1] != "port = "+strconv.Itoa(server.creds.Port) {
		t.Fatalf("conf = %s", conf)
	}
	var stored Credentials
	raw, _ := os.ReadFile(server.credentialsPath())
	if json.Unmarshal(raw, &stored) != nil || stored.Port != server.creds.Port || stored.Password != "x" {
		t.Fatalf("credentials = %s", raw)
	}
}

// A still-starting own postmaster is waited for, not mistaken for a foreign
// program on the port.
func TestOwnPostmasterRecognised(t *testing.T) {
	root := t.TempDir()
	server := &Server{cfg: Config{Root: root, Alive: func(pid int) bool { return pid == 4242 }}, data: filepath.Join(root, "pgdata"),
		creds: Credentials{Port: 55001}}
	if err := os.MkdirAll(server.data, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(content string) {
		if err := os.WriteFile(filepath.Join(server.data, "postmaster.pid"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("4242\n/data\n1700000000\n55001\n\nlocalhost\n")
	if !server.ownPostmasterRunning() {
		t.Fatal("own postmaster not recognised")
	}
	write("4242\n/data\n1700000000\n55002\n")
	if server.ownPostmasterRunning() {
		t.Fatal("other port accepted")
	}
	write("4343\n/data\n1700000000\n55001\n")
	if server.ownPostmasterRunning() {
		t.Fatal("dead pid accepted")
	}
}

// Fast user switching: the other session's postmaster may be invisible to
// process checks; a server answering with the source's credentials means
// the files are live, and they are never copied.
func TestPerUserNeverCopiesClusterThatStillAnswers(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	f.opts.Answers = func(_ context.Context, creds Credentials) bool {
		return creds.Port == 54329 && creds.Password == "secret"
	}
	place := PlacePerUser(context.Background(), f.opts)
	if place.Root != f.current || !place.InPlace || clusterPresent(f.newRoot) || place.Notice == nil || place.Notice.Kind != NoticeFailed {
		t.Fatalf("live cluster copied: %+v", place)
	}
}

// Once the copy has opened it is the user's database: a source that could
// not be retired never causes it to be replaced by a new copy.
func TestPerUserOpenedCopyIsNeverReplaced(t *testing.T) {
	f := newPerUserFixture(t, nil)
	machineCluster(t, f.current)
	place := PlacePerUser(context.Background(), f.opts)
	if err := place.MarkOpened(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.newRoot, "pgdata", "base", "16384", "1259"), []byte("work done in the profile"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Finalize never ran (crash): the next start keeps the copy and retries.
	again := PlacePerUser(context.Background(), f.opts)
	raw, _ := os.ReadFile(filepath.Join(f.newRoot, "pgdata", "base", "16384", "1259"))
	if string(raw) != "work done in the profile" || again.Source != f.current || again.InPlace {
		t.Fatalf("opened copy replaced: %q, %+v", raw, again)
	}
	if aside, _ := filepath.Glob(f.newRoot + ".copie-provisoire-*"); len(aside) != 0 {
		t.Fatalf("set aside: %v", aside)
	}
	if err := again.Finalize(migrationNow); err != nil || clusterPresent(f.current) {
		t.Fatalf("source not retired: %v", err)
	}
}

// A service whose stop is refused is used in place at once (no 30 s wait).
func TestPerUserRefusedServiceStopDoesNotWait(t *testing.T) {
	f := newPerUserFixture(t, func(_ context.Context, name string, args []string) (string, error) {
		if name == "sc.exe" && args[1] == ServiceName {
			if args[0] == "stop" {
				return "Access is denied.", os.ErrPermission
			}
			return "STATE : 4 RUNNING", nil
		}
		if name == "sc.exe" {
			return "", errNoService
		}
		return "", nil
	})
	f.opts.StopWait = 10 * time.Second
	machineCluster(t, f.current)
	started := time.Now()
	place := PlacePerUser(context.Background(), f.opts)
	if !place.InPlace || time.Since(started) > 2*time.Second {
		t.Fatalf("waited %s: %+v", time.Since(started), place)
	}
}
