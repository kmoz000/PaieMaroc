//go:build windows

package main

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// osBuild is the Windows version, e.g. "10.0.22631".
func osBuild() string {
	info := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", info.MajorVersion, info.MinorVersion, info.BuildNumber)
}
