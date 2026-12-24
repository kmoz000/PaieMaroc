package relaysync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/kmoz000/PaieMaroc/paie-maroc/internal/atomicfile"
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
	// RevokedTS is the signed time (ms) of the newest revocation held per
	// kid: a member re-authorised later (claim iat newer, V3.11) is accepted
	// again; never on an older iat. Unknown (0, records of older versions):
	// the revocation stays.
	RevokedTS map[string]int64 `json:"revokedTs,omitempty"`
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
	// Protocol is the room protocol (PROTOCOL.md "Protocol v2"): 0 or 1 for
	// v1 rooms (identity files written before v2 carry none), 2 for v2 rooms.
	// It is pinned locally: a relay announcing another protocol is refused.
	Protocol int `json:"protocol,omitempty"`
	// Kind is the installation kind of this member in a v2 room (main,
	// clone, branch).
	Kind string `json:"kind,omitempty"`
	// Limits are the room limits last read from /state (v2 rooms).
	Limits *RoomLimits `json:"limits,omitempty"`
	// Backfill is set when this member's claim gained sites (regrant): the
	// chain is replayed from the start once the new sites' keys are held, so
	// the history of the added sites is applied (V2.5).
	Backfill string `json:"backfill,omitempty"`
	// LastKeyBackupAt is the RFC 3339 time of the last owner key backup upload (V2.6).
	LastKeyBackupAt string `json:"lastKeyBackupAt,omitempty"`

	// V3.2 device verification: members marked verified by a local user
	// (kid -> keysHash at the time), the keysHash first seen per kid, and the
	// members that lost their verified mark (kid -> label) until re-verified.
	Verified   map[string]string `json:"verified,omitempty"`
	KnownKeys  map[string]string `json:"knownKeys,omitempty"`
	VerifyLost map[string]string `json:"verifyLost,omitempty"`
	// V3.2 scheduled rotation (owner): 0 = off, else 30–365 days. KeyEpoch is
	// the newest epoch this instance holds and KeyEpochAt (ms) when it first
	// held it (the relay does not date epochs).
	RotateEveryDays int   `json:"rotateEveryDays,omitempty"`
	KeyEpoch        int64 `json:"keyEpoch,omitempty"`
	KeyEpochAt      int64 `json:"keyEpochAt,omitempty"`
}

// ProtocolV2 is the protocol of rooms created by this version.
const ProtocolV2 = 2

// protocol returns the room protocol (1 for identity files without one).
func (cfg *Config) protocol() int {
	if cfg.Protocol == 0 {
		return 1
	}
	return cfg.Protocol
}

// v2 reports whether the room uses protocol v2.
func (cfg *Config) v2() bool { return cfg.protocol() == ProtocolV2 }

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
	// Retried: on Windows an antivirus or a reader holding the identity file
	// makes the rename fail for a moment.
	return atomicfile.Replace(tmp.Name(), path)
}

func (cfg *Config) identity() (*Identity, error) { return IdentityFromSeeds(cfg.Seeds) }

// keyName is the Keys entry of an epoch key: "<epoch>" in v1 rooms,
// "<epoch>/<domain>" in v2 rooms (V2.3; domain "*" or a site id).
func keyName(epoch int64, domain string) string {
	if domain == "" {
		return strconv.FormatInt(epoch, 10)
	}
	return strconv.FormatInt(epoch, 10) + "/" + domain
}

// key returns the content key of an epoch: the room key (v1) or the common
// domain "*" key (v2).
func (cfg *Config) key(epoch int64) []byte {
	if cfg.v2() {
		return cfg.domainKey(epoch, DomainCommon)
	}
	return cfg.rawKey(keyName(epoch, ""))
}

// domainKey returns the v2 key of (epoch, domain), nil when not held.
func (cfg *Config) domainKey(epoch int64, domain string) []byte {
	return cfg.rawKey(keyName(epoch, domain))
}

func (cfg *Config) rawKey(name string) []byte {
	raw, err := UnB64(cfg.Keys[name])
	if err != nil || len(raw) != 32 {
		return nil
	}
	return raw
}

// maxEpoch is the highest epoch whose (common) key this instance holds.
func (cfg *Config) maxEpoch() int64 {
	var highest int64
	for text := range cfg.Keys {
		epochText, domain, _ := strings.Cut(text, "/")
		if cfg.v2() != (domain != "") || (domain != "" && domain != DomainCommon) {
			continue
		}
		if epoch, err := strconv.ParseInt(epochText, 10, 64); err == nil && epoch > highest && cfg.key(epoch) != nil {
			highest = epoch
		}
	}
	return highest
}

// heldDomains lists the site domains (not "*") whose key of epoch is held.
func (cfg *Config) heldDomains(epoch int64) []string {
	prefix := strconv.FormatInt(epoch, 10) + "/"
	var out []string
	for name := range cfg.Keys {
		if domain, ok := strings.CutPrefix(name, prefix); ok && domain != DomainCommon && cfg.rawKey(name) != nil {
			out = append(out, domain)
		}
	}
	slices.Sort(out)
	return out
}

func (cfg *Config) setKey(epoch int64, key []byte) {
	if cfg.v2() {
		cfg.setDomainKey(epoch, DomainCommon, key)
		return
	}
	if cfg.Keys == nil {
		cfg.Keys = map[string]string{}
	}
	cfg.Keys[keyName(epoch, "")] = B64(key)
}

// setDomainKey stores a v2 key. A key already held for (epoch, domain) is
// never replaced (a relay or a racing administrator cannot swap it).
func (cfg *Config) setDomainKey(epoch int64, domain string, key []byte) bool {
	if cfg.Keys == nil {
		cfg.Keys = map[string]string{}
	}
	name := keyName(epoch, domain)
	if cfg.rawKey(name) != nil {
		return false
	}
	cfg.Keys[name] = B64(key)
	return true
}

// noteRevokedAt keeps the newest revocation time of kid.
func (cfg *Config) noteRevokedAt(kid string, ts int64) {
	if ts <= 0 {
		return
	}
	if cfg.RevokedTS == nil {
		cfg.RevokedTS = map[string]int64{}
	}
	cfg.RevokedTS[kid] = max(cfg.RevokedTS[kid], ts)
}

// revokedSince: kid is revoked and iat is not newer than the revocation
// held (or its time is unknown).
func (cfg *Config) revokedSince(kid string, iat int64) bool {
	if _, revoked := cfg.Revoked[kid]; !revoked {
		return false
	}
	ts := cfg.RevokedTS[kid]
	return ts <= 0 || iat <= ts
}
