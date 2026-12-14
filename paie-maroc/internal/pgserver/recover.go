package pgserver

// Self-healing of the per-user cluster. Every start (Ensure), every watchdog
// restart and « Réparer la base » go through the same decision:
//
//   - postmaster.pid names a live postgres of OUR binaries (image path under
//     Root's bin folder): it is starting or recovering, so it gets time to
//     answer; one that still does not answer is hung and its process tree
//     is stopped;
//   - postmaster.pid names a dead process, or a process that is not ours (the
//     PID was reused after a power loss or a kill): the file is stale and
//     removed, otherwise pg_ctl start fails with « another server might be
//     running »;
//   - postgres processes of ours without their postmaster (children that
//     survived a killed postmaster hold the shared memory): stopped.
//
// Ownership is decided by image path, never by PID alone and never through
// WMI (refused to standard users). Another account's processes cannot be
// opened, come back without image and are never touched. Each recovery is
// recorded in the diagnostic journal (Config.Journal).

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// Proc is a PostgreSQL process (postgres, pg_ctl) seen by the OS. Image is ""
// when the process belongs to another account.
type Proc struct {
	PID, PPID int
	Image     string
}

// Progress phases reported during a start (French messages for the UI).
const (
	PhasePreparing  = "preparation"
	PhaseExtracting = "extraction"
	PhaseInitdb     = "initialisation"
	PhaseStarting   = "demarrage"
	PhaseRepairing  = "reparation"
)

// Progress is one step of a start; Percent is 0-100 within the whole start.
type Progress struct {
	Phase   string `json:"phase"`
	Percent int    `json:"percent"`
	Message string `json:"message"`
}

var errRootLocked = errors.New("pgserver: le dossier PostgreSQL est utilisé par une autre instance de l'application")

// hungWait bounds the wait for a live postmaster of ours that reports "ready"
// in postmaster.pid but refuses connections.
var hungWait = 20 * time.Second

// Space needed before extracting the binaries and before initdb.
const (
	extractSpace = 300 << 20
	initdbSpace  = 120 << 20
)

func (server *Server) progress(phase string, percent int, message string) {
	if server.cfg.Progress != nil {
		server.cfg.Progress(Progress{Phase: phase, Percent: percent, Message: message})
	}
}

// journal records a recovery step (diagnostic journal and log).
func (server *Server) journal(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	server.logf("%s", message)
	if server.cfg.Journal != nil {
		server.cfg.Journal(message)
	}
}

func (server *Server) killProc(pid int) error {
	if server.cfg.Kill != nil {
		return server.cfg.Kill(pid)
	}
	return killProcess(pid)
}

func (server *Server) freeSpace(path string) (uint64, error) {
	if server.cfg.FreeSpace != nil {
		return server.cfg.FreeSpace(path)
	}
	return freeDiskBytes(path)
}

// checkSpace fails with a French message when the volume holding path has
// less than need bytes free; an unknown free space is not an error.
func (server *Server) checkSpace(path string, need uint64) error {
	free, err := server.freeSpace(path)
	if err != nil || free >= need {
		return nil
	}
	return telemetry.WithCode(telemetry.CodePGDiskFull, fmt.Errorf(
		"pgserver: espace disque insuffisant pour la base de données (%d Mo libres, %d Mo nécessaires) : libérez de la place sur le disque puis cliquez sur « Réessayer »",
		free>>20, need>>20))
}

// binInsideRoot: the binaries belong to this cluster alone (the desktop
// layout), so every process running them is ours.
func (server *Server) binInsideRoot() bool {
	if server.bin == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(server.cfg.Root), filepath.Clean(server.bin))
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// ownImage: image is one of this cluster's binaries.
func (server *Server) ownImage(image string) bool {
	if image == "" {
		return false
	}
	dir := filepath.Dir(image)
	if samePath(dir, server.bin) {
		return true
	}
	for _, variant := range []string{shortPath(server.bin), longPath(server.bin)} {
		if variant != "" && samePath(dir, variant) {
			return true
		}
	}
	return false
}

// ownProcs lists the processes running this cluster's binaries; ok is false
// when processes cannot be inspected (macOS, Linux, shared dev binaries):
// callers then rely on pg_ctl status, and PostgreSQL's own stale-file checks.
func (server *Server) ownProcs() (procs []Proc, ok bool) {
	list := server.cfg.Procs
	if list == nil {
		if !server.binInsideRoot() {
			return nil, false
		}
		list = listProcesses
	}
	all, err := list()
	if err != nil {
		server.logf("Liste des processus indisponible : %v", err)
		return nil, false
	}
	if all == nil && server.cfg.Procs == nil {
		return nil, false // not available on this OS (listProcesses returns non-nil when it works)
	}
	for _, proc := range all {
		if server.ownImage(proc.Image) {
			procs = append(procs, proc)
		}
	}
	return procs, true
}

// pidFile reads postmaster.pid: pid (line 1), port (line 4), status (line 8).
func pidFile(data string) (pid, port int, status string) {
	raw, err := os.ReadFile(filepath.Join(data, "postmaster.pid"))
	if err != nil {
		return 0, 0, ""
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	field := func(i int) string {
		if i < len(lines) {
			return strings.TrimSpace(lines[i])
		}
		return ""
	}
	pid, _ = strconv.Atoi(field(0))
	port, _ = strconv.Atoi(field(3))
	return pid, port, field(7)
}

// listenerIsOurs reports whether the server on our port is this cluster's
// postmaster (then a refused password is ours to reset, never a foreign
// program's).
func (server *Server) listenerIsOurs() bool {
	pid, port, _ := pidFile(server.data)
	if pid <= 0 || port != server.creds.Port {
		return false
	}
	if procs, ok := server.ownProcs(); ok {
		for _, proc := range procs {
			if proc.PID == pid {
				return true
			}
		}
		return false
	}
	return server.ownPostmasterRunning()
}

// postmasterAlive: false only when processes can be inspected and the
// postmaster of postmaster.pid is not among ours (killed, crashed).
func (server *Server) postmasterAlive() bool {
	procs, ok := server.ownProcs()
	if !ok {
		return true
	}
	pid, _, _ := pidFile(server.data)
	for _, proc := range procs {
		if proc.PID == pid {
			return true
		}
	}
	return false
}

// recoverStale makes the cluster startable. It returns ready when a
// postmaster of ours came up while waiting for it.
func (server *Server) recoverStale(ctx context.Context) (ready bool, err error) {
	procs, ok := server.ownProcs()
	if !ok {
		// pg_ctl status applies PostgreSQL's own checks (pid reuse included).
		if server.ownPostmasterRunning() {
			server.logf("PostgreSQL démarre déjà, attente…")
			if server.waitReady(ctx, StartTimeout) == nil {
				return true, nil
			}
		}
		return false, nil
	}
	pid, _, status := pidFile(server.data)
	var postmaster *Proc
	for i := range procs {
		if pid > 0 && procs[i].PID == pid && !strings.EqualFold(filepath.Base(procs[i].Image), exeName("pg_ctl")) {
			postmaster = &procs[i]
		}
	}
	if postmaster != nil {
		wait := StartTimeout
		if status == "ready" || status == "stopping" {
			wait = hungWait
		}
		server.logf("PostgreSQL (pid %d, %s) démarre déjà, attente…", pid, status)
		if server.waitWhileOwn(ctx, pid, wait) == nil {
			return true, nil
		}
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if procs, _ = server.ownProcs(); len(procs) > 0 {
			server.journal("PostgreSQL (pid %d) ne répondait plus : arrêté de force puis redémarré.", pid)
		}
	} else if pid > 0 {
		if err := os.Remove(filepath.Join(server.data, "postmaster.pid")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		server.journal("Fichier postmaster.pid périmé supprimé (pid %d : processus arrêté ou réutilisé par un autre programme).", pid)
	}
	if len(procs) > 0 {
		if postmaster == nil {
			server.journal("%d processus PostgreSQL orphelins (serveur principal arrêté) terminés.", len(procs))
		}
		server.killAll(procs)
		if err := server.waitGone(ctx, 15*time.Second); err != nil {
			return false, err
		}
		// The killed postmaster could not remove its pid file.
		if err := os.Remove(filepath.Join(server.data, "postmaster.pid")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

func (server *Server) killAll(procs []Proc) {
	for _, proc := range procs {
		if err := server.killProc(proc.PID); err != nil {
			server.logf("Arrêt du processus %d impossible : %v", proc.PID, err)
		}
	}
}

// waitGone waits for the processes of this cluster to exit.
func (server *Server) waitGone(ctx context.Context, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for {
		procs, ok := server.ownProcs()
		if !ok || len(procs) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return telemetry.WithCode(telemetry.CodePGCtlStartFailed, fmt.Errorf("pgserver: %d processus PostgreSQL ne s'arrêtent pas (pid %d)", len(procs), procs[0].PID))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// waitWhileOwn pings until ready, giving up early when pid is no longer one
// of our processes.
func (server *Server) waitWhileOwn(ctx context.Context, pid int, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	last := errors.New("délai dépassé")
	for time.Now().Before(deadline) {
		if last = server.ping(ctx); last == nil {
			return nil
		}
		alive := false
		procs, _ := server.ownProcs()
		for _, proc := range procs {
			alive = alive || proc.PID == pid
		}
		if !alive {
			return errors.New("le serveur s'est arrêté")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return last
}

// isAuthFailure: the server answered and refused the stored password.
func isAuthFailure(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "28P01" || pgErr.Code == "28000"
	}
	text := err.Error()
	return strings.Contains(text, "SQLSTATE 28P01") || strings.Contains(text, "password authentication failed")
}

var portLine = regexp.MustCompile(`(?m)^\s*port\s*=\s*(\d+)`)

// configuredPort is the last "port =" of postgresql.conf (0 when none).
func configuredPort(data string) int {
	raw, err := os.ReadFile(filepath.Join(data, "postgresql.conf"))
	if err != nil {
		return 0
	}
	matches := portLine.FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		return 0
	}
	port, _ := strconv.Atoi(matches[len(matches)-1][1])
	return port
}

// initdbCompleted: the cluster went through a full initdb (our settings are
// appended to postgresql.conf only after initdb succeeded).
func initdbCompleted(data string) bool {
	if !fileExists(filepath.Join(data, "PG_VERSION")) || !fileExists(filepath.Join(data, "global", "pg_control")) {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(data, "postgresql.conf"))
	return err == nil && strings.Contains(string(raw), "listen_addresses = 'localhost'")
}

// clusterHoldsUserData reports whether a pgdata folder holds a database
// created after initdb (base/<oid> with oid ≥ 16384, the first user oid):
// such a folder is never set aside as "interrupted", re-initialised or
// deleted. An unreadable base folder counts as holding data.
func clusterHoldsUserData(data string) bool {
	entries, err := os.ReadDir(filepath.Join(data, "base"))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	for _, entry := range entries {
		if oid, err := strconv.Atoi(entry.Name()); err == nil && oid >= 16384 {
			return true
		}
	}
	return false
}

const hbaBackupName = "pg_hba.conf.radexpaierh-sauvegarde"

// restoreHBA puts back pg_hba.conf after a password reset interrupted
// between its two steps.
func (server *Server) restoreHBA() error {
	backup := filepath.Join(server.data, hbaBackupName)
	if _, err := os.Stat(backup); err != nil {
		return nil
	}
	if err := os.Rename(backup, filepath.Join(server.data, "pg_hba.conf")); err != nil {
		return err
	}
	server.journal("Configuration d'accès PostgreSQL (pg_hba.conf) restaurée après une réparation interrompue.")
	return nil
}

// stopOwn stops this cluster's server: pg_ctl stop, then by force.
func (server *Server) stopOwn(ctx context.Context) {
	if pid, _, _ := pidFile(server.data); pid > 0 {
		stopCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
		_, _ = server.run(stopCtx, server.tool("pg_ctl"), "-D", server.data, "-m", "fast", "-w", "-t", "30", "stop")
		cancel()
	}
	_, _ = server.recoverStale(ctx)
}

// resetPassword gives the superuser a new random password while the server
// is stopped, without ever opening the cluster to other connections:
// PostgreSQL's single-user mode reads the command on stdin (no network).
// Single-user mode refuses Windows administrator accounts; there the server
// starts once on 127.0.0.1 with a pg_hba.conf accepting only the superuser
// from localhost, for the few seconds of the change, and the original
// pg_hba.conf is put back (also at the next start if interrupted).
func (server *Server) resetPassword(ctx context.Context) error {
	server.progress(PhaseRepairing, 70, "Réparation de l'accès à la base…")
	server.stopOwn(ctx)
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return err
	}
	password := hex.EncodeToString(secret)
	role := server.creds.User
	if role == "" {
		role = User
	}
	statement := "ALTER ROLE " + pgx.Identifier{role}.Sanitize() + " PASSWORD '" + password + "';\n"
	out, err := server.runInput(ctx, statement, server.tool("postgres"), "--single", "-D", server.data, "postgres")
	if err != nil || strings.Contains(out, "ERROR") || strings.Contains(out, "FATAL") {
		server.logf("Mode mono-utilisateur indisponible (%v) : %s", err, tail(out, 300))
		if err := server.resetPasswordLocalTrust(ctx, statement); err != nil {
			return telemetry.WithCode(telemetry.CodePGPasswordReset, fmt.Errorf("pgserver: réinitialisation de l'accès à la base impossible: %w", err))
		}
	}
	server.creds.User = role
	server.creds.Password = password
	if server.creds.Version == "" {
		server.creds.Version = Version
	}
	if err := server.saveCredentials(); err != nil {
		return err
	}
	server.journal("Identifiants de la base régénérés (mot de passe réinitialisé, données conservées).")
	return nil
}

func (server *Server) resetPasswordLocalTrust(ctx context.Context, statement string) error {
	hba := filepath.Join(server.data, "pg_hba.conf")
	backup := filepath.Join(server.data, hbaBackupName)
	raw, err := os.ReadFile(hba)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(backup, raw); err != nil {
		return err
	}
	role := server.creds.User
	if role == "" {
		role = User
	}
	if err := os.WriteFile(hba, []byte("# Radex Paie & RH : réparation temporaire\nhost all "+role+" 127.0.0.1/32 trust\n"), 0o600); err != nil {
		_ = server.restoreHBA()
		return err
	}
	defer func() { _ = server.restoreHBA() }()
	port := server.creds.Port
	if out, err := server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-l", filepath.Join(server.cfg.Root, "postgres.log"),
		"-o", "-c listen_addresses=127.0.0.1 -p "+strconv.Itoa(port), "-w", "-t", "60", "start"); err != nil {
		return fmt.Errorf("démarrage de réparation: %w %s", err, tail(out, 300))
	}
	defer func() {
		_, _ = server.run(ctx, server.tool("pg_ctl"), "-D", server.data, "-m", "fast", "-w", "-t", "30", "stop")
	}()
	conn, err := pgx.Connect(ctx, DSN(Credentials{User: role, Port: port}, "postgres"))
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(statement), ";")))
	return err
}

// cleanPartials removes interrupted extractions (postgres-partial-*); all of
// them when the root lock is held, else those older than ten minutes.
func cleanPartials(root string, all bool, log func(string)) {
	matches, _ := filepath.Glob(filepath.Join(root, "postgres-partial-*"))
	for _, dir := range matches {
		info, err := os.Stat(dir)
		if err != nil || (!all && time.Since(info.ModTime()) < 10*time.Minute) {
			continue
		}
		if err := os.RemoveAll(dir); err == nil && log != nil {
			log(fmt.Sprintf("Extraction interrompue supprimée : %s", filepath.Base(dir)))
		}
	}
}

// verifyBinaries opens the programs PostgreSQL needs: an antivirus
// quarantine (file gone) or a block (access denied) shows here.
func verifyBinaries(bin string) error {
	for _, name := range []string{"postgres", "pg_ctl", "initdb"} {
		file, err := openProgram(filepath.Join(bin, exeName(name)))
		if err != nil {
			return err
		}
		head := make([]byte, 2)
		_, readErr := file.Read(head)
		file.Close()
		if readErr != nil {
			return fmt.Errorf("%s: %w", name, readErr)
		}
	}
	return nil
}

// retry runs fn up to attempts times while it fails with an error an
// antivirus scan typically causes (sharing violation, access denied).
func retry(attempts int, pause time.Duration, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil || !transientFSError(err) {
			return err
		}
		time.Sleep(pause)
	}
	return err
}

func transientFSError(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "being used by another process") || strings.Contains(text, "sharing violation") ||
		strings.Contains(text, "access is denied")
}

// blockedBinaries explains binaries removed or blocked by an antivirus.
func blockedBinaries(bin string, cause error) error {
	return telemetry.WithCode(telemetry.CodePGBinariesBlocked, fmt.Errorf(
		"pgserver: les programmes PostgreSQL de %s sont bloqués ou supprimés (antivirus ?) : %v. "+
			"Autorisez ce dossier dans votre antivirus (Windows Defender › Historique de protection › Autoriser), puis cliquez sur « Réparer »",
		bin, cause))
}

// readCredentialsFile reads pg-credentials.json; a file that cannot be used
// (corrupted, truncated, without password) is reported as unusable.
func readCredentialsFile(path string) (Credentials, bool, error) {
	var creds Credentials
	raw, err := os.ReadFile(path)
	if err != nil {
		return creds, false, err
	}
	if err := json.Unmarshal(raw, &creds); err != nil || creds.Password == "" || creds.Port <= 0 {
		return Credentials{}, true, errors.New("identifiants illisibles ou incomplets")
	}
	return creds, true, nil
}
