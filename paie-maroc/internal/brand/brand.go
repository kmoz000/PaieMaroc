// Package brand holds the product names shown to users and the names the
// application used before it was renamed, so that existing installations can
// be found and migrated.
package brand

import (
	"os"
	"strings"
)

const (
	// DisplayName is the product name shown to users.
	DisplayName = "Radex Paie & RH"
	// FileName is the name used for files, executables and identifiers.
	FileName = "RadexPaieRH"
	// Publisher is the company publishing the application.
	Publisher = "Radex"
	// Contact is the publisher's support address.
	Contact = "karim@radex.ma"

	// DataDirName is the folder under the user configuration directory.
	DataDirName = "RadexPaieRH"
	// LegacyDataDirName is the folder used before the rename (PaieMaroc).
	LegacyDataDirName = "PaieMaroc"

	// EnvPrefix is the prefix of environment overrides; LegacyEnvPrefix is
	// still accepted so existing scripts and IT policies keep working.
	EnvPrefix       = "RADEXPAIERH_"
	LegacyEnvPrefix = "PAIEMAROC_"
)

// Env returns RADEXPAIERH_<name>, or PAIEMAROC_<name> when the first is unset
// or blank, trimmed.
func Env(name string) string {
	if value := strings.TrimSpace(os.Getenv(EnvPrefix + name)); value != "" {
		return value
	}
	return strings.TrimSpace(os.Getenv(LegacyEnvPrefix + name))
}
