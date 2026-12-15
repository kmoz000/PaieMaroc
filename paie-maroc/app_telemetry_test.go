package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/telemetry"
	"github.com/wailsapp/wails/v2/pkg/logger"
)

// Not parallel: telemetry.Default is process-wide.
func withTestTelemetry(t *testing.T) *telemetry.Client {
	t.Helper()
	client, err := telemetry.New(telemetry.Config{Dir: t.TempDir(), App: telemetry.App{Version: "dev", OS: "linux", Arch: "amd64", InstallType: "deb"}})
	if err != nil {
		t.Fatal(err)
	}
	telemetry.SetDefault(client)
	t.Cleanup(func() { telemetry.SetDefault(nil) })
	return client
}

func TestTelemetryChoiceIsAdminOnlyStoredAndApplied(t *testing.T) {
	client := withTestTelemetry(t)
	app := newTestApp(t)
	if _, err := app.GetTelemetrySettings(); err == nil {
		t.Fatal("anonymous read accepted")
	}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: setupTestPassword}); err != nil {
		t.Fatal(err)
	}
	initial, err := app.GetTelemetrySettings()
	if err != nil || initial.Decided || initial.CrashReports || initial.UsageStats || !initial.CanEdit {
		t.Fatalf("initial = %+v, %v (both must be off until accepted)", initial, err)
	}
	if _, err := app.SaveTelemetrySettings(TelemetryChoice{CrashReports: true}); err != nil {
		t.Fatal(err)
	}
	stored, _ := app.store.GetTelemetryConsent(app.ctx)
	if !stored.Decided || !stored.CrashReports || stored.UsageStats || !client.Consent().CrashReports {
		t.Fatalf("stored = %+v, client = %+v", stored, client.Consent())
	}
	client.RecordCrash(telemetry.KindGoPanic, "main", "x", "y", "")
	if client.QueueLen() != 1 {
		t.Fatal("crash not queued while opted in")
	}
	if _, err := app.SaveTelemetrySettings(TelemetryChoice{}); err != nil {
		t.Fatal(err)
	}
	if client.QueueLen() != 0 {
		t.Fatal("queue not cleared on opt-out")
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "gestion.paie", DisplayName: "Gestion", Password: setupTestPassword, Role: "manager"}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	if _, err := app.Login("gestion.paie", setupTestPassword); err != nil {
		t.Fatal(err)
	}
	read, err := app.GetTelemetrySettings()
	if err != nil || read.CanEdit || !read.Decided {
		t.Fatalf("manager read = %+v, %v", read, err)
	}
	if _, err := app.SaveTelemetrySettings(TelemetryChoice{CrashReports: true, UsageStats: true}); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager save err = %v", err)
	}
	if _, err := app.ListCrashReports(); !errors.Is(err, store.ErrAdminRequired) {
		t.Fatalf("manager crash log err = %v", err)
	}
}

func TestBoundMethodPanicKeepsOnlyMethodAndErrorClass(t *testing.T) {
	client := withTestTelemetry(t)
	log := telemetryLogger{logger.NewDefaultLogger()}
	log.Error(`process message error: C{"name":"main.App.SaveEmployee","args":[{"cin":"BE152487","lastName":"Benali","netCentimes":845000}],"callbackID":"main.App.SaveEmployee-123"} -> runtime error: index out of range [3] with length 3`)
	log.Error(`process message error: C{"name":"main.App.SaveEmployee","args":["x"]} -> error parsing arguments: json: cannot unmarshal`)
	log.Error("some other error")
	crashes := client.ListCrashes()
	if len(crashes) != 1 {
		t.Fatalf("crashes = %d, want 1", len(crashes))
	}
	raw, _ := json.Marshal(crashes[0])
	for _, leak := range []string{"BE152487", "Benali", "845000", "args"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("leak %q in %s", leak, raw)
		}
	}
	report := crashes[0].Report
	if report.Kind != telemetry.KindGoPanic || report.Component != "binding" || len(report.Frames) != 1 || report.Frames[0] != "main.App.SaveEmployee" ||
		report.Message != "runtime error: index out of range" {
		t.Fatalf("report = %+v", report)
	}
	// A panic with free text (here a name no scrubber recognises) sends no text.
	log.Error(`process message error: C{"name":"main.App.Rename"} -> salarié karim.benali introuvable`)
	if got := client.ListCrashes()[0].Report; got.Message != telemetry.Redacted || got.Frames[0] != "main.App.Rename" {
		t.Fatalf("report = %+v", got)
	}
}

func TestPGStartFailureSendsOnlyItsCode(t *testing.T) {
	client := withTestTelemetry(t)
	app := &App{appCore: &appCore{}}
	err := fmt.Errorf("ouverture: %w", telemetry.WithCode(telemetry.CodePGInitdbFailed,
		errors.New(`pgserver: initdb: FATAL: rôle « karim.benali » (SQLSTATE 28000)`)))
	app.telemetryDatabaseOpened(time.Now(), err)
	app.telemetryDatabaseOpened(time.Now(), errors.New("pgserver: karim.benali"))
	crashes := client.ListCrashes()
	if len(crashes) != 2 || crashes[1].Report.Message != "PG_INITDB_FAILED · SQLSTATE 28000" || crashes[0].Report.Message != telemetry.CodePGStartFailed {
		t.Fatalf("crashes = %+v", crashes)
	}
	if !strings.Contains(crashes[1].Detail, "pgserver: initdb: FATAL") {
		t.Fatalf("local detail lost: %q", crashes[1].Detail)
	}
}
