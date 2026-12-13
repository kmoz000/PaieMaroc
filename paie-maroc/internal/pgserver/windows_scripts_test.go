package pgserver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestElevatedCommandPropagatesExitCode(t *testing.T) {
	if command := ElevatedCommand("exit 0"); !strings.Contains(command, "-Verb RunAs") || !strings.Contains(command, "exit $p.ExitCode") {
		t.Errorf("elevated command = %s", command)
	}
}

func TestRemoveServicesScriptOnlyKnownServices(t *testing.T) {
	script, err := RemoveServicesScript([]string{ServiceName, LegacyServiceName})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Stop-Service -Name RadexPaieRHDB", "sc.exe delete PaieMarocDB", "exit $failed"} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q:\n%s", want, script)
		}
	}
	// Never deletes data folders.
	if strings.Contains(script, "Remove-Item") || strings.Contains(script, "pgdata") {
		t.Errorf("script touches data:\n%s", script)
	}
	if _, err := RemoveServicesScript([]string{"Spooler; whoami"}); err == nil {
		t.Fatal("unknown service accepted")
	}
}

// Service detection never elevates; removal elevates exactly once, bounded.
func TestLegacyServicesDetectedWithoutElevationRemovedOnce(t *testing.T) {
	runner := &fakeRunner{reply: func(_ context.Context, name string, args []string) (string, error) {
		if name == "sc.exe" && args[1] == LegacyServiceName {
			return "STATE : 4 RUNNING", nil
		}
		if name == "sc.exe" {
			return "", errNoService
		}
		return "", nil
	}}
	found := RegisteredServices(context.Background(), runner.run, LegacyServiceNames)
	if len(found) != 1 || found[0] != LegacyServiceName || runner.called("powershell.exe") {
		t.Fatalf("found %v, calls %v", found, runner.calls)
	}
	if !ServiceRunning(context.Background(), runner.run, LegacyServiceName) || ServiceRunning(context.Background(), runner.run, ServiceName) {
		t.Fatal("ServiceRunning")
	}
	if err := RemoveLegacyServices(context.Background(), runner.run, found); err != nil {
		t.Fatal(err)
	}
	elevations := 0
	for _, call := range runner.calls {
		if strings.HasPrefix(call, "powershell.exe") {
			elevations++
		}
	}
	if elevations != 1 {
		t.Fatalf("elevations = %d", elevations)
	}
}

func TestRemoveLegacyServicesPromptLeftOpenTimesOut(t *testing.T) {
	previous := ElevationTimeout
	ElevationTimeout = 100 * time.Millisecond
	t.Cleanup(func() { ElevationTimeout = previous })
	runner := &fakeRunner{reply: func(ctx context.Context, _ string, _ []string) (string, error) {
		<-ctx.Done()
		return "", errors.New("killed")
	}}
	started := time.Now()
	err := RemoveLegacyServices(context.Background(), runner.run, []string{ServiceName})
	if err == nil || !strings.Contains(err.Error(), "sans réponse") || time.Since(started) > 5*time.Second {
		t.Fatalf("err = %v", err)
	}
}
