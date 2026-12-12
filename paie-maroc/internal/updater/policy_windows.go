//go:build windows

package updater

import "golang.org/x/sys/windows/registry"

// PolicyKey is the Group Policy / Intune location of the application's
// overrides; LegacyPolicyKey (pre-rename) is read when PolicyKey is absent.
const (
	PolicyKey       = `Software\Policies\RadexPaieRH`
	LegacyPolicyKey = `Software\Policies\PaieMaroc`
)

func registryPolicies() []PolicySource {
	return []PolicySource{
		{Name: "stratégie machine (HKLM)", Read: func() (bool, bool) { return readPolicyDWORD(registry.LOCAL_MACHINE) }},
		{Name: "stratégie utilisateur (HKCU)", Read: func() (bool, bool) { return readPolicyDWORD(registry.CURRENT_USER) }},
	}
}

// readPolicyDWORD reads SilentUpdates: 1 forces on, 0 forces off, a missing
// key or any other value leaves the choice to the user.
func readPolicyDWORD(root registry.Key) (bool, bool) {
	key, err := registry.OpenKey(root, PolicyKey, registry.QUERY_VALUE)
	if err != nil {
		if key, err = registry.OpenKey(root, LegacyPolicyKey, registry.QUERY_VALUE); err != nil {
			return false, false
		}
	}
	defer key.Close()
	value, kind, err := key.GetIntegerValue("SilentUpdates")
	if err != nil || kind != registry.DWORD {
		return false, false
	}
	switch value {
	case 1:
		return true, true
	case 0:
		return false, true
	}
	return false, false
}
