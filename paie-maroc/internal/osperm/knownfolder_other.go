//go:build !windows

package osperm

// knownFolderPath has no equivalent outside Windows: folders live under $HOME.
func knownFolderPath(string) string { return "" }
