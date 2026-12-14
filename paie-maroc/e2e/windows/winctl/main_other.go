//go:build !windows

// winctl only runs on Windows (see main_windows.go); this stub keeps
// `go vet ./...` and `go build ./...` working on macOS and Linux.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "winctl: Windows uniquement (GOOS=windows go build ./e2e/windows/winctl)")
	os.Exit(2)
}
