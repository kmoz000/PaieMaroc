//go:build !e2e

package main

import (
	"context"
	"os"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/remembervault"
	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Production hooks. The end-to-end suite (paie-maroc/e2e) builds with the
// "e2e" tag, which swaps these for e2e_hooks_on.go; release builds never
// contain the overrides.

func updateBaseURL() string   { return updater.DefaultBaseURL }
func updatePublicKey() string { return updater.PublicKey }

// postgresPort 0 keeps pgserver.DefaultPort.
func postgresPort() int { return 0 }

func startHidden() bool { return false }

// userConfigDir is where the per-user data folder lives.
func userConfigDir() (string, error) { return os.UserConfigDir() }

// migrationAllowed: release builds migrate the pre-rename data folder;
// development builds (wails dev, go test) never do.
func migrationAllowed() bool { return version != updater.DevVersion }

func saveFileDialog(ctx context.Context, options runtime.SaveDialogOptions) (string, error) {
	return runtime.SaveFileDialog(ctx, options)
}

func openFileDialog(ctx context.Context, options runtime.OpenDialogOptions) (string, error) {
	return runtime.OpenFileDialog(ctx, options)
}

func openMultipleFilesDialog(ctx context.Context, options runtime.OpenDialogOptions) ([]string, error) {
	return runtime.OpenMultipleFilesDialog(ctx, options)
}

// discoverScanOverride: release builds always scan the local /24 networks.
func discoverScanOverride() (hosts []string, port int, ok bool) { return nil, 0, false }

// rememberKeychain keeps « Rester connecté » in the macOS login Keychain
// (nil elsewhere). A sandbox data folder (RADEXPAIERH_DATA_DIR) stays on the
// file, so test and demo folders never add Keychain items.
func rememberKeychain() remembervault.Keychain {
	if dataDirOverride() != "" {
		return nil
	}
	return remembervault.SystemKeychain()
}
