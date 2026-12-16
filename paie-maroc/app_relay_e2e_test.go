package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/relaysync"
)

func e2eSignal(from, tool string, args any) relaysync.ReceivedSignal {
	raw, _ := json.Marshal(args)
	payload, _ := json.Marshal(e2eStep{RunID: "run-1", Step: 3, Tool: tool, Args: raw})
	return relaysync.ReceivedSignal{ID: "x", From: from, FromLabel: "Mac du propriétaire", Kind: "test.step", Payload: payload}
}

// « Mode test e2e »: refused when off, expired or from a non-coordinator;
// read and write tools run as the local administrator; manage, SQL,
// excluded and coordinator tools are refused; every step is audited.
func TestRelayTestModeSteps(t *testing.T) {
	app := newTestApp(t)
	admin, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.e2e", DisplayName: "Admin", Password: "phrase secrète robuste"})
	if err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: t.TempDir(), ctx: context.Background()}
	ctx := context.Background()
	const coordinator = "0123456789abcdef0123456789abcdef"

	if _, ok := app.handleTestStep(ctx, e2eSignal(coordinator, "list_sites", nil)); ok {
		t.Fatal("étape exécutée hors mode test")
	}
	state := &app.relay.e2e
	state.until, state.coordinators, state.adminID = time.Now().Add(-time.Second), []string{coordinator}, admin.User.ID
	if _, ok := app.handleTestStep(ctx, e2eSignal(coordinator, "list_sites", nil)); ok {
		t.Fatal("étape exécutée après expiration")
	}
	state.until = time.Now().Add(relayTestModeDuration)
	if _, ok := app.handleTestStep(ctx, e2eSignal("ffffffffffffffffffffffffffffffff", "list_sites", nil)); ok {
		t.Fatal("étape d'un non-coordinateur exécutée")
	}
	audit, _ := app.ListMCPAudit(0)
	if len(audit) != 0 {
		t.Fatalf("étape refusée journalisée: %+v", audit)
	}

	read, ok := app.handleTestStep(ctx, e2eSignal(coordinator, "list_sites", nil))
	if !ok || !read.OK || read.RunID != "run-1" || read.Step != 3 || !strings.Contains(string(read.Result), "SITE-01") {
		t.Fatalf("lecture: %+v %s", read, read.Result)
	}
	write, ok := app.handleTestStep(ctx, e2eSignal(coordinator, "create_period", map[string]any{"input": map[string]any{"period": "2026-11"}}))
	if !ok || !write.OK {
		t.Fatalf("écriture: %+v", write)
	}
	if periods, err := app.ListPeriods(); err != nil || len(periods) != 1 {
		t.Fatalf("période non créée: %v %v", periods, err)
	}
	for _, refused := range []string{"delete_site", "close_period", "sql_query", "sql_execute", "login", "create_mcp_key",
		"relay_set_test_mode", "relay_set_verified", "e2e_step", "backup_database"} {
		result, ok := app.handleTestStep(ctx, e2eSignal(coordinator, refused, map[string]any{}))
		if !ok || result.OK || !strings.Contains(result.Error, "non autorisé") {
			t.Fatalf("%s accepté en mode test: %+v", refused, result)
		}
	}

	audit, err = app.ListMCPAudit(0)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, entry := range audit {
		if entry.KeyName != "Mac du propriétaire" || !strings.HasPrefix(entry.Tool, "e2e:") {
			t.Fatalf("ligne du journal: %+v", entry)
		}
		found[entry.Tool+"/"+map[bool]string{true: "ok", false: "ko"}[entry.OK]] = true
	}
	for _, want := range []string{"e2e:list_sites/ok", "e2e:create_period/ok", "e2e:delete_site/ko", "e2e:sql_query/ko"} {
		if !found[want] {
			t.Errorf("journal: %s absent (%v)", want, found)
		}
	}
	// Steps run as the administrator who turned test mode on, without
	// opening the window session.
	app.Logout()
	if result, ok := app.handleTestStep(ctx, e2eSignal(coordinator, "list_sites", nil)); !ok || !result.OK {
		t.Fatalf("étape après déconnexion de la fenêtre: %+v", result)
	}
	if _, err := app.currentUser(); err == nil {
		t.Fatal("une étape e2e a ouvert la session de la fenêtre")
	}
}

func TestRelayTestModeSettersRefuseMCPAndNoGroup(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.e2e", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	app.relay = &relayRuntime{dataDir: t.TempDir(), ctx: context.Background()}
	if _, err := app.RelaySetTestMode(true, nil); err == nil {
		t.Fatal("mode test sans groupe")
	}
	view := &App{appCore: app.appCore, principal: &auth.User{ID: 1, Role: auth.RoleAdmin, Enabled: true}}
	if _, err := view.RelaySetTestMode(true, nil); err == nil {
		t.Fatal("mode test activé par une vue MCP")
	}
	if err := view.RelaySetVerified("x", true); err == nil {
		t.Fatal("vérification par une vue MCP")
	}
	if _, err := view.RelaySetRotation(30); err == nil {
		t.Fatal("rotation par une vue MCP")
	}
	for _, name := range []string{"RelaySetTestMode", "RelaySetVerified", "RelaySetRotation"} {
		if mcpMethodScopes[name] != mcpExcluded {
			t.Errorf("%s exposé par MCP", name)
		}
	}
}

func TestCapE2EResult(t *testing.T) {
	small := []byte(`{"a":1}`)
	if got, cut := capE2EResult(small); cut || string(got) != string(small) {
		t.Fatal("petit résultat modifié")
	}
	big := []byte(`["` + strings.Repeat("é\"", 6000) + `"]`)
	got, cut := capE2EResult(big)
	var text string
	if !cut || json.Unmarshal(got, &text) != nil || len(text) > e2eResultCap || len(got) > 2*e2eResultCap {
		t.Fatalf("troncature: %v %d", cut, len(got))
	}
}
