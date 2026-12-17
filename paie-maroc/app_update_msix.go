package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// appInstallerURL is the App Installer file published with every release
// (release.yml). Opening it updates the MSIX package in place and registers
// it as the package's update source, so Windows also checks it at launch.
const appInstallerURL = "https://paie-dl.radex.ma/latest/RadexPaieRH.appinstaller"

// appInstallerMaxBytes bounds the download: the real file is under 2 KB.
const appInstallerMaxBytes = 64 << 10

var windowsUpdateMu sync.Mutex

// InstallWindowsUpdate (MSIX installs only) downloads the .appinstaller file
// and opens it in Windows App Installer, which shows "Mettre à jour" and
// replaces the package; the data folders are not touched. Single-flight: a
// second click while one is running is refused.
func (app *App) InstallWindowsUpdate() error {
	if status := app.updateService().Status(); status.Mode != updater.ModeManaged || status.Store {
		return errors.New("disponible uniquement pour la version MSIX de Windows")
	}
	if goruntime.GOOS != "windows" {
		return errors.New("disponible uniquement sous Windows")
	}
	if !windowsUpdateMu.TryLock() {
		return errors.New("ouverture de l'installateur déjà en cours")
	}
	defer windowsUpdateMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "radexpaierh-appinstaller-")
	if err != nil {
		return fmt.Errorf("dossier temporaire : %w", err)
	}
	path := filepath.Join(dir, "RadexPaieRH.appinstaller")
	if err := fetchAppInstaller(ctx, http.DefaultClient, appInstallerURL, path); err != nil {
		return err
	}
	// rundll32 hands the file to its registered handler (App Installer)
	// without a console window.
	if err := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path).Start(); err != nil {
		return fmt.Errorf("ouverture de l'installateur Windows impossible : %w", err)
	}
	return nil
}

// fetchAppInstaller downloads url to path and checks it is an App Installer
// file, so an error page is never handed to the shell.
func fetchAppInstaller(ctx context.Context, client *http.Client, url, path string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("téléchargement du fichier de mise à jour impossible : %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("téléchargement du fichier de mise à jour : HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, appInstallerMaxBytes+1))
	if err != nil {
		return fmt.Errorf("téléchargement du fichier de mise à jour : %w", err)
	}
	if len(body) > appInstallerMaxBytes || !strings.Contains(string(body), "<AppInstaller") {
		return errors.New("le fichier de mise à jour reçu n'est pas un fichier App Installer")
	}
	return os.WriteFile(path, body, 0o600)
}
