package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The update journal keeps the last JournalSize events (checks, downloads,
// swaps, health, rollbacks) in <data dir>/updates/journal.json, shown in
// Paramètres (« Journal des mises à jour ») for support. It is a separate
// file: state.json must stay readable by older versions after a rollback.

// JournalSize is how many events are kept.
const JournalSize = 20

const journalFile = "journal.json"

// Journal levels.
const (
	LevelInfo  = "info"
	LevelError = "erreur"
)

// JournalEntry is one event. Repeated identical events are folded (Count).
type JournalEntry struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	Event   string    `json:"event"`
	Version string    `json:"version,omitempty"`
	Message string    `json:"message"`
	Count   int       `json:"count,omitempty"`
}

var journalMu sync.Mutex

// LoadJournal returns the events, newest first.
func LoadJournal(dir string) []JournalEntry {
	journalMu.Lock()
	defer journalMu.Unlock()
	return loadJournal(dir)
}

func loadJournal(dir string) []JournalEntry {
	var entries []JournalEntry
	raw, err := os.ReadFile(filepath.Join(dir, journalFile))
	if err != nil || json.Unmarshal(raw, &entries) != nil {
		return []JournalEntry{}
	}
	return entries
}

// AppendJournal records an event; errors are ignored (never block an update
// or a start on the journal).
func AppendJournal(dir string, entry JournalEntry) {
	if dir == "" {
		return
	}
	if entry.At.IsZero() {
		entry.At = time.Now()
	}
	entry.At = entry.At.UTC()
	if entry.Level == "" {
		entry.Level = LevelInfo
	}
	journalMu.Lock()
	defer journalMu.Unlock()
	entries := loadJournal(dir)
	if len(entries) > 0 && entries[0].Event == entry.Event && entries[0].Message == entry.Message && entries[0].Version == entry.Version {
		entries[0].At = entry.At
		entries[0].Count = max(entries[0].Count, 1) + 1
	} else {
		entries = append([]JournalEntry{entry}, entries...)
	}
	if len(entries) > JournalSize {
		entries = entries[:JournalSize]
	}
	raw, err := json.MarshalIndent(entries, "", "  ")
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, "journal-*.tmp")
	if err != nil {
		return
	}
	_, writeErr := tmp.Write(raw)
	closeErr := tmp.Close()
	if writeErr != nil || closeErr != nil || os.Rename(tmp.Name(), filepath.Join(dir, journalFile)) != nil {
		_ = os.Remove(tmp.Name())
	}
}
