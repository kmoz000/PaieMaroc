package relaysync

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// A client with an app-release signer adds X-Radex-App / X-Radex-App-Proof,
// and the proof verifies against the release public key over the exact
// canonical string of PROTOCOL.md V3.8, reusing the request's ts and nonce.
func TestAppProofHeaderVerifies(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := &AppReleaseSigner{kid: "release-test-kid", priv: priv}
	client := &Client{BaseURL: "https://paie-relay.radex.ma", Room: "r1", Identity: NewIdentity(), AppProof: signer}

	body := []byte(`{"hello":"world"}`)
	header := client.signedHeaders("POST", "/v1/rooms/r1/events", "after=7", body)

	if got := header.Get("X-Radex-App"); got != "release-test-kid" {
		t.Fatalf("X-Radex-App = %q", got)
	}
	ts, nonce := header.Get("X-Paie-Ts"), header.Get("X-Paie-Nonce")
	if ts == "" || nonce == "" {
		t.Fatal("missing ts/nonce")
	}
	sum := sha256.Sum256(body)
	canonical := "PAIE-APP-v1\nrelease-test-kid\nPOST\npaie-relay.radex.ma\n" +
		"/v1/rooms/r1/events?after=7\n" + ts + "\n" + nonce + "\n" + hex.EncodeToString(sum[:])
	sig, err := UnB64(header.Get("X-Radex-App-Proof"))
	if err != nil {
		t.Fatalf("proof not base64url: %v", err)
	}
	if !ed25519.Verify(pub, []byte(canonical), sig) {
		t.Fatal("app proof does not verify over the V3.8 canonical string")
	}
}

// No app proof header is sent when the client has no release key (dev build).
func TestAppProofAbsentWithoutReleaseKey(t *testing.T) {
	client := &Client{BaseURL: "https://paie-relay.radex.ma", Room: "r1", Identity: NewIdentity()}
	header := client.signedHeaders("GET", "/v1/rooms/r1/state", "", nil)
	if header.Get("X-Radex-App") != "" || header.Get("X-Radex-App-Proof") != "" {
		t.Fatal("dev build must not send an app proof")
	}
}

// ReleaseSigner returns nil unless both build-time values are present and valid.
func TestReleaseSignerNilOnDevBuild(t *testing.T) {
	if ReleaseSigner() != nil {
		t.Fatal("dev build should have no release signer")
	}
}
