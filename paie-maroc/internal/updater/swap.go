package updater

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// System holds the operations that touch the running OS, injected so the
// swap state machine can be tested against a fake installation.
type System struct {
	// Launch starts target (exe or .app) as a new process.
	Launch func(target string) error
	// VerifyBundle checks a staged bundle's code signature (macOS); nil skips.
	VerifyBundle func(bundle string) error
	Now          func() time.Time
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
// "healthy" before the previous version is restored.
const MaxUnhealthyStarts = 2

func (s *Swapper) now() time.Time {
	if s.System.Now != nil {
		return s.System.Now()
	}
	return time.Now()
}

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
			if applied.Attempts >= MaxUnhealthyStarts {
				return s.rollback(state)
			}
			// Count the attempt before anything else can crash.
			applied.Attempts++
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
			// Never block startup on a bad staged update: drop it.
			_ = os.RemoveAll(s.Layout.Staged())
			state.Pending = nil
			_ = SaveState(s.StateDir, state)
			return false, err
		}
		return launched, nil
	}
	return false, nil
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
	_, err = s.apply(&state)
	return err
}

func (s *Swapper) apply(state *State) (bool, error) {
	pending := *state.Pending
	if pending.Staged != s.Layout.Staged() || pending.Kind != s.Layout.Kind {
		return false, errors.New("mise à jour préparée pour une autre installation")
	}
	// Re-verify what is staged right before the swap.
	var sum string
	var err error
	if s.Layout.Kind == KindAppTar {
		if s.System.VerifyBundle != nil {
			if err := s.System.VerifyBundle(pending.Staged); err != nil {
				return false, fmt.Errorf("signature du paquet: %w", err)
			}
		}
		sum, err = HashTree(pending.Staged, s.Layout.RootName())
	} else {
		sum, err = HashFile(pending.Staged)
	}
	if err != nil {
		return false, err
	}
	if sum != pending.SHA256 {
		return false, errors.New("mise à jour préparée altérée")
	}

	if err := os.RemoveAll(s.Layout.Old()); err != nil {
		return false, err
	}
	if err := os.Rename(s.Layout.Target, s.Layout.Old()); err != nil {
		return false, fmt.Errorf("mise de côté de la version actuelle: %w", err)
	}
	if err := os.Rename(pending.Staged, s.Layout.Target); err != nil {
		_ = os.Rename(s.Layout.Old(), s.Layout.Target)
		return false, fmt.Errorf("installation de la nouvelle version: %w", err)
	}
	state.Pending = nil
	state.RolledBack = nil
	state.Applied = &Applied{Version: pending.Version, FromVersion: pending.FromVersion, AppliedAt: s.now()}
	if err := SaveState(s.StateDir, *state); err != nil {
		s.undo()
		return false, err
	}
	if err := s.System.Launch(s.Layout.Target); err != nil {
		s.undo()
		state.Applied = nil
		_ = SaveState(s.StateDir, *state)
		return false, fmt.Errorf("lancement de la nouvelle version: %w", err)
	}
	return true, nil
}

// undo puts the previous version back after a failed swap.
func (s *Swapper) undo() {
	_ = os.RemoveAll(s.Layout.Failed())
	if os.Rename(s.Layout.Target, s.Layout.Failed()) == nil {
		_ = os.Rename(s.Layout.Old(), s.Layout.Target)
	}
}

func (s *Swapper) rollback(state State) (bool, error) {
	applied := *state.Applied
	if _, err := os.Lstat(s.Layout.Old()); err != nil {
		// Nothing to go back to: keep running and stop counting.
		state.Applied.Healthy = true
		return false, SaveState(s.StateDir, state)
	}
	_ = os.RemoveAll(s.Layout.Failed())
	if err := os.Rename(s.Layout.Target, s.Layout.Failed()); err != nil {
		return false, fmt.Errorf("retour à la version précédente: %w", err)
	}
	if err := os.Rename(s.Layout.Old(), s.Layout.Target); err != nil {
		_ = os.Rename(s.Layout.Failed(), s.Layout.Target)
		return false, fmt.Errorf("retour à la version précédente: %w", err)
	}
	state.Applied = nil
	state.SkipVersion = applied.Version
	state.RolledBack = &RolledBack{From: applied.Version, To: applied.FromVersion, At: s.now(), BackupPath: applied.BackupPath}
	if err := SaveState(s.StateDir, state); err != nil {
		return false, err
	}
	if err := s.System.Launch(s.Layout.Target); err != nil {
		return false, err
	}
	return true, nil
}

// MarkHealthy records that this version started correctly (database open,
// interface loaded). A no-op unless this version is a fresh update.
func MarkHealthy(stateDir, version string) error {
	state, err := LoadState(stateDir)
	if err != nil || state.Applied == nil || state.Applied.Version != version || state.Applied.Healthy {
		return err
	}
	state.Applied.Healthy = true
	return SaveState(stateDir, state)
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
