package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// `RadexPaieRH mcp-stdio`: a stdio MCP server for clients that only launch
// local commands (Claude Desktop). It forwards every tool to the running
// app's local MCP server (http://127.0.0.1:<port>/mcp) with the key from
// RADEX_MCP_KEY; RADEX_MCP_PORT overrides the default port. With
// RADEX_MCP_CA (path of the installation's CA certificate) it connects over
// HTTPS and trusts that CA only, without the OS trust store. It opens no
// window and no database: the app must be running with MCP switched on.

type bearerTransport struct {
	key  string
	next http.RoundTripper
}

func (t bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+t.key)
	return t.next.RoundTrip(r)
}

func runMCPStdio() int {
	key := strings.TrimSpace(os.Getenv("RADEX_MCP_KEY"))
	if key == "" {
		fmt.Fprintln(os.Stderr, "radex-paie mcp-stdio: RADEX_MCP_KEY manquant (clé créée dans Paramètres › MCP)")
		return 2
	}
	port := store.MCPDefaultPort
	if value, err := strconv.Atoi(os.Getenv("RADEX_MCP_PORT")); err == nil && value > 0 {
		port = value
	}
	endpoint, transport, err := mcpBridgeTransport(port, os.Getenv("RADEX_MCP_CA"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "radex-paie mcp-stdio: %v\n", err)
		return 2
	}
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "radex-paie-stdio", Version: version}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:   endpoint,
		HTTPClient: &http.Client{Transport: bearerTransport{key: key, next: transport}},
	}, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "radex-paie mcp-stdio: connexion à %s impossible (%v). Ouvrez Radex Paie & RH et activez le serveur MCP (Paramètres › MCP).\n", endpoint, err)
		return 1
	}
	defer session.Close()
	server := mcp.NewServer(&mcp.Implementation{Name: "radex-paie", Title: "Radex Paie & RH", Version: version}, nil)
	for tool, err := range session.Tools(ctx, nil) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "radex-paie mcp-stdio: liste des outils: %v\n", err)
			return 1
		}
		name := tool.Name
		server.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			return session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: req.Params.Arguments})
		})
	}
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "radex-paie mcp-stdio: %v\n", err)
		return 1
	}
	return 0
}

// mcpBridgeTransport: plain HTTP, or HTTPS pinned to the given CA file.
func mcpBridgeTransport(port int, caPath string) (string, http.RoundTripper, error) {
	caPath = strings.TrimSpace(caPath)
	if caPath == "" {
		return mcpURL(port), http.DefaultTransport, nil
	}
	data, err := os.ReadFile(caPath)
	if err != nil {
		return "", nil, fmt.Errorf("RADEX_MCP_CA illisible (%v)", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return "", nil, errors.New("RADEX_MCP_CA : aucun certificat PEM")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	return mcpServerURL(port, true), transport, nil
}
