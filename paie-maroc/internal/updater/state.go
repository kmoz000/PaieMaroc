package updater

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// State persists the updater lifecycle across restarts, in
// <data dir>/updates/state.json. Older releases must keep reading it: only
// add fields.
type State struct {
	LastCheck   time.Time   `json:"lastCheck,omitzero"`
	Pending     *Pending    `json:"pending,omitempty"`
	Applied     *Applied    `json:"applied,omitempty"`
	RolledBack  *RolledBack `json:"rolledBack,omitempty"`
	SkipVersion string      `json:"skipVersion,omitempty"`
	// FailedVersion failed to download or verify FailedAttempts times in a
	// row; background checks stop retrying it (a manual check still does).
	FailedVersion  string `json:"failedVersion,omitempty"`
	FailedAttempts int    `json:"failedAttempts,omitempty"`
}

// Pending is a verified update staged next to the installation.
type Pending struct {
	Version     string `json:"version"`
	FromVersion string `json:"fromVersion"`
	Kind        string `json:"kind"`
	SHA256      string `json:"sha256"`
	Staged      string `json:"staged"`
	Notes       string `json:"notes,omitempty"`
	ReleaseDate string `json:"releaseDate,omitempty"`
	// ApplyAttempts counts swaps that failed for a reason that may pass
	// (file locked by an antivirus…); the staged file is dropped after
	// MaxApplyAttempts. LastError is shown in Paramètres.
	ApplyAttempts int    `json:"applyAttempts,omitempty"`
	LastError     string `json:"lastError,omitempty"`
}

// Applied is an update swapped into place and not yet proven healthy.
type Applied struct {
	Version     string    `json:"version"`
	FromVersion string    `json:"fromVersion"`
	Attempts    int       `json:"attempts"`
	Healthy     bool      `json:"healthy"`
	BackupDone  bool      `json:"backupDone"`
	BackupPath  string    `json:"backupPath,omitempty"`
	AppliedAt   time.Time `json:"appliedAt"`
	// Pid is the process that counted the last attempt: a second launch
	// while it still runs (slow first start, double-click) is not counted.
	Pid int `json:"pid,omitempty"`
	// Inconclusive counts starts that ended before the database opened for
	// a reason unrelated to the new version (PostgreSQL not starting, window
	// closed during a slow start); they are not held against the update.
	Inconclusive int `json:"inconclusive,omitempty"`
	// LastReason is why the last start did not reach "healthy".
	LastReason string `json:"lastReason,omitempty"`
}

// RolledBack records an automatic return to the previous version.
type RolledBack struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	At         time.Time `json:"at"`
	BackupPath string    `json:"backupPath,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	// Code is the stable code of Reason (telemetry.CodeRollback…).
	Code string `json:"code,omitempty"`
}

const stateFile = "state.json"

// LoadState reads dir/state.json; a missing file is an empty state.
func LoadState(dir string) (State, error) {
	var state State
	data, err := os.ReadFile(filepath.Join(dir, stateFile))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		// A corrupt state must never block startup: start over.
		return State{}, nil
	}
	return state, nil
}

// SaveState writes the state atomically.
func SaveState(dir string, state State) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "state-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), filepath.Join(dir, stateFile))
}
