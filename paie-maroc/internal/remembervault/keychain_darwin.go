//go:build darwin && cgo

package remembervault

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <stdlib.h>
#include <Security/Security.h>

// rv_default_path writes the path of the user's default keychain. Reads
// preferences only: never shows a dialog.
static int rv_default_path(char *buf, UInt32 size) {
	SecKeychainRef kc = NULL;
	if (SecKeychainCopyDefault(&kc) != errSecSuccess || kc == NULL) return -1;
	UInt32 len = size;
	OSStatus st = SecKeychainGetPath(kc, &len, buf);
	CFRelease(kc);
	return st == errSecSuccess ? (int)len : -1;
}

// rv_unlocked: 1 unlocked, 0 locked, -1 unknown. A status read: never
// unlocks, never shows a dialog.
static int rv_unlocked(const char *path) {
	SecKeychainRef kc = NULL;
	if (SecKeychainOpen(path, &kc) != errSecSuccess || kc == NULL) return -1;
	SecKeychainStatus status = 0;
	OSStatus st = SecKeychainGetStatus(kc, &status);
	CFRelease(kc);
	if (st != errSecSuccess) return -1;
	return (status & kSecUnlockStateStatus) ? 1 : 0;
}
*/
import "C"

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// securityTool is the macOS Keychain CLI (absolute: never looked up in PATH).
const securityTool = "/usr/bin/security"

// securityTimeout bounds every call: a stuck tool means the file fallback.
const securityTimeout = 5 * time.Second

// securityNotFound is exit code 44 of /usr/bin/security (errSecItemNotFound).
const securityNotFound = 44

var (
	errKeychainLocked  = errors.New("trousseau verrouillé")
	errKeychainUnknown = errors.New("trousseau introuvable")
	errKeychainVerify  = errors.New("relecture du trousseau différente")
	errTokenCharset    = errors.New("jeton hors alphabet attendu")
	// The token goes through the `security -i` command line parser: only
	// characters that need no escaping inside double quotes.
	tokenCharset = regexp.MustCompile(`^[A-Za-z0-9._=+/-]{1,512}$`)
	pathCharset  = regexp.MustCompile(`^/[A-Za-z0-9._/ +@-]+$`)
)

// SystemKeychain is the login Keychain through /usr/bin/security, or nil
// (file only) inside a test binary: tests never touch the real Keychain.
func SystemKeychain() Keychain {
	if testing.Testing() {
		return nil
	}
	return SecurityCLI{Service: KeychainService}
}

// SecurityCLI stores generic passwords with /usr/bin/security. Every call
// names the keychain file explicitly (KeychainPath, else the user's default
// keychain) and first checks that it is unlocked: a locked keychain is an
// error, never an unlock dialog. The token never appears on a command line
// (it goes through stdin) nor in an error.
type SecurityCLI struct {
	Service string
	// KeychainPath is an absolute keychain file; "" means the default
	// keychain of the user (the login keychain).
	KeychainPath string
}

func (cli SecurityCLI) keychain() (string, error) {
	path := cli.KeychainPath
	if path == "" {
		buf := make([]byte, 4096)
		n := C.rv_default_path((*C.char)(unsafe.Pointer(&buf[0])), C.UInt32(len(buf)))
		if n <= 0 {
			return "", errKeychainUnknown
		}
		path = string(buf[:int(n)])
	}
	if !filepath.IsAbs(path) || !pathCharset.MatchString(path) {
		return "", errKeychainUnknown
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	switch C.rv_unlocked(cpath) {
	case 1:
		return path, nil
	case 0:
		return "", errKeychainLocked
	default:
		return "", errKeychainUnknown
	}
}

// run executes security with no terminal input except stdin, bounded in
// time. Errors carry the exit code only (stderr may echo arguments).
func (cli SecurityCLI) run(stdin string, args ...string) (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), securityTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, securityTool, args...)
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", -1, fmt.Errorf("security %s: délai dépassé", args[0])
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return "", exit.ExitCode(), fmt.Errorf("security %s: code %d", args[0], exit.ExitCode())
	}
	if err != nil {
		return "", -1, fmt.Errorf("security %s: lancement impossible", args[0])
	}
	return out.String(), 0, nil
}

func (cli SecurityCLI) Get(account string) (string, bool, error) {
	path, err := cli.keychain()
	if err != nil {
		return "", false, err
	}
	out, code, err := cli.run("", "find-generic-password", "-s", cli.Service, "-a", account, "-w", path)
	if code == securityNotFound {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return strings.TrimRight(out, "\r\n"), true, nil
}

func (cli SecurityCLI) Set(account, secret string) error {
	if !tokenCharset.MatchString(secret) {
		return errTokenCharset
	}
	path, err := cli.keychain()
	if err != nil {
		return err
	}
	// Interactive mode reads the command from stdin, so the token is not in
	// the process arguments (visible to `ps`). Its exit status says nothing
	// about the command: the item is read back below.
	line := fmt.Sprintf("add-generic-password -U -s %q -a %q -w \"%s\" \"%s\"\n", cli.Service, account, secret, path)
	if _, _, err := cli.run(line, "-i"); err != nil {
		return err
	}
	got, found, err := cli.Get(account)
	if err != nil {
		return err
	}
	if !found || got != secret {
		return errKeychainVerify
	}
	return nil
}

func (cli SecurityCLI) Delete(account string) error {
	path, err := cli.keychain()
	if err != nil {
		return err
	}
	_, code, err := cli.run("", "delete-generic-password", "-s", cli.Service, "-a", account, path)
	if code == securityNotFound {
		return nil
	}
	return err
}
