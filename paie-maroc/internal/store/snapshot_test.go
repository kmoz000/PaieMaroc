package store_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/pgserver/pgtest"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

func seededStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	dsn := pgtest.DSN(t)
	database, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if _, err := database.LoadDemoData(context.Background(), 6, []string{"2026-09", "2026-10"}); err != nil {
		t.Fatal(err)
	}
	return database, dsn
}

func countEmployees(t *testing.T, database *store.Store) int {
	t.Helper()
	page, err := database.List(context.Background(), "", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	return len(page.Items)
}

func TestSnapshotIsVerifiedPrivateAndRestorable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, _ := seededStore(t)
	// Cross-site user administration (directory and command audit) is part
	// of every snapshot too.
	if err := database.SaveRemoteUserDirectory(ctx, "kid-rabat", "Rabat", "RABAT", "2026-12-13T08:00:00Z",
		[]store.DirectoryUser{{Username: "rh.rabat", DisplayName: "RH Rabat", Role: "manager", Enabled: true}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := database.RecordUserCommandIssued(ctx, store.UserCommand{CommandID: "cmd-1", TargetKid: "kid-rabat",
		Op: "create", Username: "rh.rabat"}, "Rabat", "kid-main", "Siège"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "snapshots")
	snapshots := store.NewSnapshots(dir, database)
	snapshot, err := snapshots.Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Employees != 6 || snapshot.Periods != 2 || len(snapshot.SHA256) != 64 || snapshot.Size == 0 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	// Unix permission bits only; on Windows privacy comes from the per-user
	// profile ACL of the data folder (Go reports 0777/0666 there).
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Fatalf("dossier: %v %v", info.Mode(), err)
		}
		file, err := os.Stat(filepath.Join(dir, snapshot.Name))
		if err != nil || file.Mode().Perm() != 0o600 {
			t.Fatalf("fichier: %v %v", file.Mode(), err)
		}
	}
	status := snapshots.Status()
	if len(status.Snapshots) != 1 || status.Failed || status.Stale || status.LastSuccessAt == "" {
		t.Fatalf("status = %+v", status)
	}

	// Round trip: changes after the snapshot are undone by its restore.
	if err := database.Upsert(ctx, validEmployee("APRES-001", "")); err != nil {
		t.Fatal(err)
	}
	if countEmployees(t, database) != 7 {
		t.Fatal("ajout non visible")
	}
	_, path, err := snapshots.Verify(ctx, snapshot.Name)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.RestoreSnapshot(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got := countEmployees(t, database); got != 6 {
		t.Fatalf("après restauration: %d salariés", got)
	}
	if _, err := database.GetEmployee(ctx, "APRES-001"); err == nil {
		t.Fatal("le salarié ajouté après le snapshot existe encore")
	}
	directories, err := database.ListRemoteUserDirectories(ctx)
	if err != nil || len(directories) != 1 || len(directories[0].Users) != 1 || directories[0].Users[0].Username != "rh.rabat" {
		t.Fatalf("annuaire des utilisateurs après restauration = %+v / %v", directories, err)
	}
	audit, err := database.ListUserAdminAudit(ctx, 10)
	if err != nil || len(audit) != 1 {
		t.Fatalf("journal des commandes après restauration = %+v / %v", audit, err)
	}
}

func TestSnapshotCorruptionIsDetected(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, _ := seededStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	snapshot, err := snapshots.Take(ctx, store.SnapshotOperation, "test", "Test")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, snapshot.Name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Same size, one byte flipped: only the checksum can see it.
	raw[len(raw)/2] ^= 0xff
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := snapshots.Verify(ctx, snapshot.Name); !errors.Is(err, store.ErrSnapshotCorrupt) {
		t.Fatalf("octet modifié: err = %v", err)
	}
	// Truncated: the listing already flags it, and it is not the latest verified.
	if err := os.WriteFile(path, raw[:len(raw)/3], 0o600); err != nil {
		t.Fatal(err)
	}
	list, _ := store.ListSnapshots(dir)
	if len(list) != 1 || list[0].Problem == "" || store.LatestVerifiedSnapshot(list) != nil {
		t.Fatalf("liste = %+v", list)
	}
	if _, _, err := snapshots.Verify(ctx, snapshot.Name); !errors.Is(err, store.ErrSnapshotCorrupt) {
		t.Fatalf("tronqué: err = %v", err)
	}
	// Names outside the snapshot pattern are refused (no path traversal).
	if _, _, err := snapshots.Verify(ctx, "../"+snapshot.Name); err == nil {
		t.Fatal("nom hors dossier accepté")
	}
}

func TestSnapshotRotationKeepsExactlyFifteenDaily(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, _ := seededStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	day := time.Date(2026, 11, 1, 9, 0, 0, 0, time.Local)
	snapshots.SetClock(func() time.Time { return day })
	// Three pre-operation snapshots on the first day.
	for i := 0; i < 3; i++ {
		if _, err := snapshots.Take(ctx, store.SnapshotOperation, "cloture", "Avant clôture"); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 18; i++ {
		taken, err := snapshots.TakeDailyIfDue(ctx)
		if err != nil || !taken {
			t.Fatalf("jour %d: taken=%v err=%v", i, taken, err)
		}
		// A second start the same day takes nothing.
		if again, err := snapshots.TakeDailyIfDue(ctx); err != nil || again {
			t.Fatalf("jour %d: second snapshot le même jour", i)
		}
		day = day.Add(24 * time.Hour)
	}
	list, err := store.ListSnapshots(dir)
	if err != nil {
		t.Fatal(err)
	}
	daily, operations := 0, 0
	for _, snapshot := range list {
		if snapshot.Kind == store.SnapshotDaily {
			daily++
		} else {
			operations++
		}
	}
	if daily != store.SnapshotKeepDaily || operations != 0 {
		t.Fatalf("quotidiens = %d, avant opération = %d (anciens de plus de 15 jours)", daily, operations)
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("fichier temporaire restant: %s", entry.Name())
		}
	}
}

// An empty database (fresh initdb) never takes a daily snapshot, so it can
// never rotate the real ones away.
func TestEmptyDatabaseTakesNoDailySnapshot(t *testing.T) {
	t.Parallel()
	database := openStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	taken, err := snapshots.TakeDailyIfDue(context.Background())
	if err != nil || taken {
		t.Fatalf("taken=%v err=%v", taken, err)
	}
	if _, done, err := snapshots.TakeBefore(context.Background(), "import", "Avant import"); err != nil || done {
		t.Fatalf("avant opération sur base vide: done=%v err=%v", done, err)
	}
	if list, _ := store.ListSnapshots(dir); len(list) != 0 {
		t.Fatalf("snapshots = %+v", list)
	}
}

// ---- Kill tests: a helper process (this test binary) is killed with
// SIGKILL in the middle of a write; nothing partial may remain.

const killHelperEnv = "RADEX_SNAPSHOT_KILL_HELPER"

func TestKillHelperProcess(t *testing.T) {
	mode := os.Getenv(killHelperEnv)
	if mode == "" {
		t.Skip("processus auxiliaire des tests d'interruption")
	}
	ctx := context.Background()
	database, err := store.Open(os.Getenv("RADEX_KILL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	ready := os.Getenv("RADEX_KILL_READY")
	signal := func(text string) {
		_ = os.WriteFile(ready, []byte(text), 0o600)
		// Killed here. A sleep, not select{}: the runtime would end a process
		// whose goroutines are all blocked ("deadlock") before the kill.
		time.Sleep(time.Hour)
	}
	switch mode {
	case "snapshot":
		snapshots := store.NewSnapshots(os.Getenv("RADEX_KILL_DIR"), database)
		snapshots.SetBeforeCommit(func(temp string) { signal(temp) })
		_, err = snapshots.Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien")
	case "import":
		_, err = database.ImportCSV(ctx, &blockingCSV{rows: 7000, ready: func() { signal("import") }})
	case "import-period":
		_, err = database.ImportCSVForPeriod(ctx, "2026-10", &blockingCSV{rows: 7000, ready: func() { signal("import") }})
	}
	t.Fatalf("le processus aurait dû être tué: %v", err)
}

// blockingCSV serves a header and rows, then signals and blocks forever
// (the import transaction is still open).
type blockingCSV struct {
	rows, sent int
	pending    string
	ready      func()
}

func (reader *blockingCSV) Read(out []byte) (int, error) {
	if reader.pending == "" {
		switch {
		case reader.sent == 0:
			reader.pending = "matricule;prenom;nom;cin;cnss;rib;jours;personnes_a_charge;salaire_brut_mad\n"
		case reader.sent <= reader.rows:
			reader.pending = fmt.Sprintf("K%05d;Amine;Alaoui;AB%06d;;011780000012345678901296;26;0;8000\n", reader.sent, reader.sent)
		default:
			reader.ready()
			return 0, io.EOF
		}
		reader.sent++
	}
	n := copy(out, reader.pending)
	reader.pending = reader.pending[n:]
	return n, nil
}

func runKillHelper(t *testing.T, mode, dsn, dir string) {
	t.Helper()
	if os.Getenv(killHelperEnv) != "" {
		t.Skip("déjà dans le processus auxiliaire")
	}
	ready := filepath.Join(t.TempDir(), "ready")
	cmd := exec.Command(os.Args[0], "-test.run=^TestKillHelperProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), killHelperEnv+"="+mode, "RADEX_KILL_DSN="+dsn, "RADEX_KILL_DIR="+dir,
		"RADEX_KILL_READY="+ready, "PAIEMAROC_TEST_PG_DSN="+dsn, "RADEXPAIERH_TEST_PG_DSN="+dsn)
	var output strings.Builder
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(2 * time.Minute)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		select {
		case err := <-exited:
			t.Fatalf("le processus auxiliaire s'est arrêté avant le point d'interruption (%v):\n%s", err, output.String())
		case <-deadline:
			_ = cmd.Process.Kill()
			<-exited
			t.Fatalf("le processus auxiliaire n'a pas atteint le point d'interruption:\n%s", output.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
	if err := cmd.Process.Kill(); err != nil { // SIGKILL: no deferred cleanup runs
		t.Fatal(err)
	}
	<-exited
}

func TestKillDuringSnapshotWriteLeavesNoPartialSnapshot(t *testing.T) {
	if testing.Short() {
		t.Skip("processus tué")
	}
	ctx := context.Background()
	database, dsn := seededStore(t)
	dir := t.TempDir()
	snapshots := store.NewSnapshots(dir, database)
	before, err := snapshots.Take(ctx, store.SnapshotOperation, "avant", "Avant")
	if err != nil {
		t.Fatal(err)
	}
	runKillHelper(t, "snapshot", dsn, dir)
	list, err := store.ListSnapshots(dir)
	if err != nil || len(list) != 1 || list[0].Name != before.Name || list[0].Problem != "" {
		t.Fatalf("après interruption: %+v / %v", list, err)
	}
	entries, _ := os.ReadDir(dir)
	leftover := false
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			leftover = true
		} else if strings.HasSuffix(entry.Name(), store.BackupExtension) && entry.Name() != before.Name {
			t.Fatalf("snapshot partiel sous son nom final: %s", entry.Name())
		}
	}
	if !leftover {
		t.Fatal("le processus a été tué avant d'écrire le fichier temporaire")
	}
	if _, _, err := snapshots.Verify(ctx, before.Name); err != nil {
		t.Fatalf("le snapshot précédent n'est plus valide: %v", err)
	}
	// The next snapshot cleans the leftovers.
	if _, err := snapshots.Take(ctx, store.SnapshotDaily, "quotidien", "Snapshot quotidien"); err != nil {
		t.Fatal(err)
	}
	entries, _ = os.ReadDir(dir)
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("fichier temporaire non nettoyé: %s", entry.Name())
		}
	}
}

func TestKillDuringImportTransactionLeavesNoPartialState(t *testing.T) {
	if testing.Short() {
		t.Skip("processus tué")
	}
	for _, mode := range []string{"import", "import-period"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			dsn := pgtest.DSN(t)
			database, err := store.Open(dsn)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = database.Close() })
			if _, err := database.CreatePeriod(ctx, store.CreatePeriodInput{Period: "2026-10"}); err != nil {
				t.Fatal(err)
			}
			runKillHelper(t, mode, dsn, t.TempDir())
			// More than one former 5 000-row batch was sent: none of it is kept.
			if got := countEmployees(t, database); got != 0 {
				t.Fatalf("%d salarié(s) importé(s) malgré l'interruption", got)
			}
			page, err := database.ListPeriodEmployees(ctx, "2026-10", "", "", 50)
			if err != nil || len(page.Items) != 0 {
				t.Fatalf("paie du mois: %d / %v", len(page.Items), err)
			}
		})
	}
}
