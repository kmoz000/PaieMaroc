package pgserver

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A cluster that holds a user database is never set aside, re-initialised or
// deleted, whatever check fails (v0.5.2 wiped a cluster on a failed check).
func TestClusterWithUserDataIsNeverReinitialised(t *testing.T) {
	cases := map[string]func(t *testing.T, data string){
		// PG_VERSION lost (antivirus, partial copy): base/16384 is still there.
		"PG_VERSION absent": func(t *testing.T, data string) {
			if err := os.Remove(filepath.Join(data, "PG_VERSION")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			server := testServer(t, &fakeOS{})
			completeCluster(t, server.data, 54402)
			damage(t, server.data)
			ran := false
			server.runFn = func(context.Context, string, ...string) (string, error) {
				ran = true
				return "", errors.New("initdb ne doit pas tourner")
			}
			server.cfg.FreeSpace = func(string) (uint64, error) { return 1 << 40, nil }
			if err := server.initCluster(context.Background()); err == nil {
				t.Fatal("une base existante doit être refusée, pas réinitialisée")
			}
			if ran {
				t.Fatal("initdb lancé sur une base existante")
			}
			if !fileExists(filepath.Join(server.data, "base", "16384", "1259")) {
				t.Fatal("données déplacées ou supprimées")
			}
			if matches, _ := filepath.Glob(server.data + ".incomplet-*"); len(matches) != 0 {
				t.Fatalf("base mise de côté: %v", matches)
			}
		})
	}
}

// An unreadable pgdata (permissions) stops the start instead of initialising.
func TestUnreadableDataFolderIsNotReinitialised(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("droits POSIX nécessaires")
	}
	server := testServer(t, &fakeOS{})
	completeCluster(t, server.data, 54403)
	if err := os.Chmod(server.data, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(server.data, 0o700) })
	ran := false
	server.runFn = func(context.Context, string, ...string) (string, error) {
		ran = true
		return "", errors.New("initdb")
	}
	if err := server.initCluster(context.Background()); err == nil || ran {
		t.Fatalf("err=%v initdb=%v", err, ran)
	}
	_ = os.Chmod(server.data, 0o700)
	if !fileExists(filepath.Join(server.data, "base", "16384", "1259")) {
		t.Fatal("données supprimées")
	}
}

// Older interrupted folders are cleaned only when they hold no user database.
func TestOldIncompleteFolderWithDataIsKept(t *testing.T) {
	server := testServer(t, &fakeOS{})
	kept := server.data + ".incomplet-20260101-000000"
	completeCluster(t, kept, 54404)
	if err := os.WriteFile(filepath.Join(server.data, "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.runFn = func(context.Context, string, ...string) (string, error) { return "", errors.New("initdb simulé") }
	server.cfg.Port = 54405
	server.cfg.FreeSpace = func(string) (uint64, error) { return 1 << 40, nil }
	_ = server.initCluster(context.Background())
	if !fileExists(filepath.Join(kept, "base", "16384", "1259")) {
		t.Fatal("ancien dossier avec données supprimé")
	}
}

// PG_VERSION and a user database but no initdb marker nor credentials: the
// credentials are rebuilt, the data is kept (no initdb).
func TestClusterWithoutMarkerKeepsDataAndRebuildsCredentials(t *testing.T) {
	server := testServer(t, &fakeOS{})
	completeCluster(t, server.data, 54406)
	if err := os.WriteFile(filepath.Join(server.data, "postgresql.conf"), []byte("# rien\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.runFn = func(context.Context, string, ...string) (string, error) {
		t.Fatal("initdb lancé sur une base existante")
		return "", nil
	}
	if err := server.initCluster(context.Background()); err != nil || !server.needsReset {
		t.Fatalf("err=%v needsReset=%v", err, server.needsReset)
	}
	if !fileExists(filepath.Join(server.data, "base", "16384", "1259")) {
		t.Fatal("données supprimées")
	}
}

// An empty pgdata folder that cannot be removed does not stop initdb.
func TestEmptyDataFolderStillInitialises(t *testing.T) {
	server := testServer(t, &fakeOS{}) // pgdata exists and is empty
	ran := false
	server.runFn = func(context.Context, string, ...string) (string, error) {
		ran = true
		return "", errors.New("initdb simulé")
	}
	server.cfg.Port = 54407
	server.cfg.FreeSpace = func(string) (uint64, error) { return 1 << 40, nil }
	_ = server.initCluster(context.Background())
	if !ran {
		t.Fatal("initdb non lancé sur un dossier vide")
	}
}
