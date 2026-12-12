package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func TestRelayCursorAndOutbox(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(pgtest.DSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if seq, hash, _, err := database.RelayCursor(ctx, "room"); err != nil || seq != 0 || hash != "" {
		t.Fatalf("empty cursor: %d %q %v", seq, hash, err)
	}
	if err := database.SaveRelayCursor(ctx, "room", 7, "abc", 1); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveRelayCursor(ctx, "room", 8, "def", 2); err != nil {
		t.Fatal(err)
	}
	if seq, hash, epoch, _ := database.RelayCursor(ctx, "room"); seq != 8 || hash != "def" || epoch != 2 {
		t.Fatalf("cursor %d %q %d", seq, hash, epoch)
	}
	items := []store.RelayOutboxItem{{Scope: "payroll", Change: []byte(`{"kind":"a"}`)}, {Scope: "attendance", Change: []byte(`{"kind":"b"}`)}}
	if err := database.EnqueueRelayChanges(ctx, "room", items); err != nil {
		t.Fatal(err)
	}
	if err := database.EnqueueRelayChanges(ctx, "other", items[:1]); err != nil {
		t.Fatal(err)
	}
	got, err := database.RelayOutbox(ctx, "room", 10)
	if err != nil || len(got) != 2 || got[0].Scope != "payroll" || string(got[1].Change) != `{"kind":"b"}` || got[0].ID >= got[1].ID {
		t.Fatalf("outbox %+v %v", got, err)
	}
	if err := database.DeleteRelayOutbox(ctx, "room", []int64{got[0].ID}); err != nil {
		t.Fatal(err)
	}
	if count, _ := database.CountRelayOutbox(ctx, "room"); count != 1 {
		t.Fatalf("count %d", count)
	}

	// A restore rewinds the cursor with the data; the outbox survives.
	path := filepath.Join(t.TempDir(), "b"+store.BackupExtension)
	if err := database.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := database.SaveRelayCursor(ctx, "room", 20, "later", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Restore(ctx, path); err != nil {
		t.Fatal(err)
	}
	if seq, _, epoch, _ := database.RelayCursor(ctx, "room"); seq != 8 || epoch != 2 {
		t.Fatalf("cursor after restore %d, want 8", seq)
	}
	if count, _ := database.CountRelayOutbox(ctx, "room"); count != 1 {
		t.Fatalf("outbox after restore %d", count)
	}
	if err := database.ClearRelayState(ctx, "room"); err != nil {
		t.Fatal(err)
	}
	if count, _ := database.CountRelayOutbox(ctx, "room"); count != 0 {
		t.Fatalf("outbox after clear %d", count)
	}
}
