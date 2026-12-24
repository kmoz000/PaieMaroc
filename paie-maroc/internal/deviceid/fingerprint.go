package deviceid

import (
	"fmt"
	"strconv"
)

// fingerprintHex is the number of keys-hash hex characters read (48 bits: an
// exact integer in JavaScript too).
const fingerprintHex = 12

// KeyFingerprint is the short code of a device's keys, shown on the joining
// poste next to its ID and on the owner's « Autoriser un poste »
// confirmation, to be compared by eye: the same ID claimed with other keys
// (an impostor, or a relay swapping the encryption keys) shows another code.
//
// keysHash is relaysync.KeysHash of the three public keys (signing, X25519,
// ML-KEM; hex of SHA-256). The code is its first 48 bits modulo 10^9 (48
// bits so the modulo bias stays below 1 in 280 000), as « 123 456 789 ». Same derivation in frontend/src/relay-device.tsx
// (keyFingerprint); shared vectors in testdata/fingerprint_vectors.json.
// "" when keysHash is not hex.
func KeyFingerprint(keysHash string) string {
	if len(keysHash) < fingerprintHex {
		return ""
	}
	value, err := strconv.ParseUint(keysHash[:fingerprintHex], 16, 64)
	if err != nil {
		return ""
	}
	code := value % 1_000_000_000
	return fmt.Sprintf("%03d %03d %03d", code/1_000_000, code/1000%1000, code%1000)
}
