package updater

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Silent updates: a downloaded and verified update is installed at the next
// start without the "Mise à jour prête — redémarrer" banner. The swap itself
// is unchanged (Bootstrap always applies a staged update at startup, with
// the same verification, backup and rollback); only the prompt goes away.

// PolicySource is one IT override of the silent-update preference.
type PolicySource struct {
	// Name is shown in the interface ("stratégie machine", …).
	Name string
	// Read returns the forced value and whether this source sets one.
	Read func() (on bool, set bool)
}

// SilentSetting is the effective silent-update setting.
type SilentSetting struct {
	Enabled bool
	// Policy names the source that forces the value; "" = user choice.
	Policy string
}

// ResolveSilent applies the first source that sets a value, in order, and
// falls back to the user's preference.
func ResolveSilent(preference bool, sources []PolicySource) SilentSetting {
	for _, source := range sources {
		if source.Read == nil {
			continue
		}
		if on, set := source.Read(); set {
			return SilentSetting{Enabled: on, Policy: source.Name}
		}
	}
	return SilentSetting{Enabled: preference}
}

// SilentPolicyEnv forces silent updates on ("1") or off ("0"); meant for
// tests and scripted environments. Registry policies take precedence.
// LegacySilentPolicyEnv, the pre-rename name, is still honoured.
const (
	SilentPolicyEnv       = "RADEXPAIERH_SILENT_UPDATES"
	LegacySilentPolicyEnv = "PAIEMAROC_SILENT_UPDATES"
)

// ParsePolicyFlag reads a "1"/"0" policy value; anything else is unset.
func ParsePolicyFlag(value string) (on bool, set bool) {
	switch strings.TrimSpace(value) {
	case "1":
		return true, true
	case "0":
		return false, true
	}
	return false, false
}

// EnvPolicy reads SilentPolicyEnv.
func EnvPolicy() PolicySource {
	return PolicySource{Name: "variable " + SilentPolicyEnv, Read: func() (bool, bool) {
		if on, set := ParsePolicyFlag(os.Getenv(SilentPolicyEnv)); set {
			return on, set
		}
		return ParsePolicyFlag(os.Getenv(LegacySilentPolicyEnv))
	}}
}

// DefaultPolicySources lists the IT overrides in precedence order: on
// Windows HKLM then HKCU (Software\Policies\RadexPaieRH, else the pre-rename
// Software\Policies\PaieMaroc; DWORD SilentUpdates),
// then the environment variable.
func DefaultPolicySources() []PolicySource {
	return append(registryPolicies(), EnvPolicy())
}

// Preferences are the user's updater choices, in <data dir>/updates/
// preferences.json, separate from state.json so that the lifecycle state
// machine (and older releases rewriting it after a rollback) never loses them.
type Preferences struct {
	SilentUpdates bool `json:"silentUpdates"`
}

const preferencesFile = "preferences.json"

// LoadPreferences reads dir/preferences.json; missing or corrupt = defaults.
func LoadPreferences(dir string) Preferences {
	var prefs Preferences
	data, err := os.ReadFile(filepath.Join(dir, preferencesFile))
	if err != nil || json.Unmarshal(data, &prefs) != nil {
		return Preferences{}
	}
	return prefs
}

// SavePreferences writes dir/preferences.json atomically.
func SavePreferences(dir string, prefs Preferences) error {
	if dir == "" {
		return errors.New("dossier des mises à jour introuvable")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "preferences-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), filepath.Join(dir, preferencesFile))
}
