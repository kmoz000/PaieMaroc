package updater

// Reproductions of the update failures seen on Windows PCs: no update
// offered, update not applied, rollback after a slow restart, unclear status.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func windowsHarness(t *testing.T) (*harness, string, []byte, []byte) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "RadexPaieRH.exe")
	old, next := fakeExe("1.0.0"), fakeExe("1.1.0")
	if err := os.WriteFile(exe, old, 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe})
	h.publish("1.1.0", PlatformWindows, KindExe, next)
	return h, exe, old, next
}

// Symptom 1: a Cloudflare challenge (HTML page, HTTP 200 or 403) used to be
// reported as « manifeste non signé ou altéré ».
func TestHTMLChallengeIsReportedClearly(t *testing.T) {
	public, _ := testKey(t)
	cases := map[string]http.HandlerFunc{
		"200 html": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=UTF-8")
			fmt.Fprint(w, "<!DOCTYPE html><html><title>Just a moment...</title></html>")
		},
		"200 html without content type": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/octet-stream")
			fmt.Fprint(w, "\n  <html><body>Portail Wi-Fi</body></html>")
		},
		"403 challenge": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Cf-Mitigated", "challenge")
			w.Header().Set("Server", "cloudflare")
			w.WriteHeader(http.StatusForbidden)
		},
	}
	for name, handler := range cases {
		server := httptest.NewServer(handler)
		client, err := NewClient(server.URL+"/", public, "1.0.0")
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.FetchManifest(context.Background())
		server.Close()
		if err == nil || errors.Is(err, ErrSignature) || !(errors.Is(err, ErrHTMLPage) || errors.Is(err, ErrBlocked)) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// Symptom 3: Wails runs OnStartup in a goroutine, so a second click during a
// slow first database start launched another instance whose Bootstrap counted
// a failed start and rolled back under the live one.
func TestSecondLaunchDuringSlowStartIsNotCounted(t *testing.T) {
	h, exe, _, next := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	if exit, _ := h.swapper("1.0.0").Bootstrap(); !exit {
		t.Fatal("no swap")
	}
	first := h.swapper("1.1.0")
	first.System.Pid = func() int { return 100 }
	if exit, err := first.Bootstrap(); exit || err != nil {
		t.Fatal(exit, err)
	}
	for i := 0; i < 5; i++ {
		again := h.swapper("1.1.0")
		again.System.Pid = func() int { return 200 + i }
		again.System.Alive = func(pid int) bool { return pid == 100 } // first instance still starting
		if exit, err := again.Bootstrap(); exit || err != nil {
			t.Fatalf("launch %d: %v %v", i, exit, err)
		}
	}
	state, _ := LoadState(h.stateDir)
	if state.Applied == nil || state.Applied.Attempts != 1 {
		t.Fatalf("applied = %+v", state.Applied)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("rolled back under a live instance")
	}
}

// Symptom 3: PostgreSQL slow or not starting (first start ~100 s, the
// accounts' fight over the cluster) is not the update's fault.
func TestInconclusiveStartsDoNotRollBack(t *testing.T) {
	h, exe, old, next := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	h.swapper("1.0.0").Bootstrap()
	for i := 0; i < MaxInconclusiveStarts-1; i++ {
		if exit, err := h.swapper("1.1.0").Bootstrap(); exit || err != nil {
			t.Fatalf("start %d: %v %v", i, exit, err)
		}
		if err := MarkInconclusive(h.stateDir, "1.1.0", "base PostgreSQL non démarrée"); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("rolled back on inconclusive starts")
	}
	// Still bounded: a version that never opens the database is restored.
	h.swapper("1.1.0").Bootstrap()
	MarkInconclusive(h.stateDir, "1.1.0", "base PostgreSQL non démarrée")
	if exit, _ := h.swapper("1.1.0").Bootstrap(); !exit {
		t.Fatal("no rollback after too many inconclusive starts")
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
		t.Fatal("previous version not restored")
	}
}

// Symptom 3: a refused pre-update backup is a real failure; the rollback
// says why, in the status and the journal.
func TestRollbackReasonIsReported(t *testing.T) {
	h, _, _, _ := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	h.swapper("1.0.0").Bootstrap()
	for i := 0; i < MaxUnhealthyStarts; i++ {
		h.swapper("1.1.0").Bootstrap()
		MarkStartFailed(h.stateDir, "1.1.0", "sauvegarde avant mise à jour impossible, base non modifiée: disque plein")
	}
	if exit, _ := h.swapper("1.1.0").Bootstrap(); !exit {
		t.Fatal("no rollback")
	}
	st := h.service("1.0.0").Status()
	if st.RolledBackFrom != "1.1.0" || !strings.Contains(st.RollbackReason, "disque plein") {
		t.Fatalf("status = %+v", st)
	}
	journal := LoadJournal(h.stateDir)
	if len(journal) == 0 || journal[0].Event != "retour" || !strings.Contains(journal[0].Message, "disque plein") {
		t.Fatalf("journal = %+v", journal)
	}
}

// Symptom 2: an antivirus briefly locks the freshly written executable; the
// swap is retried instead of dropping the update.
func TestSwapRetriesLockedFile(t *testing.T) {
	previous := RenameAttempts
	RenameAttempts, RenameDelay = 5, time.Millisecond
	t.Cleanup(func() { RenameAttempts, RenameDelay = previous, 500*time.Millisecond })
	h, exe, _, next := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	failures := 2
	swapper := h.swapper("1.0.0")
	swapper.System.Rename = func(from, to string) error {
		if strings.HasSuffix(from, ".new") && failures > 0 {
			failures--
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.Errno(32)} // ERROR_SHARING_VIOLATION
		}
		return os.Rename(from, to)
	}
	if exit, err := swapper.Bootstrap(); !exit || err != nil {
		t.Fatalf("bootstrap: %v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, next) {
		t.Fatal("new version not in place")
	}
}

// Symptom 2: a lock that outlasts the retries keeps the verified update
// staged for the next starts (with the reason), then gives up cleanly.
func TestPersistentLockKeepsUpdateThenGivesUp(t *testing.T) {
	previous := RenameAttempts
	RenameAttempts, RenameDelay = 2, time.Millisecond
	t.Cleanup(func() { RenameAttempts, RenameDelay = previous, 500*time.Millisecond })
	h, exe, old, _ := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	locked := func(from, to string) error {
		if strings.HasSuffix(from, ".new") {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.Errno(32)}
		}
		return os.Rename(from, to)
	}
	for attempt := 1; attempt <= MaxApplyAttempts; attempt++ {
		swapper := h.swapper("1.0.0")
		swapper.System.Rename = locked
		if exit, err := swapper.Bootstrap(); exit || err == nil {
			t.Fatalf("attempt %d: %v %v", attempt, exit, err)
		}
		if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
			t.Fatalf("attempt %d: installation damaged", attempt)
		}
		state, _ := LoadState(h.stateDir)
		if attempt < MaxApplyAttempts {
			if state.Pending == nil || state.Pending.ApplyAttempts != attempt || state.Pending.LastError == "" {
				t.Fatalf("attempt %d: pending = %+v", attempt, state.Pending)
			}
			if st := h.service("1.0.0").Status(); st.State != "ready" || st.ApplyError == "" {
				t.Fatalf("attempt %d: status = %+v", attempt, st)
			}
		} else if state.Pending != nil {
			t.Fatal("update never dropped")
		}
	}
	if _, err := os.Stat(exe + ".new"); !os.IsNotExist(err) {
		t.Fatal("staged file kept after giving up")
	}
	journal := LoadJournal(h.stateDir)
	if len(journal) == 0 || journal[0].Level != LevelError || !strings.Contains(journal[0].Message, "abandonnée") {
		t.Fatalf("journal = %+v", journal)
	}
}

// Symptom 2: the relaunch fails (blocked by a security product): the old
// version is back in place and the verified update stays staged.
func TestLaunchFailureKeepsStagedUpdate(t *testing.T) {
	h, exe, old, next := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	swapper := h.swapper("1.0.0")
	swapper.System.Launch = func(string) error { return errors.New("accès refusé") }
	if exit, err := swapper.Bootstrap(); exit || err == nil {
		t.Fatalf("%v %v", exit, err)
	}
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, old) {
		t.Fatal("previous version not restored")
	}
	if got, _ := os.ReadFile(exe + ".new"); !bytes.Equal(got, next) {
		t.Fatal("verified update lost")
	}
	if exit, err := h.swapper("1.0.0").Bootstrap(); !exit || err != nil {
		t.Fatalf("retry: %v %v", exit, err)
	}
}

// Symptom 4: the download reports its progress and ends in « prête ».
func TestDownloadReportsProgress(t *testing.T) {
	h, _, _, next := windowsHarness(t)
	svc := h.service("1.0.0")
	var seen []int
	svc.OnChange(func(st Status) {
		if st.State == "downloading" {
			seen = append(seen, st.Progress)
		}
	})
	st := svc.Check(context.Background())
	if st.State != "ready" || st.Progress != 100 {
		t.Fatalf("status = %+v", st)
	}
	if len(seen) < 2 || seen[len(seen)-1] != 100 {
		t.Fatalf("progress = %v (payload %d bytes)", seen, len(next))
	}
	journal := LoadJournal(h.stateDir)
	if len(journal) < 2 || !strings.Contains(journal[0].Message, "prête au redémarrage") {
		t.Fatalf("journal = %+v", journal)
	}
}

func TestJournalKeepsLastEventsAndFoldsRepeats(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 3; i++ {
		AppendJournal(dir, JournalEntry{Event: "recherche", Message: "À jour."})
	}
	if journal := LoadJournal(dir); len(journal) != 1 || journal[0].Count != 3 {
		t.Fatalf("journal = %+v", journal)
	}
	for i := 0; i < JournalSize+5; i++ {
		AppendJournal(dir, JournalEntry{Event: "recherche", Message: fmt.Sprintf("événement %d", i)})
	}
	journal := LoadJournal(dir)
	if len(journal) != JournalSize || journal[0].Message != fmt.Sprintf("événement %d", JournalSize+4) {
		t.Fatalf("journal (%d) = %+v", len(journal), journal[0])
	}
}

// A clean exit before the database opened is taken back, but never after a
// real failure was recorded.
func TestMarkHealthyClearsReason(t *testing.T) {
	h, _, _, _ := windowsHarness(t)
	h.service("1.0.0").Check(context.Background())
	h.swapper("1.0.0").Bootstrap()
	h.swapper("1.1.0").Bootstrap()
	MarkInconclusive(h.stateDir, "1.1.0", "fenêtre fermée")
	if err := MarkHealthy(h.stateDir, "1.1.0"); err != nil {
		t.Fatal(err)
	}
	state, _ := LoadState(h.stateDir)
	if !state.Applied.Healthy || state.Applied.LastReason != "" {
		t.Fatalf("applied = %+v", state.Applied)
	}
}
