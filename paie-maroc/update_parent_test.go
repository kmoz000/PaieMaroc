package main

import (
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// A version launched by the updater waits for the one that launched it to
// exit (shared WebView2 profile, database start), within a bound.
func TestWaitForUpdateParent(t *testing.T) {
	t.Setenv(updater.ParentPidEnv, "4242")
	checks := 0
	alive := func(pid int) bool {
		checks++
		return pid == 4242 && checks < 3
	}
	started := time.Now()
	waitForUpdateParent(alive, 5*time.Second)
	if checks != 3 || time.Since(started) > 3*time.Second {
		t.Fatalf("checks = %d after %s", checks, time.Since(started))
	}
	if os.Getenv(updater.ParentPidEnv) != "" {
		t.Fatal("variable passed on to child processes")
	}
	// A parent that never exits does not block the start.
	t.Setenv(updater.ParentPidEnv, strconv.Itoa(4243))
	started = time.Now()
	waitForUpdateParent(func(int) bool { return true }, 300*time.Millisecond)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("waited %s", elapsed)
	}
	// Not launched by the updater: no wait at all.
	waitForUpdateParent(func(int) bool { t.Fatal("checked without a parent"); return false }, time.Second)
}
