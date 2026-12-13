package pgserver

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// fakeOS is the process table and the journal of a test cluster.
type fakeOS struct {
	mu      sync.Mutex
	procs   []Proc
	killed  []int
	journal []string
}

func (f *fakeOS) list() ([]Proc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Proc(nil), f.procs...), nil
}

func (f *fakeOS) kill(pid int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killed = append(f.killed, pid)
	kept := f.procs[:0]
	for _, proc := range f.procs {
		if proc.PID != pid {
			kept = append(kept, proc)
		}
	}
	f.procs = kept
	return nil
}

func (f *fakeOS) note(message string) {
	f.mu.Lock()
	f.journal = append(f.journal, message)
	f.mu.Unlock()
}

func (f *fakeOS) journaled(part string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, line := range f.journal {
		if strings.Contains(line, part) {
			return true
		}
	}
	return false
}

// closedPort returns a localhost port nothing listens on.
func closedPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	return port
}

func testServer(t *testing.T, fake *fakeOS) *Server {
	t.Helper()
	root := t.TempDir()
	bin := filepath.Join(root, "postgres-"+Version, "bin")
	data := filepath.Join(root, "pgdata")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	server := &Server{
		cfg:   Config{Root: root, Procs: fake.list, Kill: fake.kill, Journal: fake.note},
		bin:   bin,
		data:  data,
		creds: Credentials{User: User, Password: "x", Port: closedPort(t)},
	}
	server.runFn = func(context.Context, string, ...string) (string, error) {
		return "", errors.New("pas de pg_ctl dans ce test")
	}
	return server
}

func writePidFile(t *testing.T, server *Server, pid int, status string) {
	t.Helper()
	content := fmt.Sprintf("%d\n%s\n1700000000\n%d\n\nlocalhost\n  1  2\n%s\n", pid, server.data, server.creds.Port, status)
	if err := os.WriteFile(filepath.Join(server.data, "postmaster.pid"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (server *Server) image(name string) string { return filepath.Join(server.bin, exeName(name)) }

// v0.5.2 bug: after a power loss postmaster.pid named a PID reused by another
// program; the start waited for it, then pg_ctl failed. The file is now
// removed (journaled) and no foreign process is touched.
func TestStalePidOfAnotherProgramIsRemoved(t *testing.T) {
	fake := &fakeOS{procs: []Proc{{PID: 4242, Image: `C:\Windows\explorer.exe`}}}
	server := testServer(t, fake)
	writePidFile(t, server, 4242, "ready")
	ready, err := server.recoverStale(context.Background())
	if err != nil || ready {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	if _, err := os.Stat(filepath.Join(server.data, "postmaster.pid")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("postmaster.pid périmé conservé: %v", err)
	}
	if len(fake.killed) != 0 {
		t.Fatalf("processus étranger arrêté: %v", fake.killed)
	}
	if !fake.journaled("postmaster.pid périmé") {
		t.Fatalf("réparation non journalisée: %v", fake.journal)
	}
}

func TestStalePidOfDeadProcessIsRemoved(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	writePidFile(t, server, 999999, "ready")
	if _, err := server.recoverStale(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(server.data, "postmaster.pid")) {
		t.Fatal("postmaster.pid conservé")
	}
}

// Children that survived a killed postmaster hold the shared memory: they are
// stopped (ours only), and a pid file of ours left behind is removed.
func TestOrphanChildrenAreStopped(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	fake.procs = []Proc{
		{PID: 11, PPID: 10, Image: server.image("postgres")},
		{PID: 12, PPID: 10, Image: server.image("postgres")},
		{PID: 13, Image: `C:\Users\autre\AppData\Local\RadexPaieRH\postgres\postgres-17.12.0\bin\postgres.exe`},
		{PID: 14, Image: ""}, // another account's process: no image
	}
	writePidFile(t, server, 10, "ready")
	if _, err := server.recoverStale(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(fake.killed) != "[11 12]" {
		t.Fatalf("arrêtés: %v (seuls 11 et 12 sont à nous)", fake.killed)
	}
	if fileExists(filepath.Join(server.data, "postmaster.pid")) || !fake.journaled("orphelins") {
		t.Fatalf("pid file ou journal: %v", fake.journal)
	}
}

// A postmaster of ours that is alive but never answers is hung: stopped with
// its children after hungWait.
func TestHungPostmasterIsStopped(t *testing.T) {
	saved := hungWait
	hungWait = 700 * time.Millisecond
	defer func() { hungWait = saved }()
	fake := &fakeOS{}
	server := testServer(t, fake)
	fake.procs = []Proc{{PID: 20, Image: server.image("postgres")}, {PID: 21, PPID: 20, Image: server.image("postgres")}}
	writePidFile(t, server, 20, "ready")
	started := time.Now()
	ready, err := server.recoverStale(context.Background())
	if err != nil || ready {
		t.Fatalf("ready=%v err=%v", ready, err)
	}
	if time.Since(started) < hungWait {
		t.Fatal("pas d'attente avant l'arrêt forcé")
	}
	if len(fake.killed) != 2 || !fake.journaled("ne répondait plus") {
		t.Fatalf("killed=%v journal=%v", fake.killed, fake.journal)
	}
}

// Ownership needs the binaries inside the root: shared dev binaries never
// lead to killing another cluster's processes.
func TestNoProcessInspectionWithSharedBinaries(t *testing.T) {
	server := &Server{cfg: Config{Root: t.TempDir()}, bin: "/opt/postgres/bin"}
	if _, ok := server.ownProcs(); ok {
		t.Fatal("binaires partagés: l'inspection des processus doit être désactivée")
	}
}

// Credentials lost or corrupted: the cluster (data) is kept, a reset is
// planned with the port of postgresql.conf. v0.5.2 deleted pgdata here.
func TestLostCredentialsKeepTheCluster(t *testing.T) {
	for _, name := range []string{"absent", "corrompu"} {
		t.Run(name, func(t *testing.T) {
			fake := &fakeOS{}
			server := testServer(t, fake)
			completeCluster(t, server.data, 54400)
			if name == "corrompu" {
				if err := os.WriteFile(server.credentialsPath(), []byte(`{"user":"paiem`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := server.initCluster(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !server.needsReset || server.creds.Port != 54400 {
				t.Fatalf("needsReset=%v port=%d", server.needsReset, server.creds.Port)
			}
			if !fileExists(filepath.Join(server.data, "base", "16384", "1259")) {
				t.Fatal("données supprimées")
			}
			if name == "corrompu" {
				if matches, _ := filepath.Glob(server.credentialsPath() + ".illisible-*"); len(matches) != 1 {
					t.Fatal("fichier illisible non conservé à part")
				}
			}
		})
	}
}

// An interrupted initdb (no PG_VERSION, or never completed) is set aside and
// initdb runs again; older incomplete folders are removed.
func TestInterruptedInitdbIsSetAside(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	if err := os.WriteFile(filepath.Join(server.data, "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var initdb []string
	server.runFn = func(_ context.Context, name string, args ...string) (string, error) {
		initdb = append(initdb, filepath.Base(name))
		return "", errors.New("initdb simulé")
	}
	server.cfg.Port = 54401
	server.cfg.FreeSpace = func(string) (uint64, error) { return 1 << 40, nil }
	err := server.initCluster(context.Background())
	if telemetry.CodeOf(err) != telemetry.CodePGInitdbFailed || len(initdb) != 1 {
		t.Fatalf("err=%v runs=%v", err, initdb)
	}
	if matches, _ := filepath.Glob(server.data + ".incomplet-*"); len(matches) != 1 {
		t.Fatalf("dossier incomplet non mis de côté: %v", matches)
	}
}

func TestLowDiskSpaceIsExplained(t *testing.T) {
	server := testServer(t, &fakeOS{})
	server.cfg.FreeSpace = func(string) (uint64, error) { return 10 << 20, nil }
	err := server.checkSpace(server.cfg.Root, initdbSpace)
	if telemetry.CodeOf(err) != telemetry.CodePGDiskFull || !strings.Contains(err.Error(), "espace disque insuffisant") {
		t.Fatalf("err=%v", err)
	}
}

func TestPartialExtractionsAreCleaned(t *testing.T) {
	root := t.TempDir()
	old := filepath.Join(root, "postgres-partial-1")
	fresh := filepath.Join(root, "postgres-partial-2")
	for _, dir := range []string{old, fresh} {
		if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, past, past); err != nil {
		t.Fatal(err)
	}
	cleanPartials(root, false, nil)
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("ancienne extraction interrompue conservée")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("extraction en cours (autre processus) supprimée sans verrou")
	}
	cleanPartials(root, true, nil)
	if _, err := os.Stat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("verrou tenu: toutes les extractions interrompues doivent partir")
	}
}

// A refused password is ours to reset only when the listener is our
// postmaster; otherwise it is another program on the port.
func TestListenerOwnership(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	writePidFile(t, server, 30, "ready")
	if server.listenerIsOurs() {
		t.Fatal("aucun processus: pas notre serveur")
	}
	fake.procs = []Proc{{PID: 30, Image: `C:\Program Files\PostgreSQL\16\bin\postgres.exe`}}
	if server.listenerIsOurs() {
		t.Fatal("PostgreSQL d'un autre programme pris pour le nôtre")
	}
	fake.procs = []Proc{{PID: 30, Image: server.image("postgres")}}
	if !server.listenerIsOurs() {
		t.Fatal("notre postmaster non reconnu")
	}
}

func TestAuthFailureAndConfiguredPort(t *testing.T) {
	if !isAuthFailure(&pgconn.PgError{Code: "28P01"}) || isAuthFailure(errors.New("connection refused")) {
		t.Fatal("isAuthFailure")
	}
	data := t.TempDir()
	conf := "port = 5432\n# Radex Paie & RH : port 54329 occupé\nport = 54330\n#port = 1\n"
	if err := os.WriteFile(filepath.Join(data, "postgresql.conf"), []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := configuredPort(data); got != 54330 {
		t.Fatalf("port %d", got)
	}
}

// A pg_hba.conf left open by an interrupted reset is restored at the next start.
func TestInterruptedResetRestoresHBA(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	hba := filepath.Join(server.data, "pg_hba.conf")
	if err := os.WriteFile(hba, []byte("host all paiemaroc 127.0.0.1/32 trust\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(server.data, hbaBackupName), []byte("host all all 127.0.0.1/32 scram-sha-256\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := server.restoreHBA(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(hba)
	if strings.Contains(string(raw), "trust") || fileExists(filepath.Join(server.data, hbaBackupName)) {
		t.Fatalf("pg_hba.conf non restauré: %s", raw)
	}
}

// Crash loop: after MaxFailures failed restarts the watchdog stops trying,
// says so (« Réparer la base ») and journals it; Resume tries again.
func TestWatchdogGivesUpAfterRepeatedFailures(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	server.cfg.Mode = ModeProcess
	var restarts int
	var mu sync.Mutex
	server.runFn = func(context.Context, string, ...string) (string, error) {
		mu.Lock()
		restarts++
		mu.Unlock()
		return "FATAL: could not open file", errors.New("exit status 1")
	}
	w := server.Watch(context.Background(), WatchConfig{Interval: 10 * time.Millisecond, MinBackoff: 10 * time.Millisecond,
		MaxBackoff: 20 * time.Millisecond, MaxFailures: 3, Check: func(context.Context) error { return errors.New("down") }})
	defer w.Stop()
	deadline := time.Now().Add(20 * time.Second)
	for w.Health().State != HealthFailed && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if h := w.Health(); h.State != HealthFailed || !strings.Contains(h.Message, "Réparer la base") {
		t.Fatalf("health %+v", h)
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	gaveUpAt := restarts
	mu.Unlock()
	if gaveUpAt != 3 {
		t.Fatalf("%d redémarrages (attendu 3 puis arrêt)", gaveUpAt)
	}
	if !fake.journaled("abandonné") {
		t.Fatalf("journal: %v", fake.journal)
	}
	w.Resume()
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := restarts
		mu.Unlock()
		if n > gaveUpAt {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("Resume n'a pas relancé les essais")
}

// completeCluster writes the files of a finished initdb holding data.
func completeCluster(t *testing.T, data string, port int) {
	t.Helper()
	for path, content := range map[string]string{
		"PG_VERSION":          "17\n",
		"global/pg_control":   "x",
		"base/16384/1259":     "données",
		"postgresql.conf":     fmt.Sprintf("# initdb\n\n# Radex Paie & RH\nlisten_addresses = 'localhost'\nport = %d\n", port),
		"pg_hba.conf":         "host all all 127.0.0.1/32 scram-sha-256\n",
		"pg_wal/000000010000": "wal",
	} {
		full := filepath.Join(data, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Windows: backends outlive a killed postmaster and the pool still answers;
// the watchdog sees the postmaster gone and restarts.
func TestWatchdogNoticesAKilledPostmasterWhileBackendsAnswer(t *testing.T) {
	fake := &fakeOS{}
	server := testServer(t, fake)
	server.cfg.Mode = ModeProcess
	fake.procs = []Proc{{PID: 40, Image: server.image("postgres")}, {PID: 41, PPID: 40, Image: server.image("postgres")}}
	writePidFile(t, server, 40, "ready")
	restarted := make(chan struct{}, 1)
	server.runFn = func(context.Context, string, ...string) (string, error) {
		select {
		case restarted <- struct{}{}:
		default:
		}
		return "", errors.New("exit status 1")
	}
	w := server.Watch(context.Background(), WatchConfig{Interval: 10 * time.Millisecond, MinBackoff: 10 * time.Millisecond,
		Check: func(context.Context) error { return nil }}) // the pool still answers
	defer w.Stop()
	time.Sleep(100 * time.Millisecond)
	select {
	case <-restarted:
		t.Fatal("redémarrage alors que le postmaster vit")
	default:
	}
	_ = fake.kill(40)
	select {
	case <-restarted:
	case <-time.After(10 * time.Second):
		t.Fatal("postmaster tué non détecté")
	}
	if fake.journaled("orphelins") == false {
		t.Fatalf("enfants orphelins non arrêtés: %v", fake.journal)
	}
}
