//go:build e2e

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/remembervault"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Test-only hooks, compiled only with `-tags e2e` (paie-maroc/e2e). They let
// the end-to-end suite run several hidden instances side by side, answer file
// dialogs without a human, and point the updater at a local fake server
// signed with a throwaway key. Unset variables fall back to inert values: the
// updater never reaches the real bucket from an e2e build.

const e2eNoUpdateServer = "http://127.0.0.1:9/" // discard port: always refused

func updateBaseURL() string {
	if value := strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_UPDATE_URL")); value != "" {
		return value
	}
	return e2eNoUpdateServer
}

func updatePublicKey() string { return strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_UPDATE_PUBKEY")) }

func postgresPort() int {
	port, _ := strconv.Atoi(strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_PG_PORT")))
	return port
}

func startHidden() bool { return os.Getenv("PAIEMAROC_E2E_SHOW_WINDOW") != "1" }

// userConfigDir is <PAIEMAROC_E2E_CONFIG_DIR> when set, so that the
// data-folder migration runs on a sandbox and never on the real folder.
func userConfigDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_CONFIG_DIR")); dir != "" {
		return dir, nil
	}
	return os.UserConfigDir()
}

// migrationAllowed: e2e builds carry a release version, so they migrate only
// a sandbox config dir, never the real <config>/PaieMaroc.
func migrationAllowed() bool { return strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_CONFIG_DIR")) != "" }

// e2eDialogAnswer pops <PAIEMAROC_E2E_DIALOG_DIR>/<name> (one path written by
// the test before calling a binding). Missing file = no prepared answer.
func e2eDialogAnswer(name string) (string, bool) {
	dir := os.Getenv("PAIEMAROC_E2E_DIALOG_DIR")
	if dir == "" {
		return "", false
	}
	file := filepath.Join(dir, name)
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	_ = os.Remove(file)
	return strings.TrimSpace(string(data)), true
}

// saveFileDialog answers with the prepared path, else <dialog dir>/<default
// file name>; without a dialog dir it behaves like a cancelled dialog.
// e2eNativeDialogs: the native smoke (e2e/native) wants the real AppKit /
// Win32 sheets, so PAIEMAROC_E2E_NATIVE_DIALOGS=1 bypasses the scripted answers.
func e2eNativeDialogs() bool { return os.Getenv("PAIEMAROC_E2E_NATIVE_DIALOGS") == "1" }

func saveFileDialog(ctx context.Context, options runtime.SaveDialogOptions) (string, error) {
	if e2eNativeDialogs() {
		return runtime.SaveFileDialog(ctx, options)
	}
	if path, ok := e2eDialogAnswer("next-save"); ok {
		return path, nil
	}
	dir := os.Getenv("PAIEMAROC_E2E_DIALOG_DIR")
	if dir == "" || options.DefaultFilename == "" {
		return "", nil
	}
	return filepath.Join(dir, filepath.Base(options.DefaultFilename)), nil
}

// openFileDialog answers with the prepared path, else cancels.
func openFileDialog(ctx context.Context, options runtime.OpenDialogOptions) (string, error) {
	if e2eNativeDialogs() {
		return runtime.OpenFileDialog(ctx, options)
	}
	path, _ := e2eDialogAnswer("next-open")
	return path, nil
}

// openMultipleFilesDialog answers with the prepared paths (one per line of
// next-open), else cancels.
func openMultipleFilesDialog(ctx context.Context, options runtime.OpenDialogOptions) ([]string, error) {
	if e2eNativeDialogs() {
		return runtime.OpenMultipleFilesDialog(ctx, options)
	}
	answer, ok := e2eDialogAnswer("next-open")
	if !ok {
		return nil, nil
	}
	var paths []string
	for _, line := range strings.Split(answer, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			paths = append(paths, line)
		}
	}
	return paths, nil
}

// discoverScanOverride reads PAIEMAROC_E2E_DISCOVER_HOSTS ("127.0.0.1:4370",
// comma-separated, one port for all): the pointeuse search then tries only
// these addresses (a fake terminal served by the spec) instead of the /24.
func discoverScanOverride() (hosts []string, port int, ok bool) {
	value := strings.TrimSpace(os.Getenv("PAIEMAROC_E2E_DISCOVER_HOSTS"))
	if value == "" {
		return nil, 0, false
	}
	for _, item := range strings.Split(value, ",") {
		host, portText, err := net.SplitHostPort(strings.TrimSpace(item))
		if err != nil {
			continue
		}
		if parsed, err := strconv.Atoi(portText); err == nil && parsed > 0 {
			port = parsed
			hosts = append(hosts, host)
		}
	}
	return hosts, port, len(hosts) > 0
}

// rememberKeychain: e2e instances never touch the Keychain (file only).
func rememberKeychain() remembervault.Keychain { return nil }
