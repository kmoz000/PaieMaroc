//go:build windows

package osperm

import "golang.org/x/sys/windows"

// knownFolderPath resolves redirected user folders (e.g. OneDrive Documents).
func knownFolderPath(name string) string {
	ids := map[string]*windows.KNOWNFOLDERID{
		"Documents": windows.FOLDERID_Documents,
		"Desktop":   windows.FOLDERID_Desktop,
		"Downloads": windows.FOLDERID_Downloads,
	}
	id, ok := ids[name]
	if !ok {
		return ""
	}
	path, err := windows.KnownFolderPath(id, 0)
	if err != nil {
		return ""
	}
	return path
}
