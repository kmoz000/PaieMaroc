package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater/delta"
	"github.com/ulikunitz/xz"
)

// DevVersion is the version of builds without -ldflags "-X main.version=…"
// (wails dev, go test). The updater never runs for it.
const DevVersion = "dev"

// Config configures a Service.
type Config struct {
	Version   string
	Layout    Layout
	StateDir  string // <data dir>/updates
	BaseURL   string
	PublicKey string
	System    System
	HTTP      *http.Client // tests
	// Policies are the IT overrides of the silent-update preference, in
	// precedence order (DefaultPolicySources in the application).
	Policies []PolicySource
}

// Status is what the interface shows.
type Status struct {
	Enabled          bool   `json:"enabled"`
	CurrentVersion   string `json:"currentVersion"`
	Mode             Mode   `json:"mode"`
	Reason           string `json:"reason,omitempty"`
	Store            bool   `json:"store,omitempty"` // Microsoft Store package: the Store updates it
	State            string `json:"state"`           // disabled, idle, checking, downloading, ready, available, uptodate, stale, error
	AvailableVersion string `json:"availableVersion,omitempty"`
	Notes            string `json:"notes,omitempty"`
	ReleaseDate      string `json:"releaseDate,omitempty"`
	DownloadPage     string `json:"downloadPage,omitempty"`
	LastCheck        string `json:"lastCheck,omitempty"`
	Error            string `json:"error,omitempty"`
	// ErrorCode is the stable code of Error (telemetry.Code…), sent in
	// crash reports instead of the text.
	ErrorCode      string `json:"errorCode,omitempty"`
	RolledBackFrom string `json:"rolledBackFrom,omitempty"`
	RolledBackTo   string `json:"rolledBackTo,omitempty"`
	RollbackReason string `json:"rollbackReason,omitempty"`
	RollbackCode   string `json:"rollbackCode,omitempty"`
	BackupPath     string `json:"backupPath,omitempty"`
	// Progress of the download in state "downloading" (bytes and percent).
	Downloaded int64 `json:"downloaded,omitempty"`
	Total      int64 `json:"total,omitempty"`
	Progress   int   `json:"progress"`
	// ApplyError is why the last installation of a ready update failed.
	ApplyError string `json:"applyError,omitempty"`
	// SilentUpdates installs a ready update at the next start without the
	// banner prompt. SilentUpdatesPolicy names the IT policy forcing it
	// ("" = the user's choice in Paramètres).
	SilentUpdates       bool   `json:"silentUpdates"`
	SilentUpdatesPolicy string `json:"silentUpdatesPolicy,omitempty"`
}

// Service checks for, downloads and stages updates in the background.
type Service struct {
	cfg      Config
	client   *Client
	current  Version
	mu       sync.Mutex
	status   Status
	busy     bool
	onChange func(Status)
}

// NewService never fails: problems disable the updater with a reason.
func NewService(cfg Config) *Service {
	s := &Service{cfg: cfg, status: Status{CurrentVersion: cfg.Version, Mode: cfg.Layout.Mode, Reason: cfg.Layout.Reason, State: "disabled"}}
	setSilent(&s.status, s.resolveSilent())
	disable := func(reason string) *Service {
		s.status.Enabled, s.status.Mode, s.status.Reason = false, ModeDisabled, reason
		return s
	}
	if cfg.Layout.Store {
		// The Microsoft Store updates its package: nothing to check here.
		s.status.Store = true
		return s
	}
	// ModeManaged (MSIX): Windows App Installer updates the package. The
	// service still reads the signed manifest to say a version is available,
	// but the "Mode != ModeSwap" branch of check() means it never downloads,
	// stages or swaps anything.
	if cfg.Version == DevVersion || cfg.Version == "" {
		return disable("Version de développement : mises à jour désactivées.")
	}
	current, err := ParseVersion(cfg.Version)
	if err != nil {
		return disable("Numéro de version invalide.")
	}
	key, err := ParsePublicKey(cfg.PublicKey)
	if err != nil {
		return disable("Clé de vérification des mises à jour absente.")
	}
	if cfg.Layout.Mode == ModeDisabled {
		return disable(cfg.Layout.Reason)
	}
	client, err := NewClient(cfg.BaseURL, key, cfg.Version)
	if err != nil {
		return disable(err.Error())
	}
	if cfg.HTTP != nil {
		client.HTTP = cfg.HTTP
	}
	s.client, s.current = client, current
	s.status.Enabled, s.status.State = true, "idle"
	if state, err := LoadState(cfg.StateDir); err == nil {
		if !state.LastCheck.IsZero() {
			s.status.LastCheck = state.LastCheck.Format(time.RFC3339)
		}
		if p := state.Pending; p != nil && cfg.Layout.Mode == ModeSwap {
			if _, err := os.Lstat(p.Staged); err == nil {
				s.status.State, s.status.AvailableVersion, s.status.Notes, s.status.ReleaseDate = "ready", p.Version, p.Notes, p.ReleaseDate
				s.status.ApplyError = p.LastError
			}
		}
		if r := state.RolledBack; r != nil {
			s.status.RolledBackFrom, s.status.RolledBackTo, s.status.BackupPath, s.status.RollbackReason, s.status.RollbackCode = r.From, r.To, r.BackupPath, r.Reason, r.Code
		}
	}
	return s
}

func (s *Service) resolveSilent() SilentSetting {
	return ResolveSilent(LoadPreferences(s.cfg.StateDir).SilentUpdates, s.cfg.Policies)
}

// ErrSilentPolicy is returned when an IT policy forces the setting.
var ErrSilentPolicy = errors.New("réglage imposé par la stratégie de votre service informatique")

// SetSilentUpdates stores the user's choice ("Installer les mises à jour
// automatiquement"). Refused when a policy forces the value.
func (s *Service) SetSilentUpdates(enabled bool) (Status, error) {
	if current := s.resolveSilent(); current.Policy != "" {
		s.update(func(st *Status) { setSilent(st, current) })
		return s.Status(), ErrSilentPolicy
	}
	if err := SavePreferences(s.cfg.StateDir, Preferences{SilentUpdates: enabled}); err != nil {
		return s.Status(), err
	}
	setting := s.resolveSilent()
	s.update(func(st *Status) { setSilent(st, setting) })
	return s.Status(), nil
}

func setSilent(st *Status, setting SilentSetting) {
	st.SilentUpdates, st.SilentUpdatesPolicy = setting.Enabled, setting.Policy
}

// OnChange registers a callback for status changes (interface events).
func (s *Service) OnChange(fn func(Status)) {
	s.mu.Lock()
	s.onChange = fn
	s.mu.Unlock()
}

// Status returns the current status.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Service) update(fn func(*Status)) {
	s.mu.Lock()
	fn(&s.status)
	status, notify := s.status, s.onChange
	s.mu.Unlock()
	if notify != nil {
		notify(status)
	}
}

// MaxBackgroundFailures stops automatic re-downloads of a release that keeps
// failing verification or staging.
const MaxBackgroundFailures = 3

// Run checks after initialDelay, then every interval, until ctx ends.
func (s *Service) Run(ctx context.Context, initialDelay, interval time.Duration) {
	if !s.Status().Enabled {
		return
	}
	timer := time.NewTimer(initialDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.checkNow(ctx, false)
			timer.Reset(interval)
		}
	}
}

// Check fetches the manifest and, when allowed, downloads and stages the
// update ("Rechercher maintenant"). Concurrent calls return the current status.
func (s *Service) Check(ctx context.Context) Status { return s.checkNow(ctx, true) }

func (s *Service) checkNow(ctx context.Context, manual bool) Status {
	s.mu.Lock()
	if !s.status.Enabled || s.busy || s.status.State == "ready" {
		status := s.status
		s.mu.Unlock()
		return status
	}
	s.busy = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.busy = false
		s.mu.Unlock()
	}()

	s.update(func(st *Status) { st.State, st.Error, st.Progress, st.Downloaded, st.Total = "checking", "", 0, 0, 0 })
	err := s.check(ctx, manual)
	if err != nil {
		log.Println("mise à jour:", err)
		s.update(func(st *Status) { st.State, st.Error, st.ErrorCode = "error", err.Error(), ErrorCode(err) })
		s.journal(LevelError, "recherche", s.Status().AvailableVersion, "Échec : "+err.Error())
	}
	return s.Status()
}

func (s *Service) journal(level, event, version, message string) {
	AppendJournal(s.cfg.StateDir, JournalEntry{Level: level, Event: event, Version: version, Message: message})
}

func (s *Service) check(ctx context.Context, manual bool) error {
	state, err := LoadState(s.cfg.StateDir)
	if err != nil {
		return err
	}
	manifest, fetchErr := s.client.FetchManifest(ctx)
	state.LastCheck = time.Now().UTC()
	if err := SaveState(s.cfg.StateDir, state); err != nil {
		return err
	}
	s.update(func(st *Status) { st.LastCheck = state.LastCheck.Format(time.RFC3339) })
	if errors.Is(fetchErr, ErrExpired) {
		// Not an error for the user: the publisher has not re-signed lately.
		log.Println("mise à jour:", fetchErr)
		s.update(func(st *Status) { st.State, st.AvailableVersion = "stale", "" })
		s.journal(LevelError, "recherche", "", "Informations du serveur périmées : "+fetchErr.Error())
		return nil
	}
	if fetchErr != nil {
		return fetchErr
	}
	version, _ := ParseVersion(manifest.Version)
	if version.Compare(s.current) <= 0 {
		s.update(func(st *Status) { st.State, st.AvailableVersion = "uptodate", "" })
		s.journal(LevelInfo, "recherche", manifest.Version, "À jour (dernière version publiée : "+manifest.Version+").")
		return nil
	}
	if manifest.Version == state.SkipVersion {
		if !manual {
			// Rolled back automatically: never re-downloaded in the
			// background, but offered, and one click away.
			s.update(func(st *Status) {
				st.State, st.AvailableVersion, st.Notes, st.ReleaseDate, st.DownloadPage =
					"available", manifest.Version, manifest.Notes, manifest.ReleaseDate, manifest.DownloadPage
				st.Reason = "Cette version a été retirée automatiquement après un démarrage en échec. « Rechercher maintenant » la télécharge de nouveau."
			})
			s.journal(LevelInfo, "recherche", manifest.Version, "Version "+manifest.Version+" disponible, non retéléchargée automatiquement (retour automatique précédent).")
			return nil
		}
		state.SkipVersion = ""
		if err := SaveState(s.cfg.StateDir, state); err != nil {
			return err
		}
		s.journal(LevelInfo, "recherche", manifest.Version, "Nouvel essai de la version "+manifest.Version+" demandé.")
	}
	s.update(func(st *Status) { st.Reason = s.cfg.Layout.Reason })
	describe := func(st *Status, name string) {
		st.State, st.AvailableVersion, st.Notes, st.ReleaseDate, st.DownloadPage =
			name, manifest.Version, manifest.Notes, manifest.ReleaseDate, manifest.DownloadPage
	}
	entry, ok := manifest.Platforms[s.cfg.Layout.PlatformKey]
	tooOld := false
	if manifest.MinVersion != "" {
		minimum, _ := ParseVersion(manifest.MinVersion)
		tooOld = s.current.Compare(minimum) < 0
	}
	if s.cfg.Layout.Mode != ModeSwap || !ok || entry.Kind != s.cfg.Layout.Kind || tooOld {
		s.update(func(st *Status) {
			describe(st, "available")
			if tooOld {
				st.Reason = "Cette version est trop ancienne pour une mise à jour automatique : installez la nouvelle version manuellement."
			}
		})
		s.journal(LevelInfo, "recherche", manifest.Version, "Version "+manifest.Version+" disponible (installation manuelle).")
		return nil
	}
	if !manual && state.FailedVersion == manifest.Version && state.FailedAttempts >= MaxBackgroundFailures {
		return telemetry.WithCode(telemetry.CodeUpdateRetries, fmt.Errorf("la version %s n'a pas pu être préparée après %d essais ; utilisez « Rechercher maintenant » pour réessayer", manifest.Version, state.FailedAttempts))
	}
	s.update(func(st *Status) { describe(st, "downloading"); st.ApplyError = "" })
	s.journal(LevelInfo, "telechargement", manifest.Version, "Téléchargement de la version "+manifest.Version+".")
	prepareErr := s.prepare(ctx, manifest, entry)
	state, err = LoadState(s.cfg.StateDir)
	if err != nil {
		return err
	}
	if prepareErr != nil {
		if state.FailedVersion != manifest.Version {
			state.FailedVersion, state.FailedAttempts = manifest.Version, 0
		}
		state.FailedAttempts++
		_ = SaveState(s.cfg.StateDir, state)
		return prepareErr
	}
	state.FailedVersion, state.FailedAttempts = "", 0
	state.Pending = &Pending{
		Version: manifest.Version, FromVersion: s.cfg.Version, Kind: entry.Kind, SHA256: entry.SHA256,
		Staged: s.cfg.Layout.Staged(), Notes: manifest.Notes, ReleaseDate: manifest.ReleaseDate,
	}
	if err := SaveState(s.cfg.StateDir, state); err != nil {
		return err
	}
	s.update(func(st *Status) { describe(st, "ready"); st.Progress = 100 })
	s.journal(LevelInfo, "telechargement", manifest.Version, "Version "+manifest.Version+" téléchargée et vérifiée : prête au redémarrage.")
	return nil
}

// prepare downloads (patch first, full file as fallback), verifies and
// stages the payload at Layout.Staged().
func (s *Service) prepare(ctx context.Context, manifest Manifest, entry Platform) error {
	layout := s.cfg.Layout
	work := filepath.Join(s.cfg.StateDir, "work")
	if err := os.RemoveAll(work); err != nil {
		return err
	}
	if err := os.MkdirAll(work, 0o700); err != nil {
		return err
	}
	defer os.RemoveAll(work)
	if err := os.RemoveAll(layout.Staged()); err != nil {
		return err
	}

	// The patch base is exactly what is installed.
	basePath := layout.Target
	var baseHash string
	var err error
	if layout.Kind == KindAppTar {
		basePath = filepath.Join(work, "base.tar")
		baseHash, err = writeHashed(basePath, func(w io.Writer) error { return WriteTree(layout.Target, layout.RootName(), w) })
	} else {
		baseHash, err = HashFile(basePath)
	}
	if err != nil {
		return fmt.Errorf("lecture de la version installée: %w", err)
	}

	output := layout.Staged() + ".part"
	if layout.Kind == KindAppTar {
		output = filepath.Join(work, "new.tar")
	}
	defer os.Remove(output)

	built := false
	for _, patch := range entry.Patches {
		if patch.FromSHA256 != baseHash || patch.Format != delta.Format {
			continue
		}
		if err := s.applyPatch(ctx, patch, basePath, output, work, entry); err != nil {
			log.Println("mise à jour: correctif inutilisable, téléchargement complet:", err)
			break
		}
		built = true
		break
	}
	if !built {
		if err := s.downloadFull(ctx, entry, output, work); err != nil {
			return err
		}
	}

	if layout.Kind == KindExe {
		if err := renameRetry(s.cfg.System.Rename, output, layout.Staged()); err != nil {
			return telemetry.WithCode(telemetry.CodeUpdateStageFailed, fmt.Errorf("préparation du fichier: %w", err))
		}
		stripDownloadMark(layout.Staged())
		return nil
	}
	archive, err := os.Open(output)
	if err != nil {
		return err
	}
	err = ExtractTree(archive, layout.RootName(), layout.Staged())
	archive.Close()
	if err == nil && s.cfg.System.VerifyBundle != nil {
		err = s.cfg.System.VerifyBundle(layout.Staged())
	}
	if err == nil {
		var sum string
		if sum, err = HashTree(layout.Staged(), layout.RootName()); err == nil && sum != entry.SHA256 {
			err = errors.New("paquet extrait différent du paquet publié")
		}
	}
	if err != nil {
		_ = os.RemoveAll(layout.Staged())
		return telemetry.WithCode(telemetry.CodeUpdateStageFailed, fmt.Errorf("préparation du paquet: %w", err))
	}
	return nil
}

func (s *Service) applyPatch(ctx context.Context, patch Patch, basePath, output, work string, entry Platform) error {
	patchPath := filepath.Join(work, "patch.bin")
	defer os.Remove(patchPath)
	if err := s.downloadTo(ctx, Artifact{URL: patch.URL, Size: patch.Size, SHA256: patch.SHA256}, patchPath); err != nil {
		return err
	}
	base, err := os.Open(basePath)
	if err != nil {
		return err
	}
	defer base.Close()
	baseInfo, err := base.Stat()
	if err != nil {
		return err
	}
	patchFile, err := os.Open(patchPath)
	if err != nil {
		return err
	}
	defer patchFile.Close()
	patchInfo, err := patchFile.Stat()
	if err != nil {
		return err
	}
	return writeVerified(output, entry, func(w io.Writer) error {
		return delta.Apply(base, baseInfo.Size(), patchFile, patchInfo.Size(), w)
	})
}

func (s *Service) downloadFull(ctx context.Context, entry Platform, output, work string) error {
	if entry.Full.Encoding == "" {
		if err := s.downloadTo(ctx, entry.Full, output); err != nil {
			return err
		}
		return verifyFile(output, entry)
	}
	compressed := filepath.Join(work, "full.xz")
	defer os.Remove(compressed)
	if err := s.downloadTo(ctx, entry.Full, compressed); err != nil {
		return err
	}
	source, err := os.Open(compressed)
	if err != nil {
		return err
	}
	defer source.Close()
	return writeVerified(output, entry, func(w io.Writer) error {
		reader, err := xz.NewReader(source)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, io.LimitReader(reader, entry.Size+1))
		return err
	})
}

// progressWriter reports download progress, at most once per percent.
type progressWriter struct {
	service *Service
	total   int64
	done    int64
	percent int
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	percent := 0
	if p.total > 0 {
		percent = int(min(p.done*100/p.total, 100))
	}
	if percent != p.percent {
		p.percent = percent
		done, total := p.done, p.total
		p.service.update(func(st *Status) { st.Downloaded, st.Total, st.Progress = done, total, percent })
	}
	return len(b), nil
}

func (s *Service) downloadTo(ctx context.Context, a Artifact, path string) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	s.update(func(st *Status) { st.Downloaded, st.Total, st.Progress = 0, a.Size, 0 })
	err = s.client.Download(ctx, a, io.MultiWriter(file, &progressWriter{service: s, total: a.Size}))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// writeVerified writes produce's output to path and checks it against the
// platform's final size and sha256.
func writeVerified(path string, entry Platform, produce func(io.Writer) error) error {
	sum, err := writeHashed(path, produce)
	if err == nil && sum != entry.SHA256 {
		err = telemetry.WithCode(telemetry.CodeUpdateChecksum, errors.New("empreinte SHA-256 finale incorrecte"))
	}
	if err == nil {
		if info, statErr := os.Stat(path); statErr != nil || info.Size() != entry.Size {
			err = telemetry.WithCode(telemetry.CodeUpdateSize, errors.New("taille finale incorrecte"))
		}
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func verifyFile(path string, entry Platform) error {
	sum, err := HashFile(path)
	if err == nil && sum != entry.SHA256 {
		err = telemetry.WithCode(telemetry.CodeUpdateChecksum, errors.New("empreinte SHA-256 finale incorrecte"))
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func writeHashed(path string, produce func(io.Writer) error) (string, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	err = produce(io.MultiWriter(file, hash))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// DismissRollback hides the automatic-rollback notice for good.
func (s *Service) DismissRollback() error {
	if !s.Status().Enabled {
		return nil
	}
	state, err := LoadState(s.cfg.StateDir)
	if err != nil {
		return err
	}
	if state.RolledBack != nil {
		state.RolledBack = nil
		if err := SaveState(s.cfg.StateDir, state); err != nil {
			return err
		}
	}
	s.update(func(st *Status) {
		st.RolledBackFrom, st.RolledBackTo, st.BackupPath, st.RollbackReason, st.RollbackCode = "", "", "", "", ""
	})
	return nil
}

// RestartNow swaps the staged update in and launches it; the caller must
// quit the application immediately after a nil return.
func (s *Service) RestartNow() error {
	if s.Status().State != "ready" {
		return errors.New("aucune mise à jour prête")
	}
	swapper := Swapper{Version: s.cfg.Version, Layout: s.cfg.Layout, StateDir: s.cfg.StateDir, System: s.cfg.System}
	if err := swapper.ApplyPending(); err != nil {
		s.update(func(st *Status) {
			st.ApplyError = err.Error()
			if state, loadErr := LoadState(s.cfg.StateDir); loadErr == nil && state.Pending == nil {
				st.State = "error"
				st.Error = "installation impossible : " + err.Error()
				st.ErrorCode = applyErrorCode(err)
			}
		})
		return fmt.Errorf("installation de la mise à jour impossible : %w", err)
	}
	return nil
}

// Journal returns the last update events, newest first.
func (s *Service) Journal() []JournalEntry { return LoadJournal(s.cfg.StateDir) }
