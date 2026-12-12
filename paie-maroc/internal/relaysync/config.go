package relaysync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Config is the instance's relay membership, stored in
// <data dir>/relay/identity.json with mode 0600 (directory 0700).
//
// Decision: private keys live in a file, not in PostgreSQL. The bundled
// PostgreSQL is a machine-wide service whose dumps (app backups, exports) are
// copied around; keeping the seeds out of the database means a payroll backup
// never carries the instance's relay identity or the room content keys. On
// Windows the file inherits the per-user ACL of %AppData%.
type Config struct {
	Version   int               `json:"version"`
	RelayURL  string            `json:"relayUrl"`
	Room      string            `json:"room"`
	RoomLabel string            `json:"roomLabel"`
	Salt      string            `json:"salt"`
	OwnerKid  string            `json:"ownerKid"`
	Label     string            `json:"label"`
	Seeds     IdentitySeeds     `json:"seeds"`
	Keys      map[string]string `json:"keys"` // epoch -> b64 content key
	Enabled   bool              `json:"enabled"`
	Status    string            `json:"status"` // pending, active, revoked
	Role      string            `json:"role"`
	Sites     string            `json:"sites"`
	// RekeyPending is set when a member was revoked but the new content key
	// is not published yet; the sync loop retries until it is.
	RekeyPending bool `json:"rekeyPending,omitempty"`
	// Revoked is the sticky local record of revoked members (kid -> last
	// seq they may author); a relay cannot un-revoke them.
	Revoked map[string]int64 `json:"revoked,omitempty"`
	// Policies is the sticky record of the newest verified owner policy
	// statements; a relay cannot roll them back to an older one.
	Policies map[string]Policy `json:"policies,omitempty"`
	// OwnerOnlyWindows records, from the verified statements seen, when only
	// the owner could admit; admin-issued claims dated inside are refused.
	OwnerOnlyWindows []AdmitWindow `json:"ownerOnlyWindows,omitempty"`
	// PolicyChain is the sticky copy of the verified owner policy chain
	// (PAIE-POLICY-v2): the relay must keep publishing it as a prefix of
	// what it serves, so it can neither hide nor roll back a statement
	// once seen.
	PolicyChain []PolicyStatement `json:"policyChain,omitempty"`
	// DailyBackup enables the automatic daily upload of an encrypted backup
	// (premium service; local setting, default off).
	DailyBackup bool `json:"dailyBackup,omitempty"`
	// LastBackupAt is the RFC 3339 time of the last successful upload.
	LastBackupAt string `json:"lastBackupAt,omitempty"`
}

// ConfigPath returns the identity file inside an app data directory.
func ConfigPath(dataDir string) string { return filepath.Join(dataDir, "relay", "identity.json") }

// LoadConfig reads the identity file; os.ErrNotExist when the instance never joined.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("configuration du relais illisible: %w", err)
	}
	if cfg.Version != 1 || cfg.Room == "" {
		return nil, errors.New("configuration du relais invalide")
	}
	if cfg.Keys == nil {
		cfg.Keys = map[string]string{}
	}
	return &cfg, nil
}

// SaveConfig writes the identity file atomically with owner-only permissions.
func SaveConfig(path string, cfg *Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".identity-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (cfg *Config) identity() (*Identity, error) { return IdentityFromSeeds(cfg.Seeds) }

func (cfg *Config) key(epoch int64) []byte {
	raw, err := UnB64(cfg.Keys[strconv.FormatInt(epoch, 10)])
	if err != nil || len(raw) != 32 {
		return nil
	}
	return raw
}

// maxEpoch is the highest epoch whose key this instance holds.
func (cfg *Config) maxEpoch() int64 {
	var highest int64
	for text := range cfg.Keys {
		if epoch, err := strconv.ParseInt(text, 10, 64); err == nil && epoch > highest && cfg.key(epoch) != nil {
			highest = epoch
		}
	}
	return highest
}

func (cfg *Config) setKey(epoch int64, key []byte) {
	if cfg.Keys == nil {
		cfg.Keys = map[string]string{}
	}
	cfg.Keys[strconv.FormatInt(epoch, 10)] = B64(key)
}
