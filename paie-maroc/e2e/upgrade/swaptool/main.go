// Command swaptool applies a staged update with the updater code of the
// version it is compiled with (e2e/upgrade/build.sh copies it into the old
// tag's tree). It runs exactly what « Redémarrer maintenant » runs
// (Swapper.ApplyPending: signature and hash re-check, rename into place,
// update state) except the final relaunch: macOS LaunchServices (`open -n`)
// would start the new bundle without the test's environment, i.e. on the
// real data folder. The launch target is printed instead and the suite
// starts that binary itself, in its sandbox.
//
//	swaptool -exe <bundle>/Contents/MacOS/RadexPaieRH -state <data>/updates -version 0.5.33
package main

import (
	"encoding/json"
	"flag"
	"os"
	"runtime"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

func main() {
	exe := flag.String("exe", "", "executable inside the installed bundle")
	stateDir := flag.String("state", "", "updater state dir (<data>/updates)")
	version := flag.String("version", "", "installed version")
	flag.Parse()
	result := map[string]string{}
	if *exe == "" || *stateDir == "" || *version == "" {
		result["error"] = "usage: swaptool -exe … -state … -version …"
	} else {
		system := updater.OSSystem()
		system.Launch = func(target string) error {
			result["launched"] = target
			return nil
		}
		swapper := updater.Swapper{
			Version:  *version,
			Layout:   updater.DetectLayout(*exe, runtime.GOOS, runtime.GOARCH),
			StateDir: *stateDir,
			System:   system,
		}
		result["mode"] = string(swapper.Layout.Mode)
		result["target"] = swapper.Layout.Target
		if err := swapper.ApplyPending(); err != nil {
			result["error"] = err.Error()
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(result)
	if result["error"] != "" {
		os.Exit(1)
	}
}
