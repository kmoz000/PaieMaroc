package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
)

func TestParseSelfcheck(t *testing.T) {
	if _, ok := parseSelfcheck([]string{"--autre"}); ok {
		t.Fatal("pas de --selfcheck")
	}
	args, ok := parseSelfcheck([]string{"--selfcheck", `--selfcheck-out=C:\t\r.json`, "--selfcheck-marker=m", "--selfcheck-expect=baseline", "--selfcheck-timeout=42"})
	if !ok || args.out != `C:\t\r.json` || args.marker != "m" || args.expect != "baseline" || args.timeout != 42*time.Second {
		t.Fatalf("%+v", args)
	}
}

// Failures the user must fix are shown at once; others are retried.
func TestStartupRetryPolicy(t *testing.T) {
	for code, want := range map[string]bool{
		telemetry.CodePGDiskFull:        false,
		telemetry.CodePGDataReadOnly:    false,
		telemetry.CodePGBinariesBlocked: false,
		telemetry.CodePGCtlStartFailed:  true,
		telemetry.CodePGNotResponding:   true,
	} {
		if got := retryable(telemetry.WithCode(code, errors.New("x"))); got != want {
			t.Errorf("%s: retryable=%v", code, got)
		}
	}
}

func TestStartupDiagnosticCarriesTheError(t *testing.T) {
	saved := startup.get()
	defer startup.set(func(status *StartupStatus) { *status = saved })
	startup.set(func(status *StartupStatus) {
		status.Phase, status.Error, status.Code = PhaseStartupError, "Espace disque insuffisant", telemetry.CodePGDiskFull
	})
	text := (&App{appCore: &appCore{}}).GetStartupDiagnostic()
	if !strings.Contains(text, "PG_DISK_FULL") || !strings.Contains(text, "Espace disque insuffisant") {
		t.Fatal(text)
	}
}
