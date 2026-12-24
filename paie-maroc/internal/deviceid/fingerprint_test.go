package deviceid

import (
	"encoding/json"
	"os"
	"testing"
)

// fingerprintVector is shared with frontend/src/relay-device.test.tsx.
type fingerprintVector struct {
	Name        string `json:"name"`
	KeysHash    string `json:"keysHash"`
	Fingerprint string `json:"fingerprint"`
}

func loadFingerprintVectors(t *testing.T) []fingerprintVector {
	t.Helper()
	raw, err := os.ReadFile("testdata/fingerprint_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []fingerprintVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	if len(vectors) < 5 {
		t.Fatalf("only %d vectors", len(vectors))
	}
	return vectors
}

func TestKeyFingerprintSharedVectors(t *testing.T) {
	for _, vector := range loadFingerprintVectors(t) {
		if got := KeyFingerprint(vector.KeysHash); got != vector.Fingerprint {
			t.Errorf("%s: KeyFingerprint(%q) = %q, want %q", vector.Name, vector.KeysHash, got, vector.Fingerprint)
		}
	}
}

func TestKeyFingerprintChangesWithTheKey(t *testing.T) {
	a := KeyFingerprint("66687aadf862bd776c8fc18b8e9f8e20")
	b := KeyFingerprint("66687aadf962bd776c8fc18b8e9f8e20")
	if a == "" || a == b {
		t.Fatalf("fingerprints %q and %q", a, b)
	}
}
