// Package remembervault keeps the « Rester connecté » token of this device.
//
// On macOS the token is a generic password of the login Keychain (service
// KeychainService, account = a hash of the data folder, so two data folders
// never share it). Elsewhere, and on macOS when the Keychain cannot be used
// (locked, headless, no cgo), it lives in one file of the data folder, mode
// 0600 inside the 0700 folder. On Windows the content is sealed with DPAPI
// (CurrentUser scope), so a copy of the file is useless on another account or
// machine. The database only stores a hash, so the token alone never reveals
// a password.
package remembervault

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// FileName is the token file inside the data folder.
const FileName = "remembered-session"

// KeychainService is the service of the macOS Keychain item.
const KeychainService = "ma.radex.paie.remember"

// Keychain is a secure store of one secret per account. The real one is
// SystemKeychain (macOS); tests use a fake. Implementations never put the
// secret in an error message.
type Keychain interface {
	// Get returns the secret, found=false when there is none.
	Get(account string) (secret string, found bool, err error)
	// Set creates or replaces the secret.
	Set(account, secret string) error
	// Delete removes the secret (no error when there is none).
	Delete(account string) error
}

// Vault is the token of one data folder. The zero value (no folder) keeps
// nothing: Load finds no token, Save refuses. Without a Keychain the token is
// the file; with one, the file is only the fallback when the Keychain fails,
// and a file found by Load is moved into the Keychain.
type Vault struct {
	Dir      string
	Keychain Keychain
}

func (vault Vault) path() string { return filepath.Join(vault.Dir, FileName) }

// Account is the Keychain account of a data folder: a hash of its path, so
// the item never shows the folder and two folders never collide.
func Account(dir string) string {
	clean := filepath.Clean(dir)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	sum := sha256.Sum256([]byte(strings.ToLower(clean)))
	return hex.EncodeToString(sum[:16])
}

var fallbackLogged sync.Once

// logFallback reports once per process that the file replaces the Keychain.
// err never carries the token (see Keychain).
func logFallback(err error) {
	fallbackLogged.Do(func() {
		log.Printf("rester connecté: trousseau indisponible (%v), fichier 0600 utilisé", err)
	})
}

// Load returns the stored token, "" when there is none. A Keychain failure is
// not ErrUnreadable (the caller would clear the token): it reads the file.
func (vault Vault) Load() (string, error) {
	if vault.Dir == "" {
		return "", nil
	}
	token, err := vault.loadFile()
	if vault.Keychain == nil || err != nil {
		return token, err
	}
	account := Account(vault.Dir)
	if token != "" {
		// The file is newer than any Keychain item (it is only written when
		// the Keychain failed, and a Keychain save removes it): move it.
		if setErr := vault.Keychain.Set(account, token); setErr != nil {
			logFallback(setErr)
			return token, nil
		}
		if rmErr := os.Remove(vault.path()); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
			log.Printf("rester connecté: ancien fichier non supprimé après passage au trousseau: %v", rmErr)
		}
		return token, nil
	}
	secret, found, getErr := vault.Keychain.Get(account)
	if getErr != nil {
		logFallback(getErr)
		return "", nil
	}
	if !found {
		return "", nil
	}
	return strings.TrimSpace(secret), nil
}

func (vault Vault) loadFile() (string, error) {
	sealed, err := os.ReadFile(vault.path())
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("lecture de la session mémorisée: %w", err)
	}
	plain, err := unprotect(sealed)
	if err != nil {
		// Unreadable (other account, corrupted): the caller clears it.
		return "", ErrUnreadable
	}
	return strings.TrimSpace(string(plain)), nil
}

// ErrUnreadable means the file exists but cannot be opened by this account.
var ErrUnreadable = errors.New("session mémorisée illisible")

// Save replaces the token: in the Keychain when there is one and it works,
// else in the file (temporary file then rename, mode 0600).
func (vault Vault) Save(token string) error {
	if vault.Dir == "" {
		return errors.New("session mémorisée: dossier de données inconnu")
	}
	if token == "" {
		return errors.New("session mémorisée: jeton vide")
	}
	if vault.Keychain != nil {
		err := vault.Keychain.Set(Account(vault.Dir), token)
		if err == nil {
			// A fallback file from an earlier failure would win on Load: when
			// it cannot be removed, it gets the new token too.
			if rmErr := os.Remove(vault.path()); rmErr != nil && !errors.Is(rmErr, fs.ErrNotExist) {
				return vault.saveFile(token)
			}
			return nil
		}
		logFallback(err)
	}
	return vault.saveFile(token)
}

func (vault Vault) saveFile(token string) error {
	sealed, err := protect([]byte(token))
	if err != nil {
		return fmt.Errorf("protection de la session mémorisée: %w", err)
	}
	tmp, err := os.CreateTemp(vault.Dir, FileName+".*.tmp")
	if err != nil {
		return fmt.Errorf("session mémorisée: %w", err)
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return fmt.Errorf("session mémorisée: %w", err)
	}
	if _, err := tmp.Write(sealed); err != nil {
		tmp.Close()
		return fmt.Errorf("session mémorisée: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("session mémorisée: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("session mémorisée: %w", err)
	}
	if err := os.Rename(name, vault.path()); err != nil {
		return fmt.Errorf("session mémorisée: %w", err)
	}
	return nil
}

// Clear removes the token from the file and the Keychain (no error when there
// is none).
func (vault Vault) Clear() error {
	if vault.Dir == "" {
		return nil
	}
	var errs []error
	if err := os.Remove(vault.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, fmt.Errorf("suppression de la session mémorisée: %w", err))
	}
	if vault.Keychain != nil {
		if err := vault.Keychain.Delete(Account(vault.Dir)); err != nil {
			errs = append(errs, fmt.Errorf("suppression de la session mémorisée du trousseau: %w", err))
		}
	}
	return errors.Join(errs...)
}
