package updater

import (
	"os"
	"path/filepath"
	"strings"
)

// Mode says what the updater may do on this installation.
type Mode string

const (
	ModeDisabled Mode = "disabled" // dev build, no key, unknown platform
	ModeNotice   Mode = "notice"   // tell the user, never download
	ModeSwap     Mode = "swap"     // download, stage, swap on restart
	// ModeManaged: another system installs updates (MSIX package updated by
	// Windows App Installer). The updater never contacts the server.
	ModeManaged Mode = "managed"
)

// ManagedReason is shown in Paramètres when Windows updates the package.
const ManagedReason = "Mises à jour gérées par Windows (App Installer) : Radex Paie & RH est installé en paquet MSIX."

// ManagedLayout is the layout of an MSIX installation: the package folder
// is read-only and Windows App Installer applies new versions.
func ManagedLayout(platformKey string) Layout {
	return Layout{Mode: ModeManaged, Reason: ManagedReason, PlatformKey: platformKey}
}

// StoreReason is shown in Paramètres for the Microsoft Store package.
const StoreReason = "Mises à jour installées par le Microsoft Store."

// StoreLayout is the Microsoft Store MSIX: the Store updates it, under its
// own package identity. The updater never checks or points it at the
// direct-download package (signed under another identity).
func StoreLayout(platformKey string) Layout {
	return Layout{Mode: ModeManaged, Reason: StoreReason, PlatformKey: platformKey, Store: true}
}

// Layout describes the installed application.
type Layout struct {
	Mode        Mode   `json:"mode"`
	Reason      string `json:"reason,omitempty"`
	PlatformKey string `json:"platform"`
	Kind        string `json:"kind,omitempty"`
	// Target is what an update replaces: the .exe on Windows, the .app
	// bundle on macOS.
	Target string `json:"target,omitempty"`
	// Store: installed from the Microsoft Store (see StoreLayout).
	Store bool `json:"store,omitempty"`
}

// Staged, Old and Failed sit next to Target, on the same volume, so that
// the swap is a pair of renames.
func (l Layout) Staged() string { return l.Target + ".new" }
func (l Layout) Old() string    { return l.Target + ".old" }
func (l Layout) Failed() string { return l.Target + ".failed" }

// BundleRootName is the root of every macOS payload archive, whatever the
// installed bundle is called (a renamed app still updates). It is part of the
// update format: pre-rename clients hash the payload under this exact root,
// so it keeps the historical name. It is part of the
// update format: pre-rename clients hash the payload under this exact root,
// so it keeps the historical name.
const BundleRootName = "PaieMaroc.app"

// RootName is the archive root name of a bundle payload.
func (l Layout) RootName() string { return BundleRootName }

// DetectLayout inspects the running executable.
func DetectLayout(exe, goos, goarch string) Layout {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	switch {
	case goos == "windows" && goarch == "amd64":
		layout := Layout{Mode: ModeSwap, PlatformKey: PlatformWindows, Kind: KindExe, Target: exe}
		if !dirWritable(filepath.Dir(exe)) {
			layout.Mode, layout.Reason = ModeNotice, "Le dossier d'installation n'est pas modifiable : installez la nouvelle version avec l'installateur."
		}
		return layout
	case goos == "darwin":
		layout := Layout{Mode: ModeNotice, PlatformKey: PlatformMac, Kind: KindAppTar}
		bundle := filepath.Dir(filepath.Dir(filepath.Dir(exe))) // X.app/Contents/MacOS/exe
		if !strings.HasSuffix(bundle, ".app") || filepath.Base(filepath.Dir(exe)) != "MacOS" {
			layout.Reason = "Radex Paie & RH ne s'exécute pas depuis un paquet .app."
			return layout
		}
		layout.Target = bundle
		switch {
		case strings.Contains(bundle, "/AppTranslocation/"):
			layout.Reason = "macOS exécute Radex Paie & RH depuis un emplacement temporaire : déplacez l'application dans Applications puis relancez-la."
		case strings.HasPrefix(bundle, "/Volumes/"):
			layout.Reason = "Radex Paie & RH s'exécute depuis l'image disque : copiez-la dans Applications."
		case !dirWritable(filepath.Dir(bundle)):
			layout.Reason = "Le dossier de l'application n'est pas modifiable : installez la nouvelle version manuellement."
		default:
			layout.Mode = ModeSwap
		}
		return layout
	case goos == "linux" && goarch == "amd64":
		return Layout{Mode: ModeNotice, PlatformKey: PlatformLinux,
			Reason: "Installez la nouvelle version avec le paquet .deb."}
	}
	return Layout{Mode: ModeDisabled, Reason: "Plateforme sans mises à jour automatiques."}
}

func dirWritable(dir string) bool {
	file, err := os.CreateTemp(dir, ".radexpaierh-write-test-*")
	if err != nil {
		return false
	}
	name := file.Name()
	file.Close()
	return os.Remove(name) == nil
}
