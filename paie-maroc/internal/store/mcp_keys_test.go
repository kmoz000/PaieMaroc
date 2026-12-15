package store

import (
	"context"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
)

func TestMCPKeyLifecycle(t *testing.T) {
	ctx := context.Background()
	db, err := Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now()
	for _, bad := range []MCPKeyInput{{Name: "", Scopes: []string{MCPScopeRead}}, {Name: "x"}, {Name: "x", Scopes: []string{"root"}}, {Name: "x", Scopes: []string{MCPScopeRead}, ExpiresInDays: -1}} {
		if _, _, err := db.CreateMCPKey(ctx, bad, 1, now); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	key, secret, err := db.CreateMCPKey(ctx, MCPKeyInput{Name: "k", Scopes: []string{MCPScopeRead, MCPScopeRead}, ExpiresInDays: 30}, 1, now)
	if err != nil || len(key.Scopes) != 1 || len(secret) < 40 {
		t.Fatalf("create: %+v %v", key, err)
	}
	if _, err := db.VerifyMCPKey(ctx, secret+"x", now); err != ErrMCPKeyInvalid {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := db.VerifyMCPKey(ctx, secret, now.Add(31*24*time.Hour)); err != ErrMCPKeyExpired {
		t.Fatalf("expired: %v", err)
	}
	verified, err := db.VerifyMCPKey(ctx, secret, now)
	if err != nil || verified.ID != key.ID {
		t.Fatalf("verify: %v", err)
	}
	// Last use is written once a minute, not on every call.
	var first string
	if err := db.db.QueryRowContext(ctx, `SELECT last_used_at FROM mcp_keys WHERE id = $1`, key.ID).Scan(&first); err != nil || first == "" {
		t.Fatalf("last use not recorded: %q %v", first, err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE mcp_keys SET last_used_at = $2 WHERE id = $1`, key.ID, "2000-01-01 00:00:00"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyMCPKey(ctx, secret, now); err != nil {
		t.Fatal(err)
	}
	var refreshed string
	_ = db.db.QueryRowContext(ctx, `SELECT last_used_at FROM mcp_keys WHERE id = $1`, key.ID).Scan(&refreshed)
	if refreshed == "2000-01-01 00:00:00" {
		t.Fatal("stale last use not refreshed")
	}
	if _, err := db.VerifyMCPKey(ctx, secret, now); err != nil {
		t.Fatal(err)
	}
	var unchanged string
	_ = db.db.QueryRowContext(ctx, `SELECT last_used_at FROM mcp_keys WHERE id = $1`, key.ID).Scan(&unchanged)
	if unchanged != refreshed {
		t.Fatal("last use rewritten within the minute")
	}
	if err := db.RevokeMCPKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.VerifyMCPKey(ctx, secret, now); err != ErrMCPKeyRevoked {
		t.Fatalf("revoked: %v", err)
	}
	if err := db.RevokeMCPKey(ctx, 999); err != ErrMCPKeyInvalid {
		t.Fatalf("unknown key revoke: %v", err)
	}
	// Audit retention.
	if err := db.AppendMCPAudit(ctx, MCPAuditEntry{KeyID: key.ID, Tool: "list_sites", OK: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `INSERT INTO mcp_audit (key_id, tool, ok, created_at) VALUES ($1, 'old', true, '2020-01-01 00:00:00')`, key.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.PruneMCPAudit(ctx, MCPAuditRetention); err != nil {
		t.Fatal(err)
	}
	entries, err := db.ListMCPAudit(ctx, 10, 0)
	if err != nil || len(entries) != 1 || entries[0].Tool != "list_sites" {
		t.Fatalf("audit after prune: %+v %v", entries, err)
	}
}
