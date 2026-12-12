package main

import (
	"context"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// An instance whose group role is "paie" limited to SITE-01: local edits are
// queued for the relay, and edits it could not publish are refused before
// they reach the database.
func TestRelayHooksQueueAndGuardLocalWrites(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	room := "0123456789abcdef0123456789abcdef"
	cfg := &relaysync.Config{
		Version: 1, RelayURL: "http://127.0.0.1:9", Room: room, Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RolePaie, Sites: "SITE-01",
	}
	if err := relaysync.SaveConfig(relaysync.ConfigPath(dir), cfg); err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: dir, ctx: context.Background()}
	engine, err := relaysync.NewEngine(app.relayOptions())
	if err != nil {
		t.Fatal(err)
	}
	app.relay.engine = engine

	employee := payroll.Employee{
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456789",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01",
	}
	if err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if err := app.SaveNavetteEntry(store.NavetteEntry{SiteID: "SITE-01", Month: "2026-11", EmployeeID: "EMP-0001", Day: 2, Code: "P"}); err != nil {
		t.Fatal(err)
	}
	if count, _ := app.store.CountRelayOutbox(context.Background(), room); count != 2 {
		t.Fatalf("outbox %d, want 2", count)
	}
	other := employee
	other.ID, other.CIN, other.CNSS, other.SiteID = "EMP-0002", "AB654321", "987654321", "SITE-02"
	if err := app.SaveEmployee(other); err == nil {
		t.Fatal("SITE-02 employee saved on a SITE-01 instance")
	}
	if _, err := app.store.GetEmployee(context.Background(), "EMP-0002"); err == nil {
		t.Fatal("refused change still reached the database")
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "X"}); err == nil {
		t.Fatal("paie instance changed company settings")
	}
	status, err := app.RelayStatus()
	if err != nil || status.Role != relaysync.RolePaie || status.Pending != 2 || status.ContactEmail != RelayContactEmail {
		t.Fatalf("status %+v %v", status, err)
	}
	if _, err := app.RelayCreateGroup(RelayCreateInput{}); err == nil {
		t.Fatal("second group created on a configured instance")
	}
	// Paused sync: local edits are not queued nor blocked.
	if _, err := app.RelaySetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "Locale"}); err != nil {
		t.Fatal(err)
	}
	if count, _ := app.store.CountRelayOutbox(context.Background(), room); count != 2 {
		t.Fatalf("outbox grew while paused: %d", count)
	}
}

func TestRelayURLMustBeEncryptedOrLocal(t *testing.T) {
	for url, ok := range map[string]bool{
		"":                          true,
		"https://relay.example.com": true,
		"http://127.0.0.1:8787":     true,
		"http://localhost:8787/":    true,
		"http://203.0.113.10":       false,
		"ftp://relay.example.com":   false,
	} {
		if _, err := checkRelayURL(url); (err == nil) != ok {
			t.Errorf("%q: err=%v", url, err)
		}
	}
}

func TestRelayBindingsRequireAdmin(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	app.relay = &relayRuntime{dataDir: t.TempDir(), ctx: context.Background()}
	if _, err := app.RelayStatus(); err == nil {
		t.Fatal("status without a session")
	}
	if _, err := app.RelayIssueJoinToken(RelayInviteInput{Role: "paie"}); err == nil {
		t.Fatal("token without a session")
	}
	if err := app.RelayRevokeMember("x"); err == nil {
		t.Fatal("revoke without a session")
	}
}
