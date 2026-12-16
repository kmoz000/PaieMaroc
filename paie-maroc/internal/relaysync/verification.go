package relaysync

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Device verification, key alerts and scheduled rotation (PROTOCOL.md V3.2).

// SafetyNumber is hex(H("PAIE-SAFETY-v1\n" room "\n" min "\n" max)) of two
// members' keysHash (hex strings, compared as text).
func SafetyNumber(room, keysHashA, keysHashB string) string {
	low, high := keysHashA, keysHashB
	if high < low {
		low, high = high, low
	}
	return HexSHA256([]byte(lines("PAIE-SAFETY-v1", room, low, high)))
}

// FormatSafetyNumber renders a safety number as 12 groups of 5 digits: the
// 64-character hex text is cut into successive 5-byte chunks (its first 60
// bytes), each read as a big-endian integer, mod 100000.
func FormatSafetyNumber(hexText string) string {
	data := []byte(hexText)
	groups := make([]string, 0, 12)
	for i := 0; i < 12 && (i+1)*5 <= len(data); i++ {
		var value uint64
		for _, b := range data[i*5 : (i+1)*5] {
			value = value<<8 | uint64(b)
		}
		groups = append(groups, fmt.Sprintf("%05d", value%100000))
	}
	return strings.Join(groups, " ")
}

// KeyAlert is shown in the Synchronisation tab.
type KeyAlert struct {
	// Kind: "new_device" (a label reappears under a new kid while the old
	// one is revoked or pending) or "verification_lost" (a verified member's
	// keys changed).
	Kind   string `json:"kind"`
	Kid    string `json:"kid"`
	Label  string `json:"label"`
	OldKid string `json:"oldKid,omitempty"`
}

const (
	KeyAlertNewDevice        = "new_device"
	KeyAlertVerificationLost = "verification_lost"
)

// SafetyInfo is the safety number between this instance and a member.
type SafetyInfo struct {
	Kid      string `json:"kid"`
	Label    string `json:"label"`
	Number   string `json:"number"` // 12 groups of 5 digits
	Verified bool   `json:"verified"`
}

func (engine *Engine) memberKeysHash(kid string) (string, bool) {
	keys, ok := engine.roster.KeysOf(kid)
	if !ok {
		return "", false
	}
	return KeysHash(keys), true
}

// SafetyNumber returns the safety number with a member, from the roster last
// verified (no network round-trip).
func (engine *Engine) SafetyNumber(kid string) (SafetyInfo, error) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if kid == engine.identity.Kid() {
		return SafetyInfo{}, errors.New("choisissez un autre membre du groupe")
	}
	member, ok := engine.roster.Members[kid]
	theirs, known := engine.memberKeysHash(kid)
	if !ok || !known {
		return SafetyInfo{}, errors.New("membre inconnu ou non vérifiable (actualisez la liste)")
	}
	number := SafetyNumber(engine.cfg.Room, KeysHash(engine.identity.Public()), theirs)
	return SafetyInfo{Kid: kid, Label: member.Label, Number: FormatSafetyNumber(number),
		Verified: engine.cfg.Verified[kid] == theirs}, nil
}

// SetVerified marks (or unmarks) a member as verified, locally.
func (engine *Engine) SetVerified(kid string, verified bool) error {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if kid == engine.identity.Kid() {
		return errors.New("cette instance ne se vérifie pas elle-même")
	}
	if verified {
		theirs, ok := engine.memberKeysHash(kid)
		if !ok {
			return errors.New("membre inconnu ou non vérifiable (actualisez la liste)")
		}
		if engine.cfg.Verified == nil {
			engine.cfg.Verified = map[string]string{}
		}
		engine.cfg.Verified[kid] = theirs
		delete(engine.cfg.VerifyLost, kid)
	} else {
		delete(engine.cfg.Verified, kid)
	}
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.updateKeyAlerts()
	return nil
}

// Verified returns the members marked verified whose keys still match.
func (engine *Engine) Verified() map[string]bool {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	out := map[string]bool{}
	for kid, hash := range engine.cfg.Verified {
		if current, ok := engine.memberKeysHash(kid); ok && current == hash {
			out[kid] = true
		}
	}
	return out
}

// OwnerKid returns the kid of the group owner.
func (engine *Engine) OwnerKid() string {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	return engine.cfg.OwnerKid
}

// MemberLabel returns the label of a verified member of the last roster.
func (engine *Engine) MemberLabel(kid string) (string, bool) {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	member, ok := engine.roster.Members[kid]
	return member.Label, ok
}

func normalLabel(label string) string { return strings.ToLower(strings.TrimSpace(label)) }

// updateKeyAlerts records first-seen keys, drops verified marks whose keys
// changed and publishes the alerts (engine.mu held).
func (engine *Engine) updateKeyAlerts() {
	cfg := engine.cfg
	changed := false
	if cfg.KnownKeys == nil {
		cfg.KnownKeys = map[string]string{}
	}
	for kid := range engine.roster.Members {
		hash, ok := engine.memberKeysHash(kid)
		if !ok {
			continue
		}
		if known, seen := cfg.KnownKeys[kid]; !seen {
			cfg.KnownKeys[kid], changed = hash, true
		} else if known != hash {
			cfg.KnownKeys[kid], changed = hash, true
		}
	}
	for kid, hash := range cfg.Verified {
		current, ok := engine.memberKeysHash(kid)
		if ok && current != hash {
			if cfg.VerifyLost == nil {
				cfg.VerifyLost = map[string]string{}
			}
			cfg.VerifyLost[kid] = engine.roster.Members[kid].Label
			delete(cfg.Verified, kid)
			changed = true
		}
	}
	if changed {
		if err := SaveConfig(engine.cfgPath, cfg); err != nil {
			engine.logf("relaysync: vérification des appareils: %v", err)
		}
	}
	alerts := []KeyAlert{}
	self := engine.identity.Kid()
	for kid, label := range cfg.VerifyLost {
		alerts = append(alerts, KeyAlert{Kind: KeyAlertVerificationLost, Kid: kid, Label: label})
	}
	for _, listed := range engine.members {
		member, ok := engine.roster.Members[listed.Kid]
		if !ok || listed.Kid == self || member.Status != StatusActive || cfg.Verified[listed.Kid] != "" {
			continue
		}
		if _, revoked := cfg.Revoked[listed.Kid]; revoked {
			continue
		}
		for _, other := range engine.members {
			if other.Kid == listed.Kid || normalLabel(other.Label) != normalLabel(listed.Label) || other.JoinedAt > listed.JoinedAt {
				continue
			}
			_, revoked := cfg.Revoked[other.Kid]
			if other.Status == StatusRevoked || other.Status == StatusPending || revoked {
				alerts = append(alerts, KeyAlert{Kind: KeyAlertNewDevice, Kid: listed.Kid, Label: listed.Label, OldKid: other.Kid})
				break
			}
		}
	}
	sort.SliceStable(alerts, func(i, j int) bool {
		if alerts[i].Kind != alerts[j].Kind {
			return alerts[i].Kind < alerts[j].Kind
		}
		return alerts[i].Kid < alerts[j].Kid
	})
	engine.setStatus(func(status *Status) { status.KeyAlerts = alerts })
}

// ---------------------------------------------------------------- rotation

// SetRotation sets the owner's scheduled rotation (0 = off, 30–365 days).
func (engine *Engine) SetRotation(days int) error {
	if days != 0 && (days < 30 || days > 365) {
		return errors.New("rotation programmée : 0 (désactivée) ou de 30 à 365 jours")
	}
	engine.mu.Lock()
	defer engine.mu.Unlock()
	if engine.cfg.Role != RoleOwner {
		return errors.New("seul le propriétaire du groupe programme la rotation des clés")
	}
	engine.cfg.RotateEveryDays = days
	if engine.cfg.KeyEpochAt == 0 {
		engine.cfg.KeyEpoch, engine.cfg.KeyEpochAt = engine.cfg.maxEpoch(), engine.now().UnixMilli()
	}
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		return err
	}
	engine.syncStatusFromConfig()
	return nil
}

// noteEpoch dates the newest epoch the first time it is held (engine.mu
// held). An identity without a date gets "now": enabling the schedule never
// rotates at once.
func (engine *Engine) noteEpoch(epoch int64) {
	if epoch <= 0 || (engine.cfg.KeyEpoch == epoch && engine.cfg.KeyEpochAt > 0) {
		return
	}
	engine.cfg.KeyEpoch, engine.cfg.KeyEpochAt = epoch, engine.now().UnixMilli()
	if err := SaveConfig(engine.cfgPath, engine.cfg); err != nil {
		engine.logf("relaysync: date de la clé: %v", err)
	}
	engine.syncStatusFromConfig()
}

// rotationDue reports whether the owner's schedule asks for a new epoch.
func (engine *Engine) rotationDue() bool {
	cfg := engine.cfg
	if cfg.Role != RoleOwner || cfg.RotateEveryDays <= 0 || cfg.KeyEpochAt == 0 || cfg.KeyEpoch < engine.epoch {
		return false
	}
	age := engine.now().Sub(time.UnixMilli(cfg.KeyEpochAt))
	return age >= time.Duration(cfg.RotateEveryDays)*24*time.Hour
}

// announceRotation tells the members a new epoch exists (engine.mu held).
// A failure never undoes the rotation: members also see the relay's rekey push.
func (engine *Engine) announceRotation(ctx context.Context) {
	signal, err := engine.prepareSignal(SignalToAll, "keys.rotated", map[string]any{"epoch": engine.epoch})
	if err == nil {
		err = engine.client.PostSignal(ctx, signal)
	}
	if err != nil {
		engine.logf("relaysync: annonce de rotation non envoyée: %v", err)
	}
}
