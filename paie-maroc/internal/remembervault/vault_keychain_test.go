package remembervault

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
)

// fakeKeychain is an in-memory Keychain; fail makes every call fail.
type fakeKeychain struct {
	mu    sync.Mutex
	items map[string]string
	fail  error
	calls int
}

func newFakeKeychain() *fakeKeychain { return &fakeKeychain{items: map[string]string{}} }

func (k *fakeKeychain) Get(account string) (string, bool, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if k.fail != nil {
		return "", false, k.fail
	}
	secret, ok := k.items[account]
	return secret, ok, nil
}

func (k *fakeKeychain) Set(account, secret string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if k.fail != nil {
		return k.fail
	}
	k.items[account] = secret
	return nil
}

func (k *fakeKeychain) Delete(account string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls++
	if k.fail != nil {
		return k.fail
	}
	delete(k.items, account)
	return nil
}

func fileExists(t *testing.T, vault Vault) bool {
	t.Helper()
	_, err := os.Stat(filepath.Join(vault.Dir, FileName))
	return err == nil
}

func TestKeychainSaveLoadClearKeepsNoFile(t *testing.T) {
	kc := newFakeKeychain()
	vault := Vault{Dir: t.TempDir(), Keychain: kc}
	if err := vault.Save("rxs_1.secret"); err != nil {
		t.Fatal(err)
	}
	if fileExists(t, vault) {
		t.Fatal("token written to the file while the Keychain works")
	}
	if kc.items[Account(vault.Dir)] != "rxs_1.secret" {
		t.Fatalf("Keychain items = %v", kc.items)
	}
	if token, err := vault.Load(); err != nil || token != "rxs_1.secret" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if err := vault.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(kc.items) != 0 {
		t.Fatalf("Keychain after Clear = %v", kc.items)
	}
	if token, err := vault.Load(); err != nil || token != "" {
		t.Fatalf("Load after Clear = %q, %v", token, err)
	}
}

func TestKeychainMigratesTheFileOnLoad(t *testing.T) {
	dir := t.TempDir()
	if err := (Vault{Dir: dir}).Save("rxs_2.old"); err != nil {
		t.Fatal(err)
	}
	kc := newFakeKeychain()
	kc.items[Account(dir)] = "rxs_1.older" // stale item: the file is newer
	vault := Vault{Dir: dir, Keychain: kc}
	if token, err := vault.Load(); err != nil || token != "rxs_2.old" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if fileExists(t, vault) {
		t.Fatal("file kept after the move into the Keychain")
	}
	if kc.items[Account(dir)] != "rxs_2.old" {
		t.Fatalf("Keychain items = %v", kc.items)
	}
	if token, _ := vault.Load(); token != "rxs_2.old" {
		t.Fatalf("second Load = %q", token)
	}
}

func TestKeychainFailureFallsBackToTheFile(t *testing.T) {
	kc := newFakeKeychain()
	kc.fail = errors.New("trousseau verrouillé")
	vault := Vault{Dir: t.TempDir(), Keychain: kc}
	if err := vault.Save("rxs_3.secret"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(vault.Dir, FileName))
	if err != nil {
		t.Fatalf("no fallback file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
	// Still failing: the file is read and kept (not ErrUnreadable).
	if token, err := vault.Load(); err != nil || token != "rxs_3.secret" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if !fileExists(t, vault) {
		t.Fatal("file removed although the Keychain failed")
	}
	// The Keychain is back: the next Load moves the file.
	kc.fail = nil
	if token, err := vault.Load(); err != nil || token != "rxs_3.secret" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if fileExists(t, vault) || kc.items[Account(vault.Dir)] != "rxs_3.secret" {
		t.Fatalf("not moved: file=%v items=%v", fileExists(t, vault), kc.items)
	}
}

func TestKeychainLoadErrorIsNotUnreadable(t *testing.T) {
	kc := newFakeKeychain()
	kc.items[Account("x")] = "rxs_4.secret"
	kc.fail = errors.New("délai dépassé")
	vault := Vault{Dir: t.TempDir(), Keychain: kc}
	if token, err := vault.Load(); err != nil || token != "" {
		t.Fatalf("Load = %q, %v (a Keychain error must not clear the session)", token, err)
	}
}

func TestKeychainClearRemovesBothAndReportsFailures(t *testing.T) {
	dir := t.TempDir()
	if err := (Vault{Dir: dir}).Save("rxs_5.file"); err != nil {
		t.Fatal(err)
	}
	kc := newFakeKeychain()
	kc.items[Account(dir)] = "rxs_5.item"
	vault := Vault{Dir: dir, Keychain: kc}
	if err := vault.Clear(); err != nil {
		t.Fatal(err)
	}
	if fileExists(t, vault) || len(kc.items) != 0 {
		t.Fatalf("left: file=%v items=%v", fileExists(t, vault), kc.items)
	}
	kc.fail = errors.New("trousseau verrouillé")
	if err := vault.Clear(); err == nil {
		t.Fatal("Keychain delete failure must be reported")
	}
}

func TestKeychainAccountPerDataFolder(t *testing.T) {
	kc := newFakeKeychain()
	a := Vault{Dir: filepath.Join(t.TempDir(), "a"), Keychain: kc}
	b := Vault{Dir: filepath.Join(t.TempDir(), "b"), Keychain: kc}
	for _, v := range []Vault{a, b} {
		if err := os.MkdirAll(v.Dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if Account(a.Dir) == Account(b.Dir) {
		t.Fatal("two data folders share one account")
	}
	if Account(a.Dir) != Account(a.Dir+string(filepath.Separator)) {
		t.Fatal("account depends on a trailing separator")
	}
	if err := a.Save("rxs_6.a"); err != nil {
		t.Fatal(err)
	}
	if err := b.Save("rxs_7.b"); err != nil {
		t.Fatal(err)
	}
	if token, _ := a.Load(); token != "rxs_6.a" {
		t.Fatalf("a = %q", token)
	}
	if err := b.Clear(); err != nil {
		t.Fatal(err)
	}
	if token, _ := a.Load(); token != "rxs_6.a" {
		t.Fatalf("a after clearing b = %q", token)
	}
}

func TestSystemKeychainIsOffInTests(t *testing.T) {
	if kc := SystemKeychain(); kc != nil {
		t.Fatalf("SystemKeychain() = %T in a test binary: tests must never touch the real Keychain", kc)
	}
}

func TestZeroDirVaultIgnoresTheKeychain(t *testing.T) {
	kc := newFakeKeychain()
	vault := Vault{Keychain: kc}
	if err := vault.Save("x"); err == nil {
		t.Fatal("Save without a folder must fail")
	}
	if token, err := vault.Load(); err != nil || token != "" {
		t.Fatalf("Load = %q, %v", token, err)
	}
	if err := vault.Clear(); err != nil {
		t.Fatal(err)
	}
	if kc.calls != 0 {
		t.Fatalf("Keychain called %d times without a folder", kc.calls)
	}
}
