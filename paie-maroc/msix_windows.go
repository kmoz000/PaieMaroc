//go:build windows

package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetCurrentPackageFullName = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")

// runningAsPackage reports whether the application runs from an MSIX package.
func runningAsPackage() bool {
	if procGetCurrentPackageFullName.Find() != nil {
		return false // Windows without package identity support
	}
	var length uint32
	code, _, _ := procGetCurrentPackageFullName.Call(uintptr(unsafe.Pointer(&length)), 0)
	return packagedFromResult(code)
}
