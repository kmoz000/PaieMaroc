//go:build darwin && cgo

package remembervault

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestSecurityCLIThrowawayKeychain runs /usr/bin/security for real, off by
// default (PAIEMAROC_KEYCHAIN_IT=1). It only ever uses a throwaway keychain
// under the test's temporary folder, created and unlocked with a random
// password, named explicitly in every call and deleted afterwards: never the
// login keychain, the default keychain or the search list. It never operates
// on a locked keychain (that would show an unlock dialog).
func TestSecurityCLIThrowawayKeychain(t *testing.T) {
	if os.Getenv("PAIEMAROC_KEYCHAIN_IT") != "1" {
		t.Skip("set PAIEMAROC_KEYCHAIN_IT=1 to run against a throwaway keychain")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	password := hex.EncodeToString(raw)
	path := filepath.Join(t.TempDir(), "radex-it.keychain-db")
	security := func(args ...string) {
		t.Helper()
		cmd := exec.Command(securityTool, args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("security %s: %v %s", args[0], err, out)
		}
	}
	// create-keychain also appends the new file to the user's search list:
	// put the previous list back at once, so nothing else ever sees it.
	listed, err := exec.Command(securityTool, "list-keychains", "-d", "user").Output()
	if err != nil {
		t.Fatal(err)
	}
	var previous []string
	for _, line := range strings.Split(string(listed), "\n") {
		if line = strings.Trim(strings.TrimSpace(line), `"`); line != "" {
			previous = append(previous, line)
		}
	}
	if len(previous) == 0 {
		t.Skip("empty user search list: not touching it")
	}
	security("create-keychain", "-p", password, path)
	t.Cleanup(func() { _ = exec.Command(securityTool, "delete-keychain", path).Run() })
	security(append([]string{"list-keychains", "-d", "user", "-s"}, previous...)...)
	security("unlock-keychain", "-p", password, path)

	cli := SecurityCLI{Service: KeychainService + ".test", KeychainPath: path}
	account := Account(t.TempDir())
	if _, found, err := cli.Get(account); err != nil || found {
		t.Fatalf("empty keychain: found=%v err=%v", found, err)
	}
	if err := cli.Set(account, "rxs_1.first"); err != nil {
		t.Fatal(err)
	}
	if err := cli.Set(account, "rxs_1.second-_A"); err != nil {
		t.Fatal(err)
	}
	if got, found, err := cli.Get(account); err != nil || !found || got != "rxs_1.second-_A" {
		t.Fatalf("Get = %q %v %v", got, found, err)
	}
	if err := cli.Set(account, "bad token\"; delete-keychain x"); err == nil {
		t.Fatal("token outside the charset accepted")
	}
	if err := cli.Delete(account); err != nil {
		t.Fatal(err)
	}
	if err := cli.Delete(account); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
	if _, found, _ := cli.Get(account); found {
		t.Fatal("item left after Delete")
	}
}
