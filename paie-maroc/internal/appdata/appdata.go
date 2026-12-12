// Package appdata locates the per-user data folder and moves the folder of
// the pre-rename application (<config>/PaieMaroc) to its new name
// (<config>/RadexPaieRH).
//
// Invariants, in order of importance:
//   - payroll data is never deleted: the legacy folder is renamed, or copied,
//     verified and only then set aside under a dated name;
//   - while a legacy PostgreSQL cluster exists and the new folder has none,
//     the new folder is never used (no empty database is ever initialised
//     next to the real one): on any failure the application keeps running on
//     the legacy folder, in place, with its legacy service names;
//   - an update applied by a pre-rename version and not yet proven healthy
//     keeps the legacy folder, so that the updater can still roll back to the
//     old binary, which only knows the legacy folder.
package appdata

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// Seams for tests: forcing a failed rename or a bad copy.
var (
	renameDir   = os.Rename
	renameAside = os.Rename
	copyTree    = CopyTree
)

// MarkerName is written into the new folder after a migration.
const MarkerName = "migration-radex.json"

// Options drive Resolve.
type Options struct {
	// ConfigDir is the user configuration directory (os.UserConfigDir).
	ConfigDir string
	// Version is the running application version.
	Version string
	// Migrate allows moving the legacy folder. When false (development
	// builds, tests) Resolve only reports which folder to use.
	Migrate bool
	// StopCluster stops any PostgreSQL server still running on the cluster
	// under clusterRoot (<legacy>/postgres) before the folder moves. Called
	// only when that cluster exists. An error cancels the migration.
	StopCluster func(clusterRoot string) error
	// Now and Log are optional.
	Now func() time.Time
	Log func(string)
}

// Result says which folder to use.
type Result struct {
	Dir string `json:"dir"`
	// Legacy: Dir is the pre-rename folder, used in place. Services (launchd
	// agent, Windows service) keep their legacy names in that case.
	Legacy bool `json:"legacy"`
	// Migrated: the legacy folder was moved during this call.
	Migrated bool `json:"migrated"`
	// Method is "rename" or "copy" when Migrated.
	Method string `json:"method,omitempty"`
	// Reason explains why the legacy folder is still in use.
	Reason string `json:"reason,omitempty"`
}

// Marker is the content of MarkerName.
type Marker struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	Method     string    `json:"method"`
	MigratedAt time.Time `json:"migratedAt"`
	// SetAside is where the legacy folder was kept after a copy ("" after a
	// rename, or when it could not be moved).
	SetAside string `json:"setAside,omitempty"`
}

// Dirs returns the new and legacy folders under configDir.
func Dirs(configDir string) (current, legacy string) {
	return filepath.Join(configDir, brand.DataDirName), filepath.Join(configDir, brand.LegacyDataDirName)
}

// HasCluster reports whether dir holds a PostgreSQL cluster (<dir>/postgres/pgdata).
func HasCluster(dir string) bool {
	return ClusterExists(filepath.Join(dir, "postgres"))
}

// ClusterExists reports whether root holds an initialised cluster (root/pgdata/PG_VERSION).
func ClusterExists(root string) bool {
	info, err := os.Stat(filepath.Join(root, "pgdata", "PG_VERSION"))
	return err == nil && info.Mode().IsRegular()
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Resolve picks the data folder and, when allowed, migrates the legacy one.
// It returns an error only when nothing usable can be determined; migration
// failures are reported through Result.Reason with Legacy set.
func Resolve(opts Options) (Result, error) {
	if opts.ConfigDir == "" {
		return Result{}, errors.New("appdata: dossier de configuration inconnu")
	}
	current, legacy := Dirs(opts.ConfigDir)
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	logf := func(format string, args ...any) {
		if opts.Log != nil {
			opts.Log(fmt.Sprintf(format, args...))
		}
	}
	inPlace := func(reason string) (Result, error) {
		logf("dossier de données: %s conservé (%s)", legacy, reason)
		return Result{Dir: legacy, Legacy: true, Reason: reason}, nil
	}

	if !exists(legacy) {
		return Result{Dir: current}, nil
	}
	if exists(current) {
		if HasCluster(current) || !HasCluster(legacy) {
			return Result{Dir: current}, nil
		}
		// The new folder exists without a database while the legacy one has
		// it (e.g. created by an interrupted first run): never use it.
		if !opts.Migrate {
			return inPlace("nouveau dossier sans base de données")
		}
		parked := current + ".vide-" + now().Format("20060102-150405")
		if err := os.Rename(current, parked); err != nil {
			return inPlace("nouveau dossier incomplet impossible à écarter: " + err.Error())
		}
		logf("dossier de données: %s sans base écarté vers %s", current, parked)
	}
	if !opts.Migrate {
		return inPlace("migration désactivée (version de développement)")
	}
	if UpdateInFlight(legacy, opts.Version) {
		return inPlace("mise à jour en cours de validation")
	}
	if opts.StopCluster != nil && HasCluster(legacy) {
		if err := opts.StopCluster(filepath.Join(legacy, "postgres")); err != nil {
			return inPlace("arrêt de PostgreSQL impossible: " + err.Error())
		}
	}

	marker := Marker{From: legacy, To: current, MigratedAt: now().UTC()}
	if err := renameDir(legacy, current); err == nil {
		marker.Method = "rename"
	} else {
		logf("dossier de données: renommage impossible (%v), copie", err)
		setAside, copyErr := copyMigrate(legacy, current, now())
		if copyErr != nil {
			return inPlace("copie impossible: " + copyErr.Error())
		}
		marker.Method, marker.SetAside = "copy", setAside
	}
	if raw, err := json.MarshalIndent(marker, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(current, MarkerName), raw, 0o600)
	}
	logf("dossier de données: %s migré vers %s (%s)", legacy, current, marker.Method)
	return Result{Dir: current, Migrated: true, Method: marker.Method}, nil
}

// UpdateInFlight reports whether dir/updates records an update to version
// that was swapped in and has not yet been marked healthy.
func UpdateInFlight(dir, version string) bool {
	state, err := updater.LoadState(filepath.Join(dir, "updates"))
	if err != nil || state.Applied == nil {
		return false
	}
	return !state.Applied.Healthy && state.Applied.Version == version
}

// copyMigrate copies legacy into current through a staging folder, verifies
// every file, publishes it with one rename, then sets legacy aside. It
// returns where legacy was set aside ("" if it could not be renamed: it then
// stays in place, untouched, and the new folder wins from now on).
func copyMigrate(legacy, current string, now time.Time) (string, error) {
	staging := current + ".partial"
	if err := os.RemoveAll(staging); err != nil {
		return "", err
	}
	if err := copyTree(legacy, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := VerifyTree(legacy, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := os.Rename(staging, current); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	setAside := legacy + ".migre-" + now.Format("20060102-150405")
	if err := renameAside(legacy, setAside); err != nil {
		return "", nil
	}
	return setAside, nil
}

// CopyTree copies src into dst (which must not exist), keeping permissions
// and symbolic links.
func CopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.Mkdir(target, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			return copyFile(path, target, info.Mode().Perm())
		default:
			return nil // sockets, pipes: nothing to carry over
		}
	})
}

func copyFile(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// VerifyTree checks that every regular file and link of src exists in dst
// with the same content.
func VerifyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			if stat, err := os.Stat(target); err != nil || !stat.IsDir() {
				return fmt.Errorf("copie incomplète: dossier %s", rel)
			}
		case info.Mode()&fs.ModeSymlink != 0:
			want, _ := os.Readlink(path)
			if got, err := os.Readlink(target); err != nil || got != want {
				return fmt.Errorf("copie incomplète: lien %s", rel)
			}
		case info.Mode().IsRegular():
			a, err := hashFile(path)
			if err != nil {
				return err
			}
			b, err := hashFile(target)
			if err != nil || a != b {
				return fmt.Errorf("copie différente de l'original: %s", rel)
			}
		}
		return nil
	})
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sum.Sum(nil)), nil
}
