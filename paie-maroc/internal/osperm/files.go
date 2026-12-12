package osperm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// CheckFiles covers write access to the user folders where payslips, HR
// documents, exports and backups are saved (Documents, Desktop, Downloads).
const CheckFiles = "files"

// macFilesAndFoldersURL opens System Settings ▸ Privacy & Security ▸ Files and Folders.
const macFilesAndFoldersURL = "x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders"

// Folder is a user folder probed by the files check.
type Folder struct {
	Name string // French display name ("Documents", "Bureau", ...)
	Path string
}

// IsPermissionError reports whether err is an OS access denial (EPERM, EACCES,
// fs.ErrPermission), e.g. a macOS privacy (TCC) refusal or Windows Controlled
// Folder Access. Callers use it to point the user to « Paramètres › Autorisations système ».
func IsPermissionError(err error) bool {
	return err != nil && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES))
}

// ProbeWrite creates and deletes a temporary file in dir. On macOS the first
// access to a protected folder triggers the TCC prompt.
func ProbeWrite(dir string) error {
	file, err := os.CreateTemp(dir, ".radexpaierh-write-test-*")
	if err != nil {
		return err
	}
	name := file.Name()
	closeErr := file.Close()
	removeErr := os.Remove(name)
	return errors.Join(closeErr, removeErr)
}

// homeFolders lists Documents, Desktop and Downloads; known (may be nil)
// resolves redirected folders (Windows known folders), home is the fallback.
func homeFolders(home string, known func(name string) string) []Folder {
	specs := []struct{ name, dir string }{{"Documents", "Documents"}, {"Bureau", "Desktop"}, {"Téléchargements", "Downloads"}}
	folders := make([]Folder, 0, len(specs))
	for _, spec := range specs {
		path := ""
		if known != nil {
			path = known(spec.dir)
		}
		if path == "" && home != "" {
			path = filepath.Join(home, spec.dir)
		}
		if path != "" {
			folders = append(folders, Folder{Name: spec.name, Path: path})
		}
	}
	return folders
}

// probeFolders returns the names of folders that exist but are not writable
// (with their errors) and how many folders were actually checked. A missing
// folder is skipped. Nil UserFolders/ProbeWrite means "probe nothing": tests
// and e2e builds never touch the real home folders.
func (system *System) probeFolders() (blocked []string, errs []error, checked int) {
	if system.UserFolders == nil || system.ProbeWrite == nil {
		return nil, nil, 0
	}
	for _, folder := range system.UserFolders() {
		err := system.ProbeWrite(folder.Path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		checked++
		if err != nil {
			blocked = append(blocked, folder.Name)
			errs = append(errs, err)
		}
	}
	return blocked, errs, checked
}

func (system *System) filesCheck(ctx context.Context, options Options) Check {
	if options.OS == "windows" {
		return system.windowsFiles(ctx, options)
	}
	check := Check{ID: CheckFiles, Label: "Dossiers Documents, Bureau, Téléchargements (PDF, exports, sauvegardes)"}
	if options.OS == "darwin" && !options.ProbeFiles {
		// Writing to Documents/Desktop/Downloads shows macOS privacy prompts:
		// on page load only report the last explicit check.
		return passiveMacFiles(check, options.DataDir)
	}
	defer func() {
		if options.OS == "darwin" {
			storeFilesResult(options.DataDir, check)
		}
	}()
	blocked, errs, checked := system.probeFolders()
	switch {
	case len(blocked) > 0:
		check.Status, check.CanRequest = StatusMissing, options.OS == "darwin"
		if options.OS == "darwin" {
			check.ActionLabel = "Autoriser"
			check.Detail = "macOS bloque l'écriture dans : " + strings.Join(blocked, ", ") +
				". Autorisez Radex Paie & RH dans Réglages ▸ Confidentialité et sécurité ▸ Fichiers et dossiers."
		} else {
			check.Detail = fmt.Sprintf("Écriture impossible dans : %s (%v).", strings.Join(blocked, ", "), errors.Join(errs...))
		}
	case checked == 0:
		check.Status, check.Detail = StatusUnknown, "Aucun dossier utilisateur à vérifier."
	default:
		check.Status, check.Detail = StatusOK, "Enregistrement des bulletins, documents RH, exports et sauvegardes autorisé."
	}
	return check
}

// filesCacheName keeps the last explicit macOS folder check in the data dir.
const filesCacheName = "osperm-files.json"

type filesResult struct {
	Status    string    `json:"status"`
	Detail    string    `json:"detail"`
	CheckedAt time.Time `json:"checkedAt"`
}

func storeFilesResult(dataDir string, check Check) {
	if strings.TrimSpace(dataDir) == "" || check.Status == StatusUnknown {
		return
	}
	data, err := json.Marshal(filesResult{Status: check.Status, Detail: check.Detail, CheckedAt: time.Now()})
	if err == nil {
		_ = os.WriteFile(filepath.Join(dataDir, filesCacheName), data, 0o600)
	}
}

func passiveMacFiles(check Check, dataDir string) Check {
	check.CanRequest, check.ActionLabel = true, "Vérifier / Autoriser"
	var last filesResult
	data, err := os.ReadFile(filepath.Join(dataDir, filesCacheName))
	if err != nil || json.Unmarshal(data, &last) != nil || (last.Status != StatusOK && last.Status != StatusMissing) {
		check.Status = StatusUnchecked
		check.Detail = "Non vérifié : l'accès n'est testé qu'à votre demande, car macOS affiche alors sa demande d'autorisation."
		return check
	}
	check.Status = last.Status
	check.Detail = fmt.Sprintf("%s (vérifié le %s)", last.Detail, last.CheckedAt.Local().Format("02/01/2006 à 15:04"))
	if last.Status == StatusOK {
		check.CanRequest, check.ActionLabel = true, "Vérifier à nouveau"
	} else {
		check.ActionLabel = "Autoriser"
	}
	return check
}

func (system *System) requestMacFiles(ctx context.Context, options Options) error {
	// Touching the folders triggers the TCC prompt; open System Settings only if still denied.
	options.ProbeFiles = true
	if system.filesCheck(ctx, options).Status != StatusMissing {
		return nil
	}
	_, err := system.Run(ctx, "open", macFilesAndFoldersURL)
	return err
}

// ControlledFolderAccessQuery prints "<mode>|<allowed app>|<allowed app>..." from Get-MpPreference.
const ControlledFolderAccessQuery = "$p = Get-MpPreference; '' + [int]$p.EnableControlledFolderAccess + '|' + ($p.ControlledFolderAccessAllowedApplications -join '|')"

// ParseControlledFolderAccess reads ControlledFolderAccessQuery output. Only
// mode 1 blocks writes (2 = audit, 3/4 = disk modification only).
func ParseControlledFolderAccess(out, executable string) (enabled, allowed bool) {
	parts := strings.Split(strings.TrimSpace(out), "|")
	enabled = strings.TrimSpace(parts[0]) == "1"
	want := filepath.Clean(strings.TrimSpace(executable))
	for _, app := range parts[1:] {
		if app = strings.TrimSpace(app); app != "" && strings.EqualFold(filepath.Clean(app), want) {
			allowed = true
		}
	}
	return enabled, allowed
}

// ControlledFolderAccessCommand is the PowerShell command allowing executable
// through Defender Controlled Folder Access.
func ControlledFolderAccessCommand(executable string) string {
	return "Add-MpPreference -ControlledFolderAccessAllowedApplications '" + strings.ReplaceAll(executable, "'", "''") + "'"
}

// elevatedPowerShellCommand runs a PowerShell command in an elevated
// powershell.exe through a UAC prompt.
func elevatedPowerShellCommand(command string) string {
	return "Start-Process -FilePath powershell -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile -NonInteractive -Command " +
		strings.ReplaceAll(command, "'", "''") + "'"
}

func (system *System) windowsFiles(ctx context.Context, options Options) Check {
	check := Check{ID: CheckFiles, Label: "Dossiers Documents, Bureau, Téléchargements (PDF, exports, sauvegardes)", ActionLabel: "Autoriser (UAC)", CanRequest: true}
	out, err := system.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", ControlledFolderAccessQuery)
	if err == nil {
		if enabled, allowed := ParseControlledFolderAccess(out, options.Executable); enabled && !allowed {
			// No write probe here: a blocked write would raise a Defender alert on every refresh.
			check.Status = StatusMissing
			check.Detail = "L'accès contrôlé aux dossiers (Microsoft Defender) bloque Radex Paie & RH dans Documents, Bureau et Téléchargements. Autorisez l'application."
			return check
		}
	}
	blocked, errs, checked := system.probeFolders()
	switch {
	case len(blocked) > 0:
		check.Status = StatusMissing
		check.Detail = fmt.Sprintf("Écriture impossible dans : %s (%v). Vérifiez l'antivirus (accès contrôlé aux dossiers).", strings.Join(blocked, ", "), errors.Join(errs...))
	case checked == 0:
		check.Status, check.Detail, check.CanRequest = StatusUnknown, "Aucun dossier utilisateur à vérifier.", false
	default:
		check.Status, check.Detail, check.CanRequest = StatusOK, "Enregistrement des bulletins, documents RH, exports et sauvegardes autorisé.", false
	}
	return check
}

func (system *System) requestWindowsFiles(ctx context.Context, options Options) error {
	if strings.TrimSpace(options.Executable) == "" {
		return errors.New("chemin de l'application inconnu")
	}
	if _, err := system.Run(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command",
		elevatedPowerShellCommand(ControlledFolderAccessCommand(options.Executable))); err != nil {
		return fmt.Errorf("autorisation de l'accès contrôlé aux dossiers refusée ou annulée : %w", err)
	}
	return nil
}
