//go:build e2e

package osperm

// defaultUserFolders returns nothing in e2e builds (`-tags e2e`, see
// paie-maroc/e2e/run.sh): the files check reports "unknown" and never probes
// the real Documents/Desktop/Downloads or triggers macOS privacy prompts.
func defaultUserFolders() []Folder { return nil }
