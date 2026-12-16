package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/auth"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/payroll"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// Not parallel: the snapshot runtime and the prompt are per process.
func TestFailedSafetySnapshotWarnsAndLetsTheUserChoose(t *testing.T) {
	ctx := context.Background()
	app := newTestApp(t)
	dir := t.TempDir()
	app.dbAppDir = dir
	sandboxDataDir(t, dir)
	if _, err := app.CreateInitialAdmin(auth.CreateInput{Username: "admin.paie", DisplayName: "Admin", Password: "phrase secrète robuste"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CreatePeriod(store.CreatePeriodInput{Period: "2026-10"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.SavePeriodEmployee("2026-10", payroll.Employee{ID: "EMP-0001", FirstName: "Nadia", LastName: "Idrissi",
		CIN: "AB123456", RIB: "011780000012345678901296", DaysWorked: 26, GrossCentimes: 800_000}); err != nil {
		t.Fatal(err)
	}
	app.startSnapshots(ctx, app.store, dir)
	t.Cleanup(func() {
		stopSnapshots()
		snapshotState.Store(nil)
		snapshotPrompt.setEmitter(nil)
	})
	// Wait for the start-up daily snapshot, then make every snapshot fail
	// (its verified temporary file vanishes before the rename).
	for deadline := time.Now().Add(time.Minute); ; {
		if status, _ := app.GetSnapshotStatus(); len(status.Snapshots) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("pas de snapshot quotidien au démarrage")
		}
		time.Sleep(50 * time.Millisecond)
	}
	snapshotState.Load().manager.SetBeforeCommit(func(temp string) { _ = os.Remove(temp) })

	// Nobody to answer (no window): refused as before.
	if err := app.ClosePeriod("2026-10"); err == nil || !strings.Contains(err.Error(), "opération annulée") {
		t.Fatalf("sans fenêtre: %v", err)
	}

	var mu sync.Mutex
	var asked []SnapshotWarning
	proceed := false
	snapshotPrompt.setEmitter(func(warning SnapshotWarning) {
		mu.Lock()
		asked = append(asked, warning)
		answer := proceed
		mu.Unlock()
		go func() { _ = app.AnswerSnapshotWarning(warning.ID, answer) }()
	})

	// « Annuler »: the operation does not run.
	if err := app.ClosePeriod("2026-10"); err == nil || !strings.Contains(err.Error(), "opération annulée") {
		t.Fatalf("annuler: %v", err)
	}
	periods, err := app.store.ListPeriods(ctx)
	if err != nil || periods[0].Status != store.PeriodDraft {
		t.Fatalf("mois clôturé malgré l'annulation: %+v / %v", periods, err)
	}
	if notice, ok := snapshotNotice(time.Now()); !ok || notice.Fields[0].Field != "snapshot-failed" {
		t.Fatalf("échec du snapshot absent des notifications: %+v", notice)
	}

	// « Continuer sans sauvegarde »: the operation runs and is reported.
	mu.Lock()
	proceed = true
	mu.Unlock()
	if err := app.ClosePeriod("2026-10"); err != nil {
		t.Fatal(err)
	}
	if periods, _ := app.store.ListPeriods(ctx); periods[0].Status == store.PeriodDraft {
		t.Fatal("mois non clôturé après « Continuer sans sauvegarde »")
	}
	mu.Lock()
	if len(asked) != 2 || asked[1].Reason != "Avant clôture de 2026-10" || asked[1].Error == "" || asked[0].ID == asked[1].ID {
		t.Fatalf("questions = %+v", asked)
	}
	mu.Unlock()
	status, err := app.GetSnapshotStatus()
	if err != nil || status.LastSkippedReason != "Avant clôture de 2026-10" || !status.Failed {
		t.Fatalf("statut = %+v / %v", status, err)
	}
	notice, ok := snapshotNotice(time.Now())
	skipped := false
	for _, field := range notice.Fields {
		skipped = skipped || field.Field == "snapshot-skipped"
	}
	if !ok || !skipped || notice.Scope != "system" {
		t.Fatalf("opération sans snapshot absente des notifications: %+v", notice)
	}
	notices, err := app.GetDataNotices("", "", 50, false)
	found := false
	for _, item := range notices.General {
		found = found || item.ID == "system-snapshots"
	}
	if err != nil || !found {
		t.Fatalf("cloche = %+v / %v", notices.General, err)
	}
	journaled := false
	for _, entry := range updater.LoadJournal(filepath.Join(dir, "updates")) {
		journaled = journaled || (entry.Event == "snapshot-securite" && strings.Contains(entry.Message, "poursuivie sans sauvegarde"))
	}
	if !journaled {
		t.Fatal("« Continuer sans sauvegarde » absent du journal")
	}
	// An expired or unknown question cannot be answered.
	if err := app.AnswerSnapshotWarning("inconnu", true); err == nil {
		t.Fatal("réponse à une question inconnue acceptée")
	}
}

func TestSnapshotPromptTimesOutAsCancel(t *testing.T) {
	saved := snapshotPromptTimeout
	snapshotPromptTimeout = 50 * time.Millisecond
	t.Cleanup(func() {
		snapshotPromptTimeout = saved
		snapshotPrompt.setEmitter(nil)
	})
	snapshotPrompt.setEmitter(func(SnapshotWarning) {})
	if snapshotPrompt.ask(context.Background(), SnapshotWarning{Reason: "test"}) {
		t.Fatal("sans réponse, l'opération doit être annulée")
	}
}
