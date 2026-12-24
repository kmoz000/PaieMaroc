//go:build !windows && !darwin

package deviceid

import (
	"os"
	"strings"
)

func osMachineID() (string, error) {
	for _, path := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if raw, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(raw)) != "" {
			return strings.TrimSpace(string(raw)), nil
		}
	}
	return "", os.ErrNotExist
}
