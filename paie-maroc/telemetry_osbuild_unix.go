//go:build darwin || linux

package main

import (
	"regexp"

	"golang.org/x/sys/unix"
)

var reOSBuild = regexp.MustCompile(`[^0-9A-Za-z._-]`)

// osBuild is the kernel release (Darwin 24.1.0, Linux 6.8.0-45-generic).
func osBuild() string {
	var uts unix.Utsname
	if err := unix.Uname(&uts); err != nil {
		return ""
	}
	release := reOSBuild.ReplaceAllString(unix.ByteSliceToString(uts.Release[:]), "")
	if len(release) > 40 {
		release = release[:40]
	}
	return release
}
