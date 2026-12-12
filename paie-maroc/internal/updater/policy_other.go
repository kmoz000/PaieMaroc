//go:build !windows

package updater

// Registry policies exist only on Windows; macOS and Linux use the
// environment variable alone.
func registryPolicies() []PolicySource { return nil }
