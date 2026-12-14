package store_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// The cap is stored beside the snapshots; tests write a small one directly
// (SetLimit refuses anything under SnapshotMinLimit).
func writeLimit(t *testing.T, dir string, limit int64) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "snapshot-settings.json"), []byte(fmt.Sprintf(`{"limitBytes": %d}`, limit)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func snapshotNames(t *testing.T, dir string) map[string]string {
	t.Helper()
	list, err := store.ListSnapshots(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, snapshot := range list {
		names[snapshot.Name] = snapshot.Kind
	}
	return names
}

func TestSnapshotSizeCapRemovesOldestOperationsFirstAndKeepsNewest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, _ := seededStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	day := time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local)
	snapshots.SetClock(func() time.Time { return day })

	first, err := snapshots.Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien")
	if err != nil {
		t.Fatal(err)
	}
	size := first.Size + 1024 // manifest
	writeLimit(t, dir, size*5/2)
	for i := 0; i < 2; i++ {
		day = day.Add(time.Hour)
		if _, err := snapshots.Take(ctx, store.SnapshotOperation, "cloture", "Avant clôture"); err != nil {
			t.Fatal(err)
		}
	}
	day = day.Add(24 * time.Hour)
	second, err := snapshots.Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien")
	if err != nil {
		t.Fatal(err)
	}
	names := snapshotNames(t, dir)
	if len(names) != 2 || names[first.Name] != store.SnapshotDaily || names[second.Name] != store.SnapshotDaily {
		t.Fatalf("après plafond: %v (les snapshots avant opération partent en premier)", names)
	}
	status := snapshots.Status()
	if status.TotalSize > status.LimitBytes || status.OverLimit || status.DaysKept != 2 {
		t.Fatalf("statut = total %d / plafond %d, dépassé %v, jours %d", status.TotalSize, status.LimitBytes, status.OverLimit, status.DaysKept)
	}

	// A cap smaller than one snapshot: only the newest verified one stays,
	// reported over the limit.
	writeLimit(t, dir, size/2)
	day = day.Add(time.Hour)
	last, err := snapshots.Take(ctx, store.SnapshotOperation, "manuel", "Snapshot manuel")
	if err != nil {
		t.Fatal(err)
	}
	names = snapshotNames(t, dir)
	if len(names) != 1 || names[last.Name] == "" {
		t.Fatalf("le snapshot le plus récent doit rester seul: %v", names)
	}
	if status := snapshots.Status(); !status.OverLimit {
		t.Fatalf("dépassement non signalé: %+v", status)
	}

	if err := snapshots.SetLimit(store.SnapshotMinLimit - 1); err == nil {
		t.Fatal("plafond sous le minimum accepté")
	}
	if err := snapshots.SetLimit(store.SnapshotMinLimit); err != nil {
		t.Fatal(err)
	}
	if status := snapshots.Status(); status.LimitBytes != store.SnapshotMinLimit || status.OverLimit {
		t.Fatalf("plafond enregistré = %+v", status)
	}
}

func TestSnapshotDefaultCapAndSkippedOperationAreReported(t *testing.T) {
	t.Parallel()
	database, _ := seededStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	if status := snapshots.Status(); status.LimitBytes != store.SnapshotDefaultLimit || status.DaysKept != 0 {
		t.Fatalf("plafond par défaut = %+v", status)
	}
	snapshots.RecordSkipped("Avant clôture de 2026-10", "disque plein")
	status := snapshots.Status()
	if status.LastSkippedAt == "" || status.LastSkippedReason != "Avant clôture de 2026-10" || status.LastSkippedError != "disque plein" {
		t.Fatalf("opération sans snapshot non notée: %+v", status)
	}
	// A later successful snapshot keeps the record (the operation still ran unprotected).
	if _, err := snapshots.Take(context.Background(), store.SnapshotOperation, "manuel", "Snapshot manuel"); err != nil {
		t.Fatal(err)
	}
	if status := snapshots.Status(); status.LastSkippedAt == "" {
		t.Fatal("trace effacée par le snapshot suivant")
	}
}
