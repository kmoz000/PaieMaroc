package atomicfile

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func stub(t *testing.T, failures int) *int {
	t.Helper()
	calls := 0
	realRename, realSleep := rename, sleep
	rename = func(from, to string) error {
		calls++
		if calls <= failures {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("Access is denied.")}
		}
		return realRename(from, to)
	}
	sleep = func(time.Duration) {}
	t.Cleanup(func() { rename, sleep = realRename, realSleep })
	return &calls
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReplaceRetriesALockedTarget(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "new.tmp"), filepath.Join(dir, "identity.json")
	write(t, from, "new")
	write(t, to, "old")
	calls := stub(t, 3)
	if err := Replace(from, to); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if *calls != 4 {
		t.Fatalf("rename calls = %d, want 4", *calls)
	}
	if got, _ := os.ReadFile(to); string(got) != "new" {
		t.Fatalf("target = %q", got)
	}
}

func TestReplaceGivesUpAfterTheBound(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "new.tmp"), filepath.Join(dir, "identity.json")
	write(t, from, "new")
	calls := stub(t, 1000)
	if err := Replace(from, to); err == nil {
		t.Fatal("Replace succeeded on a target locked for good")
	}
	if *calls != attempts {
		t.Fatalf("rename calls = %d, want %d", *calls, attempts)
	}
}

func TestReplaceMissingSourceIsNotRetried(t *testing.T) {
	dir := t.TempDir()
	calls := stub(t, 0)
	if err := Replace(filepath.Join(dir, "absent"), filepath.Join(dir, "to")); err == nil {
		t.Fatal("Replace of a missing file succeeded")
	}
	if *calls != 1 {
		t.Fatalf("rename calls = %d, want 1", *calls)
	}
}

func TestReplaceConcurrentWritersLeaveOneWholeFile(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "identity.json")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			from := filepath.Join(dir, "w"+string(rune('a'+i)))
			write(t, from, "writer-"+string(rune('a'+i)))
			if err := Replace(from, to); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	got, err := os.ReadFile(to)
	if err != nil || len(got) != len("writer-a") {
		t.Fatalf("target = %q, %v", got, err)
	}
}
