package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/appdata"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver"
)

// dataDir is the data folder chosen once per process. main() resolves it
// with migration before the updater reads <data dir>/updates; everything
// else (tests included) resolves it read-only, never moving anything.
var dataDir struct {
	sync.Mutex
	resolved bool
	result   appdata.Result
	override bool
	err      error
}

// dataDirOverride is $RADEXPAIERH_DATA_DIR or $PAIEMAROC_DATA_DIR: a sandbox
// (tests, demos, QA) isolated from the real payroll data, never migrated.
func dataDirOverride() string { return brand.Env("DATA_DIR") }

// prepareDataDir runs first in main(): it migrates <config>/PaieMaroc to
// <config>/RadexPaieRH when allowed (see migrationAllowed).
func prepareDataDir() {
	resolveDataDir(migrationAllowed())
}

func resolveDataDir(migrate bool) (appdata.Result, bool, error) {
	dataDir.Lock()
	defer dataDir.Unlock()
	if dataDir.resolved {
		return dataDir.result, dataDir.override, dataDir.err
	}
	dataDir.resolved = true
	if override := dataDirOverride(); override != "" {
		dataDir.result, dataDir.override = appdata.Result{Dir: override}, true
		return dataDir.result, true, nil
	}
	configDir, err := userConfigDir()
	if err != nil {
		dataDir.err = err
		return appdata.Result{}, false, err
	}
	dataDir.result, dataDir.err = appdata.Resolve(appdata.Options{
		ConfigDir:   configDir,
		Version:     version,
		Migrate:     migrate,
		StopCluster: stopLegacyCluster,
		Log:         func(line string) { log.Println(line) },
	})
	return dataDir.result, false, dataDir.err
}

// appDataDir is the data folder: the migrated one, the legacy one kept in
// place, or the override.
func appDataDir() (string, error) {
	result, _, err := resolveDataDir(false)
	return result.Dir, err
}

// legacyDataDir reports whether the pre-rename folder is used in place; its
// PostgreSQL then keeps its pre-rename service names.
func legacyDataDir() bool {
	result, _, _ := resolveDataDir(false)
	return result.Legacy
}

// stopLegacyCluster stops the PostgreSQL of a pre-rename folder before it
// moves (macOS launchd agent, or a pg_ctl process on Linux). On Windows the
// roaming folder holds no cluster: it lives in %LOCALAPPDATA% (see
// pgserver.PlacePerUser for the move from the machine-wide %ProgramData%).
func stopLegacyCluster(root string) error {
	opts := pgserver.StopOptions{Run: runCommand, Alive: processAlive, Interrupt: interruptProcess}
	if goruntime.GOOS == "darwin" {
		if home, err := os.UserHomeDir(); err == nil {
			opts.LaunchAgentsDir = filepath.Join(home, "Library", "LaunchAgents")
			opts.Labels = []string{pgserver.LegacyLaunchAgentLabel, pgserver.LaunchAgentLabel}
			opts.Domain = "gui/" + strconv.Itoa(os.Getuid())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return pgserver.StopCluster(ctx, root, opts)
}
