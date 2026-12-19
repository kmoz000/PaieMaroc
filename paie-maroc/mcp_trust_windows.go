//go:build windows

package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
)

// Install adds the CA to CurrentUser\Root (Windows shows its own warning).
func (systemTrustStore) Install(ctx context.Context, caPath string, _ *x509.Certificate) error {
	if out, err := runCommand(ctx, "certutil.exe", "-user", "-addstore", "Root", caPath); err != nil {
		return fmt.Errorf("confiance refusée ou annulée (%s)", strings.TrimSpace(out))
	}
	return nil
}

// Remove deletes the CA from CurrentUser\Root by its thumbprint.
func (systemTrustStore) Remove(ctx context.Context, _ string, ca *x509.Certificate) error {
	if ca == nil {
		return nil
	}
	if out, err := runCommand(ctx, "certutil.exe", "-user", "-delstore", "Root", certThumbprint(ca)); err != nil {
		return fmt.Errorf("retrait refusé ou annulé (%s)", strings.TrimSpace(out))
	}
	return nil
}
