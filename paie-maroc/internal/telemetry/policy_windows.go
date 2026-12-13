//go:build windows

package telemetry

import "golang.org/x/sys/windows/registry"

// registryDisabled reads TelemetryDisabled (DWORD 1) under the machine
// policy key, then the pre-rename key.
func registryDisabled() bool {
	for _, path := range []string{`Software\Policies\RadexPaieRH`, `Software\Policies\PaieMaroc`} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, kind, err := key.GetIntegerValue("TelemetryDisabled")
		key.Close()
		if err == nil && kind == registry.DWORD && value == 1 {
			return true
		}
	}
	return false
}
