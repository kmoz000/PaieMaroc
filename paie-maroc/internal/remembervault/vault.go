// Package remembervault keeps the « Rester connecté » token of this device.
//
// The token lives in one file of the data folder, mode 0600 inside the 0700
// folder. On Windows the content is sealed with DPAPI (CurrentUser scope), so
// a copy of the file is useless on another account or machine. On macOS and
// Linux it is the plain token, readable only by the user account (no Keychain
// binding: see the trade-off in the feature notes). The database only stores
// a hash, so the file alone never reveals a password.
package remembervault

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FileName is the token file inside the data folder.
const FileName = "remembered-session"

// Vault is the token file of one data folder. The zero value (no folder) keeps
// nothing: Load finds no token, Save refuses.
type Vault struct {
	Dir string
}

func (vault Vault) path() string { return filepath.Join(vault.Dir, FileName) }

// Load returns the stored token, "" when there is none.
func (vault Vault) Load() (string, error) {
	if vault.Dir == "" {
		return "", nil
	}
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

// Save replaces the token (temporary file then rename, mode 0600).
func (vault Vault) Save(token string) error {
	if vault.Dir == "" {
		return errors.New("session mémorisée: dossier de données inconnu")
	}
	if token == "" {
		return errors.New("session mémorisée: jeton vide")
	}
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

// Clear removes the token (no error when there is none).
func (vault Vault) Clear() error {
	if vault.Dir == "" {
		return nil
	}
	if err := os.Remove(vault.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("suppression de la session mémorisée: %w", err)
	}
	return nil
}
