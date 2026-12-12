//go:build !e2e

package osperm

import "os"

// defaultUserFolders lists the real Documents, Desktop and Downloads folders.
// The e2e build (userfolders_e2e.go) replaces it so the suite never writes
// into the real home folders nor triggers macOS privacy prompts.
func defaultUserFolders() []Folder {
	home, _ := os.UserHomeDir()
	return homeFolders(home, knownFolderPath)
}
