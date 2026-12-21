package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

const mcpTestPassword = "phrase secrète robuste"

// mcpTestServer: an administrator signed in to the window, the MCP server on,
// and a key with every scope.
func mcpTestServer(t *testing.T) (*App, int, string) {
	t.Helper()
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.mcp", DisplayName: "Admin", Password: mcpTestPassword}); err != nil {
		t.Fatal(err)
	}
	port := freeTestPort(t)
	if status, err := app.SetMCPServer(true, port); err != nil || !status.Running {
		t.Fatalf("SetMCPServer: %+v %v", status, err)
	}
	t.Cleanup(app.stopMCP)
	full, err := app.CreateMCPKey(store.MCPKeyInput{Name: "complet", Scopes: []string{store.MCPScopeFull}})
	if err != nil {
		t.Fatal(err)
	}
	return app, port, full.Secret
}

// Finding 1: no window session, no MCP call; the next session's user is the caller.
func TestMCPFollowsWindowSession(t *testing.T) {
	app, port, secret := mcpTestServer(t)
	manager, err := app.CreateUser(auth.CreateInput{Username: "gest.paie", DisplayName: "Gestion", Password: mcpTestPassword,
		Role: auth.RoleManager, SiteIDs: []string{"SITE-01"}})
	if err != nil {
		t.Fatal(err)
	}
	session, err := connectMCP(t, port, secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	if text, isErr := callText(t, session, "mcp_whoami", nil); isErr || !strings.Contains(text, `"user":"admin.mcp"`) {
		t.Fatalf("whoami admin: %s", text)
	}

	app.Logout()
	for _, tool := range []string{"list_sites", "mcp_whoami", "sql_query", "list_users"} {
		var args map[string]any
		if tool == "sql_query" {
			args = map[string]any{"sql": "SELECT 1"}
		}
		text, isErr := callText(t, session, tool, args)
		if !isErr || !strings.Contains(text, "aucune session ouverte") {
			t.Errorf("%s sans session: %v %s", tool, isErr, text)
		}
	}
	if _, err := app.currentUser(); err == nil {
		t.Fatal("un appel MCP a ouvert la session de la fenêtre")
	}
	keys, err := app.store.ListMCPKeys(app.ctx)
	if err != nil || len(keys) != 1 || keys[0].RevokedAt != "" {
		t.Fatalf("la clé doit rester valide: %+v %v", keys, err)
	}

	// The manager signs in: calls run as the manager (no admin tools, no SQL).
	if _, err := app.Login("gest.paie", mcpTestPassword); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callText(t, session, "mcp_whoami", nil); isErr || !strings.Contains(text, `"user":"gest.paie"`) || !strings.Contains(text, `"role":"manager"`) {
		t.Fatalf("whoami gestionnaire: %s", text)
	}
	if text, isErr := callText(t, session, "list_users", nil); !isErr {
		t.Fatalf("list_users accepté pour un gestionnaire: %s", text)
	}
	if text, isErr := callText(t, session, "sql_query", map[string]any{"sql": "SELECT 1"}); !isErr || !strings.Contains(text, "administrateur") {
		t.Fatalf("sql_query accepté pour un gestionnaire: %s", text)
	}
	if text, isErr := callText(t, session, "list_periods", nil); isErr {
		t.Fatalf("list_periods gestionnaire: %s", text)
	}
	if user, err := app.currentUser(); err != nil || user.ID != manager.ID {
		t.Fatalf("session de la fenêtre changée: %+v %v", user, err)
	}

	// The administrator again: admin tools come back.
	app.Logout()
	if _, err := app.Login("admin.mcp", mcpTestPassword); err != nil {
		t.Fatal(err)
	}
	if text, isErr := callText(t, session, "list_users", nil); isErr || !strings.Contains(text, "gest.paie") {
		t.Fatalf("list_users admin: %s", text)
	}
}

// A site-limited key narrows the signed-in user's sites, never widens them.
func TestMCPPrincipalSites(t *testing.T) {
	admin := auth.User{ID: 1, Username: "a", Role: auth.RoleAdmin, Enabled: true, AllowedModules: []string{"payroll"}}
	got, err := mcpPrincipal(store.MCPKey{Name: "k"}, admin)
	if err != nil || got.Role != auth.RoleAdmin || got.ID != 1 {
		t.Fatalf("clé tous sites: %+v %v", got, err)
	}
	got, err = mcpPrincipal(store.MCPKey{Name: "k", SiteIDs: []string{"SITE-02"}}, admin)
	if err != nil || got.Role != auth.RoleManager || len(got.SiteIDs) != 1 || got.SiteIDs[0] != "SITE-02" || got.AllowedModules != nil {
		t.Fatalf("clé limitée, admin: %+v %v", got, err)
	}
	manager := auth.User{ID: 2, Role: auth.RoleManager, Enabled: true, SiteIDs: []string{"SITE-01", "SITE-03"}}
	got, err = mcpPrincipal(store.MCPKey{Name: "k", SiteIDs: []string{"SITE-03", "SITE-04"}}, manager)
	if err != nil || len(got.SiteIDs) != 1 || got.SiteIDs[0] != "SITE-03" {
		t.Fatalf("intersection: %+v %v", got, err)
	}
	if _, err := mcpPrincipal(store.MCPKey{Name: "k", SiteIDs: []string{"SITE-04"}}, manager); err == nil {
		t.Fatal("aucun site commun accepté")
	}
	got, err = mcpPrincipal(store.MCPKey{Name: "k"}, manager)
	if err != nil || len(got.SiteIDs) != 2 || got.Role != auth.RoleManager {
		t.Fatalf("clé tous sites, gestionnaire: %+v %v", got, err)
	}
}

// Finding 2: the manage scope never creates or changes an administrator.
func TestMCPRefusesAdminAccounts(t *testing.T) {
	app, port, secret := mcpTestServer(t)
	other, err := app.CreateUser(auth.CreateInput{Username: "admin.deux", DisplayName: "Admin 2", Password: mcpTestPassword, Role: auth.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	session, err := connectMCP(t, port, secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for _, role := range []string{auth.RoleAdmin, "", "Admin"} {
		text, isErr := callText(t, session, "create_user", map[string]any{"input": map[string]any{
			"username": "ia.admin", "displayName": "IA", "password": mcpTestPassword, "role": role}})
		if !isErr || !strings.Contains(text, "administrateur") {
			t.Fatalf("create_user rôle %q: %s", role, text)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"set_user_paused", map[string]any{"id": other.ID, "paused": true}},
		{"set_user_enabled", map[string]any{"id": other.ID, "enabled": false}},
		{"set_user_permissions", map[string]any{"id": other.ID, "allowedModules": []string{"payroll"}, "siteIDs": []string{"SITE-01"}}},
		{"delete_user", map[string]any{"id": other.ID}},
		{"set_user_paused", map[string]any{"id": 999999, "paused": true}}, // unknown target: refused too
	} {
		if text, isErr := callText(t, session, c.tool, c.args); !isErr {
			t.Errorf("%s accepté sur un administrateur: %s", c.tool, text)
		}
	}
	if updated, err := app.store.GetUser(app.ctx, other.ID); err != nil || !updated.Enabled || updated.Paused || updated.Role != auth.RoleAdmin {
		t.Fatalf("administrateur modifié: %+v %v", updated, err)
	}
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if tool.Name == "reset_user_password" || tool.Name == "relay_user_command" || tool.Name == "restore_database" {
			t.Errorf("%s exposé", tool.Name)
		}
	}
	// Payroll managers stay manageable over MCP.
	text, isErr := callText(t, session, "create_user", map[string]any{"input": map[string]any{
		"username": "ia.gestion", "displayName": "Gestion IA", "password": mcpTestPassword, "role": auth.RoleManager}})
	if isErr {
		t.Fatalf("create_user gestionnaire: %s", text)
	}
	var created auth.User
	if err := json.Unmarshal([]byte(text), &created); err != nil || created.Role != auth.RoleManager {
		t.Fatalf("gestionnaire: %s %v", text, err)
	}
	if text, isErr := callText(t, session, "set_user_paused", map[string]any{"id": created.ID, "paused": true}); isErr {
		t.Fatalf("pause d'un gestionnaire: %s", text)
	}
	// The window keeps full control.
	if err := app.SetUserPaused(other.ID, true); err != nil {
		t.Fatalf("fenêtre: %v", err)
	}
}

// Finding 3: file paths stay inside the MCP exports / imports folders.
func TestMCPConfinePath(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	for _, ok := range []string{"a.csv", filepath.Join("sub", "b.pdf"), filepath.Join(root, "c.csv"), filepath.Join(root, "sub", "..", "d.csv")} {
		got, err := mcpConfinePath(root, ok)
		if err != nil {
			t.Errorf("%q refusé: %v", ok, err)
			continue
		}
		if rel, err := filepath.Rel(realRoot, got); err != nil || strings.HasPrefix(rel, "..") {
			t.Errorf("%q -> %q hors du dossier", ok, got)
		}
	}
	bad := []string{"", "  ", "..", filepath.Join("..", "x.csv"), filepath.Join("sub", "..", "..", "x.csv"),
		filepath.Join(outside, "secret.txt"), filepath.Join(root, "missing", "x.csv"), "sub", root, "x.csv:flux"}
	if filepath.Separator == '\\' {
		bad = append(bad, `C:x.csv`, `\x.csv`, `\\serveur\partage\x.csv`)
	} else {
		bad = append(bad, "/etc/passwd")
	}
	// Symbolic links: a folder or a file leading out (skipped where links need rights).
	if err := os.Symlink(outside, filepath.Join(root, "lien")); err == nil {
		bad = append(bad, filepath.Join("lien", "secret.txt"), filepath.Join("lien", "nouveau.csv"))
	} else {
		t.Logf("liens symboliques indisponibles: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "fichier.csv")); err == nil {
		bad = append(bad, "fichier.csv")
	}
	if err := os.Symlink(filepath.Join(outside, "absent.txt"), filepath.Join(root, "pendant.csv")); err == nil {
		bad = append(bad, "pendant.csv")
	}
	for _, path := range bad {
		if got, err := mcpConfinePath(root, path); err == nil {
			t.Errorf("%q accepté -> %q", path, got)
		}
	}
}

// Finding 3 through the server: exports land in the exports folder, anything else is refused.
func TestMCPFileToolsConfined(t *testing.T) {
	app, port, secret := mcpTestServer(t)
	dir := t.TempDir()
	app.mcp.guardMu.Lock()
	app.mcp.filesDir = dir
	app.mcp.guardMu.Unlock()
	session, err := connectMCP(t, port, secret, "")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	outside := filepath.Join(t.TempDir(), "COLLABORATEURS.csv")
	for _, path := range []string{outside, filepath.Join("..", "COLLABORATEURS.csv"), filepath.Join("..", "imports", "x.csv")} {
		if text, isErr := callText(t, session, "export_employees_csv", map[string]any{"savePaths": []string{path}}); !isErr || !strings.Contains(text, "chemin refusé") {
			t.Errorf("savePaths %q: %s", path, text)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("fichier écrit hors du dossier MCP")
	}
	if text, isErr := callText(t, session, "export_employees_csv", map[string]any{"savePaths": []string{"COLLABORATEURS.csv"}}); isErr {
		t.Fatalf("export dans le dossier MCP: %s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, mcpExportsFolder, "COLLABORATEURS.csv")); err != nil {
		t.Fatalf("export absent du dossier exports: %v", err)
	}
	// An open path in the exports folder is outside the imports folder.
	exported := filepath.Join(dir, mcpExportsFolder, "COLLABORATEURS.csv")
	if text, isErr := callText(t, session, "import_employees_csv", map[string]any{"openPaths": []string{exported}}); !isErr || !strings.Contains(text, "chemin refusé") {
		t.Fatalf("openPaths hors imports: %s", text)
	}
	if text, isErr := callText(t, session, "mcp_whoami", nil); isErr || !strings.Contains(text, "exportsDir") {
		t.Fatalf("whoami: %s", text)
	}
}

// Finding 4: destructive methods need the manage scope.
func TestMCPDestructiveMethodsNeedManage(t *testing.T) {
	for name, scope := range mcpMethodScopes {
		destructive := false
		for _, word := range []string{"Delete", "Remove", "Clear", "Reset", "Restore", "Revoke", "Purge"} {
			if strings.Contains(name, word) {
				destructive = true
			}
		}
		if destructive && scope != mcpManage && scope != mcpExcluded {
			t.Errorf("%s: portée %q, gestion attendue", name, scope)
		}
	}
	for _, name := range []string{"DeleteTalent", "DeleteTalentOnboarding", "RemoveEmployeeFromPeriod"} {
		if mcpMethodScopes[name] != mcpManage {
			t.Errorf("%s doit être en gestion", name)
		}
	}
	if mcpMethodScopes["RestoreDatabase"] != mcpExcluded {
		t.Error("RestoreDatabase doit rester hors MCP")
	}
	for _, name := range mcpHeavyMethods {
		if _, ok := mcpMethodScopes[name]; !ok {
			t.Errorf("outil lourd inconnu: %s", name)
		}
	}
}

// Finding 5: token bucket per key, 10/s with a burst of 30.
func TestMCPRateLimiter(t *testing.T) {
	clock := time.Unix(1_800_000_000, 0)
	limiter := newMCPRateLimiter(mcpRatePerSecond, mcpRateBurst)
	limiter.now = func() time.Time { return clock }
	for i := range 30 {
		if ok, _ := limiter.allow(1); !ok {
			t.Fatalf("requête %d refusée dans la rafale", i+1)
		}
	}
	ok, wait := limiter.allow(1)
	if ok || wait <= 0 || wait > 100*time.Millisecond {
		t.Fatalf("31e requête: %v %v", ok, wait)
	}
	if ok, _ := limiter.allow(2); !ok {
		t.Fatal("une autre clé est limitée")
	}
	clock = clock.Add(100 * time.Millisecond)
	if ok, _ := limiter.allow(1); !ok {
		t.Fatal("pas de jeton après 100 ms")
	}
	if ok, _ := limiter.allow(1); ok {
		t.Fatal("deux jetons après 100 ms")
	}
	clock = clock.Add(time.Hour)
	for i := range 30 {
		if ok, _ := limiter.allow(1); !ok {
			t.Fatalf("rafale plafonnée à 30: refus à %d", i+1)
		}
	}
	if ok, _ := limiter.allow(1); ok {
		t.Fatal("plus de 30 jetons accumulés")
	}

	recorder := httptest.NewRecorder()
	writeMCPRateLimited(recorder, 250*time.Millisecond)
	var body struct {
		JSONRPC string `json:"jsonrpc"`
		Error   struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if recorder.Code != http.StatusTooManyRequests || recorder.Header().Get("Retry-After") != "1" ||
		json.Unmarshal(recorder.Body.Bytes(), &body) != nil || body.JSONRPC != "2.0" || body.Error.Code == 0 || body.Error.Message == "" {
		t.Fatalf("réponse 429: %d %q %s", recorder.Code, recorder.Header().Get("Retry-After"), recorder.Body.String())
	}
}

// Finding 5 through the server: the key's requests beyond the bucket get 429.
func TestMCPRateLimitHTTP(t *testing.T) {
	app, port, secret := mcpTestServer(t)
	app.mcp.guardMu.Lock()
	app.mcp.limiter = newMCPRateLimiter(0.001, 3)
	app.mcp.guardMu.Unlock()
	statuses := []int{}
	for i := range 4 {
		payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/list","params":{}}`, i+1)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, mcpURL(port), bytes.NewBufferString(payload))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		statuses = append(statuses, resp.StatusCode)
		if i == 3 && (resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(body), `"jsonrpc":"2.0"`) || resp.Header.Get("Retry-After") == "") {
			t.Fatalf("4e requête: %d %s", resp.StatusCode, body)
		}
	}
	for _, status := range statuses[:3] {
		if status == http.StatusTooManyRequests {
			t.Fatalf("limite atteinte trop tôt: %v", statuses)
		}
	}
}

// Finding 5: one call at a time per heavy tool.
func TestMCPHeavyToolSingleFlight(t *testing.T) {
	svc := &mcpService{}
	release, err := svc.startHeavy("sql_query")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.startHeavy("sql_query"); err == nil || !strings.Contains(err.Error(), "déjà en cours") {
		t.Fatalf("deuxième appel lourd accepté: %v", err)
	}
	other, err := svc.startHeavy(mcpToolName("RenderPayslipsPDF"))
	if err != nil {
		t.Fatalf("un autre outil lourd est bloqué: %v", err)
	}
	other()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done, err := svc.startHeavy("list_sites")
			if err != nil {
				t.Errorf("outil léger limité: %v", err)
				return
			}
			done()
		}()
	}
	wg.Wait()
	release()
	again, err := svc.startHeavy("sql_query")
	if err != nil {
		t.Fatalf("outil lourd non libéré: %v", err)
	}
	again()
}
