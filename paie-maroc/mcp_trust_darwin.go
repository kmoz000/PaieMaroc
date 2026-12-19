//go:build darwin

package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func loginKeychain() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db"), nil
}

// Install trusts the CA for TLS in the user's login keychain (macOS asks
// for the user's password or Touch ID).
func (systemTrustStore) Install(ctx context.Context, caPath string, _ *x509.Certificate) error {
	keychain, err := loginKeychain()
	if err != nil {
		return err
	}
	if out, err := runCommand(ctx, "/usr/bin/security", "add-trusted-cert", "-r", "trustRoot", "-p", "ssl", "-k", keychain, caPath); err != nil {
		return fmt.Errorf("confiance refusée ou annulée (%s)", strings.TrimSpace(out))
	}
	return nil
}

// Remove drops the trust setting, then the certificate itself, by its thumbprint.
func (systemTrustStore) Remove(ctx context.Context, caPath string, ca *x509.Certificate) error {
	keychain, err := loginKeychain()
	if err != nil {
		return err
	}
	if out, err := runCommand(ctx, "/usr/bin/security", "remove-trusted-cert", caPath); err != nil && !strings.Contains(out, "could not be found") {
		return fmt.Errorf("retrait refusé ou annulé (%s)", strings.TrimSpace(out))
	}
	if ca != nil {
		_, _ = runCommand(ctx, "/usr/bin/security", "delete-certificate", "-Z", certThumbprint(ca), keychain)
	}
	return nil
}
