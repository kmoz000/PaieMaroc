package telemetry

import (
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/brand"
)

// EnvPolicyName disables telemetry for IT: RADEXPAIERH_TELEMETRY=0 (or the
// pre-rename PAIEMAROC_TELEMETRY=0).
const EnvPolicyName = "RADEXPAIERH_TELEMETRY"

// PolicyReason returns why an IT policy disables telemetry, or "": the
// Windows policy HKLM\Software\Policies\RadexPaieRH TelemetryDisabled=1
// (DWORD) or the environment variable.
func PolicyReason() string {
	if envDisabled(brand.Env("TELEMETRY")) {
		return "variable " + EnvPolicyName + "=0"
	}
	if registryDisabled() {
		return `stratégie HKLM\Software\Policies\RadexPaieRH TelemetryDisabled=1`
	}
	return ""
}

func envDisabled(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "0", "false", "off", "no", "non":
		return true
	}
	return false
}
