package main

import (
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/updater"
)

// Windows return codes of GetCurrentPackageFullName.
const (
	errorSuccess            = 0
	errorInsufficientBuffer = 122   // packaged: the name does not fit a zero-length buffer
	appModelErrorNoPackage  = 15700 // APPMODEL_ERROR_NO_PACKAGE: not packaged
)

// packagedFromResult interprets GetCurrentPackageFullName: the process has
// a package identity (MSIX) when the call succeeds or only lacks room for
// the name.
func packagedFromResult(code uintptr) bool {
	return code == errorSuccess || code == errorInsufficientBuffer
}

// storeIdentityName is the package identity of the Microsoft Store build
// (Partner Center); the direct-download MSIX is "Radex.PaieRH".
const storeIdentityName = "radex.ma.RadexPaieRH"

// isStorePackage reports whether a package family name ("Name_PublisherId")
// is the Microsoft Store build.
func isStorePackage(familyName string) bool {
	name, _, ok := strings.Cut(familyName, "_")
	return ok && strings.EqualFold(name, storeIdentityName)
}

// resolveLayout picks how this installation is updated. An MSIX package is
// updated by Windows App Installer: our updater must neither download nor
// swap (the package folder is read-only and owned by Windows).
func resolveLayout(packaged func() bool, platformKey string, detect func() updater.Layout) updater.Layout {
	if packaged != nil && packaged() {
		return updater.ManagedLayout(platformKey)
	}
	return detect()
}
