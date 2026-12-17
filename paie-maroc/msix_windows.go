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

var procGetCurrentPackageFamilyName = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFamilyName")

// packageFamilyName is the running package's family name ("Name_PublisherId"),
// or "" when the process has no package identity.
func packageFamilyName() string {
	if procGetCurrentPackageFamilyName.Find() != nil {
		return ""
	}
	var length uint32
	procGetCurrentPackageFamilyName.Call(uintptr(unsafe.Pointer(&length)), 0)
	if length == 0 || length > 256 {
		return ""
	}
	buf := make([]uint16, length)
	code, _, _ := procGetCurrentPackageFamilyName.Call(uintptr(unsafe.Pointer(&length)), uintptr(unsafe.Pointer(&buf[0])))
	if code != errorSuccess {
		return ""
	}
	return windows.UTF16ToString(buf)
}
