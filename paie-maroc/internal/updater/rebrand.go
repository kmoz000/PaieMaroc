package updater

import (
	"errors"
	"os"
	"path/filepath"
)

// LegacyBundleName is the macOS bundle installed before the rename; updates
// delivered by those versions swap the new application in at that path.
const LegacyBundleName = "PaieMaroc.app"

// CurrentBundleName is the bundle name of fresh installations.
const CurrentBundleName = "Radex Paie & RH.app"

// ErrNoRename means the bundle keeps its name (nothing failed).
var ErrNoRename = errors.New("pas de renommage")

// RenameLegacyBundle renames <dir>/PaieMaroc.app to <dir>/Radex Paie & RH.app
// once the running version is proven healthy, then launches the renamed
// bundle; the caller exits when it returns nil. It is a no-op (ErrNoRename)
// unless every condition holds: swap mode, legacy name, no update staged or
// waiting for validation (their paths derive from the bundle path), and a
// free destination. A failed launch puts the old name back.
func (s *Swapper) RenameLegacyBundle() error {
	layout := s.Layout
	if layout.Mode != ModeSwap || layout.Kind != KindAppTar || s.Version == DevVersion ||
		filepath.Base(layout.Target) != LegacyBundleName {
		return ErrNoRename
	}
	state, err := LoadState(s.StateDir)
	if err != nil {
		return err
	}
	if state.Pending != nil || (state.Applied != nil && !state.Applied.Healthy) {
		return ErrNoRename
	}
	if _, err := os.Lstat(layout.Staged()); err == nil {
		return ErrNoRename
	}
	renamed := Layout{Mode: layout.Mode, PlatformKey: layout.PlatformKey, Kind: layout.Kind,
		Target: filepath.Join(filepath.Dir(layout.Target), CurrentBundleName)}
	if _, err := os.Lstat(renamed.Target); err == nil {
		return ErrNoRename // a fresh installation already sits there
	}
	if err := os.Rename(layout.Target, renamed.Target); err != nil {
		return err
	}
	if s.System.Launch == nil {
		_ = os.Rename(renamed.Target, layout.Target)
		return errors.New("lanceur absent")
	}
	if err := s.System.Launch(renamed.Target); err != nil {
		_ = os.Rename(renamed.Target, layout.Target)
		return err
	}
	// The previous version kept for rollback follows, so that the next
	// update cleans it up as usual.
	if _, err := os.Lstat(layout.Old()); err == nil {
		if _, err := os.Lstat(renamed.Old()); errors.Is(err, os.ErrNotExist) {
			_ = os.Rename(layout.Old(), renamed.Old())
		}
	}
	return nil
}
