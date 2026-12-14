// Package pgserver installs, starts and supervises the PostgreSQL server that
// ships with Radex Paie & RH. The server listens on localhost only and keeps running
// in the background (launchd agent on macOS, the user's own pg_ctl process on
// Windows and Linux) so the desktop app connects to it with pgx. Every OS
// account has its own private cluster in its profile.
package pgserver

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/ulikunitz/xz"
)

// Version is the bundled PostgreSQL build (zonky embedded-postgres-binaries).
const Version = "17.12.0"

// longRootLimit: longer cluster roots are used through their 8.3 form.
const longRootLimit = 120

// DefaultPort is the first localhost port tried for a new cluster. Each
// account's cluster gets its own free port at initdb (two Windows sessions
// may run side by side), stored in pg-credentials.json.
const DefaultPort = 54329

// portSearchSpan is how many ports after the preferred one are tried.
const portSearchSpan = 200

// StartTimeout bounds a cold start: the first start on Windows (antivirus
// scanning fresh binaries, initdb) has been measured near 100 s.
var StartTimeout = 180 * time.Second

// User is the superuser created by initdb; Database is the payroll database.
// Both keep their pre-rename names: they live inside existing clusters and
// are never shown to users.
const (
	User     = "paiemaroc"
	Database = "paiemaroc"
)

// Config locates the binaries and the cluster.
type Config struct {
	// Root holds the extracted binaries, the cluster (pgdata) and credentials.
	Root string
	// Archive is the bundled .txz; ignored when BinDir is set.
	Archive string
	// BinDir points at already-extracted binaries (dev, tests).
	BinDir string
	// Port forces the cluster's port at initdb (tests, e2e); 0 picks the
	// first free port from DefaultPort.
	Port int
	// Mode selects how the server is kept alive: ModeService (OS service,
	// default for the desktop app) or ModeProcess (detached pg_ctl, tests).
	Mode Mode
	// Log receives progress lines; may be nil.
	Log func(string)
	// Service names the launchd agent (macOS) or Windows service supervising
	// the cluster; "" means the current name (LaunchAgentLabel / ServiceName).
	// Installations still running on their pre-rename folder pass the legacy
	// name so that one cluster never has two supervisors.
	Service string
	// KeepACL leaves the root's permissions alone: a machine-wide cluster of
	// an earlier version used in place until it can be moved (rewriting its
	// ACL would lock another Windows account out).
	KeepACL bool
	// Alive reports whether a process exists (postmaster.pid); nil = the OS.
	Alive func(pid int) bool
	// Procs lists the PostgreSQL processes (nil = the OS on Windows; macOS
	// and Linux rely on pg_ctl status). Kill stops one (nil = the OS).
	Procs func() ([]Proc, error)
	Kill  func(pid int) error
	// FreeSpace reports the bytes available on a path's volume (nil = the OS).
	FreeSpace func(path string) (uint64, error)
	// Progress receives the steps of a start (UI progress screen); may be nil.
	Progress func(Progress)
	// Journal receives each recovery performed (diagnostic journal); may be nil.
	Journal func(message string)
	// LockWait bounds the wait for another instance holding the cluster
	// (default 5 min).
	LockWait time.Duration
}

// Mode is the supervision strategy.
type Mode int

const (
	ModeService Mode = iota
	ModeProcess
)

// Credentials are generated once at initdb and stored next to the cluster.
type Credentials struct {
	User     string `json:"user"`
	Password string `json:"password"`
	Port     int    `json:"port"`
	Version  string `json:"version"`
}

// Names of the OS services supervising the cluster, current and pre-rename.
const (
	LaunchAgentLabel       = "ma.radex.paierh.postgres"
	LegacyLaunchAgentLabel = "ma.paiemaroc.postgres"
	ServiceName            = "RadexPaieRHDB"
	LegacyServiceName      = "PaieMarocDB"
)

func (server *Server) serviceName() string {
	if server.cfg.Service != "" {
		return server.cfg.Service
	}
	if runtime.GOOS == "windows" {
		return ServiceName
	}
	return LaunchAgentLabel
}

// Server is a running, reachable cluster.
type Server struct {
	cfg   Config
	bin   string
	data  string
	creds Credentials
	// How the server is kept alive, for the settings screen.
	Supervisor string
	// runFn replaces run in tests (fake runner).
	runFn func(ctx context.Context, name string, args ...string) (string, error)
	// needsReset: the cluster exists but its credentials were lost or no
	// longer match (see resetPassword).
	needsReset bool
}

// ErrNoBinaries means neither an archive nor a bin dir could be found.
var ErrNoBinaries = telemetry.WithCode(telemetry.CodePGNoBinaries, errors.New("pgserver: binaires PostgreSQL introuvables"))

// Ensure installs (first run), repairs, starts and waits for the cluster.
// See recover.go for the self-healing decisions.
func Ensure(ctx context.Context, cfg Config) (*Server, error) {
	if cfg.Root == "" {
		return nil, errors.New("pgserver: Root requis")
	}
	if err := os.MkdirAll(cfg.Root, 0o700); err != nil {
		return nil, notWritable(cfg.Root, err)
	}
	// PostgreSQL on Windows is not long-path aware: a deep profile folder
	// (redirected, long user name) goes past MAX_PATH inside pgdata. The
	// 8.3 form of the same folder is used then.
	if len(cfg.Root) > longRootLimit {
		if short := shortPath(cfg.Root); short != "" && len(short) < len(cfg.Root) {
			cfg.Root = short
		}
	}
	server := &Server{cfg: cfg, data: filepath.Join(cfg.Root, "pgdata")}
	server.progress(PhasePreparing, 1, "Préparation de la base de données…")
	if err := checkWritable(cfg.Root); err != nil {
		return nil, notWritable(cfg.Root, err)
	}
	wait := cfg.LockWait
	if wait <= 0 {
		wait = 5 * time.Minute
	}
	unlock, err := lockRoot(cfg.Root, wait)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// Before any file (credentials, pgdata) is written: on Windows the root
	// would otherwise inherit ProgramData's ACL, readable by every user.
	// Re-applied on every start to repair older installs.
	if !cfg.KeepACL {
		if err := secureRootHook(ctx, server); err != nil {
			server.logf("Droits du dossier PostgreSQL non restreints: %v", err)
		}
	}
	bin, err := server.binaries()
	if err != nil {
		return nil, err
	}
	server.bin = bin
	if err := server.restoreHBA(); err != nil {
		server.logf("pg_hba.conf non restauré : %v", err)
	}
	if err := server.initCluster(ctx); err != nil {
		return nil, err
	}
	server.progress(PhaseStarting, 80, "Démarrage de la base de données…")
	if !server.needsReset {
		err := server.ping(ctx)
		if err == nil {
			server.Supervisor = "déjà démarré"
			return server, server.ensureDatabase(ctx, Database)
		}
		if isAuthFailure(err) && server.listenerIsOurs() {
			server.journal("Le mot de passe enregistré ne correspond plus à la base : réinitialisation.")
			server.needsReset = true
		}
	}
	if server.needsReset {
		if err := server.resetPassword(ctx); err != nil {
			return nil, err
		}
		server.needsReset = false
	}
	ready, err := server.recoverStale(ctx)
	if err != nil {
		return nil, err
	}
	if ready {
		server.Supervisor = "déjà démarré"
		return server, server.ensureDatabase(ctx, Database)
	}
	if err := server.start(ctx); err != nil {
		return nil, err
	}
	server.progress(PhaseStarting, 88, "Ouverture de la base de données…")
	if err := server.waitReady(ctx, StartTimeout); err != nil {
		return nil, telemetry.WithCode(telemetry.CodePGNotResponding, fmt.Errorf("pgserver: PostgreSQL ne répond pas sur localhost:%d: %w%s", server.creds.Port, err, server.logTail()))
	}
	if err := server.ensureDatabase(ctx, Database); err != nil {
		return nil, err
	}
	return server, nil
}

// checkWritable creates and removes a file in dir (read-only profile,
// redirected folder without rights).
func checkWritable(dir string) error {
	probe := filepath.Join(dir, ".ecriture-test")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		return err
	}
	return os.Remove(probe)
}

func notWritable(dir string, err error) error {
	return telemetry.WithCode(telemetry.CodePGDataReadOnly, fmt.Errorf(
		"pgserver: le dossier de la base de données %s n'est pas accessible en écriture (%v) : vérifiez l'espace disque et les droits de votre profil Windows, puis cliquez sur « Réessayer »", dir, err))
}

// DSN returns a pgx connection string for database.
func (server *Server) DSN(database string) string {
	return DSN(server.creds, database)
}

// DSN builds a localhost connection string.
func DSN(creds Credentials, database string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword(creds.User, creds.Password),
		Host: "127.0.0.1:" + strconv.Itoa(creds.Port), Path: "/" + database}
	u.RawQuery = "sslmode=disable&application_name=RadexPaieRH"
	return u.String()
}

// BinDir is the directory holding postgres, initdb and pg_ctl.
func (server *Server) BinDir() string { return server.bin }

// DataDir is the cluster directory.
func (server *Server) DataDir() string { return server.data }

// Port is the listening port.
func (server *Server) Port() int { return server.creds.Port }

// CreateDatabase creates database if it does not exist (tests use one per case).
func (server *Server) CreateDatabase(ctx context.Context, name string) error {
	return server.ensureDatabase(ctx, name)
}

// DropDatabase removes a database, terminating its connections.
func (server *Server) DropDatabase(ctx context.Context, name string) error {
	conn, err := pgx.Connect(ctx, server.DSN("postgres"))
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	return err
}

// Stop shuts the cluster down (tests and uninstall; the app leaves it running).
func (server *Server) Stop(ctx context.Context) error {
	_, err := server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-m", "fast", "-w", "stop")
	return err
}

func (server *Server) logf(format string, args ...any) {
	if server.cfg.Log != nil {
		server.cfg.Log(fmt.Sprintf(format, args...))
	}
}

func (server *Server) tool(name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(server.bin, name)
}

// binaries returns a bin directory, extracting the bundled archive once.
func (server *Server) binaries() (string, error) {
	cfg := server.cfg
	if cfg.BinDir != "" {
		return cfg.BinDir, nil
	}
	archive := cfg.Archive
	if archive == "" {
		archive = FindArchive()
	}
	if archive == "" {
		return "", ErrNoBinaries
	}
	return installBinaries(archive, cfg.Root, server)
}

// InstallBinaries extracts archive once into root/postgres-<Version> and
// returns its bin directory (tests share one extraction).
func InstallBinaries(archive, root string) (string, error) {
	return installBinaries(archive, root, nil)
}

// installBinaries extracts the archive when the binaries are missing or
// damaged (antivirus quarantine): to a postgres-partial-* folder renamed into
// place once complete, retried when an antivirus holds a file. With server
// (Ensure, root lock held) every interrupted extraction is removed first.
func installBinaries(archive, root string, server *Server) (string, error) {
	target := filepath.Join(root, "postgres-"+Version)
	bin := filepath.Join(target, "bin")
	journal := func(format string, args ...any) {
		if server != nil {
			server.journal(format, args...)
		}
	}
	cleanPartials(root, server != nil, func(line string) { journal("%s", line) })
	if _, err := os.Stat(target); err == nil || !errors.Is(err, fs.ErrNotExist) {
		verifyErr := verifyBinaries(bin)
		if verifyErr == nil {
			return bin, nil
		}
		if server == nil {
			return "", verifyErr
		}
		aside := uniquePath(target + ".defectueux-" + time.Now().Format("20060102-150405"))
		if err := retry(5, time.Second, func() error { return os.Rename(target, aside) }); err != nil {
			_ = os.RemoveAll(target)
		}
		if _, err := os.Stat(target); err == nil {
			return "", blockedBinaries(bin, verifyErr)
		}
		journal("Programmes PostgreSQL endommagés ou bloqués (%v) : nouvelle extraction.", verifyErr)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	if server != nil {
		if err := server.checkSpace(root, extractSpace); err != nil {
			return "", err
		}
		server.progress(PhaseExtracting, 5, "Installation de PostgreSQL…")
	}
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		tmp, err := os.MkdirTemp(root, "postgres-partial-")
		if err != nil {
			return "", err
		}
		err = extractTxz(archive, tmp, func(done, total int64) {
			if server != nil && total > 0 {
				server.progress(PhaseExtracting, 5+int(50*done/total), fmt.Sprintf("Installation de PostgreSQL… %d %%", 100*done/total))
			}
		})
		if err == nil {
			err = retry(10, 500*time.Millisecond, func() error { return os.Rename(tmp, target) })
			if err != nil {
				if verifyBinaries(bin) == nil {
					_ = os.RemoveAll(tmp)
					return bin, nil // extracted concurrently by another process
				}
			}
		}
		if err == nil {
			if err = verifyBinaries(bin); err == nil {
				return bin, nil
			}
			_ = os.RemoveAll(target)
		}
		_ = os.RemoveAll(tmp)
		lastErr = err
		if !transientFSError(err) {
			break
		}
		journal("Extraction de PostgreSQL gênée (%v) : nouvel essai %d/3.", err, attempt+1)
		time.Sleep(time.Duration(attempt) * 2 * time.Second)
	}
	if transientFSError(lastErr) {
		return "", blockedBinaries(bin, lastErr)
	}
	if isNoSpace(lastErr) {
		return "", telemetry.WithCode(telemetry.CodePGDiskFull, fmt.Errorf("pgserver: espace disque insuffisant pour installer PostgreSQL : libérez de la place puis cliquez sur « Réessayer » (%v)", lastErr))
	}
	return "", telemetry.WithCode(telemetry.CodePGExtractFailed, fmt.Errorf("pgserver: extraction de %s: %w", filepath.Base(archive), lastErr))
}

func isNoSpace(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "no space left") || strings.Contains(text, "not enough space") || strings.Contains(text, "disk is full")
}

func exeName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// ArchiveName is the bundled archive name for a platform. The macOS build
// ships universal binaries (x86_64 + arm64), so one archive serves both.
func ArchiveName(goos, goarch string) string {
	if goos == "darwin" {
		return "postgres-darwin.txz"
	}
	arch := map[string]string{"amd64": "x86_64", "arm64": "arm_64"}[goarch]
	return fmt.Sprintf("postgres-%s-%s.txz", goos, arch)
}

// FindArchive looks for the bundled archive next to the executable
// (Windows: postgres\, macOS: Contents/Resources/postgres/, Debian package:
// /usr/lib/radex-paierh/postgres/, or /usr/lib/paie-maroc/postgres/ for the
// pre-rename package) or at $RADEXPAIERH_PG_ARCHIVE / $PAIEMAROC_PG_ARCHIVE.
func FindArchive() string {
	if env := brand.Env("PG_ARCHIVE"); env != "" {
		return env
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return findArchiveNear(filepath.Dir(exe), ArchiveName(runtime.GOOS, runtime.GOARCH))
}

// findArchiveNear looks for the bundled archive relative to the executable's
// folder: postgres\ next to the exe (NSIS install, and the MSIX package
// folder under WindowsApps, read-only — extraction goes to ProgramData),
// Contents/Resources/postgres in a macOS bundle, the Debian location.
func findArchiveNear(dir, name string) string {
	for _, candidate := range []string{
		filepath.Join(dir, "postgres", name),
		filepath.Join(dir, "..", "Resources", "postgres", name),
		filepath.Join("/usr/lib/radex-paierh/postgres", name),
		filepath.Join("/usr/lib/paie-maroc/postgres", name),
	} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

func extractTxz(archive, target string, onProgress func(done, total int64)) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	var total int64
	if info, err := file.Stat(); err == nil {
		total = info.Size()
	}
	counted := &countingReader{reader: file, total: total, report: onProgress}
	reader, err := xz.NewReader(counted)
	if err != nil {
		return err
	}
	tr := tar.NewReader(reader)
	root := filepath.Clean(target) + string(os.PathSeparator)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		path := filepath.Join(target, filepath.FromSlash(header.Name))
		if !strings.HasPrefix(path+string(os.PathSeparator), root) && path != filepath.Clean(target) {
			return fmt.Errorf("chemin hors archive: %s", header.Name)
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, os.FileMode(header.Mode)&0o755|0o600)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(header.Linkname) || strings.HasPrefix(header.Linkname, "/") || strings.ContainsAny(header.Linkname, "\\:") || strings.Contains(header.Linkname, "..") {
				return fmt.Errorf("lien symbolique refusé: %s", header.Name)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.Symlink(header.Linkname, path); err != nil {
				return err
			}
		}
	}
}

// countingReader reports how much of the archive has been read.
type countingReader struct {
	reader io.Reader
	done   int64
	total  int64
	last   int64
	report func(done, total int64)
}

func (counter *countingReader) Read(p []byte) (int, error) {
	n, err := counter.reader.Read(p)
	counter.done += int64(n)
	if counter.report != nil && counter.total > 0 && counter.done-counter.last > counter.total/50 {
		counter.last = counter.done
		counter.report(counter.done, counter.total)
	}
	return n, err
}

func (server *Server) credentialsPath() string {
	return filepath.Join(server.cfg.Root, "pg-credentials.json")
}

// initCluster runs initdb once with a random password and C locale (no ICU).
// An existing cluster is never deleted: lost or corrupted credentials are
// rebuilt (port from postgresql.conf, new password set by resetPassword); a
// folder left by an interrupted initdb is set aside and initdb runs again.
func (server *Server) initCluster(ctx context.Context) error {
	creds, present, credErr := readCredentialsFile(server.credentialsPath())
	// A PG_VERSION that cannot be checked (antivirus lock, permissions, I/O
	// error) is not a missing one: nothing is set aside or initialised.
	if _, err := os.Stat(filepath.Join(server.data, "PG_VERSION")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return telemetry.WithCode(telemetry.CodePGInitdbFailed, fmt.Errorf("pgserver: dossier de la base illisible, aucune réinitialisation: %w", err))
	}
	hasVersion := fileExists(filepath.Join(server.data, "PG_VERSION"))
	if !hasVersion && clusterHoldsUserData(server.data) {
		// A user database is there: never treated as an interrupted initdb.
		return telemetry.WithCode(telemetry.CodePGInitdbFailed, errors.New("pgserver: la base existante est incomplète (PG_VERSION absent) ; elle est conservée telle quelle, aucune réinitialisation. Copiez le diagnostic pour le support : vos snapshots restent dans le dossier de données"))
	}
	if credErr == nil && hasVersion {
		server.creds = creds
		return nil
	}
	stamp := time.Now().Format("20060102-150405")
	// A cluster holding a user database keeps its data even without the
	// initdb marker: only its credentials are rebuilt.
	if hasVersion && (initdbCompleted(server.data) || present || clusterHoldsUserData(server.data)) {
		if present {
			aside := uniquePath(server.credentialsPath() + ".illisible-" + stamp)
			if err := os.Rename(server.credentialsPath(), aside); err != nil {
				return telemetry.WithCode(telemetry.CodePGCredentials, fmt.Errorf("pgserver: identifiants illisibles: %w", credErr))
			}
		}
		port := configuredPort(server.data)
		if port == 0 {
			port = DefaultPort
		}
		server.creds = Credentials{User: User, Port: port, Version: Version}
		server.needsReset = true
		state := "absents"
		if present {
			state = "illisibles"
		}
		server.journal("Identifiants de la base %s : la base existante est conservée, de nouveaux identifiants vont être créés.", state)
		return nil
	}
	entries, readErr := os.ReadDir(server.data)
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		return telemetry.WithCode(telemetry.CodePGInitdbFailed, fmt.Errorf("pgserver: dossier de la base illisible, aucune réinitialisation: %w", readErr))
	}
	if readErr == nil && len(entries) > 0 {
		// initdb interrupted (no PG_VERSION, or never completed): no user
		// data can be in it. Kept aside once; older leftovers are removed
		// only when they hold no user database either.
		old, _ := filepath.Glob(server.data + ".incomplet-*")
		for _, dir := range old {
			if !clusterHoldsUserData(dir) {
				_ = os.RemoveAll(dir)
			}
		}
		if err := os.Rename(server.data, uniquePath(server.data+".incomplet-"+stamp)); err != nil {
			return telemetry.WithCode(telemetry.CodePGInitdbFailed, fmt.Errorf("pgserver: dossier pgdata incomplet non déplacé: %w", err))
		}
		server.journal("Initialisation interrompue de la base détectée : dossier mis de côté, nouvelle initialisation.")
	} else if readErr == nil {
		_ = os.Remove(server.data) // empty folder only (os.Remove refuses others)
	}
	// initdb only ever runs into a missing or empty folder, so a failed
	// initdb can remove what it created and nothing else.
	// initdb accepts an empty folder (one that could not be removed, e.g.
	// locked on Windows); anything else is refused.
	if _, err := os.Lstat(server.data); !errors.Is(err, fs.ErrNotExist) {
		if left, readErr := os.ReadDir(server.data); readErr != nil || len(left) > 0 {
			return telemetry.WithCode(telemetry.CodePGInitdbFailed, errors.New("pgserver: le dossier de la base existe encore, aucune réinitialisation"))
		}
	}
	if err := server.checkSpace(server.cfg.Root, initdbSpace); err != nil {
		return err
	}
	server.progress(PhaseInitdb, 60, "Création de la base de données…")
	server.logf("Création de la base PostgreSQL…")
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	port := server.cfg.Port
	if port == 0 {
		free, err := FreePort(DefaultPort)
		if err != nil {
			return err
		}
		port = free
	}
	server.creds = Credentials{User: User, Password: hex.EncodeToString(secret), Port: port, Version: Version}
	pwfile := filepath.Join(server.cfg.Root, ".pwfile")
	if err := os.WriteFile(pwfile, []byte(server.creds.Password+"\n"), 0o600); err != nil {
		return err
	}
	defer os.Remove(pwfile)
	if out, err := server.run(ctx, server.tool("initdb"), "-D", server.data, "-U", User, "--pwfile="+pwfile,
		"-A", "scram-sha-256", "-E", "UTF8", "--locale=C", "--no-instructions"); err != nil {
		_ = os.RemoveAll(server.data)
		return telemetry.WithCode(telemetry.CodePGInitdbFailed, fmt.Errorf("pgserver: initdb: %w\n%s", err, tail(out, 800)))
	}
	// Localhost only, modest memory for a desktop.
	conf := fmt.Sprintf("\n# Radex Paie & RH\nlisten_addresses = 'localhost'\nport = %d\nshared_buffers = 64MB\nmax_connections = 40\n"+
		"logging_collector = on\nlog_directory = 'log'\nlog_filename = 'postgresql-%%a.log'\nlog_truncate_on_rotation = on\n", port)
	file, err := os.OpenFile(filepath.Join(server.data, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.WriteString(conf); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return server.saveCredentials()
}

func (server *Server) saveCredentials() error {
	raw, err := json.MarshalIndent(server.creds, "", "  ")
	if err != nil {
		return err
	}
	tmp := server.credentialsPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, server.credentialsPath())
}

func (server *Server) ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, server.DSN("postgres"))
	if err != nil {
		return err
	}
	return conn.Close(ctx)
}

func (server *Server) waitReady(ctx context.Context, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	var last error
	for time.Now().Before(deadline) {
		if last = server.ping(ctx); last == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return last
}

// portBusy reports whether something already listens on the port.
func portBusy(port int) bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// portFree: nothing answers and the port can be bound on localhost (IPv4,
// and IPv6 when the machine has it: listen_addresses = 'localhost').
func portFree(port int) bool {
	if portBusy(port) {
		return false
	}
	for _, address := range []string{"127.0.0.1", "[::1]"} {
		listener, err := net.Listen("tcp", address+":"+strconv.Itoa(port))
		if err != nil {
			if address == "[::1]" && !isAddrInUse(err) {
				continue // no IPv6 loopback on this machine
			}
			return false
		}
		listener.Close()
	}
	return true
}

func isAddrInUse(err error) bool {
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "address already in use") || strings.Contains(text, "only one usage of each socket address")
}

// FreePort returns the first free localhost port from preferred on.
func FreePort(preferred int) (int, error) {
	for port := preferred; port < preferred+portSearchSpan && port < 65536; port++ {
		if portFree(port) {
			return port, nil
		}
	}
	return 0, telemetry.WithCode(telemetry.CodePGNoFreePort, fmt.Errorf("pgserver: aucun port libre entre %d et %d", preferred, preferred+portSearchSpan-1))
}

// ownPostmasterRunning: postmaster.pid names a live process listening on our
// port (lines 1 and 4 of the file).
func (server *Server) ownPostmasterRunning() bool {
	raw, err := os.ReadFile(filepath.Join(server.data, "postmaster.pid"))
	if err != nil {
		return false
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) < 4 {
		return false
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(lines[0]))
	port, _ := strconv.Atoi(strings.TrimSpace(lines[3]))
	if pid <= 0 || port != server.creds.Port {
		return false
	}
	if server.cfg.Alive != nil {
		return server.cfg.Alive(pid)
	}
	// postmaster.pid is often stale (PostgreSQL killed at logoff) and its
	// pid may be reused: ask pg_ctl, which applies PostgreSQL's own check.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err = server.run(ctx, server.tool("pg_ctl"), "status", "-D", server.data)
	return err == nil
}

// ProcessAlive reports whether a process exists; on Windows a process of
// another session (access denied) counts as alive.
func ProcessAlive(pid int) bool { return processAlive(pid) }

// relocatePort moves the cluster to another free port: the stored one is
// taken by another program (often another Windows session's cluster).
// postgresql.conf keeps the last "port =" line, so one is appended.
func (server *Server) relocatePort() error {
	previous := server.creds.Port
	port, err := FreePort(previous + 1)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(server.data, "postgresql.conf"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(file, "\n# Radex Paie & RH : port %d occupé\nport = %d\n", previous, port)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	server.creds.Port = port
	if err := server.saveCredentials(); err != nil {
		return err
	}
	server.logf("Port %d occupé par un autre programme : PostgreSQL utilise désormais le port %d.", previous, port)
	return nil
}

func (server *Server) start(ctx context.Context) error {
	if portBusy(server.creds.Port) {
		// A server answers but refuses our credentials: another program (or
		// another Windows session's cluster) owns the port.
		if server.cfg.Mode != ModeProcess {
			return telemetry.WithCode(telemetry.CodePGPortInUse, fmt.Errorf("pgserver: le port %d est déjà utilisé par un autre programme", server.creds.Port))
		}
		if err := server.relocatePort(); err != nil {
			return telemetry.WithCode(telemetry.CodePGPortInUse, fmt.Errorf("pgserver: le port %d est déjà utilisé et aucun autre n'est libre: %w", server.creds.Port, err))
		}
	}
	if server.cfg.Mode == ModeService {
		supervisor, err := server.startService(ctx)
		if err == nil {
			server.Supervisor = supervisor
			return nil
		}
		server.logf("Service PostgreSQL indisponible (%v), démarrage en arrière-plan.", err)
	}
	if out, err := server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-l", filepath.Join(server.cfg.Root, "postgres.log"), "-w", "-t", strconv.Itoa(int(StartTimeout/time.Second)), "start"); err != nil {
		return telemetry.WithCode(telemetry.CodePGCtlStartFailed, fmt.Errorf("pgserver: pg_ctl start: %w\n%s", err, tail(out, 800)))
	}
	if server.Supervisor == "" {
		server.Supervisor = "processus en arrière-plan"
	}
	return nil
}

func (server *Server) ensureDatabase(ctx context.Context, name string) error {
	conn, err := pgx.Connect(ctx, server.DSN("postgres"))
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var exists bool
	if err := conn.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()+" ENCODING 'UTF8' TEMPLATE template0")
	return err
}

// run captures output through a temporary file rather than a pipe: pg_ctl
// start leaves the postmaster holding inherited handles, and on Windows a pipe
// would keep Wait blocked for as long as the server runs.
func (server *Server) run(ctx context.Context, name string, args ...string) (string, error) {
	return server.runInput(ctx, "", name, args...)
}

// runInput is run with stdin (single-user mode reads its command there).
func (server *Server) runInput(ctx context.Context, stdin string, name string, args ...string) (string, error) {
	if server.runFn != nil {
		return server.runFn(ctx, name, args...)
	}
	output, err := os.CreateTemp("", "radexpaierh-pg-*.log")
	if err != nil {
		return "", err
	}
	defer os.Remove(output.Name())
	defer output.Close()
	command := exec.CommandContext(ctx, name, args...)
	hideWindow(command)
	command.Stdout, command.Stderr = output, output
	if stdin != "" {
		command.Stdin = strings.NewReader(stdin)
	}
	runErr := command.Run()
	raw, _ := os.ReadFile(output.Name())
	return string(raw), runErr
}

func (server *Server) logTail() string {
	for _, path := range []string{filepath.Join(server.cfg.Root, "postgres.log"), filepath.Join(server.cfg.Root, "postgres-service.log")} {
		if raw, err := os.ReadFile(path); err == nil && len(raw) > 0 {
			return "\n" + tail(string(raw), 800)
		}
	}
	return ""
}

func tail(text string, n int) string {
	if len(text) > n {
		return "…" + text[len(text)-n:]
	}
	return text
}
