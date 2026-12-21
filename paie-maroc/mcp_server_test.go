package main

import (
	"net"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Every exported *App method must be classified (or explicitly excluded),
// and the generated parameter names must match the Go signatures.
func TestMCPEveryMethodClassified(t *testing.T) {
	appType := reflect.TypeOf(&App{})
	for i := range appType.NumMethod() {
		method := appType.Method(i)
		if _, ok := mcpMethodScopes[method.Name]; !ok {
			t.Errorf("%s: classez-la dans mcpMethodScopes (lecture, écriture, gestion ou exclue)", method.Name)
		}
		meta, ok := mcpMethodInfo[method.Name]
		if !ok {
			t.Errorf("%s: relancez go generate (mcp_methods_gen.go)", method.Name)
			continue
		}
		if len(meta.Params) != method.Type.NumIn()-1 {
			t.Errorf("%s: noms de paramètres périmés, relancez go generate", method.Name)
		}
	}
	for name := range mcpMethodScopes {
		if _, ok := appType.MethodByName(name); !ok {
			t.Errorf("%s: classée mais n'existe plus", name)
		}
	}
	for _, name := range []string{"Login", "Logout", "ChangeOwnPassword", "CreateMCPKey", "RevokeMCPKey", "ListMCPKeys", "SetMCPServer", "RestartToUpdate", "RescueDatabaseFromSnapshot",
		"ResetDatabaseToZero", "LoginRemember", "ListRememberedSessions", "RevokeRememberedSession", "ResetUserPassword", "CreateInitialAdmin",
		"SetMCPHTTPS", "TrustMCPCertificate", "UntrustMCPCertificate", "ExportMCPCertificate", "RelayUserCommand", "ListMCPAudit", "GetMCPStatus"} {
		if mcpMethodScopes[name] != mcpExcluded {
			t.Errorf("%s doit rester hors MCP", name)
		}
	}
	if _, err := buildMCPTools(); err != nil {
		t.Fatal(err)
	}
}

func TestMCPToolName(t *testing.T) {
	for in, want := range map[string]string{"ListEmployees": "list_employees", "GenerateCNSSBDS": "generate_cnssbds",
		"RenderHRDocumentPDF": "render_hr_document_pdf", "GetMCPStatus": "get_mcp_status"} {
		if got := mcpToolName(in); got != want {
			t.Errorf("%s -> %s, want %s", in, got, want)
		}
	}
}

func TestMCPWriteSQLGuard(t *testing.T) {
	for _, ok := range []string{"UPDATE employees SET city = 'Agadir' WHERE id = $1", "INSERT INTO sites (id, name) VALUES ($1, $2) RETURNING id",
		"DELETE FROM attendance_holidays WHERE date = $1"} {
		if err := store.CheckMCPWriteSQL(ok); err != nil {
			t.Errorf("%q refusé: %v", ok, err)
		}
	}
	for _, bad := range []string{"DROP TABLE employees", "TRUNCATE employees", "ALTER TABLE x ADD COLUMN y int",
		"UPDATE mcp_keys SET revoked_at = ''", "DELETE FROM mcp_audit", "UPDATE app_users SET role = 'admin'",
		"select 1; delete from employees", "COPY employees TO '/tmp/x'", "SELECT pg_read_file('/etc/passwd')",
		"UPDATE app_settings SET value_json = '{}' WHERE key = 'mcp_server'", "DELETE FROM public.app_settings"} {
		if err := store.CheckMCPWriteSQL(bad); err == nil {
			t.Errorf("%q accepté", bad)
		}
	}
}

type testBearer struct {
	key, origin string
}

func (b testBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.key)
	if b.origin != "" {
		r.Header.Set("Origin", b.origin)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func freeTestPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func connectMCP(t *testing.T, port int, key, origin string) (*mcp.ClientSession, error) {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: mcpURL(port),
		HTTPClient: &http.Client{Transport: testBearer{key: key, origin: origin}}, MaxRetries: -1}, nil)
}

func callText(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	text := ""
	for _, content := range result.Content {
		if tc, ok := content.(*mcp.TextContent); ok {
			text += tc.Text
		}
	}
	return text, result.IsError
}

func TestMCPServerEndToEnd(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.mcp", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SaveSite(store.Site{ID: "SITE-02", Name: "Agadir", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	port := freeTestPort(t)
	status, err := app.SetMCPServer(true, port)
	if err != nil || !status.Running {
		t.Fatalf("SetMCPServer: %+v %v", status, err)
	}
	t.Cleanup(app.stopMCP)

	full, err := app.CreateMCPKey(store.MCPKeyInput{Name: "complet", Scopes: []string{store.MCPScopeFull}})
	if err != nil {
		t.Fatal(err)
	}
	reader, err := app.CreateMCPKey(store.MCPKeyInput{Name: "lecture", Scopes: []string{store.MCPScopeRead}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreateMCPKey(store.MCPKeyInput{Name: "x", Scopes: []string{store.MCPScopeSQLRead}, SiteIDs: []string{"SITE-02"}}); err == nil {
		t.Fatal("clé limitée à un site avec SQL acceptée")
	}

	session, err := connectMCP(t, port, full.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	names := map[string]bool{}
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		names[tool.Name] = true
	}
	for _, want := range []string{"list_sites", "create_employee", "close_period", "sql_query", "sql_execute", "mcp_whoami",
		"e2e_devices", "e2e_step", "relay_safety_number"} {
		if !names[want] {
			t.Errorf("outil %s absent pour la clé complète", want)
		}
	}
	for _, never := range []string{"login", "create_mcp_key", "revoke_mcp_key", "restart_to_update", "change_own_password",
		"relay_set_test_mode", "relay_set_verified", "relay_set_rotation"} {
		if names[never] {
			t.Errorf("outil %s exposé", never)
		}
	}
	text, isErr := callText(t, session, "list_sites", nil)
	if isErr || !strings.Contains(text, "Agadir") {
		t.Fatalf("list_sites: %s", text)
	}
	text, isErr = callText(t, session, "list_users", nil)
	if isErr || strings.Contains(strings.ToLower(text), "hash") || strings.Contains(text, "argon2") {
		t.Fatalf("list_users: %s", text)
	}
	text, isErr = callText(t, session, "sql_query", map[string]any{"sql": "SELECT name FROM sites WHERE id = $1", "args": []any{"SITE-02"}})
	if isErr || !strings.Contains(text, "Agadir") {
		t.Fatalf("sql_query: %s", text)
	}
	if text, isErr = callText(t, session, "sql_query", map[string]any{"sql": "UPDATE sites SET name = 'x'"}); !isErr {
		t.Fatalf("écriture acceptée en lecture seule: %s", text)
	}
	if text, isErr = callText(t, session, "sql_execute", map[string]any{"sql": "DELETE FROM mcp_audit"}); !isErr {
		t.Fatalf("écriture du journal MCP acceptée: %s", text)
	}

	// Read-only key: no write tools; a write via another name is unknown.
	readSession, err := connectMCP(t, port, reader.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer readSession.Close()
	for tool, err := range readSession.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name == "create_employee" || tool.Name == "sql_query" || tool.Name == "close_period" || tool.Name == "e2e_step" || tool.Name == "e2e_devices" {
			t.Errorf("clé lecture: %s exposé", tool.Name)
		}
	}

	// Revoked key and browser origin are refused.
	if err := app.RevokeMCPKey(reader.Key.ID); err != nil {
		t.Fatal(err)
	}
	if s, err := connectMCP(t, port, reader.Secret, ""); err == nil {
		s.Close()
		t.Fatal("clé révoquée acceptée")
	}
	if s, err := connectMCP(t, port, full.Secret, "http://evil.example"); err == nil {
		s.Close()
		t.Fatal("origine de navigateur acceptée")
	}
	if s, err := connectMCP(t, port, "rxp_inconnue", ""); err == nil {
		s.Close()
		t.Fatal("clé inconnue acceptée")
	}

	// The audit has the calls, without arguments.
	audit, err := app.ListMCPAudit(0)
	if err != nil || len(audit) < 4 {
		t.Fatalf("journal: %d %v", len(audit), err)
	}
	for _, entry := range audit {
		if strings.Contains(entry.Detail, "Agadir") {
			t.Fatalf("données dans le journal: %+v", entry)
		}
	}
}

// MCP calls run as the window's user, never open or close the window session,
// and stop while nobody is signed in.
func TestMCPDoesNotTouchWindowSession(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.mcp", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	port := freeTestPort(t)
	if _, err := app.Login("admin.mcp", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetMCPServer(true, port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.stopMCP)
	key, err := app.CreateMCPKey(store.MCPKeyInput{Name: "k", Scopes: []string{store.MCPScopeRead}, SiteIDs: []string{"SITE-01"}, ExpiresInDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	session, err := connectMCP(t, port, key.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if text, isErr := callText(t, session, "list_periods", nil); isErr {
				t.Errorf("list_periods: %s", text)
			}
		}()
	}
	wg.Wait()
	if user, err := app.currentUser(); err != nil || user.Username != "admin.mcp" {
		t.Fatalf("un appel MCP a changé la session de la fenêtre: %+v %v", user, err)
	}
	app.Logout()
	if text, isErr := callText(t, session, "list_periods", nil); !isErr || !strings.Contains(text, "aucune session") {
		t.Fatalf("appel accepté sans session: %s", text)
	}
	if _, err := app.currentUser(); err == nil {
		t.Fatal("un appel MCP a ouvert la session de la fenêtre")
	}
	if _, err := app.Login("admin.mcp", "phrase secrète robuste"); err != nil {
		t.Fatal(err)
	}
	// A site-limited key is not an administrator.
	if text, isErr := callText(t, session, "mcp_whoami", nil); isErr || !strings.Contains(text, "SITE-01") {
		t.Fatalf("whoami: %s", text)
	}
}

func TestMCPScrubKeepsInvitationsDropsSecrets(t *testing.T) {
	value := map[string]any{"token": "invite", "syncToken": "s", "nested": []any{map[string]any{"passwordHash": "h", "name": "x", "seeds": "k"}}}
	got := scrubSecrets(value).(map[string]any)
	if got["token"] != "invite" {
		t.Fatal("invitation token removed")
	}
	if _, ok := got["syncToken"]; ok {
		t.Fatal("sync token kept")
	}
	inner := got["nested"].([]any)[0].(map[string]any)
	if _, ok := inner["passwordHash"]; ok || inner["name"] != "x" {
		t.Fatalf("nested scrub: %+v", inner)
	}
	if _, ok := inner["seeds"]; ok {
		t.Fatal("seeds kept")
	}
}
