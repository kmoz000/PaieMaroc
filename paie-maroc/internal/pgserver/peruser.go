package pgserver

// One private cluster per Windows account. Versions before 0.5.2 kept a single
// machine-wide cluster in %ProgramData%\RadexPaieRH\postgres (or
// %ProgramData%\PaieMaroc\postgres) locked to ONE user SID: a second Windows
// account re-locked it to itself, and the accounts fought over it. Each
// account now has its cluster in %LOCALAPPDATA%\RadexPaieRH\postgres.
//
// PlacePerUser decides, without elevation, where this account's cluster is:
//   - already in the profile: used as is;
//   - a machine-wide cluster this account can read: stopped, copied into the
//     profile (to a temporary name, verified, then put in place), and the old
//     folder renamed *.migre-<date> only once the copy has opened (Finalize):
//     an update rolled back before that still finds its data;
//   - a machine-wide cluster of another account: a fresh private cluster and
//     a French notice explaining how to bring the data over;
//   - an old cluster still run by the Windows service, which only an
//     administrator can stop: used in place this time, with a one-time button.
// Data is never deleted. The decision logic is OS-independent and tested with
// temporary folders and fake runners.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LegacyRoot is a machine-wide cluster of an earlier version.
type LegacyRoot struct {
	Root    string
	Service string // Windows service that may run it
}

// Notice kinds.
const (
	NoticeForeign  = "autre-compte"
	NoticeMoved    = "deja-deplacee"
	NoticeService  = "ancien-service"
	NoticeMigrated = "deplacee"
	NoticeFailed   = "deplacement-impossible"
)

// Notice is shown once to the user (banner and Paramètres).
type Notice struct {
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Message string `json:"message"`
	Source  string `json:"source,omitempty"`
}

// PerUserOptions inject the environment into PlacePerUser.
type PerUserOptions struct {
	// NewRoot is %LOCALAPPDATA%\RadexPaieRH\postgres.
	NewRoot string
	// Legacy lists the machine-wide roots, newest name first.
	Legacy []LegacyRoot
	// NoMove uses a readable legacy cluster in place instead of moving it
	// (development builds).
	NoMove bool
	Run    func(ctx context.Context, name string, args ...string) (string, error)
	// Alive must report a process of another Windows session as alive
	// (ProcessAlive does: access denied means it exists).
	Alive func(pid int) bool
	// Answers reports a server accepting the source's credentials (nil = a
	// real connection): a cluster that still answers is never copied,
	// whatever the process checks say.
	Answers func(ctx context.Context, creds Credentials) bool
	Now     func() time.Time
	Log     func(string)
	// StopWait bounds the wait for a stopped server (default 30 s).
	StopWait time.Duration
}

// PerUserPlace is where this account's cluster lives.
type PerUserPlace struct {
	Root string
	// InPlace: a machine-wide cluster used where it is (its ACL is left
	// alone, see Config.KeepACL).
	InPlace bool
	Notice  *Notice
	// Services are legacy Windows services still registered.
	Services []string
	// Fallback is used when the freshly copied cluster does not start.
	Fallback *PerUserPlace
	// Source is the machine-wide root copied into the profile, renamed by
	// Finalize once the copy has opened.
	Source string
}

const (
	migrationRecordName = "migration-profil.json"
	// MovedMarkerName is left in a machine-wide root that could not be
	// renamed after its move (no right to rename in its parent folder).
	MovedMarkerName = "DEPLACEE-VERS-PROFIL.json"
)

type migrationRecord struct {
	Source   string    `json:"source"`
	CopiedAt time.Time `json:"copiedAt"`
	// Opened: the copy has been opened by the application (it may hold new
	// work): never replaced by a new copy from then on.
	Opened      bool   `json:"opened"`
	Finalized   bool   `json:"finalized"`
	FinalizedAs string `json:"finalizedAs,omitempty"`
}

type legacyState int

const (
	legacyAbsent legacyState = iota
	legacyReadable
	legacyForeign
	legacyMoved
)

func (opts PerUserOptions) now() time.Time {
	if opts.Now != nil {
		return opts.Now()
	}
	return time.Now()
}

func (opts PerUserOptions) logf(format string, args ...any) {
	if opts.Log != nil {
		opts.Log(fmt.Sprintf(format, args...))
	}
}

// PlacePerUser locates (and when needed moves) this account's cluster.
func PlacePerUser(ctx context.Context, opts PerUserOptions) PerUserPlace {
	place := PerUserPlace{Root: opts.NewRoot}
	if opts.Run != nil {
		place.Services = RegisteredServices(ctx, opts.Run, LegacyServiceNames)
	}
	record, hasRecord := readMigrationRecord(opts.NewRoot)
	if clusterPresent(opts.NewRoot) {
		if !hasRecord || record.Finalized {
			return place
		}
		// A copy that never opened (crash, or the update was rolled back
		// and the old version kept using the source): copy again. A copy
		// that opened is kept; only the source still has to be retired.
		if record.Opened || probeLegacy(record.Source) != legacyReadable {
			place.Source = record.Source
			return place
		}
		aside := uniquePath(opts.NewRoot + ".copie-provisoire-" + opts.now().Format("20060102-150405"))
		if err := os.Rename(opts.NewRoot, aside); err != nil {
			opts.logf("copie provisoire non remplacée (%v) : elle est conservée", err)
			place.Source = record.Source
			return place
		}
		opts.logf("copie provisoire mise de côté dans %s, nouvelle copie depuis %s", aside, record.Source)
	}

	var readable *LegacyRoot
	foreign, moved := "", ""
	for i := range opts.Legacy {
		switch probeLegacy(opts.Legacy[i].Root) {
		case legacyReadable:
			if readable == nil {
				readable = &opts.Legacy[i]
			}
		case legacyForeign:
			if foreign == "" {
				foreign = opts.Legacy[i].Root
			}
		case legacyMoved:
			if moved == "" {
				moved = opts.Legacy[i].Root
			}
		}
	}
	switch {
	case readable != nil && opts.NoMove:
		return PerUserPlace{Root: readable.Root, InPlace: true, Services: place.Services}
	case readable != nil:
		return migrateToProfile(ctx, opts, *readable, place)
	case foreign != "":
		place.Notice = foreignNotice(foreign)
	case moved != "":
		place.Notice = movedNotice(moved)
	}
	return place
}

func foreignNotice(source string) *Notice {
	return &Notice{
		Kind:  NoticeForeign,
		Title: "Les données existantes appartiennent à un autre compte Windows",
		Message: "Une base Radex Paie & RH existe déjà sur cet ordinateur (" + source + "), mais elle appartient à un autre compte Windows " +
			"et n'est pas accessible depuis votre session. Une base vide et privée a été créée pour votre compte. " +
			"Pour retrouver ces données : ouvrez une session avec l'autre compte Windows, lancez Radex Paie & RH, faites " +
			"Paramètres société › Sauvegarde & données › « Sauvegarder maintenant », puis restaurez ce fichier ici " +
			"(ou utilisez la synchronisation entre postes).",
		Source: source,
	}
}

func movedNotice(source string) *Notice {
	return &Notice{
		Kind:  NoticeMoved,
		Title: "Les données existantes ont été déplacées dans un autre compte Windows",
		Message: "La base Radex Paie & RH de cet ordinateur (" + source + ") a déjà été déplacée dans le profil d'un autre compte Windows. " +
			"Une base vide et privée a été créée pour votre compte. Pour retrouver ces données : ouvrez une session avec cet autre " +
			"compte, faites Paramètres société › Sauvegarde & données › « Sauvegarder maintenant », puis restaurez ce fichier ici " +
			"(ou utilisez la synchronisation entre postes).",
		Source: source,
	}
}

// migrateToProfile stops the machine-wide cluster, copies it into the profile
// and returns the new place, or the old one in place when it cannot move yet.
func migrateToProfile(ctx context.Context, opts PerUserOptions, source LegacyRoot, place PerUserPlace) PerUserPlace {
	inPlace := func(notice *Notice) PerUserPlace {
		return PerUserPlace{Root: source.Root, InPlace: true, Notice: notice, Services: place.Services}
	}
	failed := func(reason string) PerUserPlace {
		opts.logf("déplacement de %s impossible : %s", source.Root, reason)
		return inPlace(&Notice{
			Kind:  NoticeFailed,
			Title: "Base de données pas encore déplacée dans votre profil",
			Message: "La base de " + source.Root + " n'a pas pu être déplacée dans votre profil Windows (" + reason + "). " +
				"Elle est utilisée à son emplacement actuel ; un nouvel essai a lieu au prochain démarrage. Aucune donnée n'a été modifiée.",
			Source: source.Root,
		})
	}
	if source.Service != "" && opts.Run != nil && ServiceRunning(ctx, opts.Run, source.Service) {
		// Stopping a service needs rights a standard session does not have:
		// try once, never elevate here, and do not wait when refused.
		_, stopErr := opts.Run(ctx, "sc.exe", "stop", source.Service)
		if stopErr != nil || !waitServiceStopped(ctx, opts, source.Service) {
			opts.logf("ancien service %s actif : base utilisée sur place", source.Service)
			return inPlace(&Notice{
				Kind:  NoticeService,
				Title: "Ancien service Windows encore actif",
				Message: "Votre base est encore servie par l'ancien service Windows " + source.Service + ". Un administrateur peut cliquer sur " +
					"« Retirer l'ancien service Windows » (Paramètres société › Sauvegarde & données) : la base sera alors déplacée dans votre " +
					"profil Windows au prochain démarrage. En attendant, tout fonctionne normalement.",
				Source: source.Root,
			})
		}
	}
	if opts.Run != nil && opts.Alive != nil {
		if err := StopCluster(ctx, source.Root, StopOptions{Run: opts.Run, Alive: opts.Alive, Wait: opts.StopWait}); err != nil {
			return failed("le serveur PostgreSQL de l'ancien dossier tourne encore")
		}
	}
	// Last guard, independent of process visibility (another Windows
	// session's postmaster): a server still answering with the source's
	// credentials means the files are live.
	if creds, err := readCredentials(source.Root); err == nil && opts.answers(ctx, creds) {
		return failed("le serveur PostgreSQL de l'ancien dossier tourne encore (autre session Windows ?)")
	}
	stamp := opts.now().Format("20060102-150405")
	if err := os.MkdirAll(opts.NewRoot, 0o700); err != nil {
		return failed(err.Error())
	}
	partial := filepath.Join(opts.NewRoot, "pgdata.copie-"+stamp)
	if err := copyClusterData(filepath.Join(source.Root, "pgdata"), partial); err != nil {
		_ = os.RemoveAll(partial) // our own incomplete copy, never the source
		return failed("copie : " + err.Error())
	}
	creds, err := os.ReadFile(filepath.Join(source.Root, "pg-credentials.json"))
	if err == nil {
		var parsed Credentials
		if err = json.Unmarshal(creds, &parsed); err == nil && (parsed.Password == "" || parsed.Port == 0) {
			err = errors.New("identifiants incomplets")
		}
	}
	if err != nil {
		_ = os.RemoveAll(partial)
		return failed("identifiants : " + err.Error())
	}
	// The record comes first: a crash from here on is retried from the
	// untouched source at the next start.
	if err := writeMigrationRecord(opts.NewRoot, migrationRecord{Source: source.Root, CopiedAt: opts.now().UTC()}); err != nil {
		_ = os.RemoveAll(partial)
		return failed(err.Error())
	}
	if err := writeFileAtomic(filepath.Join(opts.NewRoot, "pg-credentials.json"), creds); err != nil {
		_ = os.RemoveAll(partial)
		return failed(err.Error())
	}
	data := filepath.Join(opts.NewRoot, "pgdata")
	if _, err := os.Lstat(data); err == nil {
		// Leftover of an earlier failed initdb or copy: set aside, never deleted.
		if err := os.Rename(data, uniquePath(data+".ancien-"+stamp)); err != nil {
			_ = os.RemoveAll(partial)
			return failed(err.Error())
		}
	}
	if err := os.Rename(partial, data); err != nil {
		_ = os.RemoveAll(partial)
		return failed(err.Error())
	}
	opts.logf("base copiée de %s vers %s", source.Root, opts.NewRoot)
	fallback := inPlace(nil)
	place.Source = source.Root
	place.Fallback = &fallback
	place.Notice = &Notice{
		Kind:  NoticeMigrated,
		Title: "Base de données déplacée dans votre profil Windows",
		Message: "Votre base Radex Paie & RH est désormais privée à votre compte Windows (" + opts.NewRoot + "). " +
			"L'ancien dossier " + source.Root + " est conservé, renommé en « .migre-<date> » ; vous pourrez le supprimer plus tard.",
		Source: source.Root,
	}
	return place
}

func waitServiceStopped(ctx context.Context, opts PerUserOptions, name string) bool {
	wait := opts.StopWait
	if wait == 0 {
		wait = 30 * time.Second
	}
	for deadline := time.Now().Add(wait); ; {
		if !ServiceRunning(ctx, opts.Run, name) {
			out, _ := opts.Run(ctx, "sc.exe", "query", name)
			if !strings.Contains(out, "PENDING") {
				return true
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (opts PerUserOptions) answers(ctx context.Context, creds Credentials) bool {
	if opts.Answers != nil {
		return opts.Answers(ctx, creds)
	}
	server := &Server{creds: creds}
	return server.ping(ctx) == nil
}

func readCredentials(root string) (Credentials, error) {
	var creds Credentials
	raw, err := os.ReadFile(filepath.Join(root, "pg-credentials.json"))
	if err != nil {
		return creds, err
	}
	return creds, json.Unmarshal(raw, &creds)
}

// MarkOpened records that the copy in the profile has been opened by the
// application: from then on it is the user's database and is never replaced
// by a new copy of the source. Called before Finalize.
func (place PerUserPlace) MarkOpened() error {
	if place.Source == "" || place.InPlace {
		return nil
	}
	record, ok := readMigrationRecord(place.Root)
	if !ok || record.Opened {
		return nil
	}
	record.Opened = true
	return writeMigrationRecord(place.Root, record)
}

// Finalize retires the machine-wide source once the copy has opened: renamed
// <root>.migre-<date>, or, without the right to rename it, marked with
// MovedMarkerName. Nothing is deleted.
func (place PerUserPlace) Finalize(now time.Time) error {
	if place.Source == "" || place.InPlace {
		return nil
	}
	record, ok := readMigrationRecord(place.Root)
	if !ok || record.Finalized {
		return nil
	}
	if _, err := os.Lstat(place.Source); errors.Is(err, fs.ErrNotExist) {
		record.Finalized = true
		return writeMigrationRecord(place.Root, record)
	}
	target := uniquePath(place.Source + ".migre-" + now.Format("20060102"))
	if err := os.Rename(place.Source, target); err == nil {
		record.FinalizedAs = target
	} else {
		marker, _ := json.MarshalIndent(map[string]string{"movedTo": "profil Windows", "at": now.UTC().Format(time.RFC3339)}, "", "  ")
		if markErr := os.WriteFile(filepath.Join(place.Source, MovedMarkerName), marker, 0o600); markErr != nil {
			return fmt.Errorf("ancien dossier %s ni renommé (%v) ni marqué (%v)", place.Source, err, markErr)
		}
		record.FinalizedAs = filepath.Join(place.Source, MovedMarkerName)
	}
	record.Finalized = true
	return writeMigrationRecord(place.Root, record)
}

// probeLegacy reads (never writes) a machine-wide root: actually opening the
// files tells what this unelevated session may do, whatever the ACL says.
func probeLegacy(root string) legacyState {
	if root == "" {
		return legacyAbsent
	}
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return legacyForeign
		}
		if matches, _ := filepath.Glob(root + ".migre-*"); len(matches) > 0 {
			return legacyMoved
		}
		return legacyAbsent
	}
	if _, err := os.Stat(filepath.Join(root, MovedMarkerName)); err == nil {
		return legacyMoved
	}
	version, err := os.Open(filepath.Join(root, "pgdata", "PG_VERSION"))
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return legacyForeign
		}
		if matches, _ := filepath.Glob(root + ".migre-*"); len(matches) > 0 {
			return legacyMoved
		}
		return legacyAbsent // binaries only, no cluster
	}
	version.Close()
	creds, err := os.Open(filepath.Join(root, "pg-credentials.json"))
	if err != nil {
		return legacyForeign
	}
	creds.Close()
	if _, err := os.ReadDir(filepath.Join(root, "pgdata", "base")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return legacyForeign
	}
	return legacyReadable
}

func clusterPresent(root string) bool {
	info, err := os.Stat(filepath.Join(root, "pgdata", "PG_VERSION"))
	return err == nil && info.Mode().IsRegular()
}

// copySkip: files of a running server, recreated at start.
var copySkip = map[string]bool{"postmaster.pid": true, "postmaster.opts": true}

// copyClusterData copies pgdata (stopped) and verifies the copy: same files,
// same sizes.
func copyClusterData(from, to string) error {
	var files, bytes int64
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(to, 0o700)
		}
		if !strings.Contains(rel, string(filepath.Separator)) && copySkip[rel] {
			return nil
		}
		target := filepath.Join(to, rel)
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o700)
		case entry.Type().IsRegular():
			n, err := copyFile(path, target)
			files++
			bytes += n
			return err
		default:
			return fmt.Errorf("%s : type de fichier non pris en charge", rel)
		}
	})
	if err != nil {
		return err
	}
	gotFiles, gotBytes, err := treeSize(to)
	if err != nil {
		return err
	}
	if gotFiles != files || gotBytes != bytes {
		return fmt.Errorf("copie incomplète (%d/%d fichiers, %d/%d octets)", gotFiles, files, gotBytes, bytes)
	}
	if !fileExists(filepath.Join(to, "PG_VERSION")) {
		return errors.New("PG_VERSION absent de la copie")
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func treeSize(root string) (files, bytes int64, err error) {
	err = filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes, err
}

func copyFile(from, to string) (int64, error) {
	in, err := os.Open(from)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return n, err
}

func readMigrationRecord(root string) (migrationRecord, bool) {
	var record migrationRecord
	raw, err := os.ReadFile(filepath.Join(root, migrationRecordName))
	if err != nil || json.Unmarshal(raw, &record) != nil || record.Source == "" {
		return migrationRecord{}, false
	}
	return record, true
}

func writeMigrationRecord(root string, record migrationRecord) error {
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(root, migrationRecordName), raw)
}

func writeFileAtomic(path string, raw []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// uniquePath returns path, or path-2, path-3… when it exists.
func uniquePath(path string) string {
	candidate := path
	for i := 2; ; i++ {
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", path, i)
	}
}
