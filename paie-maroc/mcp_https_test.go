package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func connectMCPTLS(t *testing.T, port int, key string, client *http.Client) (*mcp.ClientSession, error) {
	t.Helper()
	transport := client.Transport
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	return c.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: mcpServerURL(port, true),
		HTTPClient: &http.Client{Transport: bearerTransport{key: key, next: transport}}, MaxRetries: -1}, nil)
}

// HTTPS on: the server speaks TLS only with the installation's CA; a client
// trusting that CA works, one without it fails, plain HTTP is refused.
func TestMCPServerHTTPS(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.tls", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	trust := &fakeTrust{}
	certDir := filepath.Join(t.TempDir(), mcpTLSDirName)
	app.mcp = &mcpService{app: &App{appCore: app.appCore}, certDir: certDir, trust: trust}
	port := freeTestPort(t)
	if _, err := app.SetMCPServer(true, port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.stopMCP)
	status, err := app.SetMCPHTTPS(true)
	if err != nil || !status.Running || !status.HTTPS {
		t.Fatalf("SetMCPHTTPS: %+v %v", status, err)
	}
	if status.URL != "https://127.0.0.1:"+strconv.Itoa(port)+"/mcp" || status.CAPath != filepath.Join(certDir, mcpCACertFile) {
		t.Fatalf("statut: %+v", status)
	}
	if status.CertTrusted || status.CertExpires == "" {
		t.Fatalf("confiance avant l'action: %+v", status)
	}
	key, err := app.CreateMCPKey(store.MCPKeyInput{Name: "tls", Scopes: []string{store.MCPScopeRead}})
	if err != nil {
		t.Fatal(err)
	}

	_, pinned, err := mcpBridgeTransport(port, status.CAPath)
	if err != nil {
		t.Fatal(err)
	}
	session, err := connectMCPTLS(t, port, key.Secret, &http.Client{Transport: pinned})
	if err != nil {
		t.Fatalf("client avec la CA: %v", err)
	}
	if text, isErr := callText(t, session, "mcp_whoami", nil); isErr || !strings.Contains(text, "tls") {
		t.Fatalf("whoami: %s", text)
	}
	session.Close()

	if s, err := connectMCPTLS(t, port, key.Secret, &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}}); err == nil {
		s.Close()
		t.Fatal("client sans la CA accepté")
	}
	// No silent fallback: plain HTTP on the same port is refused.
	if s, err := connectMCP(t, port, key.Secret, ""); err == nil {
		s.Close()
		t.Fatal("HTTP en clair accepté avec HTTPS actif")
	}

	// End to end with curl --cacert (loopback only), when curl exists.
	if curl, err := exec.LookPath("curl"); err == nil {
		body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}`
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		// Windows curl (Schannel) asks for revocation status, which a local CA has no server for.
		tlsArgs := []string{"-sS", "--fail", "--cacert", status.CAPath}
		if runtime.GOOS == "windows" {
			tlsArgs = append(tlsArgs, "--ssl-no-revoke")
		}
		out, err := exec.CommandContext(ctx, curl, append(tlsArgs, "-X", "POST", status.URL,
			"-H", "Authorization: Bearer "+key.Secret, "-H", "Content-Type: application/json",
			"-H", "Accept: application/json, text/event-stream", "--data", body)...).CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("radex-paie")) {
			t.Fatalf("curl --cacert: %v %s", err, out)
		}
		out, err = exec.CommandContext(ctx, curl, "-sS", "--fail", "-X", "POST", status.URL, "-H", "Authorization: Bearer "+key.Secret,
			"-H", "Content-Type: application/json", "--data", body).CombinedOutput()
		if err == nil {
			t.Fatalf("curl sans --cacert accepté: %s", out)
		}
	}

	// Trust goes through the injected store only.
	if status, err = app.TrustMCPCertificate(); err != nil || !status.CertTrusted || trust.calls != 1 {
		t.Fatalf("confiance: %+v %v", status, err)
	}
	if status, err = app.UntrustMCPCertificate(); err != nil || status.CertTrusted {
		t.Fatalf("retrait: %+v %v", status, err)
	}

	// Back to HTTP: the same CA stays for next time.
	ca, _ := app.mcp.certs.current()
	if status, err = app.SetMCPHTTPS(false); err != nil || status.HTTPS || !strings.HasPrefix(status.URL, "http://") {
		t.Fatalf("retour HTTP: %+v %v", status, err)
	}
	if s, err := connectMCP(t, port, key.Secret, ""); err != nil {
		t.Fatalf("HTTP après retour: %v", err)
	} else {
		s.Close()
	}
	if _, err := app.SetMCPHTTPS(true); err != nil {
		t.Fatal(err)
	}
	if again, _ := app.mcp.certs.current(); !again.Equal(ca) {
		t.Fatal("CA régénérée")
	}
}

// Without a certificate folder or trust store (tests that never inject
// them), HTTPS refuses to start instead of touching the real data folder.
func TestMCPHTTPSNeedsInjectedFolder(t *testing.T) {
	app := newTestApp(t)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.tls2", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	port := freeTestPort(t)
	if _, err := app.SetMCPServer(true, port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.stopMCP)
	if _, err := app.SetMCPHTTPS(true); err == nil {
		t.Fatal("HTTPS sans dossier de certificats accepté")
	}
	// Refused before saving: the switch and the URL stay on HTTP, as the server.
	if status, err := app.GetMCPStatus(); err != nil || status.HTTPS || !status.Running || !strings.HasPrefix(status.URL, "http://") {
		t.Fatalf("après refus: %+v %v", status, err)
	}
	// The real platform verifier (read-only) does not trust a fresh local CA.
	fresh := newMCPCerts(t.TempDir(), nil)
	if err := fresh.ensure(); err != nil {
		t.Fatal(err)
	}
	if _, leaf := fresh.current(); (systemTrustStore{}).Trusted(leaf) {
		t.Fatal("CA neuve déjà approuvée par le système")
	}
	app.mcp.certDir = t.TempDir()
	if _, err := app.TrustMCPCertificate(); err == nil {
		t.Fatal("confiance sans magasin injecté acceptée")
	}
}

// Audit regressions: Origin null, inactive creator (SQL included),
// site-limited keys without e2e tools, journal without SQL values.
func TestMCPAuditHardening(t *testing.T) {
	app := newTestApp(t)
	admin, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.audit", DisplayName: "Admin", Password: "phrase secrète robuste"})
	if err != nil {
		t.Fatal(err)
	}
	port := freeTestPort(t)
	if _, err := app.SetMCPServer(true, port); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.stopMCP)
	full, err := app.CreateMCPKey(store.MCPKeyInput{Name: "complet", Scopes: []string{store.MCPScopeFull}})
	if err != nil {
		t.Fatal(err)
	}
	limited, err := app.CreateMCPKey(store.MCPKeyInput{Name: "site", Scopes: []string{store.MCPScopeRead, store.MCPScopeWrite}, SiteIDs: []string{"SITE-01"}})
	if err != nil {
		t.Fatal(err)
	}
	if s, err := connectMCP(t, port, full.Secret, "null"); err == nil {
		s.Close()
		t.Fatal("Origin: null accepté")
	}
	session, err := connectMCP(t, port, limited.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	for tool, err := range session.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(tool.Name, "e2e_") || tool.Name == "relay_user_command" {
			t.Errorf("clé limitée: %s exposé", tool.Name)
		}
	}
	session.Close()

	session, err = connectMCP(t, port, full.Secret, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, isErr := callText(t, session, "sql_execute", map[string]any{"sql": "INSERT INTO sites (id, name) VALUES ('SITE-01', 'secret-valeur')"}); !isErr {
		t.Fatal("doublon accepté")
	}
	audit, err := app.ListMCPAudit(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range audit {
		if entry.Tool == "sql_execute" && (strings.Contains(entry.Detail, "SITE-01") || !strings.HasPrefix(entry.Detail, "SQLSTATE")) {
			t.Fatalf("journal SQL: %q", entry.Detail)
		}
	}
	session.Close()

	// The creator is paused: every tool is refused, SQL included.
	if _, err := app.CreateUser(auth.CreateInput{Username: "admin.deux", DisplayName: "Deux", Password: "autre phrase robuste", Role: auth.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	app.Logout()
	if _, err := app.Login("admin.deux", "autre phrase robuste"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetUserPaused(admin.User.ID, true); err != nil {
		t.Fatal(err)
	}
	if s, err := connectMCP(t, port, full.Secret, ""); err == nil {
		s.Close()
		t.Fatal("clé d'un administrateur en pause acceptée")
	}
}
