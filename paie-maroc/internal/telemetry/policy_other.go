//go:build !windows

package telemetry

// registryDisabled: Group Policy exists on Windows only.
func registryDisabled() bool { return false }
