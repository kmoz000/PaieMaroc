package store_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/store"
)

// Choosing a file to restore: anything that is not a complete backup is
// refused by InspectBackup (before anything is replaced) with a French
// sentence, whatever its name.
func TestInspectBackupRefusesFilesThatAreNotCompleteBackups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	database := openStore(t)
	if err := database.Upsert(ctx, validEmployee("EMP-001", "168764720")); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "bonne"+store.BackupExtension)
	if err := database.Backup(ctx, good); err != nil {
		t.Fatal(err)
	}
	full, err := os.ReadFile(good)
	if err != nil {
		t.Fatal(err)
	}
	var garbage bytes.Buffer
	zw := gzip.NewWriter(&garbage)
	_, _ = zw.Write([]byte("ceci n'est pas un dump\n"))
	_ = zw.Close()
	cases := map[string][]byte{
		"empty" + store.BackupExtension:             nil,
		"notes.txt renamed" + store.BackupExtension: []byte("liste de courses\n"),
		"truncated" + store.BackupExtension:         full[:len(full)/2],
		"gzip of text" + store.BackupExtension:      garbage.Bytes(),
		"fake sqlite.db":                            append([]byte("SQLite format 3\x00"), make([]byte, 100)...),
	}
	for name, content := range cases {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := store.InspectBackup(ctx, path)
		if err == nil || strings.TrimSpace(err.Error()) == "" || !strings.Contains(err.Error(), "sauvegarde") {
			t.Errorf("%s: err = %v, want a French refusal about the backup", name, err)
			continue
		}
		notEnglish(t, err.Error())
	}
	if _, err := store.InspectBackup(ctx, filepath.Join(dir, "absent"+store.BackupExtension)); err == nil {
		t.Error("missing file accepted")
	}
	if info, err := store.InspectBackup(ctx, good); err != nil || info.Employees != 1 {
		t.Fatalf("valid backup = %+v / %v", info, err)
	}
}
