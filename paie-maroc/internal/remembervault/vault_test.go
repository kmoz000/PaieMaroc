package remembervault

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestVaultSaveLoadClear(t *testing.T) {
	vault := Vault{Dir: t.TempDir()}
	if token, err := vault.Load(); err != nil || token != "" {
		t.Fatalf("empty vault = %q, %v", token, err)
	}
	if err := vault.Save("rxs_1.secret"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(vault.Dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
	if token, err := vault.Load(); err != nil || token != "rxs_1.secret" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if err := vault.Clear(); err != nil {
		t.Fatal(err)
	}
	if err := vault.Clear(); err != nil {
		t.Fatalf("second Clear: %v", err)
	}
	if token, _ := vault.Load(); token != "" {
		t.Fatalf("token after Clear = %q", token)
	}
}

func TestZeroVaultKeepsNothing(t *testing.T) {
	var vault Vault
	if err := vault.Save("x"); err == nil {
		t.Fatal("Save without a folder must fail")
	}
	if token, err := vault.Load(); err != nil || token != "" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if err := vault.Clear(); err != nil {
		t.Fatal(err)
	}
}
