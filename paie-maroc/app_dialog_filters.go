package main

import (
	goruntime "runtime"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// cnssPreEstablishedFilters is the file filter of the CNSS préétabli picker.
//
// Windows (IFileOpenDialog) matches each pattern as a glob, so "DS_*" also
// offers a préétabli saved without an extension. Wails v2.15 on macOS
// (WailsContext.m, USE_NEW_FILTERS) strips "*." and turns every pattern into
// a UTType by file extension: "DS_*" becomes the extension "DS_*", which
// matches nothing, so an extensionless DS_ file was greyed out. On macOS the
// picker therefore offers every file; GenerateCNSSBDS validates the content.
func cnssPreEstablishedFilters(goos string) []runtime.FileFilter {
	if goos == "darwin" {
		return nil
	}
	return []runtime.FileFilter{{DisplayName: "Préétabli CNSS (DS_* ou TXT)", Pattern: "DS_*;*.txt"}}
}

func currentCNSSPreEstablishedFilters() []runtime.FileFilter {
	return cnssPreEstablishedFilters(goruntime.GOOS)
}
