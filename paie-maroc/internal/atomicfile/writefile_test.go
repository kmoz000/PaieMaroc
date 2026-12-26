package atomicfile

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestWriteFileReplacesWholeAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "PAIE_CSV_2026-12.csv")
	write(t, path, "old")
	if err := WriteFile(path, []byte("new content"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "new content" {
		t.Fatalf("content = %q, %v", got, err)
	}
	// Windows has no Unix permission bits (files report 0666).
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("perm = %v", info.Mode().Perm())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("leftover files: %v", entries)
	}
}

// A target that stays locked keeps the previous file intact and removes the temp.
func TestWriteFileKeepsOldFileWhenReplaceFails(t *testing.T) {
	stub(t, attempts)
	dir := t.TempDir()
	path := filepath.Join(dir, "export.csv")
	write(t, path, "old")
	if err := WriteFile(path, []byte("new"), 0o600); err == nil {
		t.Fatal("expected the locked replace to fail")
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("old file changed: %q", got)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
