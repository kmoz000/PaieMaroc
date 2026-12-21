package main

import (
	"context"
	"os"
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
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01",
	}
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if err := app.SaveNavetteEntry(store.NavetteEntry{SiteID: "SITE-01", Month: "2026-11", EmployeeID: "EMP-0001", Day: 2, Code: "P"}); err != nil {
		t.Fatal(err)
	}
	if count, _ := app.store.CountRelayOutbox(context.Background(), room); count != 2 {
		t.Fatalf("outbox %d, want 2", count)
	}
	other := employee
	other.ID, other.CIN, other.CNSS, other.SiteID = "EMP-0002", "AB654321", "987654326", "SITE-02"
	if _, err := app.SaveEmployee(other); err == nil {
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
	// Paused sync (changed on purpose, v0.5.30): local edits are queued as
	// usual and sent when sync is turned back on; what the role may not
	// publish is refused as when sync is on.
	if _, err := app.RelaySetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveCompanySettings(store.CompanySettings{Name: "Locale"}); err == nil {
		t.Fatal("paie instance changed company settings while paused")
	}
	employee.LastName = "Hors synchro"
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	if count, _ := app.store.CountRelayOutbox(context.Background(), room); count != 3 {
		t.Fatalf("outbox %d while paused, want 3 (edit queued)", count)
	}
	if status, _ := app.RelayStatus(); status.Enabled || status.Pending != 3 {
		t.Fatalf("paused status %+v", status.Status)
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

// Leaves and month operations are queued (or refused for a site-limited
// instance), then "Quitter / réinitialiser" forgets the identity, the cursor
// and the outbox so the PC can join again.
func TestRelayEntityHooksAndReset(t *testing.T) {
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
		ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi", CIN: "AB123456", CNSS: "123456784",
		RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000, SiteID: "SITE-01",
	}
	if _, err := app.SaveEmployee(employee); err != nil {
		t.Fatal(err)
	}
	leave, err := app.SaveEmployeeLeave(store.LeaveInput{EmployeeID: "EMP-0001", LeaveType: "conge_paye", StartDate: "2026-12-01", EndDate: "2026-12-02", Days: 2})
	if err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteEmployeeLeave(leave.ID); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if count, _ := app.store.CountRelayOutbox(ctx, room); count != 3 {
		t.Fatalf("outbox %d, want 3 (employee, leave save, leave delete)", count)
	}
	// Month operations need an all-sites group role.
	if _, err := app.store.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-11"}); err != nil {
		t.Fatal(err)
	}
	if err := app.ClosePeriod("2026-11"); err == nil {
		t.Fatal("SITE-01 instance closed a month for the whole group")
	}
	if period, _ := app.store.GetPeriod(ctx, "2026-11"); period.Status != store.PeriodDraft {
		t.Fatal("refused close reached the database")
	}
	if err := app.store.SaveRelayCursor(ctx, room, 4, "ab", 1); err != nil {
		t.Fatal(err)
	}

	if _, err := app.RelayReset(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(relaysync.ConfigPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("identity still present: %v", err)
	}
	if count, _ := app.store.CountRelayOutbox(ctx, room); count != 0 {
		t.Fatalf("outbox kept %d", count)
	}
	if seq, _, _, _ := app.store.RelayCursor(ctx, room); seq != 0 {
		t.Fatalf("cursor kept %d", seq)
	}
	status, err := app.RelayStatus()
	if err != nil || status.Configured || status.State != "off" {
		t.Fatalf("status after reset %+v %v", status, err)
	}
	if err := app.refuseIfConfigured(); err != nil {
		t.Fatal(err)
	}
	// Unsynchronised again: every local edit is allowed.
	if err := app.ClosePeriod("2026-11"); err != nil {
		t.Fatal(err)
	}
}

// A poste no longer (or not yet) admitted keeps no group role to check: with
// sync off, its local edits outside its former sites are not refused.
func TestRelayAllowSkipsRevokedOrPendingMembership(t *testing.T) {
	t.Parallel()
	for _, membership := range []string{relaysync.StatusRevoked, relaysync.StatusPending} {
		app := newTestApp(t)
		if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		cfg := &relaysync.Config{
			Version: 1, RelayURL: "http://127.0.0.1:9", Room: "0123456789abcdef0123456789abcdef", Seeds: relaysync.NewIdentity().Seeds(),
			Enabled: false, Status: membership, Role: relaysync.RolePaie, Sites: "SITE-01",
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
		if err := app.relayAllow(relaysync.KindEmployeeSave, "SITE-02"); err != nil {
			t.Fatalf("%s, sync off: local edit of SITE-02 refused: %v", membership, err)
		}
	}
}
