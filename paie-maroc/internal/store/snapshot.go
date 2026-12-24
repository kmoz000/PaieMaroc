package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// Automatic local snapshots: the regular backup format (.paiebak, configuration
// files included, so restore already works), written in the per-user data
// folder. A snapshot is
//   - written to a temporary file, flushed to disk, then verified there (full
//     read with row counts, SHA-256), renamed into place and the folder flushed;
//   - committed by its manifest (<name>.json, also written atomically): a data
//     file without manifest is an interrupted snapshot and is never offered;
//   - rotated only after a new snapshot verified: the 15 newest daily ones are
//     kept, pre-operation ones for 15 days (20 at most), and the folder stays
//     under its size cap (oldest removed first, pre-operation ones before
//     daily ones); the newest verified snapshot is never removed.
const (
	SnapshotDaily     = "daily"
	SnapshotOperation = "operation"
	// SnapshotKeepDaily daily snapshots are kept (one per day: 15 days).
	SnapshotKeepDaily = 15
	// SnapshotKeepOperation caps the pre-operation snapshots, also removed
	// after SnapshotOperationMaxAge.
	SnapshotKeepOperation   = 20
	SnapshotOperationMaxAge = 15 * 24 * time.Hour
	// SnapshotStaleAfter: older than this, the last snapshot is reported late.
	SnapshotStaleAfter = 36 * time.Hour
	// SnapshotDefaultLimit caps the total size of the folder (Paramètres ›
	// Sauvegardes); SnapshotMinLimit is the smallest cap accepted.
	SnapshotDefaultLimit int64 = 5 << 30
	SnapshotMinLimit     int64 = 500 << 20

	snapshotFormat       = "paiemaroc-snapshot"
	snapshotStatusName   = "snapshot-status.json"
	snapshotSettingsName = "snapshot-settings.json"
	snapshotPrefix       = "snapshot-"
	manifestSuffix       = ".json"
)

var (
	snapshotNamePattern = regexp.MustCompile(`^snapshot-[0-9]{8}-[0-9]{6}(-[0-9]+)?-[a-z0-9-]{1,40}\.paiebak$`)
	snapshotCodePattern = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)
	// ErrSnapshotCorrupt: the file does not match its manifest or cannot be read.
	ErrSnapshotCorrupt = errors.New("snapshot endommagé")
)

// Snapshot describes one verified snapshot (its manifest).
type Snapshot struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Employees int    `json:"employees"`
	Periods   int    `json:"periods"`
	LastMonth string `json:"lastMonth"`
	// Problem is set by the listing when the file no longer matches (never stored).
	Problem string `json:"problem,omitempty"`
}

type snapshotManifest struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	Snapshot
}

// SnapshotStatus is what Paramètres › Sauvegardes shows.
type SnapshotStatus struct {
	Dir           string     `json:"dir"`
	Snapshots     []Snapshot `json:"snapshots"`
	TotalSize     int64      `json:"totalSize"`
	LastAttemptAt string     `json:"lastAttemptAt"`
	LastSuccessAt string     `json:"lastSuccessAt"`
	LastError     string     `json:"lastError"`
	LastErrorAt   string     `json:"lastErrorAt"`
	// Failed: the last attempt failed. Stale: no verified snapshot for more
	// than 36 h (or none at all).
	Failed     bool `json:"failed"`
	Stale      bool `json:"stale"`
	KeepDaily  int  `json:"keepDaily"`
	KeepDays   int  `json:"keepDays"`
	InProgress bool `json:"inProgress"`
	// LimitBytes caps TotalSize (bytes on disk); OverLimit: the newest
	// verified snapshot alone is over the cap (kept anyway). DaysKept: days
	// that actually have a verified snapshot.
	LimitBytes   int64 `json:"limitBytes"`
	DefaultLimit int64 `json:"defaultLimit"`
	MinLimit     int64 `json:"minLimit"`
	OverLimit    bool  `json:"overLimit"`
	DaysKept     int   `json:"daysKept"`
	// The last risky operation run without its safety snapshot (the user
	// chose « Continuer sans sauvegarde »); empty when none.
	LastSkippedAt     string `json:"lastSkippedAt"`
	LastSkippedReason string `json:"lastSkippedReason"`
	LastSkippedError  string `json:"lastSkippedError"`
}

type snapshotState struct {
	LastAttemptAt     string `json:"lastAttemptAt"`
	LastSuccessAt     string `json:"lastSuccessAt"`
	LastError         string `json:"lastError"`
	LastErrorAt       string `json:"lastErrorAt"`
	LastSkippedAt     string `json:"lastSkippedAt,omitempty"`
	LastSkippedReason string `json:"lastSkippedReason,omitempty"`
	LastSkippedError  string `json:"lastSkippedError,omitempty"`
}

// snapshotSettings is this computer's choice for its snapshot folder (kept
// beside the snapshots, never in the database: a restore must not change it).
type snapshotSettings struct {
	LimitBytes int64 `json:"limitBytes"`
}

// Snapshots takes, lists, rotates and verifies the snapshots of one folder.
// One snapshot is written at a time.
type Snapshots struct {
	dir   string
	store *Store
	now   func() time.Time
	mu    sync.Mutex
	// beforeCommit (tests): called with the verified temporary file, before
	// it is renamed into place.
	beforeCommit func(temp string)
	busy         sync.Mutex
	inProgress   bool
}

// NewSnapshots manages the snapshots of store in dir (created private).
func NewSnapshots(dir string, store *Store) *Snapshots {
	return &Snapshots{dir: dir, store: store, now: time.Now}
}

// Dir is the snapshot folder.
func (snapshots *Snapshots) Dir() string { return snapshots.dir }

// SetClock replaces the clock (tests).
func (snapshots *Snapshots) SetClock(now func() time.Time) { snapshots.now = now }

// SetBeforeCommit installs a hook run on the verified temporary file (tests).
func (snapshots *Snapshots) SetBeforeCommit(hook func(temp string)) { snapshots.beforeCommit = hook }

// Take writes, verifies and records a snapshot, then rotates the folder.
// code names the file (letters, digits, dashes); reason is the French label.
func (snapshots *Snapshots) Take(ctx context.Context, kind, code, reason string) (Snapshot, error) {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	return snapshots.take(ctx, kind, code, reason)
}

// TakeBefore is the safety snapshot before a risky operation. An empty
// database (fresh install) has nothing to protect: no snapshot, no error.
func (snapshots *Snapshots) TakeBefore(ctx context.Context, code, reason string) (Snapshot, bool, error) {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	hasData, err := snapshots.store.HasData(ctx)
	if err != nil {
		return Snapshot{}, false, fmt.Errorf("snapshot de sécurité: %w", err)
	}
	if !hasData {
		return Snapshot{}, false, nil
	}
	snapshot, err := snapshots.take(ctx, SnapshotOperation, code, reason)
	return snapshot, err == nil, err
}

// TakeDailyIfDue takes today's daily snapshot unless one already exists, a
// snapshot is being written, or the database is empty (an empty base must
// never rotate the real snapshots away).
func (snapshots *Snapshots) TakeDailyIfDue(ctx context.Context) (bool, error) {
	if !snapshots.mu.TryLock() {
		return false, nil
	}
	defer snapshots.mu.Unlock()
	today := snapshots.now().Local().Format("2006-01-02")
	list, _ := ListSnapshots(snapshots.dir)
	for _, snapshot := range list {
		if snapshot.Kind != SnapshotDaily || snapshot.Problem != "" {
			continue
		}
		if created, err := time.Parse(time.RFC3339Nano, snapshot.CreatedAt); err == nil && created.Local().Format("2006-01-02") == today {
			return false, nil
		}
	}
	hasData, err := snapshots.store.HasData(ctx)
	if err != nil {
		return false, err
	}
	if !hasData {
		return false, nil
	}
	_, err = snapshots.take(ctx, SnapshotDaily, "quotidien", "Snapshot quotidien")
	return err == nil, err
}

func (snapshots *Snapshots) setInProgress(on bool) {
	snapshots.busy.Lock()
	snapshots.inProgress = on
	snapshots.busy.Unlock()
}

func (snapshots *Snapshots) take(ctx context.Context, kind, code, reason string) (Snapshot, error) {
	if !snapshotCodePattern.MatchString(code) {
		return Snapshot{}, errors.New("snapshot: code invalide")
	}
	snapshots.setInProgress(true)
	defer snapshots.setInProgress(false)
	started := snapshots.now()
	state := readSnapshotState(snapshots.dir)
	state.LastAttemptAt = started.UTC().Format(time.RFC3339)
	snapshot, err := snapshots.write(ctx, kind, code, reason, started)
	if err != nil {
		state.LastError, state.LastErrorAt = err.Error(), state.LastAttemptAt
		_ = writeSnapshotState(snapshots.dir, state)
		return Snapshot{}, fmt.Errorf("snapshot: %w", err)
	}
	state.LastSuccessAt, state.LastError, state.LastErrorAt = snapshot.CreatedAt, "", ""
	_ = writeSnapshotState(snapshots.dir, state)
	snapshots.prune()
	return snapshot, nil
}

func (snapshots *Snapshots) write(ctx context.Context, kind, code, reason string, now time.Time) (Snapshot, error) {
	if err := os.MkdirAll(snapshots.dir, 0o700); err != nil {
		return Snapshot{}, fmt.Errorf("dossier des snapshots: %w", err)
	}
	_ = os.Chmod(snapshots.dir, 0o700)
	stamp := now.Local().Format("20060102-150405")
	name := snapshotPrefix + stamp + "-" + code + BackupExtension
	for i := 2; fileOrManifestExists(filepath.Join(snapshots.dir, name)); i++ {
		name = fmt.Sprintf("%s%s-%d-%s%s", snapshotPrefix, stamp, i, code, BackupExtension)
	}
	final := filepath.Join(snapshots.dir, name)
	snapshot := Snapshot{Name: name, Kind: kind, Reason: reason, CreatedAt: now.UTC().Format(time.RFC3339Nano)}
	err := snapshots.store.writeBackupFileChecked(ctx, final, false, func(temp string) error {
		sum, size, err := fileSHA256(temp)
		if err != nil {
			return err
		}
		info, err := InspectBackup(ctx, temp)
		if err != nil {
			return err
		}
		snapshot.Size, snapshot.SHA256 = size, sum
		snapshot.Employees, snapshot.Periods, snapshot.LastMonth = info.Employees, info.Periods, info.LastMonth
		if snapshots.beforeCommit != nil {
			snapshots.beforeCommit(temp)
		}
		return ctx.Err()
	})
	if err != nil {
		return Snapshot{}, err
	}
	// The manifest commits the snapshot; without it the file is never offered.
	manifest, err := json.MarshalIndent(snapshotManifest{Format: snapshotFormat, Version: 1, Snapshot: snapshot}, "", "  ")
	if err == nil {
		err = writeFileAtomic(final+manifestSuffix, manifest)
	}
	if err != nil {
		_ = os.Remove(final)
		return Snapshot{}, fmt.Errorf("manifeste du snapshot: %w", err)
	}
	return snapshot, nil
}

// prune applies the retention after a verified snapshot. Errors are ignored:
// a file not removed now is removed next time.
func (snapshots *Snapshots) prune() {
	list, err := ListSnapshots(snapshots.dir)
	if err != nil || len(list) == 0 {
		return
	}
	now := snapshots.now()
	newestVerified := ""
	for _, snapshot := range list {
		if snapshot.Problem == "" {
			newestVerified = snapshot.Name
			break
		}
	}
	daily, operations := 0, 0
	for _, snapshot := range list {
		if snapshot.Name == newestVerified {
			if snapshot.Kind == SnapshotDaily {
				daily++
			} else {
				operations++
			}
			continue
		}
		remove := false
		if snapshot.Kind == SnapshotDaily {
			daily++
			remove = daily > SnapshotKeepDaily
		} else {
			operations++
			created, err := time.Parse(time.RFC3339Nano, snapshot.CreatedAt)
			remove = operations > SnapshotKeepOperation || (err == nil && now.Sub(created) > SnapshotOperationMaxAge)
		}
		if remove {
			removeSnapshot(snapshots.dir, snapshot.Name)
		}
	}
	snapshots.pruneToLimit(newestVerified)
	// Leftovers of interrupted snapshots (this folder, our names only): no
	// snapshot is being written while the lock is held.
	entries, err := os.ReadDir(snapshots.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, snapshotPrefix) || entry.IsDir() {
			continue
		}
		path := filepath.Join(snapshots.dir, name)
		switch {
		case strings.Contains(name, BackupExtension+".tmp-"), strings.Contains(name, manifestSuffix+".tmp-"):
			_ = os.Remove(path)
		case snapshotNamePattern.MatchString(name) && !fileExists(path+manifestSuffix) && newestVerified != "":
			_ = os.Remove(path) // data file of a snapshot that never committed
		}
	}
}

// pruneToLimit removes the oldest snapshots while the folder is over its size
// cap: damaged ones first, then pre-operation ones, then daily ones, oldest
// first. The newest verified snapshot is always kept, even alone over the cap
// (Status reports OverLimit then).
func (snapshots *Snapshots) pruneToLimit(newestVerified string) {
	limit := readSnapshotLimit(snapshots.dir)
	list, err := ListSnapshots(snapshots.dir)
	if err != nil {
		return
	}
	total := int64(0)
	for _, snapshot := range list {
		total += snapshotDiskSize(snapshots.dir, snapshot.Name)
	}
	if total <= limit {
		return
	}
	rank := func(snapshot Snapshot) int {
		switch {
		case snapshot.Problem != "":
			return 0
		case snapshot.Kind != SnapshotDaily:
			return 1
		default:
			return 2
		}
	}
	candidates := make([]Snapshot, 0, len(list))
	for _, snapshot := range list {
		if snapshot.Name != newestVerified {
			candidates = append(candidates, snapshot)
		}
	}
	// list is newest first: oldest first within each rank.
	sort.SliceStable(candidates, func(i, j int) bool {
		if rank(candidates[i]) != rank(candidates[j]) {
			return rank(candidates[i]) < rank(candidates[j])
		}
		if candidates[i].CreatedAt != candidates[j].CreatedAt {
			return candidates[i].CreatedAt < candidates[j].CreatedAt
		}
		return candidates[i].Name < candidates[j].Name
	})
	for _, snapshot := range candidates {
		if total <= limit {
			return
		}
		size := snapshotDiskSize(snapshots.dir, snapshot.Name)
		removeSnapshot(snapshots.dir, snapshot.Name)
		if !fileOrManifestExists(filepath.Join(snapshots.dir, snapshot.Name)) {
			total -= size
		}
	}
}

// snapshotDiskSize is the space a snapshot takes (data file and manifest).
func snapshotDiskSize(dir, name string) int64 {
	size := int64(0)
	for _, path := range []string{filepath.Join(dir, name), filepath.Join(dir, name+manifestSuffix)} {
		if info, err := os.Stat(path); err == nil {
			size += info.Size()
		}
	}
	return size
}

// readSnapshotLimit is the configured cap, the default when none is set.
func readSnapshotLimit(dir string) int64 {
	var settings snapshotSettings
	if raw, err := os.ReadFile(filepath.Join(dir, snapshotSettingsName)); err == nil {
		_ = json.Unmarshal(raw, &settings)
	}
	if settings.LimitBytes <= 0 {
		return SnapshotDefaultLimit
	}
	return settings.LimitBytes
}

func writeSnapshotLimit(dir string, limit int64) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(snapshotSettings{LimitBytes: limit}, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, snapshotSettingsName), raw)
}

// SetLimit changes the size cap of the folder (at least SnapshotMinLimit)
// and applies it at once. Waits for a snapshot being written.
func (snapshots *Snapshots) SetLimit(limit int64) error {
	if limit < SnapshotMinLimit {
		return fmt.Errorf("taille maximale des snapshots trop petite : %d Mo au minimum", SnapshotMinLimit>>20)
	}
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	if err := writeSnapshotLimit(snapshots.dir, limit); err != nil {
		return fmt.Errorf("enregistrement de la taille maximale des snapshots: %w", err)
	}
	list, _ := ListSnapshots(snapshots.dir)
	if latest := LatestVerifiedSnapshot(list); latest != nil {
		snapshots.pruneToLimit(latest.Name)
	}
	return nil
}

// RecordSkipped notes a risky operation run without its safety snapshot
// (the user chose to continue after the snapshot failed).
func (snapshots *Snapshots) RecordSkipped(reason, cause string) {
	snapshots.mu.Lock()
	defer snapshots.mu.Unlock()
	state := readSnapshotState(snapshots.dir)
	state.LastSkippedAt = snapshots.now().UTC().Format(time.RFC3339)
	state.LastSkippedReason, state.LastSkippedError = reason, cause
	_ = writeSnapshotState(snapshots.dir, state)
}

// SnapshotCounts are the employees and months of the open database (checked
// against a snapshot's manifest after a restore).
func (store *Store) SnapshotCounts(ctx context.Context) (employees, periods int, err error) {
	if err = store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM employees`).Scan(&employees); err != nil {
		return 0, 0, err
	}
	if err = store.q().QueryRowContext(ctx, `SELECT COUNT(*) FROM payroll_periods`).Scan(&periods); err != nil {
		return 0, 0, err
	}
	return employees, periods, nil
}

func removeSnapshot(dir, name string) {
	// Manifest first: a crash in between leaves an uncommitted file, cleaned later.
	if err := os.Remove(filepath.Join(dir, name+manifestSuffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return
	}
	_ = os.Remove(filepath.Join(dir, name))
}

// ListSnapshots returns the committed snapshots of dir, newest first. A
// snapshot whose file is missing or has another size gets a Problem.
func ListSnapshots(dir string) ([]Snapshot, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Snapshot{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := []Snapshot{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, BackupExtension+manifestSuffix) {
			continue
		}
		data := strings.TrimSuffix(name, manifestSuffix)
		if !snapshotNamePattern.MatchString(data) {
			continue
		}
		snapshot, err := readManifest(filepath.Join(dir, name))
		if err != nil || snapshot.Name != data {
			list = append(list, Snapshot{Name: data, Problem: "manifeste illisible"})
			continue
		}
		info, err := os.Stat(filepath.Join(dir, data))
		switch {
		case err != nil:
			snapshot.Problem = "fichier manquant"
		case info.Size() != snapshot.Size:
			snapshot.Problem = "taille différente du manifeste : snapshot endommagé"
		}
		list = append(list, snapshot)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].CreatedAt != list[j].CreatedAt {
			return list[i].CreatedAt > list[j].CreatedAt
		}
		return list[i].Name > list[j].Name
	})
	return list, nil
}

func readManifest(path string) (Snapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, err
	}
	var manifest snapshotManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return Snapshot{}, err
	}
	if manifest.Format != snapshotFormat || manifest.SHA256 == "" {
		return Snapshot{}, errors.New("manifeste inconnu")
	}
	manifest.Problem = ""
	return manifest.Snapshot, nil
}

// SnapshotStatusOf reads the state of dir without the database (also usable
// when the database cannot start).
func SnapshotStatusOf(dir string, now time.Time) SnapshotStatus {
	list, err := ListSnapshots(dir)
	state := readSnapshotState(dir)
	status := SnapshotStatus{
		Dir: dir, Snapshots: list, LastAttemptAt: state.LastAttemptAt, LastSuccessAt: state.LastSuccessAt,
		LastError: state.LastError, LastErrorAt: state.LastErrorAt,
		KeepDaily: SnapshotKeepDaily, KeepDays: int(SnapshotOperationMaxAge / (24 * time.Hour)),
		LimitBytes: readSnapshotLimit(dir), DefaultLimit: SnapshotDefaultLimit, MinLimit: SnapshotMinLimit,
		LastSkippedAt: state.LastSkippedAt, LastSkippedReason: state.LastSkippedReason, LastSkippedError: state.LastSkippedError,
	}
	if status.Snapshots == nil {
		status.Snapshots = []Snapshot{}
	}
	if err != nil {
		status.LastError = "lecture du dossier des snapshots: " + err.Error()
	}
	days := map[string]bool{}
	for _, snapshot := range list {
		status.TotalSize += snapshotDiskSize(dir, snapshot.Name)
		if created, err := time.Parse(time.RFC3339Nano, snapshot.CreatedAt); err == nil && snapshot.Problem == "" {
			days[created.Local().Format("2006-01-02")] = true
		}
	}
	status.OverLimit = status.TotalSize > status.LimitBytes
	status.DaysKept = len(days) // days with at least one verified snapshot
	status.Failed = state.LastErrorAt != "" && state.LastErrorAt >= state.LastSuccessAt
	latest := LatestVerifiedSnapshot(list)
	status.Stale = true
	if latest != nil {
		if created, err := time.Parse(time.RFC3339Nano, latest.CreatedAt); err == nil && now.Sub(created) <= SnapshotStaleAfter {
			status.Stale = false
		}
	}
	return status
}

// Status is SnapshotStatusOf for this folder, with the writing flag.
func (snapshots *Snapshots) Status() SnapshotStatus {
	status := SnapshotStatusOf(snapshots.dir, snapshots.now())
	snapshots.busy.Lock()
	status.InProgress = snapshots.inProgress
	snapshots.busy.Unlock()
	return status
}

// LatestVerifiedSnapshot is the newest snapshot without a known problem.
func LatestVerifiedSnapshot(list []Snapshot) *Snapshot {
	for i := range list {
		if list[i].Problem == "" {
			return &list[i]
		}
	}
	return nil
}

// Verify checks a snapshot end to end (checksum against its manifest, then a
// full read with row counts) and returns its path.
func (snapshots *Snapshots) Verify(ctx context.Context, name string) (Snapshot, string, error) {
	return VerifySnapshot(ctx, snapshots.dir, name)
}

// VerifySnapshot is Verify for a folder.
func VerifySnapshot(ctx context.Context, dir, name string) (Snapshot, string, error) {
	if !snapshotNamePattern.MatchString(name) {
		return Snapshot{}, "", errors.New("snapshot inconnu")
	}
	path := filepath.Join(dir, name)
	snapshot, err := readManifest(path + manifestSuffix)
	if err != nil || snapshot.Name != name {
		return Snapshot{}, path, fmt.Errorf("%w : manifeste illisible", ErrSnapshotCorrupt)
	}
	sum, size, err := fileSHA256(path)
	if err != nil {
		return snapshot, path, fmt.Errorf("%w : %v", ErrSnapshotCorrupt, err)
	}
	if size != snapshot.Size || sum != snapshot.SHA256 {
		return snapshot, path, fmt.Errorf("%w : le contenu ne correspond plus à sa somme de contrôle", ErrSnapshotCorrupt)
	}
	if _, err := InspectBackup(ctx, path); err != nil {
		return snapshot, path, fmt.Errorf("%w : %v", ErrSnapshotCorrupt, err)
	}
	return snapshot, path, nil
}

func fileSHA256(path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

func readSnapshotState(dir string) snapshotState {
	var state snapshotState
	if raw, err := os.ReadFile(filepath.Join(dir, snapshotStatusName)); err == nil {
		_ = json.Unmarshal(raw, &state)
	}
	return state
}

func writeSnapshotState(dir string, state snapshotState) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, snapshotStatusName), raw)
}

// writeFileAtomic writes a private file through a flushed temporary file and
// a rename, then flushes the folder.
func writeFileAtomic(path string, content []byte) error {
	temp := path + ".tmp-" + time.Now().Format("150405.000000000")
	defer os.Remove(temp)
	file, err := os.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		return err
	}
	syncDir(filepath.Dir(path))
	return nil
}

// syncDir flushes a folder entry (rename durability). Windows has no
// directory fsync; NTFS journals the rename.
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if handle, err := os.Open(dir); err == nil {
		_ = handle.Sync()
		_ = handle.Close()
	}
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func fileOrManifestExists(path string) bool {
	_, err := os.Lstat(path)
	_, errManifest := os.Lstat(path + manifestSuffix)
	return err == nil || errManifest == nil
}
