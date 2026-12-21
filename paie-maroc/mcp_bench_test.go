package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func BenchmarkMCPServerFor(b *testing.B) {
	svc := &mcpService{app: &App{appCore: &appCore{}}}
	key := store.MCPKey{ID: 1, Name: "bench", Scopes: []string{store.MCPScopeFull}}
	if _, err := buildMCPTools(); err != nil {
		b.Fatal(err)
	}
	b.Run("build", func(b *testing.B) {
		for range b.N {
			svc.serverFor(key)
		}
	})
	b.Run("cached", func(b *testing.B) {
		for range b.N {
			svc.cachedServerFor(key)
		}
	})
}

// Full round trip: HTTP, key check, tool call, audit (real PostgreSQL).
func BenchmarkMCPCallRoundTrip(b *testing.B) {
	app := newBenchApp(b)
	port := freeBenchPort(b)
	if _, err := app.SetMCPServer(true, port); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(app.stopMCP)
	key, err := app.CreateMCPKey(store.MCPKeyInput{Name: "bench", Scopes: []string{store.MCPScopeFull}})
	if err != nil {
		b.Fatal(err)
	}
	app.mcp.guardMu.Lock()
	app.mcp.limiter = newMCPRateLimiter(1e9, 1e9) // measure the call, not the per-key limit
	app.mcp.guardMu.Unlock()
	client := &http.Client{}
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_sites","arguments":{}}}`)
	b.ResetTimer()
	for range b.N {
		req, _ := http.NewRequest(http.MethodPost, mcpURL(port), bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key.Secret)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := client.Do(req)
		if err != nil {
			b.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			b.Fatalf("status %d", resp.StatusCode)
		}
	}
}

func newBenchApp(b *testing.B) *App {
	b.Helper()
	database, err := store.Open(pgtest.DSN(b))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = database.Close() })
	app := &App{appCore: &appCore{ctx: context.Background(), store: database}}
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.bench", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		b.Fatal(err)
	}
	return app
}

func freeBenchPort(b *testing.B) int {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
