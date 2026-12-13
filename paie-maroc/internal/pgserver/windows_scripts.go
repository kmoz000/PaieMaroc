package pgserver

// Windows PowerShell helpers. They live in a file without build constraints
// so that their text is tested on every platform.

import (
	"encoding/base64"
	"unicode/utf16"
)

// ElevatedCommand wraps script in a UAC-elevated, hidden PowerShell and
// propagates its exit code. Only ever run from an explicit button click.
func ElevatedCommand(script string) string {
	encoded := encodePowerShell(script)
	return "$p = Start-Process -FilePath powershell.exe -Verb RunAs -Wait -PassThru -WindowStyle Hidden " +
		"-ArgumentList '-NoProfile','-NonInteractive','-EncodedCommand','" + encoded + "'; exit $p.ExitCode"
}

func encodePowerShell(script string) string {
	units := utf16.Encode([]rune(script))
	raw := make([]byte, len(units)*2)
	for i, unit := range units {
		raw[2*i], raw[2*i+1] = byte(unit), byte(unit>>8)
	}
	return base64.StdEncoding.EncodeToString(raw)
}
