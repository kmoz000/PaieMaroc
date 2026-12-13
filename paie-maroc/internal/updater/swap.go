package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

// System holds the operations that touch the running OS, injected so the
// swap state machine can be tested against a fake installation.
type System struct {
	// Launch starts target (exe or .app) as a new process.
	Launch func(target string) error
	// VerifyBundle checks a staged bundle's code signature (macOS); nil skips.
	VerifyBundle func(bundle string) error
	Now          func() time.Time
	// Alive reports whether a process exists; nil = unknown (never alive).
	Alive func(pid int) bool
	// Pid is this process's id; nil = os.Getpid.
	Pid func() int
	// Rename replaces os.Rename (tests simulate locked files).
	Rename func(from, to string) error
}

// Swapper applies staged updates and rolls back broken ones. It runs first
// in main(), before the database opens.
type Swapper struct {
	Version  string
	Layout   Layout
	StateDir string
	System   System
}

// MaxUnhealthyStarts is how many launches a fresh update gets to reach
// "healthy" (database open) before the previous version is restored. Starts
// that failed for reasons unrelated to the update (MarkInconclusive) are not
// counted, up to MaxInconclusiveStarts.
const (
	MaxUnhealthyStarts    = 2
	MaxInconclusiveStarts = 6
	// MaxApplyAttempts: a staged update whose swap keeps failing for a
	// passing reason (locked file) is dropped after this many starts.
	MaxApplyAttempts = 3
)

// RenameAttempts and RenameDelay: on Windows an antivirus or the indexer
// briefly opens a freshly written executable, and a rename then fails with
// a sharing violation; it is retried.
var (
	RenameAttempts = 1
	RenameDelay    = 500 * time.Millisecond
)

func init() {
	if runtime.GOOS == "windows" {
		RenameAttempts = 12
	}
}

func (s *Swapper) now() time.Time {
	if s.System.Now != nil {
		return s.System.Now()
	}
	return time.Now()
}

func (s *Swapper) pid() int {
	if s.System.Pid != nil {
		return s.System.Pid()
	}
	return os.Getpid()
}

func (s *Swapper) alive(pid int) bool {
	return pid > 0 && s.System.Alive != nil && s.System.Alive(pid)
}

func (s *Swapper) rename(from, to string) error {
	return renameRetry(s.System.Rename, from, to)
}

func renameRetry(rename func(from, to string) error, from, to string) error {
	if rename == nil {
		rename = os.Rename
	}
	var err error
	for attempt := 0; attempt < max(RenameAttempts, 1); attempt++ {
		if attempt > 0 {
			time.Sleep(RenameDelay)
		}
		if err = rename(from, to); err == nil {
			return nil
		}
		if errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return err
}

func (s *Swapper) journal(level, event, version, message string) {
	AppendJournal(s.StateDir, JournalEntry{At: s.now(), Level: level, Event: event, Version: version, Message: message})
}

// errPermanent marks a staged update that can never be applied as is.
type errPermanent struct{ error }

func (e errPermanent) Unwrap() error { return e.error }

// Bootstrap runs at startup. It returns true when another process was
// launched and the caller must exit at once.
func (s *Swapper) Bootstrap() (bool, error) {
	if s.Layout.Mode != ModeSwap || s.Version == DevVersion {
		return false, nil
	}
	current, err := ParseVersion(s.Version)
	if err != nil {
		return false, err
	}
	state, err := LoadState(s.StateDir)
	if err != nil {
		return false, err
	}

	if applied := state.Applied; applied != nil {
		if applied.Version != s.Version {
			// Rolled back, or another version installed by hand.
			state.Applied = nil
		} else if !applied.Healthy {
			if applied.Pid != s.pid() && s.alive(applied.Pid) {
				// Another instance of this version is still starting (slow
				// first database start, second click): not a failed start.
				return false, nil
			}
			if applied.Attempts >= MaxUnhealthyStarts || applied.Inconclusive >= MaxInconclusiveStarts {
				return s.rollback(state)
			}
			// Count the attempt before anything else can crash.
			applied.Attempts++
			applied.Pid = s.pid()
			return false, SaveState(s.StateDir, state)
		}
	}
	_ = os.RemoveAll(s.Layout.Failed())

	if pending := state.Pending; pending != nil {
		version, err := ParseVersion(pending.Version)
		if err != nil || version.Compare(current) <= 0 {
			_ = os.RemoveAll(s.Layout.Staged())
			state.Pending = nil
			return false, SaveState(s.StateDir, state)
		}
		launched, err := s.apply(&state)
		if err != nil {
			s.applyFailed(&state, err)
			return false, err
		}
		return launched, nil
	}
	return false, nil
}

// applyFailed never blocks startup: a staged update that can never apply is
// dropped at once, one hitting a passing problem (locked file) is retried at
// the next starts, then dropped. Either way the reason is kept for
// Paramètres and the journal.
func (s *Swapper) applyFailed(state *State, err error) {
	if state.Pending == nil {
		return
	}
	pending := state.Pending
	pending.ApplyAttempts++
	pending.LastError = err.Error()
	var permanent errPermanent
	drop := errors.As(err, &permanent) || pending.ApplyAttempts >= MaxApplyAttempts
	message := "Installation de la version " + pending.Version + " impossible : " + err.Error()
	if drop {
		_ = os.RemoveAll(s.Layout.Staged())
		state.Pending = nil
		state.FailedVersion, state.FailedAttempts = pending.Version, MaxBackgroundFailures
		message += " ; mise à jour abandonnée (« Rechercher maintenant » la retélécharge)."
	} else {
		message += " ; nouvel essai au prochain démarrage."
	}
	s.journal(LevelError, "installation", pending.Version, message)
	_ = SaveState(s.StateDir, *state)
}

// ApplyPending swaps a staged update now (the "Redémarrer maintenant"
// button) and launches it. The caller quits right after.
func (s *Swapper) ApplyPending() error {
	state, err := LoadState(s.StateDir)
	if err != nil {
		return err
	}
	if state.Pending == nil {
		return errors.New("aucune mise à jour prête")
	}
	if _, err = s.apply(&state); err != nil {
		s.applyFailed(&state, err)
	}
	return err
}

// samePath compares installation paths; Windows paths are case-insensitive
// (os.Executable may differ in case between two launches).
func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func (s *Swapper) apply(state *State) (bool, error) {
	pending := *state.Pending
	if !samePath(pending.Staged, s.Layout.Staged()) || pending.Kind != s.Layout.Kind {
		return false, errPermanent{errors.New("mise à jour préparée pour une autre installation")}
	}
	// Re-verify what is staged right before the swap.
	var sum string
	var err error
	if s.Layout.Kind == KindAppTar {
		if s.System.VerifyBundle != nil {
			if err := s.System.VerifyBundle(s.Layout.Staged()); err != nil {
				return false, errPermanent{telemetry.WithCode(telemetry.CodeUpdateSignature, fmt.Errorf("signature du paquet: %w", err))}
			}
		}
		sum, err = HashTree(s.Layout.Staged(), s.Layout.RootName())
	} else {
		sum, err = HashFile(s.Layout.Staged())
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, errPermanent{errors.New("fichier préparé introuvable")}
	}
	if err != nil {
		return false, err
	}
	if sum != pending.SHA256 {
		return false, errPermanent{errors.New("mise à jour préparée altérée")}
	}
	stripDownloadMark(s.Layout.Staged())

	if err := s.clearOld(); err != nil {
		return false, err
	}
	if err := s.rename(s.Layout.Target, s.Layout.Old()); err != nil {
		return false, telemetry.WithCode(telemetry.CodeUpdateApplyFailed, fmt.Errorf("mise de côté de la version actuelle: %w", err))
	}
	if err := s.rename(s.Layout.Staged(), s.Layout.Target); err != nil {
		_ = s.rename(s.Layout.Old(), s.Layout.Target)
		return false, telemetry.WithCode(telemetry.CodeUpdateApplyFailed, fmt.Errorf("installation de la nouvelle version: %w", err))
	}
	state.Pending = nil
	state.RolledBack = nil
	state.Applied = &Applied{Version: pending.Version, FromVersion: pending.FromVersion, AppliedAt: s.now()}
	if err := SaveState(s.StateDir, *state); err != nil {
		s.undo()
		state.Pending, state.Applied = &pending, nil
		return false, err
	}
	if err := s.System.Launch(s.Layout.Target); err != nil {
		s.undo()
		state.Applied = nil
		state.Pending = &pending
		_ = SaveState(s.StateDir, *state)
		return false, telemetry.WithCode(telemetry.CodeUpdateApplyFailed, fmt.Errorf("lancement de la nouvelle version: %w", err))
	}
	s.journal(LevelInfo, "installation", pending.Version, "Version "+pending.Version+" installée, redémarrage.")
	return true, nil
}

// clearOld removes the copy kept by the previous update. A file still in use
// (that version still running) is moved aside instead of failing the update.
func (s *Swapper) clearOld() error {
	old := s.Layout.Old()
	if _, err := os.Lstat(old); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.RemoveAll(old); err == nil {
		return nil
	}
	aside := fmt.Sprintf("%s-%d", old, s.now().UnixNano())
	if err := s.rename(old, aside); err != nil {
		return fmt.Errorf("ancienne version %s encore utilisée: %w", filepath.Base(old), err)
	}
	return nil
}

// undo puts the previous version back after a failed swap.
func (s *Swapper) undo() {
	_ = os.RemoveAll(s.Layout.Failed())
	if s.rename(s.Layout.Target, s.Layout.Failed()) == nil {
		_ = s.rename(s.Layout.Old(), s.Layout.Target)
		// Keep the verified file staged: the next start may retry.
		_ = s.rename(s.Layout.Failed(), s.Layout.Staged())
	}
}

func (s *Swapper) rollback(state State) (bool, error) {
	applied := *state.Applied
	reason := applied.LastReason
	if reason == "" {
		reason = fmt.Sprintf("%d démarrages sans ouverture de la base", applied.Attempts)
	}
	if _, err := os.Lstat(s.Layout.Old()); err != nil {
		// Nothing to go back to: keep running and stop counting.
		state.Applied.Healthy = true
		s.journal(LevelError, "retour", applied.Version, "Version "+applied.Version+" en difficulté ("+reason+") mais aucune version précédente à restaurer.")
		return false, SaveState(s.StateDir, state)
	}
	_ = os.RemoveAll(s.Layout.Failed())
	if err := s.rename(s.Layout.Target, s.Layout.Failed()); err != nil {
		return false, fmt.Errorf("retour à la version précédente: %w", err)
	}
	if err := s.rename(s.Layout.Old(), s.Layout.Target); err != nil {
		_ = s.rename(s.Layout.Failed(), s.Layout.Target)
		return false, fmt.Errorf("retour à la version précédente: %w", err)
	}
	state.Applied = nil
	state.SkipVersion = applied.Version
	state.RolledBack = &RolledBack{From: applied.Version, To: applied.FromVersion, At: s.now(), BackupPath: applied.BackupPath, Reason: reason, Code: rollbackCode(applied)}
	if err := SaveState(s.StateDir, state); err != nil {
		return false, err
	}
	s.journal(LevelError, "retour", applied.Version, "Retour automatique à la version "+applied.FromVersion+" : "+reason+".")
	if err := s.System.Launch(s.Layout.Target); err != nil {
		return false, err
	}
	return true, nil
}

// MarkHealthy records that this version started correctly (database open).
// A no-op unless this version is a fresh update.
func MarkHealthy(stateDir, version string) error {
	state, err := LoadState(stateDir)
	if err != nil || state.Applied == nil || state.Applied.Version != version || state.Applied.Healthy {
		return err
	}
	state.Applied.Healthy = true
	state.Applied.LastReason = ""
	if err := SaveState(stateDir, state); err != nil {
		return err
	}
	AppendJournal(stateDir, JournalEntry{Event: "sante", Version: version, Message: "Version " + version + " démarrée correctement (base ouverte)."})
	return nil
}

// MarkInconclusive takes back the attempt counted by Bootstrap: this start
// ended before the database opened for a reason unrelated to the update
// (PostgreSQL slow or not starting, window closed during the start).
func MarkInconclusive(stateDir, version, reason string) error {
	state, err := LoadState(stateDir)
	if err != nil || state.Applied == nil || state.Applied.Version != version || state.Applied.Healthy {
		return err
	}
	applied := state.Applied
	if applied.Attempts > 0 {
		applied.Attempts--
	}
	applied.Inconclusive++
	applied.LastReason = reason
	if err := SaveState(stateDir, state); err != nil {
		return err
	}
	AppendJournal(stateDir, JournalEntry{Level: LevelError, Event: "demarrage", Version: version,
		Message: "Démarrage non concluant, non compté contre la mise à jour : " + reason})
	return nil
}

// MarkStartFailed records why this start failed (counted against the update).
func MarkStartFailed(stateDir, version, reason string) error {
	state, err := LoadState(stateDir)
	if err != nil || state.Applied == nil || state.Applied.Version != version || state.Applied.Healthy {
		return err
	}
	state.Applied.LastReason = reason
	if err := SaveState(stateDir, state); err != nil {
		return err
	}
	AppendJournal(stateDir, JournalEntry{Level: LevelError, Event: "demarrage", Version: version, Message: "Démarrage en échec : " + reason})
	return nil
}

// PendingBackup reports whether this version was just installed by the
// updater and has not yet backed up the database it is about to migrate.
func PendingBackup(stateDir, version string) bool {
	if version == DevVersion {
		return false
	}
	state, err := LoadState(stateDir)
	return err == nil && state.Applied != nil && state.Applied.Version == version && !state.Applied.BackupDone
}

// MarkBackupDone stores the pre-upgrade backup path ("" when the database
// was empty).
func MarkBackupDone(stateDir, version, path string) error {
	state, err := LoadState(stateDir)
	if err != nil || state.Applied == nil || state.Applied.Version != version {
		return err
	}
	state.Applied.BackupDone = true
	state.Applied.BackupPath = path
	return SaveState(stateDir, state)
}
