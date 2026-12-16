package main

import (
	"context"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// A branch site of a v2 group only creates or edits its own sites, with a
// clear message; the users limit defaults to 10 and follows the group.
func TestRelayBranchSiteGuardAndUserLimit(t *testing.T) {
	t.Parallel()
	app := newTestApp(t)
	app.attachInstallationGuard(app.store) // the hooks of a newly opened database (users limit)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.annexe", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if got := app.maxLocalUsers(); got != relaysync.DefaultMaxUsersPerInstallation {
		t.Fatalf("users limit without a group: %d", got)
	}
	dir := t.TempDir()
	cfg := &relaysync.Config{
		Version: 1, Protocol: relaysync.ProtocolV2, Kind: relaysync.InstallBranch, RelayURL: "http://127.0.0.1:9",
		Room: "0123456789abcdef0123456789abcdef", Seeds: relaysync.NewIdentity().Seeds(),
		Enabled: true, Status: relaysync.StatusActive, Role: relaysync.RoleAdmin, Sites: "SITE-02",
		Limits: &relaysync.RoomLimits{MaxUsersPerInstallation: 2},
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
	if _, err := app.SaveSite(store.Site{ID: "SITE-03", Name: "Autre"}); err == nil || !strings.Contains(err.Error(), "site succursale") {
		t.Fatalf("branch created a site outside its claim: %v", err)
	}
	if _, err := app.SaveSite(store.Site{ID: "SITE-02", Name: "Annexe"}); err != nil {
		t.Fatal(err)
	}
	if app.maxLocalUsers() != 2 {
		t.Fatal("group users limit not applied")
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "paie.1", DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateUser(auth.CreateInput{Username: "paie.2", DisplayName: "Paie", Password: "phrase secrète robuste", Role: auth.RoleManager}); err == nil {
		t.Fatal("third active account accepted with a limit of 2")
	}
}
